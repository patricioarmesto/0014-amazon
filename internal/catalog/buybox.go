package catalog

import (
	"cmp"
	"slices"
)

// BuyBox es la oferta que se lleva el botón "Agregar al carrito", y por qué.
type BuyBox struct {
	Offer
	Reason string `json:"reason"`
}

// compare ordena por la regla del ejercicio: menor precio, después menor envío,
// después mayor rating. Da negativo si a le gana a b.
//
// La Buy Box real usa muchas más variables (quién despacha, cancelaciones,
// demoras, historial del vendedor) y su fórmula no es pública. Acá la regla es
// simple a propósito: se puede explicar en una frase, y con los mismos datos da
// siempre el mismo ganador, así que se puede probar.
func compare(a, b Offer) int {
	return cmp.Or(
		cmp.Compare(a.PriceCents, b.PriceCents),
		cmp.Compare(a.ShippingDays, b.ShippingDays),
		cmp.Compare(b.SellerRating, a.SellerRating), // al revés: más rating es mejor
		// Empate en todo: sin este último paso el ganador dependería del orden en
		// que la base devuelva las filas, y podría cambiar entre dos consultas.
		cmp.Compare(a.SellerID, b.SellerID),
	)
}

// Rank ordena las ofertas y devuelve la ganadora (nil si ninguna tiene stock).
// Las que no tienen stock van al final: se muestran, pero no compiten. Un precio
// imbatible que nadie puede comprar no le sirve al cliente.
//
// La Buy Box se calcula en cada lectura y no se guarda: depende de precio y stock,
// que cambian todo el tiempo, y una copia guardada quedaría vieja.
func Rank(offers []Offer) *BuyBox {
	slices.SortFunc(offers, func(a, b Offer) int {
		if (a.Stock > 0) != (b.Stock > 0) {
			if a.Stock > 0 {
				return -1
			}
			return 1
		}
		return compare(a, b)
	})
	if len(offers) == 0 || offers[0].Stock <= 0 {
		return nil
	}
	return &BuyBox{offers[0], reason(offers)}
}

// reason compara a la ganadora con la segunda: la primera variable en la que
// difieren es la que decidió.
func reason(ranked []Offer) string {
	if len(ranked) == 1 || ranked[1].Stock <= 0 {
		return "gana por ser la única oferta con stock"
	}
	first, second := ranked[0], ranked[1]
	switch {
	case first.PriceCents != second.PriceCents:
		return "gana por menor precio"
	case first.ShippingDays != second.ShippingDays:
		return "empata en precio y gana por envío más rápido"
	case first.SellerRating != second.SellerRating:
		return "empata en precio y envío, y gana por mejor rating del vendedor"
	}
	return "empata en todo y se desempata por id de vendedor"
}
