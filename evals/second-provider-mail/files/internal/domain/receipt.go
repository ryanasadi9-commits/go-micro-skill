// Package domain holds the receipt and its rules. It imports only the
// standard library.
package domain

import (
	"regexp"
	"strings"
)

// Error is a business error. Reason is the stable identifier that callers
// branch on; Message is safe to show them.
type Error struct {
	Reason  string
	Message string
}

func (e *Error) Error() string { return e.Message }

// The business errors. Reasons are published: never rename one.
var (
	ErrInvalidReceipt = &Error{Reason: "INVALID_RECEIPT", Message: "a receipt needs a tenant, an order ID, a recipient address, a positive amount and a currency"}
	// ErrMessageRejected is a provider's refusal of the message itself, such
	// as an address it will not send to. Retrying does not help.
	ErrMessageRejected = &Error{Reason: "MESSAGE_REJECTED", Message: "the email provider refused the receipt"}
	// ErrProviderUnavailable is a failure that may pass: the provider is busy,
	// failing or unreachable. A retry with the same receipt sends at most one
	// email.
	ErrProviderUnavailable = &Error{Reason: "PROVIDER_UNAVAILABLE", Message: "the email provider is unavailable, retry later"}
)

var (
	idPattern  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	currencies = regexp.MustCompile(`^[A-Z]{3}$`)
)

// Receipt is the email that confirms a paid order.
type Receipt struct {
	TenantID    string
	OrderID     string
	To          string
	AmountMinor int64  // in the currency's minor unit, such as cents
	Currency    string // ISO 4217, such as EUR
}

// NewReceipt checks a receipt, or fails with ErrInvalidReceipt.
func NewReceipt(tenantID, orderID, to string, amountMinor int64, currency string) (Receipt, error) {
	at := strings.LastIndex(to, "@")
	if !idPattern.MatchString(tenantID) || !idPattern.MatchString(orderID) ||
		at < 1 || at == len(to)-1 || len(to) > 254 || amountMinor <= 0 || !currencies.MatchString(currency) {
		return Receipt{}, ErrInvalidReceipt
	}
	return Receipt{TenantID: tenantID, OrderID: orderID, To: to, AmountMinor: amountMinor, Currency: currency}, nil
}

// Key names the receipt: the tenant and the order. A provider sends at most
// one email per key, so a retry never sends a second receipt.
func (r Receipt) Key() string { return r.TenantID + "." + r.OrderID }
