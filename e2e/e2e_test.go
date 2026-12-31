// Package e2e prueba el sistema de punta a punta contra el stack levantado:
//
//	E2E_URL=http://localhost:3000 go test ./e2e -count=1 -v
//
// Sin E2E_URL se saltea, así `go test ./...` anda sin Docker. Aparta el carrito
// demo y restaura precios y stock, pero deja pedidos y un producto de prueba.
package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	headphones = "00000000-0000-4000-8000-000000000001"
	keyboard   = "00000000-0000-4000-8000-000000000003"
	monitor    = "00000000-0000-4000-8000-000000000004"
)

type offer struct {
	ID         string
	SellerName string `json:"seller_name"`
	PriceCents int    `json:"price_cents"`
	Stock      int
	Reason     string
}
type product struct {
	ID, Title, Category string
	BuyBox              *offer `json:"buy_box"`
	Offers              []offer
}
type cart struct {
	Items []struct {
		OfferID    string `json:"offer_id"`
		PriceCents int    `json:"price_cents"`
		Quantity   int
	}
	SubtotalCents    int `json:"subtotal_cents"`
	ExpiresInSeconds int `json:"expires_in_seconds"`
}
type order struct {
	ID, Status string
	TotalCents int `json:"total_cents"`
	Items      []struct {
		Title      string `json:"title_snapshot"`
		PriceCents int    `json:"price_cents_snapshot"`
		Quantity   int
	}
}

var base = os.Getenv("E2E_URL")

func do(t *testing.T, method, path string, body any, want int, out any) {
	t.Helper()
	code, raw := send(t, method, path, body)
	if code != want {
		t.Fatalf("%s %s: HTTP %d, esperaba %d: %s", method, path, code, want, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%s %s: %v en %s", method, path, err, raw)
		}
	}
}

func send(t *testing.T, method, path string, body any) (int, []byte) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, base+path, &buf)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Error(err)
		return 0, nil
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, raw
}

type m = map[string]any

func getProduct(t *testing.T, id string) (p product) {
	t.Helper()
	do(t, "GET", "/products/"+id, nil, 200, &p)
	return p
}

// best es la mejor oferta según los datos al día. La Buy Box guardada puede venir
// atrasada, así que las pruebas que no son sobre ella no la usan.
func best(t *testing.T, id string) offer {
	t.Helper()
	return getProduct(t, id).Offers[0]
}

// waitBox espera a que la grilla muestre a esa ganadora con ese precio y stock.
func waitBox(t *testing.T, id string, want offer, reason string) {
	t.Helper()
	eventually(t, 10*time.Second, fmt.Sprintf("buy box %+v", want), func() bool {
		var list []product
		do(t, "GET", "/products", nil, 200, &list)
		i := slices.IndexFunc(list, func(p product) bool { return p.ID == id })
		b := list[i].BuyBox
		return b != nil && b.ID == want.ID && b.PriceCents == want.PriceCents && b.Stock == want.Stock && strings.Contains(b.Reason, reason)
	})
}

// change modifica una oferta y la restaura al terminar la prueba.
func change(t *testing.T, o offer, body m) {
	t.Helper()
	t.Cleanup(func() { do(t, "PATCH", "/offers/"+o.ID, m{"price_cents": o.PriceCents, "stock": o.Stock}, 200, nil) })
	do(t, "PATCH", "/offers/"+o.ID, body, 200, nil)
}

func add(t *testing.T, id string, quantity int) {
	t.Helper()
	do(t, "POST", "/cart/items", m{"offer_id": id, "quantity": quantity}, 200, nil)
}

func clearCart(t *testing.T) cart {
	t.Helper()
	var c cart
	do(t, "GET", "/cart", nil, 200, &c)
	for _, i := range c.Items {
		do(t, "DELETE", "/cart/items/"+i.OfferID, nil, 200, nil)
	}
	return c
}

// eventually espera la consistencia eventual de Kafka, ClickHouse y Elasticsearch.
func eventually(t *testing.T, limit time.Duration, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("no pasó a tiempo: %s", what)
}

func sales(t *testing.T, by, field, name string) (total int) {
	t.Helper()
	var rows []m
	do(t, "GET", "/api/stats?"+by, nil, 200, &rows)
	for _, r := range rows {
		if name == "" || r[field] == name {
			total += int(r["amount_cents"].(float64))
		}
	}
	return total
}

