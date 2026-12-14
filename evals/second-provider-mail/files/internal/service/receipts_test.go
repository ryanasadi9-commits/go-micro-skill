package service

import (
	"context"
	"errors"
	"testing"

	"github.com/acme/receipts/internal/domain"
	"github.com/acme/receipts/internal/port/inbound/commands"
)

type fakeMail struct {
	sent []domain.Receipt
	err  error
}

func (f *fakeMail) Send(_ context.Context, r domain.Receipt) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	f.sent = append(f.sent, r)
	return "ref-" + r.Key(), nil
}

var valid = commands.SendReceiptCommand{TenantID: "acme", OrderID: "o-1", To: "ana@example.com", AmountMinor: 1999, Currency: "EUR"}

func TestSendReceiptSendsTheCheckedReceipt(t *testing.T) {
	mail := &fakeMail{}
	got, err := NewReceiptService(mail).SendReceipt(t.Context(), valid)
	if err != nil || got.ProviderRef != "ref-acme.o-1" || len(mail.sent) != 1 {
		t.Fatalf("got %+v, %v, sent %d", got, err, len(mail.sent))
	}
}

func TestInvalidReceiptsAreNotSent(t *testing.T) {
	mail := &fakeMail{}
	bad := valid
	bad.Currency = "euro"
	if _, err := NewReceiptService(mail).SendReceipt(t.Context(), bad); !errors.Is(err, domain.ErrInvalidReceipt) || len(mail.sent) != 0 {
		t.Fatalf("got %v, sent %d", err, len(mail.sent))
	}
}

func TestProviderErrorsPassThrough(t *testing.T) {
	for _, want := range []error{domain.ErrMessageRejected, domain.ErrProviderUnavailable} {
		if _, err := NewReceiptService(&fakeMail{err: want}).SendReceipt(t.Context(), valid); !errors.Is(err, want) {
			t.Errorf("got %v, want %v", err, want)
		}
	}
}
