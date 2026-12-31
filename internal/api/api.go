// Package api es la capa HTTP: catálogo, ofertas, carrito y pedidos.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strings"

	"github.com/patricioarmesto/0014-amazon/internal/cart"
	"github.com/patricioarmesto/0014-amazon/internal/catalog"
	"github.com/patricioarmesto/0014-amazon/internal/events"
	"github.com/patricioarmesto/0014-amazon/internal/search"
	"github.com/patricioarmesto/0014-amazon/internal/store"
)

const demoUser = "demo"

type API struct {
	Store *store.Store
	Cart  *cart.Cart
	Pub   *events.Publisher
	Index search.Index
}

func (a *API) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /products", a.listProducts)
	mux.HandleFunc("POST /products", a.createProduct)
	mux.HandleFunc("GET /products/{id}", a.getProduct)
	mux.HandleFunc("PATCH /offers/{id}", a.updateOffer)
	mux.HandleFunc("GET /cart", a.getCart)
	mux.HandleFunc("POST /cart/items", a.addItem)
	mux.HandleFunc("PATCH /cart/items/{offer_id}", a.setItem)
	mux.HandleFunc("DELETE /cart/items/{offer_id}", a.removeItem)
	mux.HandleFunc("POST /checkout", a.checkout)
	mux.HandleFunc("GET /orders", a.listOrders)
	mux.HandleFunc("GET /orders/{id}", a.getOrder)
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("respuesta: %v", err)
	}
}

func fail(w http.ResponseWriter, code int, msg string) {
	reply(w, code, map[string]string{"error": msg})
}

// failWith traduce los errores conocidos a su código. El resto se loguea y al
// cliente le llega un mensaje genérico, sin detalles internos.
func failWith(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound), errors.Is(err, cart.ErrNotInCart):
		fail(w, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrDuplicateSKU):
		fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, cart.ErrTooMany), errors.Is(err, store.ErrTotalTooBig):
		fail(w, http.StatusBadRequest, err.Error())
	default:
		log.Printf("error interno: %v", err)
		fail(w, http.StatusInternalServerError, "error interno")
	}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "JSON inválido")
		return false
	}
	return true
}

var uuid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// pathID corta acá los ids mal formados: Postgres los rechazaría con un error de
// tipo que terminaría en un 500, cuando lo correcto es "eso no existe".
func pathID(w http.ResponseWriter, r *http.Request, name string) (string, bool) {
	id := strings.ToLower(r.PathValue(name))
	if !uuid.MatchString(id) {
		fail(w, http.StatusNotFound, store.ErrNotFound.Error())
		return "", false
	}
	return id, true
}

func (a *API) listProducts(w http.ResponseWriter, r *http.Request) {
	text, category := strings.TrimSpace(r.URL.Query().Get("query")), r.URL.Query().Get("category")
	var list []store.Listing
	var err error
	if text == "" {
		// Sin texto no hay relevancia que calcular: va directo a Postgres, y el
		// catálogo se sigue viendo aunque Elasticsearch esté caído.
		list, err = a.Store.Products(r.Context(), category)
	} else {
		var ids []string
		ids, err = a.Index.Search(r.Context(), text, category)
		if err != nil {
			log.Printf("búsqueda: %v", err)
			fail(w, http.StatusBadGateway, "el buscador no está disponible")
			return
		}
		list, err = a.Store.ProductsByID(r.Context(), ids)
	}
	if err != nil {
		failWith(w, err)
		return
	}
	reply(w, http.StatusOK, list)
}

func (a *API) getProduct(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	l, err := a.Store.Product(r.Context(), id)
	if err != nil {
		failWith(w, err)
		return
	}
	reply(w, http.StatusOK, l)
}

func (a *API) createProduct(w http.ResponseWriter, r *http.Request) {
	var p catalog.Product
	if !decode(w, r, &p) {
		return
	}
	if err := p.Validate(); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	p, err := a.Store.CreateProduct(r.Context(), p)
	if err != nil {
		failWith(w, err)
		return
	}
	// Primero la fuente de verdad, después el índice. Si Elasticsearch falla, el
	// producto ya existe: respondemos 201 igual y se indexa en el próximo arranque.
	if err := a.Index.Add(context.WithoutCancel(r.Context()), p); err != nil {
		log.Printf("producto %s creado pero sin indexar: %v", p.ID, err)
	}
	reply(w, http.StatusCreated, p)
}

