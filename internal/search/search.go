// Package search es el buscador sobre Elasticsearch.
//
// Elasticsearch es un índice DERIVADO: una copia del catálogo acomodada para
// buscar texto por relevancia. La fuente de verdad es Postgres. Por eso el índice
// solo tiene título, descripción y categoría, que casi no cambian. Precio y stock
// cambian todo el tiempo y no están: si estuvieran, la búsqueda podría mostrar un
// precio viejo o elegir una Buy Box sin stock.
//
// La búsqueda devuelve ids en orden de relevancia y el resto sale de Postgres. Si
// el índice se borra, al reiniciar el backend se reconstruye entero.
package search

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/patricioarmesto/0014-amazon/internal/catalog"
)

// "text" se analiza: el analyzer spanish unifica plurales, acentos y saca palabras
// vacías, así "auricular" encuentra "Auriculares". "keyword" se guarda tal cual,
// para filtrar por igualdad.
const mapping = `{
  "settings": { "number_of_shards": 1, "number_of_replicas": 0 },
  "mappings": {
    "dynamic": "strict",
    "properties": {
      "title":       { "type": "text", "analyzer": "spanish" },
      "description": { "type": "text", "analyzer": "spanish" },
      "category":    { "type": "keyword" }
    }
  }
}`

type Index struct{ URL string }

type document struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Category    string `json:"category"`
}

type statusError struct {
	code int
	body string
}

func (e *statusError) Error() string { return fmt.Sprintf("elasticsearch %d: %s", e.code, e.body) }

func (x Index) do(ctx context.Context, method, path string, body []byte, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, x.URL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 2000))
		return &statusError{res.StatusCode, string(msg)}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// Ensure crea el índice si todavía no existe.
func (x Index) Ensure(ctx context.Context) error {
	err := x.do(ctx, http.MethodHead, "/products", nil, nil)
	var se *statusError
	if errors.As(err, &se) && se.code == http.StatusNotFound {
		return x.do(ctx, http.MethodPut, "/products", []byte(mapping), nil)
	}
	return err
}

// Add usa el id del producto como id del documento: indexarlo dos veces deja el
// índice igual. Eso permite reindexar todo en cada arranque sin duplicar.
//
// Un documento nuevo tarda hasta ~1s en aparecer en las búsquedas: Elasticsearch
// junta los cambios y los hace visibles en cada "refresh".
func (x Index) Add(ctx context.Context, products ...catalog.Product) error {
	if len(products) == 0 {
		return nil
	}
	// Bulk: una línea de acción y una de documento por producto (NDJSON).
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, p := range products {
		if err := enc.Encode(map[string]any{"index": map[string]string{"_id": p.ID}}); err != nil {
			return err
		}
		if err := enc.Encode(document{p.Title, p.Description, p.Category}); err != nil {
			return err
		}
	}
	var res struct {
		Errors bool `json:"errors"`
	}
	if err := x.do(ctx, http.MethodPost, "/products/_bulk", buf.Bytes(), &res); err != nil {
		return err
	}
	// Bulk responde 200 aunque fallen documentos sueltos: hay que mirar el flag.
	if res.Errors {
		return errors.New("el bulk tuvo documentos con error")
	}
	return nil
}

func query(text, category string) map[string]any {
	b := map[string]any{"must": map[string]any{"multi_match": map[string]any{
		"query": text,
		// La última palabra vale como prefijo: "auri" encuentra "Auriculares". Sin
		// esto solo matchean palabras completas, y quien escribe a medias no ve nada.
		// A cambio, el prefijo suma un puntaje fijo, sin premiar palabras raras.
		"type": "bool_prefix",
		// El título pesa el triple: quien busca "auriculares" quiere auriculares
		// antes que un parlante que los nombra en la descripción.
		"fields": []string{"title^3", "description"},
	}}}
	if category != "" {
		// filter descarta sin puntuar: la categoría no hace a algo más relevante.
		b["filter"] = map[string]any{"term": map[string]any{"category": category}}
	}
	return map[string]any{"size": 50, "_source": false, "query": map[string]any{"bool": b}}
}

// Search devuelve los ids de producto, del más relevante al menos.
func (x Index) Search(ctx context.Context, text, category string) ([]string, error) {
	body, err := json.Marshal(query(text, category))
	if err != nil {
		return nil, err
	}
	var res struct {
		Hits struct {
			Hits []struct {
				ID string `json:"_id"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := x.do(ctx, http.MethodPost, "/products/_search", body, &res); err != nil {
		return nil, err
	}
	ids := []string{}
	for _, h := range res.Hits.Hits {
		ids = append(ids, h.ID)
	}
	return ids, nil
}
