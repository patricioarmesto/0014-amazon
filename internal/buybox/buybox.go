// Package buybox mantiene la Buy Box guardada en cada producto.
//
// El catálogo se lee muchísimo más de lo que cambian las ofertas. Calcular la
// ganadora en cada lectura repite la misma cuenta miles de veces; guardarla la
// hace una vez por cambio, y la grilla lee una sola tabla.
//
// Se hace aparte, por Kafka, para que el vendedor que cambia un precio y el
// cliente que compra no esperen este cálculo. El costo es consistencia eventual:
// por un instante el catálogo puede mostrar a la ganadora anterior. No afecta lo
// que se cobra, porque el checkout lee precio y stock de la oferta.
package buybox

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/segmentio/kafka-go"

	"github.com/patricioarmesto/0014-amazon/internal/events"
	"github.com/patricioarmesto/0014-amazon/internal/store"
)

// Run consume offers.events. Del evento usa solo el id del producto y relee las
// ofertas: así no importa si llega repetido o tarde, el resultado siempre sale
// del estado actual. El offset se confirma después de guardar; ante una caída el
// evento se repite, y recalcular dos veces da lo mismo.
//
// shortcut: recalcula una vez por evento; si un producto muy vendido genera miles
// por segundo, juntar los de una ventana corta y recalcular una vez por producto.
func Run(ctx context.Context, st *store.Store, r *kafka.Reader) {
	for ctx.Err() == nil {
		msg, err := r.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("buy box: %v", err)
				time.Sleep(time.Second)
			}
			continue
		}
		var ev events.OfferEvent
		if err := json.Unmarshal(msg.Value, &ev); err != nil {
			log.Printf("buy box: evento ilegible, se descarta: %v", err)
		} else if !events.Retry(ctx, "recalcular buy box", func() error { return st.RefreshBuyBox(ctx, ev.ProductID) }) {
			return
		}
		if err := r.CommitMessages(ctx, msg); err != nil {
			log.Printf("buy box: commit: %v", err)
		}
	}
}
