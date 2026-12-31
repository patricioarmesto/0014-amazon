-- Postgres es la fuente de verdad de catálogo, precio, stock y pedidos.
--
-- Producto y oferta son cosas distintas. El PRODUCTO es la ficha del catálogo:
-- qué es, cómo se llama, en qué categoría está. Hay una sola aunque lo vendan
-- veinte. La OFERTA es lo que pone cada vendedor sobre esa ficha: su precio, su
-- stock y sus días de envío. Si precio y stock vivieran en products, cada
-- vendedor tendría que duplicar la ficha y no habría nada que comparar.
CREATE TABLE products (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    sku         text NOT NULL UNIQUE,
    title       text NOT NULL,
    description text NOT NULL DEFAULT '',
    category    text NOT NULL,
    -- Dato DERIVADO de offers: la oferta ganadora ya calculada, para que el catálogo
    -- se lea de una sola tabla. La escribe solo el consumer de offers.events, puede
    -- atrasarse un instante y nunca decide una compra. NULL: nadie tiene stock.
    buy_box     jsonb
);

CREATE TABLE sellers (
    id     uuid    PRIMARY KEY DEFAULT gen_random_uuid(),
    name   text    NOT NULL UNIQUE,
    rating numeric NOT NULL CHECK (rating BETWEEN 0 AND 5)
);

CREATE TABLE offers (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id    uuid NOT NULL REFERENCES products (id),
    seller_id     uuid NOT NULL REFERENCES sellers (id),
    -- La plata va en centavos enteros: con decimales flotantes se pierden centavos.
    price_cents   int  NOT NULL CHECK (price_cents > 0),
    -- Última red contra la sobreventa: aunque un UPDATE esté mal escrito, la base
    -- no acepta stock negativo.
    stock         int  NOT NULL CHECK (stock >= 0),
    shipping_days int  NOT NULL CHECK (shipping_days >= 0),
    -- Un vendedor tiene una sola oferta por producto: la cambia, no la duplica.
    -- El índice de este UNIQUE también sirve para buscar las ofertas de un producto.
    UNIQUE (product_id, seller_id)
);

CREATE TABLE orders (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     text        NOT NULL,
    status      text        NOT NULL CHECK (status IN ('confirmado', 'preparando', 'enviado', 'entregado')),
    total_cents int         NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);

-- Los campos _snapshot son una copia de lo que se compró. El pedido es un hecho
-- que ya pasó: si mañana la oferta sube de precio, este pedido no cambia.
CREATE TABLE order_items (
    id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id             uuid NOT NULL REFERENCES orders (id),
    product_id           uuid NOT NULL REFERENCES products (id),
    seller_id            uuid NOT NULL REFERENCES sellers (id),
    title_snapshot       text NOT NULL,
    price_cents_snapshot int  NOT NULL,
    quantity             int  NOT NULL CHECK (quantity > 0)
);
-- Postgres no indexa las claves foráneas solo; sin esto, cada pedido lee toda la tabla.
CREATE INDEX ON order_items (order_id);

INSERT INTO sellers (name, rating) VALUES
('TecnoSur', 4.8), ('Casa Lucía', 4.5), ('Depósito Central', 3.9), ('Pampa Store', 4.2);

INSERT INTO products (id, sku, title, description, category) VALUES
('00000000-0000-4000-8000-000000000001', 'AUD-001', 'Auriculares inalámbricos', 'Cancelación de ruido y 30 horas de batería', 'audio'),
('00000000-0000-4000-8000-000000000002', 'AUD-002', 'Parlante portátil', 'Resistente al agua, se conecta con el celular o con auriculares', 'audio'),
('00000000-0000-4000-8000-000000000003', 'COM-001', 'Teclado mecánico', 'Switches marrones, formato 75%', 'computacion'),
('00000000-0000-4000-8000-000000000004', 'COM-002', 'Monitor 27 pulgadas', 'Panel IPS de 144 Hz, ideal para programar', 'computacion'),
('00000000-0000-4000-8000-000000000005', 'HOG-001', 'Cafetera de filtro', 'Jarra de vidrio de 1,2 litros', 'hogar'),
('00000000-0000-4000-8000-000000000006', 'HOG-002', 'Lámpara de escritorio', 'Luz cálida regulable y brazo articulado', 'hogar'),
('00000000-0000-4000-8000-000000000007', 'LIB-001', 'Cuaderno de sistemas distribuidos', 'Apuntes sobre colas, réplicas y consistencia', 'libros'),
('00000000-0000-4000-8000-000000000008', 'LIB-002', 'Recetario de cocina rioplatense', '120 recetas para todos los días', 'libros');

-- Cada producto muestra un caso distinto de la Buy Box.
INSERT INTO offers (product_id, seller_id, price_cents, stock, shipping_days)
SELECT p.id, s.id, v.price_cents, v.stock, v.shipping_days
FROM (VALUES
    -- Gana por menor precio, aunque sea el envío más lento.
    ('AUD-001', 'TecnoSur',         9800000,  8, 1),
    ('AUD-001', 'Casa Lucía',       9500000,  5, 2),
    ('AUD-001', 'Depósito Central', 8900000,  6, 5),
    -- Mismo precio: gana el envío más rápido.
    ('AUD-002', 'Casa Lucía',       4500000, 10, 3),
    ('AUD-002', 'Pampa Store',      4500000,  7, 1),
    -- Mismo precio y envío: gana el mejor rating.
    ('COM-001', 'TecnoSur',         8500000,  4, 2),
    ('COM-001', 'Pampa Store',      8500000,  9, 2),
    ('COM-001', 'Casa Lucía',       8900000, 12, 1),
    -- La más barata no tiene stock, así que no compite.
    ('COM-002', 'Depósito Central', 29900000, 0, 4),
    ('COM-002', 'TecnoSur',         32000000, 3, 2),
    ('COM-002', 'Pampa Store',      33500000, 5, 1),
    -- Una sola oferta con stock.
    ('HOG-001', 'Casa Lucía',       5200000,  6, 2),
    ('HOG-001', 'Depósito Central', 4700000,  0, 3),
    ('HOG-002', 'Casa Lucía',       1900000, 15, 2),
    ('HOG-002', 'Depósito Central', 1750000, 20, 6),
    ('LIB-001', 'Pampa Store',      2400000,  3, 2),
    ('LIB-001', 'TecnoSur',         2600000,  8, 1),
    -- Nadie tiene stock: el producto sigue en el catálogo, sin Buy Box.
    ('LIB-002', 'Pampa Store',      2100000,  0, 2),
    ('LIB-002', 'Casa Lucía',       2250000,  0, 3)
) AS v (sku, seller, price_cents, stock, shipping_days)
JOIN products p ON p.sku = v.sku
JOIN sellers s ON s.name = v.seller;
