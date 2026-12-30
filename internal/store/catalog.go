// Package store es el acceso a Postgres, la fuente de verdad. El índice de
// Elasticsearch se puede reconstruir desde acá; al revés no.
package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/lib/pq"

	"github.com/patricioarmesto/0014-amazon/internal/catalog"
)

var (
	ErrNotFound     = errors.New("no existe")
	ErrDuplicateSKU = errors.New("ya existe un producto con ese sku")
)

type Store struct{ DB *sql.DB }

// Listing es un producto con todas sus ofertas ordenadas y la ganadora.
type Listing struct {
	catalog.Product
	BuyBox *catalog.BuyBox `json:"buy_box"` // null si nadie tiene stock
	Offers []catalog.Offer `json:"offers"`
}

const offerSelect = `SELECT o.id, o.product_id, o.seller_id, s.name, s.rating, o.price_cents, o.stock, o.shipping_days
	FROM offers o JOIN sellers s ON s.id = o.seller_id`

func scanOffer(row interface{ Scan(...any) error }) (o catalog.Offer, err error) {
	err = row.Scan(&o.ID, &o.ProductID, &o.SellerID, &o.SellerName, &o.SellerRating, &o.PriceCents, &o.Stock, &o.ShippingDays)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return o, err
}

// Products lista el catálogo, opcionalmente de una categoría.
func (s *Store) Products(ctx context.Context, category string) ([]Listing, error) {
	// shortcut: sin paginar, alcanza para 8 productos; paginar cuando haya cientos.
	return s.listings(ctx, `SELECT id, sku, title, description, category FROM products
		WHERE $1 = '' OR category = $1 ORDER BY title`, category)
}

// ProductsByID respeta el orden de ids. El orden es la relevancia que calculó
// Elasticsearch, y un WHERE id = ANY(...) solo la perdería: SQL no garantiza
// ningún orden si no se lo pedís.
func (s *Store) ProductsByID(ctx context.Context, ids []string) ([]Listing, error) {
	return s.listings(ctx, `SELECT id, sku, title, description, category FROM products
		WHERE id = ANY($1::uuid[]) ORDER BY array_position($1::uuid[], id)`, pq.Array(ids))
}

func (s *Store) Product(ctx context.Context, id string) (Listing, error) {
	list, err := s.ProductsByID(ctx, []string{id})
	if err != nil {
		return Listing{}, err
	}
	if len(list) == 0 {
		return Listing{}, ErrNotFound
	}
	return list[0], nil
}

func (s *Store) listings(ctx context.Context, query string, arg any) ([]Listing, error) {
	rows, err := s.DB.QueryContext(ctx, query, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Listing{}
	ids := []string{}
	for rows.Next() {
		l := Listing{Offers: []catalog.Offer{}}
		if err := rows.Scan(&l.ID, &l.SKU, &l.Title, &l.Description, &l.Category); err != nil {
			return nil, err
		}
		list = append(list, l)
		ids = append(ids, l.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Una sola consulta trae las ofertas de todos los productos. Consultar por
	// cada uno (el problema N+1) sería una ida a la base por tarjeta de la grilla.
	offers, err := s.offers(ctx, `WHERE o.product_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, err
	}
	byProduct := map[string][]catalog.Offer{}
	for _, o := range offers {
		byProduct[o.ProductID] = append(byProduct[o.ProductID], o)
	}
	for i := range list {
		if found := byProduct[list[i].ID]; found != nil {
			list[i].Offers = found
		}
		list[i].BuyBox = catalog.Rank(list[i].Offers)
	}
	return list, nil
}

func (s *Store) offers(ctx context.Context, where string, ids []string) ([]catalog.Offer, error) {
	rows, err := s.DB.QueryContext(ctx, offerSelect+` `+where, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []catalog.Offer
	for rows.Next() {
		o, err := scanOffer(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, o)
	}
	return list, rows.Err()
}

func (s *Store) Offer(ctx context.Context, id string) (catalog.Offer, error) {
	return scanOffer(s.DB.QueryRowContext(ctx, offerSelect+` WHERE o.id = $1`, id))
}

// CreateProduct crea solo la ficha. Nace sin ofertas y por lo tanto sin Buy Box:
// que un producto exista en el catálogo no quiere decir que alguien lo venda.
func (s *Store) CreateProduct(ctx context.Context, p catalog.Product) (catalog.Product, error) {
	err := s.DB.QueryRowContext(ctx,
		`INSERT INTO products (sku, title, description, category) VALUES ($1, $2, $3, $4) RETURNING id`,
		p.SKU, p.Title, p.Description, p.Category).Scan(&p.ID)
	var pgErr *pq.Error
	if errors.As(err, &pgErr) && pgErr.Code.Name() == "unique_violation" {
		return p, ErrDuplicateSKU
	}
	return p, err
}

// UpdateOffer cambia precio, stock o los dos; nil deja el valor como está.
func (s *Store) UpdateOffer(ctx context.Context, id string, price, stock *int) (catalog.Offer, error) {
	res, err := s.DB.ExecContext(ctx,
		`UPDATE offers SET price_cents = COALESCE($2, price_cents), stock = COALESCE($3, stock) WHERE id = $1`,
		id, price, stock)
	if err != nil {
		return catalog.Offer{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return catalog.Offer{}, err
	} else if n == 0 {
		return catalog.Offer{}, ErrNotFound
	}
	return s.Offer(ctx, id)
}

// CartLine es lo que hay que saber de una oferta para mostrarla en el carrito.
type CartLine struct {
	catalog.Offer
	Title string
}

// CartLines trae precio y stock de AHORA para las ofertas del carrito.
func (s *Store) CartLines(ctx context.Context, offerIDs []string) ([]CartLine, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT o.id, o.product_id, s.name, o.price_cents, o.stock, o.shipping_days, p.title
		 FROM offers o JOIN sellers s ON s.id = o.seller_id JOIN products p ON p.id = o.product_id
		 WHERE o.id = ANY($1::uuid[]) ORDER BY p.title, s.name`, pq.Array(offerIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []CartLine
	for rows.Next() {
		var l CartLine
		if err := rows.Scan(&l.ID, &l.ProductID, &l.SellerName, &l.PriceCents, &l.Stock, &l.ShippingDays, &l.Title); err != nil {
			return nil, err
		}
		list = append(list, l)
	}
	return list, rows.Err()
}
