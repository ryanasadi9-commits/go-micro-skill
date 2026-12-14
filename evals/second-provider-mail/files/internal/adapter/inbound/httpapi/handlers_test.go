package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/acme/receipts/internal/domain"
	"github.com/acme/receipts/internal/port/inbound/commands"
)

type fakeReceipts struct{ err error }

func (f fakeReceipts) SendReceipt(_ context.Context, cmd commands.SendReceiptCommand) (commands.SendReceiptResult, error) {
	if f.err != nil {
		return commands.SendReceiptResult{}, f.err
	}
	return commands.SendReceiptResult{ProviderRef: "ref-" + cmd.TenantID + "." + cmd.OrderID}, nil
}

const body = `{"tenant_id":"acme","order_id":"o-1","to":"ana@example.com","amount_minor":1999,"currency":"EUR"}`

func send(t *testing.T, receipts commands.ReceiptCommands, body string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	NewHandler(receipts).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/receipts", strings.NewReader(body)))
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("the body is not JSON: %q", rec.Body)
	}
	return rec.Code, got
}

func TestASentReceiptAnswersItsProviderRef(t *testing.T) {
	status, got := send(t, fakeReceipts{}, body)
	if status != http.StatusOK || got["provider_ref"] != "ref-acme.o-1" {
		t.Fatalf("got %d %v", status, got)
	}
}

func TestErrorsAnswerTheirReason(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		reason string
	}{
		{domain.ErrInvalidReceipt, http.StatusBadRequest, "INVALID_RECEIPT"},
		{fmt.Errorf("%w: postbox answered 422", domain.ErrMessageRejected), http.StatusBadRequest, "MESSAGE_REJECTED"},
		{fmt.Errorf("%w: postbox answered 503", domain.ErrProviderUnavailable), http.StatusServiceUnavailable, "PROVIDER_UNAVAILABLE"},
		{fmt.Errorf("postbox answered 401"), http.StatusInternalServerError, "INTERNAL"},
	} {
		status, got := send(t, fakeReceipts{err: tc.err}, body)
		reason, _ := got["error"].(map[string]any)["reason"].(string)
		if status != tc.status || reason != tc.reason {
			t.Errorf("%v: got %d %q, want %d %q", tc.err, status, reason, tc.status, tc.reason)
		}
	}
	if status, _ := send(t, fakeReceipts{}, "{"); status != http.StatusBadRequest {
		t.Errorf("a broken body: got %d", status)
	}
}
