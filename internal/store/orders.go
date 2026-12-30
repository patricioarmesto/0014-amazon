package store

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/lib/pq"
)

type OrderItem struct {
	ProductID  string `json:"product_id"`
	SellerID   string `json:"seller_id"`
	SellerName string `json:"seller_name"`
	Title      string `json:"title_snapshot"`
	PriceCents int    `json:"price_cents_snapshot"`
	Quantity   int    `json:"quantity"`
	// Category solo viaja en el evento para los reportes; no se guarda en el pedido.
	Category string `json:"-"`
}

type Order struct {
	ID         string      `json:"id"`
	UserID     string      `json:"user_id"`
	Status     string      `json:"status"`
	TotalCents int         `json:"total_cents"`
	CreatedAt  time.Time   `json:"created_at"`
	Items      []OrderItem `json:"items"`
}

// Shortage dice qué oferta no alcanzó, para que el cliente sepa qué corregir.
type Shortage struct {
	OfferID   string `json:"offer_id"`
	Title     string `json:"title"`
	Requested int    `json:"requested"`
	Available int    `json:"available"`
}

type StockError struct{ Shortages []Shortage }

func (e *StockError) Error() string {
	return fmt.Sprintf("falta stock en %d oferta(s)", len(e.Shortages))
}

var ErrTotalTooBig = errors.New("el total supera el máximo por pedido")

// Checkout convierte un carrito (offer_id -> cantidad) en un pedido.
//
// Todo pasa en UNA transacción: verificar stock, descontarlo y crear el pedido.
// Si fueran pasos sueltos, una caída en el medio dejaría stock descontado sin
// pedido (unidades perdidas) o un pedido sin stock (una venta que no se puede
// cumplir). Con la transacción, o pasa todo o no pasó nada.
func (s *Store) Checkout(ctx context.Context, userID string, cart map[string]int) (Order, error) {
	order := Order{UserID: userID}
	ids := make([]string, 0, len(cart))
	for id := range cart {
		ids = append(ids, id)
	}
	slices.Sort(ids)

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return order, err
	}
	// Después de un Commit exitoso, Rollback no hace nada. En cualquier otra
	// salida deshace todo, incluidos los descuentos ya hechos.
	defer tx.Rollback()

	// FOR UPDATE bloquea las filas hasta el final de la transacción. Si dos
	// checkouts quieren la última unidad, el segundo espera acá y, cuando sigue,
	// lee el stock que dejó el primero. Con un SELECT común los dos leerían
	// stock = 1 y los dos creerían que pueden vender.
	//
	// ORDER BY o.id evita el deadlock: si un carrito bloqueara A y después B, y
	// otro B y después A, se esperarían para siempre. Todos en el mismo orden.
	//
	// OF o: solo las ofertas. Producto y vendedor se leen, no hace falta frenarlos.
	rows, err := tx.QueryContext(ctx,
		`SELECT o.id, o.product_id, o.seller_id, s.name, p.title, p.category, o.price_cents, o.stock
		 FROM offers o JOIN products p ON p.id = o.product_id JOIN sellers s ON s.id = o.seller_id
		 WHERE o.id = ANY($1::uuid[]) ORDER BY o.id FOR UPDATE OF o`, pq.Array(ids))
	if err != nil {
		return order, err
	}
	defer rows.Close()
	found := map[string]bool{}
	var short []Shortage
	total := 0
	for rows.Next() {
		var id string
		var stock int
		var it OrderItem
		if err := rows.Scan(&id, &it.ProductID, &it.SellerID, &it.SellerName, &it.Title, &it.Category, &it.PriceCents, &stock); err != nil {
			return order, err
		}
		found[id] = true
		it.Quantity = cart[id]
		if stock < it.Quantity {
			short = append(short, Shortage{id, it.Title, it.Quantity, stock})
		}
		// El precio es el de esta lectura, con la fila bloqueada: nadie lo puede
		// cambiar entre que lo leemos y que lo cobramos.
		total += it.PriceCents * it.Quantity
		order.Items = append(order.Items, it)
	}
	if err := rows.Err(); err != nil {
		return order, err
	}
	for _, id := range ids {
		if !found[id] {
			short = append(short, Shortage{OfferID: id, Title: "oferta que ya no existe", Requested: cart[id]})
		}
	}
	// Juntamos todos los faltantes antes de responder, así el cliente corrige el
	// carrito de una vez y no descubre los problemas de a uno.
	if len(short) > 0 {
		return order, &StockError{short}
	}
	if total > math.MaxInt32 { // orders.total_cents es int
		return order, ErrTotalTooBig
	}

	quantities := make([]int64, len(ids))
	for i, id := range ids {
		quantities[i] = int64(cart[id])
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE offers o SET stock = o.stock - v.quantity
		 FROM unnest($1::uuid[], $2::int[]) AS v (id, quantity) WHERE o.id = v.id`,
		pq.Array(ids), pq.Array(quantities)); err != nil {
		return order, err
	}

	if err := tx.QueryRowContext(ctx,
		`INSERT INTO orders (user_id, status, total_cents) VALUES ($1, 'confirmado', $2)
		 RETURNING id, status, total_cents, created_at`, userID, total).
		Scan(&order.ID, &order.Status, &order.TotalCents, &order.CreatedAt); err != nil {
		return order, err
	}
	// Título y precio se copian (snapshot) en vez de guardar solo el id de la
	// oferta. La oferta va a cambiar; el pedido es el comprobante de lo que se
	// compró y a cuánto, y tiene que decir lo mismo dentro de un año.
	for _, it := range order.Items {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO order_items (order_id, product_id, seller_id, title_snapshot, price_cents_snapshot, quantity)
			 VALUES ($1, $2, $3, $4, $5, $6)`,
			order.ID, it.ProductID, it.SellerID, it.Title, it.PriceCents, it.Quantity); err != nil {
			return order, err
		}
	}
	return order, tx.Commit()
}

