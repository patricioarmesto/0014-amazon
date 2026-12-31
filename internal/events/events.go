// Package events envuelve Kafka: los topics, los mensajes y cómo se publican.
package events

import (
	"context"
	"encoding/json"
	"log"
	"slices"
	"time"

	"github.com/segmentio/kafka-go"
)

const (
	OrdersTopic   = "orders.events"
	OffersTopic   = "offers.events"
	OfferChanged  = "offer.changed"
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

// OfferEvent avisa que cambió una oferta de un producto. No lleva precio ni stock a
// propósito: quien lo consume lee el valor actual, y así un evento atrasado no
// puede pisar un dato más nuevo.
type OfferEvent struct {
	Type      string `json:"type"`
	ProductID string `json:"product_id"`
}

type Publisher struct{ w *kafka.Writer }

func NewPublisher(broker string) *Publisher {
	return &Publisher{&kafka.Writer{
		Addr: kafka.TCP(broker),
		// Misma key, misma partición, y Kafka solo garantiza orden dentro de una
		// partición. En pedidos la key es el id del pedido: "enviado" no llega antes
		// que "preparando". En ofertas es el id del producto: a un producto lo procesa
		// un solo consumer, y distintos productos se reparten entre particiones.
		Balancer:     &kafka.Hash{},
		RequiredAcks: kafka.RequireAll,
		// El default junta mensajes durante 1 segundo; acá queremos verlo enseguida.
		BatchTimeout: 10 * time.Millisecond,
	}}
}

func (p *Publisher) PublishOrders(ctx context.Context, events ...OrderEvent) {
	messages := make([]kafka.Message, 0, len(events))
	for _, e := range events {
		messages = append(messages, message(OrdersTopic, e.OrderID, e))
	}
	p.publish(ctx, messages)
}

// PublishOfferChanges avisa una vez por producto, aunque hayan cambiado varias de
// sus ofertas: la Buy Box se recalcula por producto.
func (p *Publisher) PublishOfferChanges(ctx context.Context, productIDs ...string) {
	slices.Sort(productIDs)
	var messages []kafka.Message
	for _, id := range slices.Compact(productIDs) {
		messages = append(messages, message(OffersTopic, id, OfferEvent{OfferChanged, id}))
	}
	p.publish(ctx, messages)
}

func message(topic, key string, event any) kafka.Message {
	body, err := json.Marshal(event)
	if err != nil {
		panic(err) // solo structs propios con campos simples: no puede fallar
	}
	return kafka.Message{Topic: topic, Key: []byte(key), Value: body}
}

// publish se llama DESPUÉS del commit en Postgres: publicar antes anunciaría algo
// que todavía puede fallar. Si Kafka no responde, el cambio ya está guardado y es
// válido, así que solo lo logueamos: falta esa venta en el reporte, o la Buy Box
// queda vieja hasta el próximo cambio de ese producto o el próximo arranque.
// Garantizar el envío pide un Transactional Outbox, fuera de alcance a propósito.
func (p *Publisher) publish(ctx context.Context, messages []kafka.Message) {
	// Si el cliente cortó la conexión, el evento tiene que salir igual.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := p.w.WriteMessages(ctx, messages...); err != nil {
		log.Printf("no se pudieron publicar %d evento(s): %v", len(messages), err)
	}
}

func NewReader(broker, group, topic string) *kafka.Reader {
	return kafka.NewReader(kafka.ReaderConfig{
		Brokers:     []string{broker},
		GroupID:     group,
		Topic:       topic,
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
