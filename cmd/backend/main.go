// El backend es un solo binario: API HTTP, worker de envíos y dos consumers (Buy
// Box y reportes). Se comunican por Kafka y las bases, no por memoria, así que
// separarlos en procesos sería mover estas goroutines a otros main.
package main

import (
	"context"
	"database/sql"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	_ "github.com/lib/pq"
	"github.com/redis/go-redis/v9"
	"github.com/segmentio/kafka-go"

	"github.com/patricioarmesto/0014-amazon/internal/api"
	"github.com/patricioarmesto/0014-amazon/internal/buybox"
	"github.com/patricioarmesto/0014-amazon/internal/cart"
	"github.com/patricioarmesto/0014-amazon/internal/catalog"
	"github.com/patricioarmesto/0014-amazon/internal/events"
	"github.com/patricioarmesto/0014-amazon/internal/report"
	"github.com/patricioarmesto/0014-amazon/internal/search"
	"github.com/patricioarmesto/0014-amazon/internal/shipping"
	"github.com/patricioarmesto/0014-amazon/internal/store"
)

func env(key string) string {
	v := os.Getenv(key)
	if v == "" {
		log.Fatalf("falta la variable %s", key)
	}
	return v
}

// cartTTL sale de CART_TTL_SECONDS (default 7 días). Es configurable para poder
// ver vencer un carrito en segundos.
func cartTTL() time.Duration {
	raw := os.Getenv("CART_TTL_SECONDS")
	if raw == "" {
		return 7 * 24 * time.Hour
	}
	seconds, err := strconv.Atoi(raw)
	if err != nil || seconds <= 0 {
		log.Fatalf("CART_TTL_SECONDS tiene que ser un entero mayor a 0, no %q", raw)
	}
	return time.Duration(seconds) * time.Second
}

// rebuildDerived rehace los datos derivados: la Buy Box de cada producto y el índice
// de Elasticsearch. La primera vez procesa el seed; las siguientes repara lo que se
// haya perdido, por ejemplo un evento que no llegó a Kafka.
//
// shortcut: recorre todo el catálogo antes de atender; con miles de productos,
// moverlo a un comando aparte.
func rebuildDerived(ctx context.Context, st *store.Store, index search.Index) error {
	if err := index.Ensure(ctx); err != nil {
		return err
	}
	list, err := st.Products(ctx, "")
	if err != nil {
		return err
	}
	products := make([]catalog.Product, len(list))
	for i, l := range list {
		products[i] = l.Product
		if err := st.RefreshBuyBox(ctx, l.ID); err != nil {
			return err
		}
	}
	return index.Add(ctx, products...)
}

func main() {
	// Con SIGTERM (docker compose down / restart) se cancela el contexto.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := sql.Open("postgres", env("POSTGRES_DSN"))
	if err != nil {
		log.Fatal(err)
	}
	st := &store.Store{DB: db}
	index := search.Index{URL: env("ELASTICSEARCH_URL")}
	broker := env("KAFKA_BROKER")
	pub := events.NewPublisher(broker)
	ch := report.ClickHouse{URL: env("CLICKHOUSE_URL"), User: env("CLICKHOUSE_USER"), Password: env("CLICKHOUSE_PASSWORD")}
	a := &api.API{
		Store: st,
		Cart:  &cart.Cart{Redis: redis.NewClient(&redis.Options{Addr: env("REDIS_ADDR")}), TTL: cartTTL()},
		Pub:   pub,
		Index: index,
	}

	if !events.Retry(ctx, "reconstruir derivados", func() error { return rebuildDerived(ctx, st, index) }) {
		return
	}

	sales := events.NewReader(broker, "reporter", events.OrdersTopic)
	offers := events.NewReader(broker, "buybox", events.OffersTopic)
	var workers sync.WaitGroup
	workers.Go(func() { shipping.Run(ctx, st, pub) })
	workers.Go(func() { ch.Run(ctx, sales) })
	workers.Go(func() { buybox.Run(ctx, st, offers) })

	mux := http.NewServeMux()
	a.Routes(mux)
	mux.HandleFunc("GET /api/stats", ch.Stats)
	srv := &http.Server{Addr: ":8080", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		log.Print("backend escuchando en :8080")
		if err := srv.ListenAndServe(); err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	<-ctx.Done()
	timeout, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(timeout); err != nil {
		log.Printf("shutdown: %v", err)
	}
	workers.Wait()
	// Cerrar los readers los saca del grupo. Si el proceso muere sin avisar, Kafka
	// espera ~30s antes de darle las particiones al siguiente, y mientras tanto ni la
	// Buy Box ni el reporte se actualizan.
	for _, r := range []*kafka.Reader{sales, offers} {
		if err := r.Close(); err != nil {
			log.Printf("kafka: %v", err)
		}
	}
	log.Print("backend apagado")
}