func (s *Store) Orders(ctx context.Context, userID string) ([]Order, error) {
	// shortcut: últimos 50 sin paginar, alcanza para la demo.
	return s.orders(ctx, `WHERE user_id = $1 ORDER BY created_at DESC LIMIT 50`, userID)
}

func (s *Store) Order(ctx context.Context, id string) (Order, error) {
	list, err := s.orders(ctx, `WHERE id = $1`, id)
	if err != nil {
		return Order{}, err
	}
	if len(list) == 0 {
		return Order{}, ErrNotFound
	}
	return list[0], nil
}

func (s *Store) orders(ctx context.Context, where, arg string) ([]Order, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, user_id, status, total_cents, created_at FROM orders `+where, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Order{}
	ids := []string{}
	position := map[string]int{}
	for rows.Next() {
		o := Order{Items: []OrderItem{}}
		if err := rows.Scan(&o.ID, &o.UserID, &o.Status, &o.TotalCents, &o.CreatedAt); err != nil {
			return nil, err
		}
		position[o.ID] = len(list)
		list = append(list, o)
		ids = append(ids, o.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	items, err := s.DB.QueryContext(ctx,
		`SELECT i.order_id, i.product_id, i.seller_id, s.name, i.title_snapshot, i.price_cents_snapshot, i.quantity
		 FROM order_items i JOIN sellers s ON s.id = i.seller_id
		 WHERE i.order_id = ANY($1::uuid[]) ORDER BY i.title_snapshot, s.name`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer items.Close()
	for items.Next() {
		var orderID string
		var it OrderItem
		if err := items.Scan(&orderID, &it.ProductID, &it.SellerID, &it.SellerName, &it.Title, &it.PriceCents, &it.Quantity); err != nil {
			return nil, err
		}
		o := &list[position[orderID]]
		o.Items = append(o.Items, it)
	}
	return list, items.Err()
}

type StatusChange struct{ OrderID, Status string }

// AdvanceOrders mueve cada pedido UN paso. Es un solo UPDATE con CASE y no tres
// seguidos: con tres, un pedido confirmado pasaría a preparando en el primero, a
// enviado en el segundo y a entregado en el tercero, todo en el mismo tick.
func (s *Store) AdvanceOrders(ctx context.Context) ([]StatusChange, error) {
	rows, err := s.DB.QueryContext(ctx,
		`UPDATE orders SET status = CASE status
			WHEN 'confirmado' THEN 'preparando'
			WHEN 'preparando' THEN 'enviado'
			WHEN 'enviado'    THEN 'entregado'
		 END
		 WHERE status <> 'entregado' RETURNING id, status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var changes []StatusChange
	for rows.Next() {
		var c StatusChange
		if err := rows.Scan(&c.OrderID, &c.Status); err != nil {
			return nil, err
		}
		changes = append(changes, c)
	}
	return changes, rows.Err()
}
