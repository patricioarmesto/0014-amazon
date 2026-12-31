# ADR-005: Buy Box guardada en el producto y recalculada por Kafka

Estado: aceptado. Reemplaza el cálculo en cada lectura de la primera versión.

## Contexto

El catálogo se lee mucho más de lo que cambian las ofertas. Calcular la Buy Box en
cada lectura obliga a traer todas las ofertas de todos los productos de la página y a
repetir la misma cuenta aunque nada haya cambiado.

## Decisión

`products.buy_box` guarda la oferta ganadora con lo necesario para mostrarla. Cada
cambio en una oferta (`PATCH /offers/:id` o el stock que descuenta un checkout)
publica `offer.changed` en `offers.events` después del commit. Un consumer relee las
ofertas de ese producto, aplica la regla y guarda el resultado.

- El evento lleva solo el id del producto. Al releer, un evento repetido o atrasado
  no puede dejar un valor viejo.
- La key es el id del producto y el topic tiene 3 particiones: los cambios de un
  producto se procesan en orden y los productos se reparten entre consumers.
- El recálculo bloquea la fila del producto antes de leer, por si dos consumers se
  superponen mientras Kafka reasigna particiones.

## Consecuencias

La grilla y la búsqueda leen una sola tabla, y cambiar un precio no espera el cálculo.

A cambio hay consistencia eventual: por un instante, o más si el consumer está
atrasado, se muestra a la ganadora anterior. No afecta lo que se cobra: el carrito y
el checkout leen precio y stock de `offers`.

Cada venta genera un recálculo. Si un producto recibe miles por segundo, conviene
juntar los eventos de una ventana corta.

Si Kafka no responde al publicar, la Buy Box queda vieja hasta el próximo cambio de
ese producto o hasta el próximo arranque, que recalcula todas. Evitarlo pide un
Transactional Outbox, fuera de alcance a propósito.
