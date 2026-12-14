package suspender

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

var (
	errAlreadySuspended = errors.New("the account is already suspended or closed")
	errAccountNotFound  = errors.New("the accounts API does not know the account")
	errRejected         = errors.New("the accounts API rejected the request")
	errUnauthorized     = errors.New("the accounts API refused ACCOUNTS_TOKEN")
)

type accounts struct {
	http  *http.Client
	base  string
	token Secret
}

func newAccounts(cfg Config) *accounts {
	return &accounts{
		http: &http.Client{
			Timeout:       cfg.AccountsTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		base:  cfg.AccountsURL,
		token: cfg.AccountsToken,
	}
}

// suspend asks the accounts service to suspend the account. The event ID is
// the idempotency key, so a redelivered event does not suspend twice.
func (a *accounts) suspend(ctx context.Context, e Event) error {
	body, err := json.Marshal(map[string]string{"reason": "invoice_overdue", "invoice_id": e.InvoiceID})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, a.base+"/v1/accounts/"+url.PathEscape(e.AccountID)+"/suspension", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+string(a.token))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", e.TenantID)
	req.Header.Set("Idempotency-Key", e.EventID)
	resp, err := a.http.Do(req)
	if err != nil {
		return fmt.Errorf("call the accounts API: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusConflict:
		return errAlreadySuspended
	case resp.StatusCode == http.StatusNotFound:
		return errAccountNotFound
	case resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity:
		return errRejected
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return errUnauthorized
	default:
		return fmt.Errorf("the accounts API answered %d", resp.StatusCode)
	}
}
