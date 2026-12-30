// Package catalog define producto, oferta y la regla de la Buy Box.
//
// El producto es la ficha del catálogo: una sola, sin precio ni stock. La oferta
// es el precio, el stock y el envío de UN vendedor para ese producto. Lo que se
// agrega al carrito y se compra es siempre una oferta.
package catalog

import (
	"errors"
	"strings"
)

type Product struct {
	ID          string `json:"id"`
	SKU         string `json:"sku"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Category    string `json:"category"`
}

type Offer struct {
	ID           string  `json:"id"`
	ProductID    string  `json:"product_id"`
	SellerID     string  `json:"seller_id"`
	SellerName   string  `json:"seller_name"`
	SellerRating float64 `json:"seller_rating"`
	PriceCents   int     `json:"price_cents"`
	Stock        int     `json:"stock"`
	ShippingDays int     `json:"shipping_days"`
}

// Topes para que los importes entren en las columnas int de Postgres.
const (
	MaxPriceCents = 100_000_000 // un millón de pesos
	MaxStock      = 1_000_000
	MaxQuantity   = 20 // por oferta en el carrito
)

// Validate corre en el servidor: lo que valide un formulario es comodidad,
// cualquiera puede llamar a la API con curl.
func (p *Product) Validate() error {
	p.SKU = strings.TrimSpace(p.SKU)
	p.Title = strings.TrimSpace(p.Title)
	p.Category = strings.TrimSpace(p.Category)
	if p.SKU == "" || p.Title == "" || p.Category == "" {
		return errors.New("sku, title y category son obligatorios")
	}
	return nil
}