// updateOffer guarda la oferta y avisa por Kafka. La respuesta no espera a que se
// recalcule la Buy Box del producto. Elasticsearch no se entera: su índice no
// tiene precio ni stock.
func (a *API) updateOffer(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	// Punteros para distinguir "stock: 0" (dejar sin stock) de "no mandó stock".
	var in struct {
		PriceCents *int `json:"price_cents"`
		Stock      *int `json:"stock"`
	}
	if !decode(w, r, &in) {
		return
	}
	switch {
	case in.PriceCents == nil && in.Stock == nil:
		fail(w, http.StatusBadRequest, "mandá price_cents, stock o los dos")
		return
	case in.PriceCents != nil && (*in.PriceCents <= 0 || *in.PriceCents > catalog.MaxPriceCents):
		fail(w, http.StatusBadRequest, "price_cents fuera de rango")
		return
	case in.Stock != nil && (*in.Stock < 0 || *in.Stock > catalog.MaxStock):
		fail(w, http.StatusBadRequest, "stock fuera de rango")
		return
	}
	o, err := a.Store.UpdateOffer(r.Context(), id, in.PriceCents, in.Stock)
	if err != nil {
		failWith(w, err)
		return
	}
	a.Pub.PublishOfferChanges(r.Context(), o.ProductID)
	reply(w, http.StatusOK, o)
}

type cartItem struct {
	OfferID       string `json:"offer_id"`
	ProductID     string `json:"product_id"`
	Title         string `json:"title"`
	SellerName    string `json:"seller_name"`
	PriceCents    int    `json:"price_cents"`
	Stock         int    `json:"stock"`
	ShippingDays  int    `json:"shipping_days"`
	Quantity      int    `json:"quantity"`
	SubtotalCents int    `json:"subtotal_cents"`
}

// replyCart cruza las cantidades de Redis con el precio y stock actuales de
// Postgres. Si un vendedor cambió el precio, el carrito lo muestra al recargar.
func (a *API) replyCart(w http.ResponseWriter, ctx context.Context) {
	quantities, err := a.Cart.Items(ctx)
	if err != nil {
		failWith(w, err)
		return
	}
	remaining, err := a.Cart.Remaining(ctx)
	if err != nil {
		failWith(w, err)
		return
	}
	ids := make([]string, 0, len(quantities))
	for id := range quantities {
		ids = append(ids, id)
	}
	lines, err := a.Store.CartLines(ctx, ids)
	if err != nil {
		failWith(w, err)
		return
	}
	items, total := []cartItem{}, 0
	for _, l := range lines {
		subtotal := l.PriceCents * quantities[l.ID]
		total += subtotal
		items = append(items, cartItem{l.ID, l.ProductID, l.Title, l.SellerName, l.PriceCents, l.Stock, l.ShippingDays, quantities[l.ID], subtotal})
	}
	reply(w, http.StatusOK, map[string]any{
		"items": items, "subtotal_cents": total, "expires_in_seconds": int(remaining.Seconds()),
	})
}

func (a *API) getCart(w http.ResponseWriter, r *http.Request) { a.replyCart(w, r.Context()) }

func validQuantity(w http.ResponseWriter, quantity int) bool {
	if quantity < 1 {
		fail(w, http.StatusBadRequest, "quantity tiene que ser mayor a 0")
		return false
	}
	if quantity > catalog.MaxQuantity {
		failWith(w, cart.ErrTooMany)
		return false
	}
	return true
}

