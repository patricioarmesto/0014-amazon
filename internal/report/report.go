// Package report pasa las ventas de Kafka a ClickHouse y responde el dashboard.
//
// Por qué no sumar directo en Postgres: "ventas por categoría de todo el año"
// recorre muchísimas filas, y haría competir al reporte con los checkouts por la
// misma base. ClickHouse guarda por columnas y está hecho para esas sumas. A
// cambio llega con un poco de atraso y no sirve para cambiar una fila: el pedido
// y su estado viven en Postgres, y acá solo queda la venta.
package report

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/segmentio/kafka-go"

	"github.com/patricioarmesto/0014-amazon/internal/events"
)

type ClickHouse struct{ URL, User, Password string }

func (c ClickHouse) query(ctx context.Context, sql string, body []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	q := req.URL.Query()
	q.Set("database", "amazon")
	q.Set("query", sql)
	// Sin esto ClickHouse devuelve los enteros de 64 bits como strings.
	q.Set("output_format_json_quote_64bit_integers", "0")
	req.URL.RawQuery = q.Encode()
	req.SetBasicAuth(c.User, c.Password)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	out, err := io.ReadAll(res.Body)
	if err == nil && res.StatusCode != http.StatusOK {
		err = fmt.Errorf("clickhouse %d: %s", res.StatusCode, out)
	}
	return out, err
}

type row struct {
	Date        string `json:"date"`
	OrderID     string `json:"order_id"`
	Category    string `json:"category"`
	SellerName  string `json:"seller_name"`
	AmountCents int    `json:"amount_cents"`
	EventType   string `json:"event_type"`
}

// rows convierte un mensaje en una fila por item. Solo le interesa
// order.created: si también contara order.status_changed, cada pedido sumaría
// cuatro veces, una por estado.
func rows(value []byte) ([]row, error) {
	var ev events.OrderEvent
	if err := json.Unmarshal(value, &ev); err != nil {
		return nil, err
	}
	if ev.Type != events.OrderCreated {
		return nil, nil
	}
	var list []row
	for _, it := range ev.Items {
		list = append(list, row{ev.OccurredAt.UTC().Format(time.DateTime), ev.OrderID, it.Category, it.SellerName, it.AmountCents, ev.Type})
	}
	return list, nil
}

// Run junta eventos y los inserta en lote: cada INSERT en ClickHouse crea un
// archivo nuevo en disco, así que rinde con pocos inserts grandes y sufre con
// muchos de una fila.
//
// El offset se confirma después del insert. Si el proceso muere entre los dos, al
// volver repite el lote y esas ventas cuentan dos veces; al revés, se perderían.
// Que no pase ninguna de las dos es Exactly-Once, fuera de alcance a propósito.
func (c ClickHouse) Run(ctx context.Context, r *kafka.Reader) {
	for ctx.Err() == nil {
		first, err := r.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("reportes: %v", err)
				time.Sleep(time.Second)
			}
			continue
		}
		batch := []kafka.Message{first}
		window, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		for len(batch) < 100 {
			m, err := r.FetchMessage(window)
			if err != nil {
				break
			}
			batch = append(batch, m)
		}
		cancel()

		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		for _, m := range batch {
			list, err := rows(m.Value)
			if err != nil {
				// Reintentar no lo va a arreglar, y trabarse frenaría a los demás.
				log.Printf("reportes: evento ilegible, se descarta: %v", err)
				continue
			}
			for _, one := range list {
				if err := enc.Encode(one); err != nil {
					log.Printf("reportes: %v", err)
				}
			}
		}
		// Con ClickHouse caído se queda reintentando sin confirmar el offset: los
		// eventos esperan en Kafka y el reporte se atrasa, pero no pierde ventas.
		if buf.Len() > 0 && !events.Retry(ctx, "insert en clickhouse", func() error {
			_, err := c.query(ctx, "INSERT INTO orders_report FORMAT JSONEachRow", buf.Bytes())
			return err
		}) {
			return
		}
		if err := r.CommitMessages(ctx, batch...); err != nil {
			log.Printf("reportes: commit: %v", err)
		}
	}
}

// Stats responde GET /api/stats?by-day, ?by-category y ?by-seller.
func (c ClickHouse) Stats(w http.ResponseWriter, r *http.Request) {
	var sql string
	switch q := r.URL.Query(); {
	case q.Has("by-day"):
		sql = `SELECT toDate(date) AS day, sum(amount_cents) AS amount_cents FROM orders_report GROUP BY day ORDER BY day`
	case q.Has("by-category"):
		sql = `SELECT category, sum(amount_cents) AS amount_cents FROM orders_report GROUP BY category ORDER BY amount_cents DESC`
	case q.Has("by-seller"):
		sql = `SELECT seller_name, sum(amount_cents) AS amount_cents FROM orders_report GROUP BY seller_name ORDER BY amount_cents DESC`
	default:
		reply(w, http.StatusBadRequest, `{"error":"usá ?by-day, ?by-category o ?by-seller"}`)
		return
	}
	out, err := c.query(r.Context(), sql+" FORMAT JSON", nil)
	var res struct {
		Data json.RawMessage `json:"data"`
	}
	if err == nil {
		err = json.Unmarshal(out, &res)
	}
	if err != nil {
		log.Printf("stats: %v", err)
		reply(w, http.StatusBadGateway, `{"error":"reportes no disponibles"}`)
		return
	}
	reply(w, http.StatusOK, string(res.Data))
}

func reply(w http.ResponseWriter, code int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	io.WriteString(w, body)
}
