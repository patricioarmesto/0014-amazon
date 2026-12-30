# ADR-001: Producto y oferta separados, con una Buy Box de regla fija

Estado: aceptado.

## Contexto

Varios vendedores ofrecen lo mismo con distinto precio, stock y envío. Si cada uno
publicara su propia ficha, el cliente vería el mismo producto repetido y no habría
una forma directa de comparar.

## Decisión

`products` guarda la ficha y `offers` lo que pone cada vendedor, con una sola oferta
por producto y vendedor. Lo que se agrega al carrito es una oferta.

La Buy Box elige entre las ofertas con stock: menor `price_cents`; en empate, menor
`shipping_days`; en empate, mayor rating. Si empatan en todo, decide el id del
vendedor, para que el resultado no dependa del orden de las filas. Se calcula en
cada lectura y la respuesta incluye el motivo.

## Consecuencias

Un cambio de precio o stock se refleja en la lectura siguiente, sin nada que
invalidar. La regla se explica en una frase y se prueba con una tabla de casos. A
cambio, siempre premia al más barato, aunque tarde mucho o tenga mal rating. La Buy
Box real combina muchas más variables; eso queda fuera de alcance a propósito.
