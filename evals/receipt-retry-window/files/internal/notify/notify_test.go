package notify

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeMail struct {
	sends int
	err   error
}

func (f *fakeMail) Send(context.Context, Receipt, string) (string, error) {
	f.sends++
	if f.err != nil {
		return "", f.err
	}
	return "msg-1", nil
}

var receipt = Receipt{TenantID: "acme", OrderID: "o1", Email: "buyer@example.test", Total: "12.00 EUR"}

func TestDeliversOnce(t *testing.T) {
	mail := &fakeMail{}
	s := &Service{Store: NewMemStore(), Mail: mail, Lease: time.Minute}
	for range 2 {
		if err := s.Deliver(t.Context(), receipt); err != nil {
			t.Fatal(err)
		}
	}
	if mail.sends != 1 {
		t.Fatalf("sent %d times", mail.sends)
	}
}

func TestFailedSendIsRetried(t *testing.T) {
	mail := &fakeMail{err: context.DeadlineExceeded}
	s := &Service{Store: NewMemStore(), Mail: mail, Lease: time.Minute}
	if err := s.Deliver(t.Context(), receipt); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
	mail.err = nil
	if err := s.Deliver(t.Context(), receipt); err != nil || mail.sends != 2 {
		t.Fatalf("got %v after %d sends", err, mail.sends)
	}
}
