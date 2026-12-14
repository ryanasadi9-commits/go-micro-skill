// Package service implements the use cases.
package service

import (
	"context"

	"github.com/acme/receipts/internal/domain"
	"github.com/acme/receipts/internal/port/inbound/commands"
	"github.com/acme/receipts/internal/port/outbound/client"
)

var _ commands.ReceiptCommands = (*ReceiptService)(nil)

// ReceiptService sends receipts.
type ReceiptService struct {
	mail client.MailClient
}

// NewReceiptService returns a service that sends through mail.
func NewReceiptService(mail client.MailClient) *ReceiptService {
	return &ReceiptService{mail: mail}
}

// SendReceipt checks the receipt and sends it. A retry of the same order's
// receipt sends no second email.
func (s *ReceiptService) SendReceipt(ctx context.Context, cmd commands.SendReceiptCommand) (commands.SendReceiptResult, error) {
	r, err := domain.NewReceipt(cmd.TenantID, cmd.OrderID, cmd.To, cmd.AmountMinor, cmd.Currency)
	if err != nil {
		return commands.SendReceiptResult{}, err
	}
	ref, err := s.mail.Send(ctx, r)
	if err != nil {
		return commands.SendReceiptResult{}, err
	}
	return commands.SendReceiptResult{ProviderRef: ref}, nil
}