// addItem no compara contra el stock: el carrito no reserva nada, y lo que hay
// ahora puede no estar al pagar. El único control que vale es el del checkout.
func (a *API) addItem(w http.ResponseWriter, r *http.Request) {
	var in struct {
		OfferID  string `json:"offer_id"`
		Quantity int    `json:"quantity"`
	}
	if !decode(w, r, &in) || !validQuantity(w, in.Quantity) {
		return
	}
	in.OfferID = strings.ToLower(in.OfferID)
	if !uuid.MatchString(in.OfferID) {
		fail(w, http.StatusBadRequest, "offer_id inválido")
		return
	}
	if _, err := a.Store.Offer(r.Context(), in.OfferID); err != nil {
		failWith(w, err)
		return
	}
	if err := a.Cart.Add(r.Context(), in.OfferID, in.Quantity); err != nil {
		failWith(w, err)
		return
	}
	a.replyCart(w, r.Context())
}

func (a *API) setItem(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "offer_id")
	if !ok {
		return
	}
	var in struct {
		Quantity int `json:"quantity"`
	}
	if !decode(w, r, &in) || !validQuantity(w, in.Quantity) {
		return
	}
	if err := a.Cart.Set(r.Context(), id, in.Quantity); err != nil {
		failWith(w, err)
		return
	}
	a.replyCart(w, r.Context())
}

func (a *API) removeItem(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "offer_id")
	if !ok {
		return
	}
	if err := a.Cart.Remove(r.Context(), id); err != nil {
		failWith(w, err)
		return
	}
	a.replyCart(w, r.Context())
}

// checkout: Redis dice qué quiere comprar, Postgres decide si se puede.
//
// shortcut: sin Idempotency-Key, dos POST simultáneos con stock de sobra crean dos
// pedidos. El frontend deshabilita el botón; para cubrir reintentos de red hace
// falta la clave, que es el tema de los ejercicios 0003 y 0007.
func (a *API) checkout(w http.ResponseWriter, r *http.Request) {
	items, err := a.Cart.Items(r.Context())
	if err != nil {
		failWith(w, err)
		return
	}
	if len(items) == 0 {
		fail(w, http.StatusBadRequest, "el carrito está vacío o venció")
		return
	}
	order, err := a.Store.Checkout(r.Context(), demoUser, items)
	var short *store.StockError
	if errors.As(err, &short) {
		// El carrito queda como estaba, para que se pueda corregir y reintentar.
		reply(w, http.StatusConflict, map[string]any{"error": short.Error(), "shortages": short.Shortages})
		return
	} else if err != nil {
		failWith(w, err)
		return
	}

	// El pedido ya está confirmado: lo que sigue no lo puede deshacer. Se vacía
	// después del commit; si fuera antes y el checkout fallara, se perdería el
	// carrito. Borramos solo lo comprado, por si entró algo nuevo en el medio.
	ctx := context.WithoutCancel(r.Context())
	bought := make([]string, 0, len(items))
	for id := range items {
		bought = append(bought, id)
	}
	if err := a.Cart.Remove(ctx, bought...); err != nil {
		log.Printf("pedido %s creado pero no se pudo vaciar el carrito: %v", order.ID, err)
	}
	event := events.OrderEvent{Type: events.OrderCreated, OrderID: order.ID, Status: order.Status, OccurredAt: order.CreatedAt}
	products := make([]string, 0, len(order.Items))
	for _, it := range order.Items {
		products = append(products, it.ProductID)
		event.Items = append(event.Items, events.Item{Category: it.Category, SellerName: it.SellerName, AmountCents: it.PriceCents * it.Quantity})
	}
	a.Pub.PublishOrders(ctx, event)
	// Vender también cambia la oferta: con la última unidad, la Buy Box pasa a otro.
	a.Pub.PublishOfferChanges(ctx, products...)
	reply(w, http.StatusCreated, order)
}

func (a *API) listOrders(w http.ResponseWriter, r *http.Request) {
	orders, err := a.Store.Orders(r.Context(), demoUser)
	if err != nil {
		failWith(w, err)
		return
	}
	reply(w, http.StatusOK, orders)
}

func (a *API) getOrder(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	order, err := a.Store.Order(r.Context(), id)
	if err != nil {
		failWith(w, err)
		return
	}
	reply(w, http.StatusOK, order)
}
