// Package shipping SIMULA el sistema de logística. En la realidad estos cambios
// los disparan personas y máquinas: alguien arma el paquete, un camión lo escanea,
// un repartidor confirma la entrega. Acá los dispara un reloj, para poder ver el
// recorrido completo del pedido en un minuto.
//
// Lo que sí se parece a lo real es la forma: la logística cambia el estado en la
// fuente de verdad y lo anuncia en Kafka, sin saber quién escucha.
package shipping

import (
	"context"
	"log"
	"time"

	"github.com/patricioarmesto/0014-amazon/internal/events"
	"github.com/patricioarmesto/0014-amazon/internal/store"
)

const interval = 20 * time.Second

// Run avanza todos los pedidos un paso cada 20 segundos. El reloj es global y no
// por pedido: uno recién creado puede avanzar enseguida si justo toca el tick.
//
// shortcut: supone un solo backend; con dos réplicas los pedidos avanzarían al
// doble de velocidad y haría falta elegir un líder.
func Run(ctx context.Context, st *store.Store, pub *events.Publisher) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		changes, err := st.AdvanceOrders(ctx)
		if err != nil {
			log.Printf("envíos: %v", err) // el próximo tick lo reintenta
			continue
		}
		if len(changes) == 0 {
			continue
		}
		batch := make([]events.OrderEvent, 0, len(changes))
		for _, c := range changes {
			log.Printf("envíos: pedido %s -> %s", c.OrderID, c.Status)
			batch = append(batch, events.OrderEvent{
				Type: events.StatusChanged, OrderID: c.OrderID, Status: c.Status, OccurredAt: time.Now().UTC(),
			})
		}
		pub.PublishOrders(ctx, batch...)
	}
}
