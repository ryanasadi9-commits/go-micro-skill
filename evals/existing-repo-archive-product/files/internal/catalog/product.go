// Package catalog holds products and the rules for changing them.
package catalog

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrNotFound = errors.New("product not found")
	ErrInvalid  = errors.New("invalid product")
	ErrConflict = errors.New("product already exists")
)

// Product is one sellable item of a tenant.
type Product struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	PriceCents int64     `json:"price_cents"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

const (
	maxIDLen      = 64
	maxNameLen    = 200
	maxPriceCents = 100_000_000
)

// Validate checks the fields a client sets.
func (p Product) Validate() error {
	if p.ID == "" || len(p.ID) > maxIDLen || strings.Trim(p.ID, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
		return fmt.Errorf("%w: id must be 1 to %d lowercase letters, digits or '-'", ErrInvalid, maxIDLen)
	}
	if strings.TrimSpace(p.Name) == "" || len(p.Name) > maxNameLen || !utf8.ValidString(p.Name) {
		return fmt.Errorf("%w: name must be 1 to %d bytes of text", ErrInvalid, maxNameLen)
	}
	return validPrice(p.PriceCents)
}

func validPrice(cents int64) error {
	if cents < 0 || cents > maxPriceCents {
		return fmt.Errorf("%w: price_cents must be between 0 and %d", ErrInvalid, maxPriceCents)
	}
	return nil
}
