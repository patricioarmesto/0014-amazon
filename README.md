# 0014-amazon — ¿Cómo funciona Amazon?

Ejercicio 0014 del curso "¿Cómo funciona...?", nivel Medio, track E-commerce /
Pagos · repo `patricioarmesto/0014-amazon`.

## Qué se construye

Un mini Amazon en localhost: un catálogo donde varios vendedores compiten por la
Buy Box, búsqueda por relevancia, carrito con vencimiento, checkout sin sobreventa,
envío simulado y reportes de ventas. El código está comentado en español
rioplatense, explicando el porqué de cada decisión.

## Cómo correrlo

```bash
docker compose up
```

Abrir http://localhost:3000. La primera vez tarda por la descarga de imágenes.

- Después de cambiar código: `docker compose up --build`.
- Si el puerto 3000 está ocupado: `FRONTEND_PORT=3009 docker compose up`.
- Para borrar todos los datos: `docker compose down -v`.
- Elasticsearch necesita cerca de 1 GB de RAM libre en Docker.

## Arquitectura en texto

```
Navegador ── :3000 ──> nginx (frontend React)
                          │
                          v
                    backend (Go, :8080)
  GET /products?query= ──> Elasticsearch (ids por relevancia) ──> Postgres
  GET /products ──> Postgres (producto con su Buy Box ya guardada)
  PATCH /offers/:id ──> Postgres ──> Kafka (offer.changed)
  /cart ──> Redis (cantidades) + Postgres (precio y stock actuales)
  POST /checkout ──> Redis (leer carrito)
                 ──> Postgres (una transacción: bloquear, descontar, crear pedido)
                 ──> Redis (vaciar) ──> Kafka (order.created y offer.changed)

  offers.events ──> consumer ──> relee ofertas ──> guarda la Buy Box en products
  worker de envíos (cada 20 s) ──> Postgres ──> Kafka (order.status_changed)
  orders.events ──> consumer (solo order.created) ──> ClickHouse ──> GET /api/stats
```

El backend es un solo binario; API, worker y consumers corren como goroutines.

| Pieza | Código |
|---|---|
| Producto, oferta y regla de Buy Box | `internal/catalog` |
| Consumer que recalcula la Buy Box | `internal/buybox` |
| SQL, checkout y pedidos | `internal/store` |
| Carrito en Redis | `internal/cart` |
| Índice y búsqueda | `internal/search` |
| HTTP | `internal/api` |
| Envío simulado | `internal/shipping` |
| Consumer y reportes | `internal/report` |
| Kafka | `internal/events` |

### Endpoints

| Método y ruta | Respuestas |
|---|---|
| `GET /products?query=&category=` | 200, 502 si el buscador está caído |
| `GET /products/:id` | 200, 404 |
| `POST /products` `{sku, title, description, category}` | 201, 400, 409 |
| `PATCH /offers/:id` `{price_cents, stock}` | 200, 400, 404 |
| `GET /cart` | 200 |
| `POST /cart/items` `{offer_id, quantity}` | 200, 400, 404 |
| `PATCH /cart/items/:offer_id` `{quantity}` | 200, 400, 404 |
| `DELETE /cart/items/:offer_id` | 200 |
| `POST /checkout` | 201, 400 carrito vacío, 409 falta stock |
| `GET /orders`, `GET /orders/:id` | 200, 404 |
| `GET /api/stats?by-day`, `?by-category`, `?by-seller` | Agregados desde ClickHouse |
| `GET /health` | 200 |

## Alcance y decisiones de diseño

Invariantes, modos de falla y cuándo revisar cada decisión:
[docs/design.md](docs/design.md).

- El producto es la ficha del catálogo; la oferta es el precio, stock y envío de
  cada vendedor. La Buy Box sale de una regla fija
  ([ADR-001](docs/adr/ADR-001-product-offer-buy-box.md)).