func TestE2E(t *testing.T) {
	if base == "" {
		t.Skip("definí E2E_URL para correrla contra el stack")
	}
	saved := clearCart(t)
	t.Cleanup(func() {
		clearCart(t)
		for _, i := range saved.Items {
			add(t, i.OfferID, i.Quantity)
		}
	})

	t.Run("búsqueda por relevancia", func(t *testing.T) {
		var list []product
		do(t, "GET", "/products?query=auriculares&category=audio", nil, 200, &list)
		// El parlante nombra "auriculares" en la descripción: aparece, pero después.
		if len(list) < 2 || list[0].ID != headphones {
			t.Errorf("resultados: %+v", list)
		}
		// Palabras a medio escribir. Desde 3 letras: "te" y "me" son palabras vacías y
		// el analyzer spanish las descarta.
		for word, id := range map[string]string{"auriculares": headphones, "teclado": keyboard, "mecanico": keyboard, "monitor": monitor} {
			for n := 3; n <= len(word); n++ {
				do(t, "GET", "/products?query="+word[:n], nil, 200, &list)
				if !slices.ContainsFunc(list, func(p product) bool { return p.ID == id }) {
					t.Errorf("%q no encontró %s", word[:n], word)
				}
			}
		}
		do(t, "GET", "/products?query=auriculares&category=hogar", nil, 200, &list)
		if len(list) != 0 {
			t.Errorf("la categoría no filtró: %+v", list)
		}
		do(t, "GET", "/products?category=libros", nil, 200, &list)
		for _, p := range list {
			if p.Category != "libros" {
				t.Errorf("categoría %s", p.Category)
			}
		}
	})

	t.Run("crear producto", func(t *testing.T) {
		token := fmt.Sprintf("prueba%d", time.Now().UnixNano())
		body := m{"sku": token, "title": "Producto " + token, "category": "hogar"}
		var p product
		do(t, "POST", "/products", body, 201, &p)
		do(t, "POST", "/products", body, 409, nil)
		do(t, "POST", "/products", m{"sku": "x", "title": " ", "category": "hogar"}, 400, nil)
		if p = getProduct(t, p.ID); p.BuyBox != nil {
			t.Error("un producto sin ofertas no puede tener Buy Box")
		}
		eventually(t, 5*time.Second, "producto en el índice", func() bool {
			var list []product
			do(t, "GET", "/products?query="+token, nil, 200, &list)
			return len(list) == 1
		})
	})

	t.Run("buy box", func(t *testing.T) {
		p := getProduct(t, headphones)
		winner, rival := p.Offers[0], p.Offers[1]
		waitBox(t, headphones, winner, "")
		cheap := rival
		cheap.PriceCents = winner.PriceCents - 1
		change(t, rival, m{"price_cents": cheap.PriceCents})
		waitBox(t, headphones, cheap, "menor precio")
		do(t, "PATCH", "/offers/"+rival.ID, m{"stock": 0}, 200, nil)
		waitBox(t, headphones, winner, "menor precio")
		// Una ráfaga de cambios tiene que terminar en el último valor.
		change(t, winner, m{"stock": 1})
		for stock := 2; stock <= 30; stock++ {
			do(t, "PATCH", "/offers/"+winner.ID, m{"stock": stock}, 200, nil)
		}
		last := winner
		last.Stock = 30
		waitBox(t, headphones, last, "")
		do(t, "PATCH", "/offers/"+rival.ID, m{}, 400, nil)
		do(t, "PATCH", "/offers/"+rival.ID, m{"stock": -1}, 400, nil)
		do(t, "PATCH", "/offers/no-es-un-id", m{"stock": 1}, 404, nil)
	})

	t.Run("carrito", func(t *testing.T) {
		o := best(t, keyboard)
		var c cart
		add(t, o.ID, 1)
		add(t, o.ID, 1)
		do(t, "PATCH", "/cart/items/"+o.ID, m{"quantity": 3}, 200, &c)
		if len(c.Items) != 1 || c.Items[0].Quantity != 3 || c.SubtotalCents != 3*o.PriceCents || c.ExpiresInSeconds <= 0 {
			t.Errorf("carrito: %+v", c)
		}
		// El carrito no guarda el precio: si cambia la oferta, cambia el subtotal.
		change(t, o, m{"price_cents": o.PriceCents + 500})
		do(t, "GET", "/cart", nil, 200, &c)
		if c.SubtotalCents != 3*(o.PriceCents+500) {
			t.Errorf("subtotal con precio viejo: %d", c.SubtotalCents)
		}
		do(t, "POST", "/cart/items", m{"offer_id": o.ID, "quantity": 18}, 400, nil)
		do(t, "PATCH", "/cart/items/"+o.ID, m{"quantity": 0}, 400, nil)
		do(t, "POST", "/cart/items", m{"offer_id": headphones, "quantity": 1}, 404, nil)
		do(t, "DELETE", "/cart/items/"+o.ID, nil, 200, &c)
		if len(c.Items) != 0 {
			t.Errorf("no se borró: %+v", c)
		}
		do(t, "PATCH", "/cart/items/"+o.ID, m{"quantity": 1}, 404, nil)
		do(t, "POST", "/checkout", nil, 400, nil)
	})

	t.Run("falta stock: rollback completo", func(t *testing.T) {
		good, bad := best(t, headphones), best(t, monitor)
		var before, after []order
		do(t, "GET", "/orders", nil, 200, &before)
		add(t, good.ID, 1)
		add(t, bad.ID, bad.Stock+1)
		var res struct {
			Shortages []struct {
				OfferID              string `json:"offer_id"`
				Requested, Available int
			}
		}
		do(t, "POST", "/checkout", nil, 409, &res)
		if len(res.Shortages) != 1 || res.Shortages[0].OfferID != bad.ID || res.Shortages[0].Available != bad.Stock {
			t.Errorf("detalle: %+v", res)
		}
		if got := best(t, headphones).Stock; got != good.Stock {
			t.Errorf("se descontó stock de un checkout fallido: %d", got)
		}
		do(t, "GET", "/orders", nil, 200, &after)
		if len(after) > 0 && (len(before) == 0 || after[0].ID != before[0].ID) {
			t.Error("quedó un pedido a medias")
		}
		if c := clearCart(t); len(c.Items) != 2 {
			t.Errorf("el carrito tenía que quedar intacto: %+v", c)
		}
	})

	t.Run("última unidad con 10 checkouts simultáneos", func(t *testing.T) {
		o := best(t, keyboard)
		change(t, o, m{"stock": 1})
		add(t, o.ID, 1)
		codes := make(chan int)
		for range 10 {
			go func() { code, _ := send(t, "POST", "/checkout", nil); codes <- code }()
		}
		count := map[int]int{}
		for range 10 {
			count[<-codes]++
		}
		// 409: vio stock 0. 400: llegó cuando el carrito ya estaba vacío.
		if count[201] != 1 || count[201]+count[409]+count[400] != 10 {
			t.Errorf("códigos: %v", count)
		}
		t.Logf("códigos: %v", count)
	})

	t.Run("compra, snapshot, reporte y envío", func(t *testing.T) {
		a, b := getProduct(t, headphones), getProduct(t, monitor)
		oa, ob := a.Offers[0], b.Offers[0]
		change(t, oa, m{"stock": 5})
		change(t, ob, m{"stock": 5})
		// Esperamos a que se asienten las ventas de las pruebas anteriores.
		time.Sleep(2 * time.Second)
		day, category, seller := sales(t, "by-day", "", ""), sales(t, "by-category", "category", a.Category), sales(t, "by-seller", "seller_name", oa.SellerName)
		add(t, oa.ID, 2)
		add(t, ob.ID, 1)
		var o order
		do(t, "POST", "/checkout", nil, 201, &o)
		total := 2*oa.PriceCents + ob.PriceCents
		if o.Status != "confirmado" || o.TotalCents != total || len(o.Items) != 2 {
			t.Fatalf("pedido: %+v", o)
		}
		sold := oa
		sold.Stock = 3
		if got := best(t, headphones).Stock; got != 3 {
			t.Errorf("stock %d, esperaba 3", got)
		}
		waitBox(t, headphones, sold, "") // la venta también actualiza la Buy Box
		do(t, "PATCH", "/offers/"+oa.ID, m{"price_cents": oa.PriceCents + 100}, 200, nil)
		var again order
		do(t, "GET", "/orders/"+o.ID, nil, 200, &again)
		if again.TotalCents != total || again.Items[0].PriceCents != oa.PriceCents || again.Items[0].Title != a.Title {
			t.Errorf("el pedido cambió con la oferta: %+v", again)
		}
		eventually(t, 10*time.Second, "venta en ClickHouse", func() bool { return sales(t, "by-day", "", "") == day+total })
		if got := sales(t, "by-category", "category", a.Category); got != category+2*oa.PriceCents {
			t.Errorf("ventas de %s: %d", a.Category, got-category)
		}
		if got := sales(t, "by-seller", "seller_name", oa.SellerName); got != seller+2*oa.PriceCents {
			t.Errorf("ventas de %s: %d", oa.SellerName, got-seller)
		}
		eventually(t, 25*time.Second, "avance del envío", func() bool {
			do(t, "GET", "/orders/"+o.ID, nil, 200, &again)
			return again.Status == "preparando"
		})
		// El cambio de estado también pasó por Kafka y no tiene que sumar ventas.
		time.Sleep(2 * time.Second)
		if got := sales(t, "by-day", "", ""); got != day+total {
			t.Errorf("un cambio de estado sumó ventas: %d", got-day-total)
		}
	})

	do(t, "GET", "/health", nil, 200, nil)
	do(t, "GET", "/api/stats", nil, 400, nil)
	do(t, "GET", "/orders/"+headphones, nil, 404, nil)
}
