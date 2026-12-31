# Diseño: qué garantiza el sistema y cómo falla

Este documento completa al [README](../README.md) (cómo correrlo y arquitectura) y
a los ADR (por qué se decidió cada cosa). Acá está lo que hay que saber para
tocarlo sin romperlo.

## Flujo del checkout y los eventos

```mermaid
sequenceDiagram
    participant C as Cliente
    participant B as Backend
    participant R as Redis
    participant P as Postgres
    participant K as Kafka
    participant H as ClickHouse
    C->>B: POST /checkout
    B->>R: lee el carrito
    B->>P: BEGIN, FOR UPDATE, verifica, descuenta, crea pedido, COMMIT
    Note over B,K: Desde acá nada se puede deshacer
    B->>R: borra lo comprado
    B->>K: order.created (orders.events)
    B->>K: offer.changed (offers.events)
    B-->>C: 201
    K->>B: offer.changed
    B->>P: relee ofertas y guarda la Buy Box
    K->>B: order.created
    B->>H: inserta una fila por item
```

## Invariantes

| Nunca pasa que… | Lo garantiza | Lo prueba |
|---|---|---|
| Se venda stock que no existe | `SELECT ... FOR UPDATE` ([ADR-003](adr/ADR-003-transactional-checkout.md)) y `CHECK (stock >= 0)` | E2E «última unidad con 10 checkouts simultáneos» |
| Quede un pedido a medias | Una sola transacción | E2E «falta stock: rollback completo» |
| Se cobre un precio viejo | Carrito y checkout leen `offers`, nunca `buy_box` | E2E «carrito» |
| Un pedido cambie porque cambió la oferta | Copia de título y precio en `order_items` | E2E «compra, snapshot, reporte y envío» |
| Gane la Buy Box una oferta sin stock | `catalog.Rank` | `TestRank` |
| Un cambio de estado sume ventas | El reporte solo usa `order.created` | `TestRows` y E2E «compra, snapshot, reporte y envío» |

Los E2E corren con el stack levantado:
`E2E_URL=http://localhost:3000 go test ./e2e -count=1 -v`.

## Modos de falla

Cada servicio se apagó con `docker compose stop` mientras se usaba la API, y se
volvió a prender (medido el 2026-12-30).

| Caído | Qué deja de andar | Qué sigue andando | Al volver |
|---|---|---|---|
| Elasticsearch | Búsqueda con texto (502) | Catálogo, detalle, carrito, checkout, reportes | No se perdió ninguna venta ni cambio |
| ClickHouse | `/api/stats` (502) | Todo lo demás | La venta hecha durante la caída aparece en el reporte: esperó en Kafka |
| Redis | Ver el carrito y comprar (500) | Catálogo, búsqueda, cambiar ofertas, pedidos, reportes | El carrito sigue ahí (Redis usa `appendonly`) |
| Kafka | Nada a la vista: el checkout responde 201 | Toda la API | **La venta no llega nunca al reporte y la Buy Box queda vieja** |
| Postgres | Catálogo, búsqueda, detalle, carrito, ofertas, checkout y pedidos (500) | `/api/stats` | El carrito sigue en Redis |

Dos cosas para tener presentes:

- **Una caída de Kafka es silenciosa.** El cliente no ve ningún error; solo queda
  un log `no se pudieron publicar N evento(s)`. La Buy Box se corrige con el
  próximo cambio de ese producto. El reporte no se corrige solo.
- **`/health` responde 200 aunque Postgres esté caído.** Solo dice que el proceso
  está vivo, no que puede atender.

### Sin probar (sale de leer el código)

| Situación | Qué debería pasar |
|---|---|
| Reiniciar el backend | Recalcula todas las Buy Box y reindexa el catálogo; no recupera ventas del reporte |
| Kafka colgado en vez de apagado | Cada publicación espera hasta 5 s; el checkout publica dos veces |
| El backend muere justo después del `COMMIT` | El pedido vale, el carrito queda lleno y no salen los eventos |
| El consumer de reportes muere entre el insert y el commit del offset | Ese lote se cuenta dos veces |
| Crear un producto con Elasticsearch caído | Responde 201 y no aparece en la búsqueda hasta el próximo arranque |

## Cuándo revisar cada decisión

| Si pasa esto… | Se rompe | Habría que |
|---|---|---|
| El reporte tiene que cuadrar con los pedidos | Publicar después del commit, sin reintento persistente | Transactional Outbox |
| El cliente reintenta el `POST /checkout` | Se pueden crear dos pedidos | `Idempotency-Key` |
| Una oferta vende muchísimo | Los checkouts de esa oferta pasan de a uno | Reservas o stock repartido |
| Miles de cambios por segundo en un producto | Un recálculo de Buy Box por evento | Juntar los eventos de una ventana corta |
| Hay una segunda réplica del backend | Los pedidos avanzan el doble de rápido | Elegir un líder para el worker de envíos |
| El catálogo llega a miles de productos | Listado sin paginar y arranque lento | Paginar y mover la reconstrucción a un comando |
| Hay usuarios reales | Carrito y pedidos son de `demo` | Autenticación y carrito `cart:<id>` |

## Material de estudio

[`study-book/how-amazon-works.html`](../study-book/how-amazon-works.html) explica
el ejercicio para aprenderlo. Refleja el código al 2026-12-30 y no se actualiza
solo: ante una diferencia, vale el código.
