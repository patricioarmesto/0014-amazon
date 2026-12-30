package report

import "testing"

func TestRows(t *testing.T) {
	created := `{"type":"order.created","order_id":"o1","occurred_at":"2026-01-02T03:04:05-03:00","items":[
		{"category":"audio","seller_name":"A","amount_cents":100},{"category":"hogar","seller_name":"B","amount_cents":250}]}`
	got, err := rows([]byte(created))
	if err != nil || len(got) != 2 {
		t.Fatalf("esperaba una fila por item: %v %v", got, err)
	}
	if got[0].Date != "2026-01-02 06:04:05" || got[1].AmountCents != 250 || got[1].SellerName != "B" {
		t.Errorf("filas mal armadas: %+v", got)
	}
	if got, err := rows([]byte(`{"type":"order.status_changed","order_id":"o1","status":"enviado"}`)); err != nil || got != nil {
		t.Errorf("un cambio de estado no es una venta: %v %v", got, err)
	}
	if _, err := rows([]byte(`{`)); err == nil {
		t.Error("un evento ilegible tiene que dar error")
	}
}
