-- ClickHouse es solo para reportes: guarda por columnas, así que sumar millones
-- de importes lee una sola columna. A cambio, es muy malo actualizando una fila,
-- y por eso el pedido (que cambia de estado) vive en Postgres.
--
-- Una fila por ITEM y no por pedido: un pedido puede mezclar categorías y
-- vendedores, y con una sola fila no se podría repartir la venta entre ellos.
-- Categoría y vendedor van copiados como texto: acá no hacemos JOIN.
CREATE TABLE IF NOT EXISTS amazon.orders_report
(
    date         DateTime('UTC'),
    order_id     String,
    category     LowCardinality(String),
    seller_name  LowCardinality(String),
    amount_cents Int64,
    event_type   LowCardinality(String)
)
ENGINE = MergeTree()
PARTITION BY toYYYYMM(date)
ORDER BY (date, category);
