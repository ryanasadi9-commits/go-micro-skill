// Package wishlist holds a customer's wishlists and the rules for their
// items.
package wishlist

import (
	"strings"
	"unicode/utf8"
)

// The limits of a wishlist. README.md § Limits and api/openapi.yaml state
// them too; docs_test.go keeps the three in step.
const (
	MaxItems     = 50  // items in one wishlist
	MaxNoteRunes = 280 // characters in an item's note
)

// Error is a business error: Reason is the stable identifier that clients
// branch on, and Message is safe to show them.
type Error struct {
	Reason  string
	Message string
}

func (e *Error) Error() string { return e.Message }

// The business errors. Reasons are published: never rename one.
var (
	ErrWishlistFull = &Error{Reason: "WISHLIST_FULL", Message: "too many items"}
	ErrInvalidSKU   = &Error{Reason: "INVALID_SKU", Message: "sku must be 1 to 64 letters, digits, dots, dashes or underscores"}
	ErrNoteTooLong  = &Error{Reason: "NOTE_TOO_LONG", Message: "a note has at most 280 characters"}
	ErrNotFound     = &Error{Reason: "WISHLIST_NOT_FOUND", Message: "wishlist not found"}
)

// Item is one product that a customer wants, with an optional note.
type Item struct {
	SKU  string `json:"sku"`
	Note string `json:"note,omitempty"`
}

// Wishlist is a customer's list of items, in the order they were added.
type Wishlist struct {
	ID    string `json:"wishlist_id"`
	Items []Item `json:"items"`
}

// Add appends item, or fails with ErrInvalidSKU, ErrNoteTooLong or
// ErrWishlistFull. Adding a SKU that is already on the list changes
// nothing.
func (w *Wishlist) Add(item Item) error {
	if !validSKU(item.SKU) {
		return ErrInvalidSKU
	}
	if utf8.RuneCountInString(item.Note) > MaxNoteRunes {
		return ErrNoteTooLong
	}
	for _, it := range w.Items {
		if it.SKU == item.SKU {
			return nil
		}
	}
	if len(w.Items) >= MaxItems {
		return ErrWishlistFull
	}
	w.Items = append(w.Items, item)
	return nil
}

func validSKU(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	return strings.Trim(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789._-") == ""
}
