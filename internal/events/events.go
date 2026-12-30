// Package events envuelve Kafka: el topic, los mensajes y cómo se publican.
package events

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/segmentio/kafka-go"
)

const (
	OrdersTopic   = "orders.events"
	OrderCreated  = "order.created"
	StatusChanged = "order.status_changed"
)

// OrderEvent lleva todo lo que necesita quien lo consume (categoría, vendedor,
// importe). Así el reporte no tiene que volver a consultar Postgres, donde
// además esos datos ya podrían haber cambiado.
type OrderEvent struct {
	Type       string    `json:"type"`
	OrderID    string    `json:"order_id"`
	Status     string    `json:"status"`
	OccurredAt time.Time `json:"occurred_at"`
	Items      []Item    `json:"items,omitempty"` // solo en order.created
}

type Item struct {
	Category    string `json:"category"`
	SellerName  string `json:"seller_name"`
	AmountCents int    `json:"amount_cents"`
}

type Publisher struct{ w *kafka.Writer }

func NewPublisher(broker string) *Publisher {
	return &Publisher{&kafka.Writer{
		Addr:  kafka.TCP(broker),
		Topic: OrdersTopic,
		// La key es el id del pedido: misma key, misma partición, y Kafka solo
		// garantiza orden dentro de una partición. Así "enviado" no llega antes
		// que "preparando" para un mismo pedido.
		Balancer:     &kafka.Hash{},
		RequiredAcks: kafka.RequireAll,
		// El default junta mensajes durante 1 segundo; acá queremos verlo enseguida.
		BatchTimeout: 10 * time.Millisecond,
	}}
}

// Publish se llama DESPUÉS del commit en Postgres: publicar antes anunciaría un
// pedido que todavía puede fallar. Si Kafka no responde, el pedido ya existe y
// es válido, así que solo lo logueamos; esa venta falta en el reporte.
// Garantizar el envío pide un Transactional Outbox, fuera de alcance a propósito.
func (p *Publisher) Publish(ctx context.Context, events ...OrderEvent) {
	// Si el cliente cortó la conexión, el evento tiene que salir igual.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	messages := make([]kafka.Message, 0, len(events))
	for _, e := range events {
		body, err := json.Marshal(e)
		if err != nil {
			log.Printf("evento %s: %v", e.OrderID, err)
			continue
		}
		messages = append(messages, kafka.Message{Key: []byte(e.OrderID), Value: body})
	}
	if err := p.w.WriteMessages(ctx, messages...); err != nil {
		log.Printf("no se pudieron publicar %d evento(s): %v", len(messages), err)
	}
}

func NewReader(broker, group string) *kafka.Reader {
	return kafka.NewReader(kafka.ReaderConfig{
		Brokers:     []string{broker},
		GroupID:     group,
		Topic:       OrdersTopic,
		StartOffset: kafka.FirstOffset,
		MaxBytes:    10e6,
		// Con el default (10s) una lectura pendiente demora el apagado todo ese rato.
		MaxWait: 500 * time.Millisecond,
	})
}

// Retry insiste hasta que fn ande o se cancele ctx (en ese caso devuelve false).
func Retry(ctx context.Context, what string, fn func() error) bool {
	for {
		err := fn()
		if err == nil {
			return true
		}
		log.Printf("%s: %v (reintento en 2s)", what, err)
		select {
		case <-ctx.Done():
			return false
		case <-time.After(2 * time.Second):
		}
	}
}