- La Buy Box se guarda en el producto y se recalcula por Kafka con cada cambio de
  oferta, así el catálogo lee una sola tabla. Puede atrasarse un instante; el precio
  que se cobra sale siempre de la oferta
  ([ADR-005](docs/adr/ADR-005-async-buy-box.md)).
- El carrito vive en Redis con TTL y guarda cantidades, no precios
  ([ADR-002](docs/adr/ADR-002-redis-cart-ttl.md)).
- El checkout bloquea las ofertas y descuenta stock en la misma transacción que
  crea el pedido ([ADR-003](docs/adr/ADR-003-transactional-checkout.md)).
- Elasticsearch es un índice derivado, sin precio ni stock
  ([ADR-004](docs/adr/ADR-004-elasticsearch-derived-index.md)).
- El pedido guarda una copia del título y del precio: no cambia aunque cambie la
  oferta.
- Las ventas se reportan desde ClickHouse, con una fila por item. La entrega es "al
  menos una vez": si el consumer muere justo después de insertar, ese lote puede
  contarse dos veces. La fuente de verdad sigue siendo el pedido en Postgres.
- Hay un tope de 20 unidades por oferta en el carrito y de un millón de pesos por
  precio, para que los totales entren en un `int`.
- El usuario es fijo (`demo`) y el puerto escucha solo en `127.0.0.1`.

## Qué queda fuera a propósito

Pagos reales, devoluciones, recomendaciones personalizadas, precios dinámicos,
logística real, antifraude, cuentas de usuario, Idempotency-Key, Transactional
Outbox, DLT, Exactly-Once, Schema Registry, manejo fino de rebalancing y monitoreo
de producción. Están **fuera de alcance a propósito**: el objetivo es entender
catálogo, ofertas, carrito y checkout.

Una consecuencia para tener en cuenta: sin Idempotency-Key, dos `POST /checkout`
simultáneos con stock de sobra crean dos pedidos. El frontend deshabilita el botón
mientras espera; la solución completa se ve en los ejercicios 0003 y 0007.

## Cómo probar

1. Buscá `auriculares`: primero aparecen los auriculares y después el parlante, que
   solo los nombra en la descripción. También sirve una palabra a medio escribir,
   como `auri`.
2. Entrá a un producto y mirá qué oferta gana y por qué. Cambiá un precio o dejá al
   ganador sin stock.
3. Agregá productos, comprá y seguí el pedido en **Mis pedidos**. Llega a
   `entregado` en cerca de un minuto.
4. Subí el precio de una oferta que ya compraste: el pedido no cambia.
5. En **Cómo romperlo** probá la última unidad dos veces y la guerra de precios.
6. Para ver vencer el carrito, usá un TTL corto y después volvé al normal:
   ```bash
   CART_TTL_SECONDS=15 docker compose up -d backend
   docker compose up -d backend
   ```
7. Mirá cada pieza por dentro:
   ```bash
   docker compose exec redis redis-cli HGETALL cart:demo
   docker compose exec elasticsearch curl -s 'localhost:9200/products/_search?pretty'
   docker compose exec kafka /opt/kafka/bin/kafka-console-consumer.sh \
     --bootstrap-server localhost:9092 --topic orders.events --from-beginning
   docker compose exec clickhouse clickhouse-client --user amazon --password amazon \
     --query 'SELECT * FROM amazon.orders_report'
   ```
8. Mirá los avisos de ofertas y la Buy Box guardada:
   ```bash
   docker compose exec kafka /opt/kafka/bin/kafka-console-consumer.sh \
     --bootstrap-server localhost:9092 --topic offers.events --from-beginning
   docker compose exec postgres psql -U amazon \
     -c "SELECT title, buy_box->>'seller_name' AS gana FROM products"
   ```
9. Borrá el índice y reconstruilo desde Postgres:
   ```bash
   docker compose exec elasticsearch curl -s -X DELETE localhost:9200/products
   docker compose restart backend
   ```
10. Tests: `go test ./...`. De punta a punta, con el stack levantado (menos de un
   minuto): `E2E_URL=http://localhost:3000 go test ./e2e -count=1 -v`.
