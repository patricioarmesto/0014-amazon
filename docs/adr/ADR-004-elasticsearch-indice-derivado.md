# ADR-004: Elasticsearch como índice derivado, sin precio ni stock

Estado: aceptado.

## Contexto

Elasticsearch ordena texto por relevancia y entiende plurales y acentos en español.
No tiene transacciones entre documentos y sus cambios tardan en verse.

## Decisión

El índice `products` tiene solo título (con triple peso), descripción y categoría.
La búsqueda devuelve ids en orden de relevancia y el producto, las ofertas y la Buy
Box salen de Postgres respetando ese orden. La última palabra vale como prefijo
(`bool_prefix`), así `auri` encuentra "Auriculares". Sin texto, se lista directo de Postgres.

Al arrancar, el backend crea el índice si falta y vuelve a indexar todo el catálogo.
`POST /products` guarda en Postgres y después indexa.

## Consecuencias

La búsqueda nunca muestra un precio o un stock viejo, y cambiar una oferta no obliga
a reindexar. A cambio, cada búsqueda hace una consulta más, y no se puede filtrar por
precio dentro de Elasticsearch. El analyzer descarta palabras vacías como "te" o
"me": al empezar a escribir "teclado", recién hay resultados desde la tercera letra. Un producto nuevo tarda hasta 1 segundo en aparecer.
Si falla la indexación, el producto existe pero no se encuentra hasta el próximo
arranque. Si se cae Elasticsearch, el catálogo y las compras siguen andando.
