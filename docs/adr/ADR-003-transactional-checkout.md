# ADR-003: Checkout en una transacción con bloqueo de filas

Estado: aceptado.

## Contexto

Un pedido puede tener varias ofertas y dos personas pueden querer la última unidad
al mismo tiempo. No puede haber sobreventa ni pedidos a medias.

## Decisión

Una sola transacción de Postgres bloquea las ofertas con `SELECT ... FOR UPDATE`,
verifica el stock de todas, descuenta y crea el pedido con una copia de título y
precio. Si falta stock en alguna, rollback y 409 con el detalle de todas las que
faltan. Las filas se bloquean ordenadas por id, para que dos carritos con las mismas
ofertas no se bloqueen entre sí (deadlock).

Un `UPDATE ... WHERE stock >= cantidad`, como en el ejercicio 0013, alcanza para un
solo producto. Con varios, bloquear primero permite informar todos los faltantes
juntos y cobrar exactamente el precio leído.

## Consecuencias

Los checkouts de una misma oferta pasan de a uno: es correcto, y en un producto muy
demandado es un cuello de botella. El carrito se vacía y el evento se publica después
del commit. Si el proceso muere ahí, el pedido es válido, pero el carrito queda lleno
y la venta falta en el reporte. Evitarlo pide un Transactional Outbox, fuera de
alcance a propósito.
