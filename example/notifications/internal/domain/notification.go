package domain

import (
	"net/mail"
	"unicode/utf8"
)

type Notification struct {
	TenantID string
	EventID  string // the producer's ID: the same on every redelivery and republish
	To       string
	Template string
	Params   map[string]string
}

func (n Notification) Check() error {
	if !validID(n.TenantID) || !validID(n.EventID) {
		return ErrInvalidID
	}
	if !validAddress(n.To) {
		return ErrInvalidRecipient
	}
	if !validName(n.Template) {
		return ErrInvalidTemplate
	}
	if len(n.Params) > MaxParams {
		return ErrInvalidParams
	}
	for name, value := range n.Params {
		if !validName(name) || len(value) > MaxParamValueBytes || !utf8.ValidString(value) {
			return ErrInvalidParams
		}
	}
	return nil
}

// Key identifies the delivery wherever it is deduplicated: in the delivery
// store and as the provider's idempotency key. Both IDs exclude '.', so the
// key is unambiguous.
func (n Notification) Key() string { return n.TenantID + "." + n.EventID }

func validID(s string) bool {
	return fits(s, MaxIDBytes, func(c byte) bool {
		return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '-' || c == '_'
	})
}

func validName(s string) bool {
	return fits(
		s,
		MaxTemplateBytes,
		func(c byte) bool { return 'a' <= c && c <= 'z' || '0' <= c && c <= '9' || c == '_' },
	)
}

func fits(s string, maxBytes int, ok func(byte) bool) bool {
	if s == "" || len(s) > maxBytes {
		return false
	}
	for i := range len(s) {
		if !ok(s[i]) {
			return false
		}
	}
	return true
}

// validAddress accepts only a bare address, such as "ana@example.com": no
// display name, comments or surrounding spaces.
func validAddress(s string) bool {
	if len(s) > MaxAddressBytes {
		return false
	}
	a, err := mail.ParseAddress(s)
	return err == nil && a.Name == "" && a.Address == s
}
