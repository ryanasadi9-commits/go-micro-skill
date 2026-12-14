// Package commands is the inbound port: the use cases that transports call,
// with plain types only.
package commands

import "context"

// ReceiptCommands is implemented by service.ReceiptService.
type ReceiptCommands interface {
	SendReceipt(context.Context, SendReceiptCommand) (SendReceiptResult, error)
}

// SendReceiptCommand asks to email the receipt of a paid order.
type SendReceiptCommand struct {
	TenantID    string
	OrderID     string
	To          string
	AmountMinor int64
	Currency    string
}

// SendReceiptResult names the email that the provider accepted.
type SendReceiptResult struct {
	ProviderRef string
}
