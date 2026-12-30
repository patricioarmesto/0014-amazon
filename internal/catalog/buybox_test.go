package catalog

import (
	"slices"
	"strings"
	"testing"
)

func TestRank(t *testing.T) {
	o := func(id string, price, days int, rating float64, stock int) Offer {
		return Offer{ID: id, SellerID: id, PriceCents: price, ShippingDays: days, SellerRating: rating, Stock: stock}
	}
	for name, c := range map[string]struct {
		offers []Offer
		winner string // vacío: sin Buy Box
		reason string
	}{
		"menor precio gana aunque tarde más": {[]Offer{o("a", 200, 1, 5, 1), o("b", 100, 9, 1, 1)}, "b", "menor precio"},
		"empate en precio":                   {[]Offer{o("a", 100, 3, 5, 1), o("b", 100, 1, 1, 1)}, "b", "envío"},
		"empate en precio y envío":           {[]Offer{o("a", 100, 1, 4, 1), o("b", 100, 1, 4.5, 1)}, "b", "rating"},
		"empate total":                       {[]Offer{o("b", 100, 1, 4, 1), o("a", 100, 1, 4, 1)}, "a", "id de vendedor"},
		"la más barata sin stock no compite": {[]Offer{o("a", 1, 1, 5, 0), o("b", 100, 1, 1, 1)}, "b", "única"},
		"nadie tiene stock":                  {[]Offer{o("a", 1, 1, 5, 0)}, "", ""},
		"sin ofertas":                        {nil, "", ""},
	} {
		// El orden de entrada no tiene que influir: probamos también al revés.
		for range 2 {
			slices.Reverse(c.offers)
			got := Rank(c.offers)
			switch {
			case got == nil && c.winner != "", got != nil && got.ID != c.winner:
				t.Errorf("%s: ganó %+v, esperaba %q", name, got, c.winner)
			case got != nil && !strings.Contains(got.Reason, c.reason):
				t.Errorf("%s: motivo %q", name, got.Reason)
			}
		}
	}
}
