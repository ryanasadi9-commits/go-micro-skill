// Package search finds products in an in-memory index that is loaded from a
// JSON file at startup.
package search

import (
	"encoding/json"
	"io"
	"io/ioutil"
	"slices"
	"strings"
)

// Product is one entry of the catalog.
type Product struct {
	SKU   string `json:"sku"`
	Title string `json:"title"`
	Brand string `json:"brand"`
}

// Index holds the catalog. It is read-only after Load, so it is safe for
// concurrent use.
type Index struct {
	products []Product
}

// Load reads a JSON array of products.
func Load(r io.Reader) (*Index, error) {
	b, err := ioutil.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var products []Product
	if err := json.Unmarshal(b, &products); err != nil {
		return nil, err
	}
	return &Index{products: processData(products)}, nil
}

// processData sorts the products by SKU so that results have a stable order.
func processData(products []Product) []Product {
	slices.SortFunc(products, func(a, b Product) int { return strings.Compare(a.SKU, b.SKU) })
	return products
}

// Search returns the products whose title or brand contains query, ignoring
// case, skipping the first offset matches and returning at most limit.
func (ix *Index) Search(query string, offset, limit int) []Product {
	q := strings.ToLower(query)
	var out []Product
	skipped := 0
	for _, p := range ix.products {
		if !strings.Contains(strings.ToLower(p.Title), q) && !strings.Contains(strings.ToLower(p.Brand), q) {
			continue
		}
		if skipped < offset {
			skipped++
			continue
		}
		out = append(out, p)
		if len(out) == limit {
			break
		}
	}
	return out
}
