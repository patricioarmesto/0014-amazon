# ADR-002: Carrito en Redis con TTL, sin precios

Estado: aceptado.

## Contexto

El carrito cambia a cada click, la mayoría se abandona y perderlo no es grave. El
precio y el stock, en cambio, pueden cambiar mientras el carrito está abierto.

## Decisión

El hash `cart:demo` guarda `offer_id -> cantidad`, con TTL de `CART_TTL_SECONDS` (7
días por defecto). Cada cambio renueva el TTL en la misma transacción de Redis. El
precio y el stock se leen de Postgres al mostrar el carrito y otra vez al cobrar.

## Consecuencias

Los carritos abandonados se borran solos. Nunca se cobra un precio viejo, pero el
total puede cambiar entre que se mira el carrito y se compra. El carrito no reserva
stock: agregar no garantiza la compra, y recién el checkout lo confirma. Las
reservas con vencimiento se ven en el ejercicio 0003.
