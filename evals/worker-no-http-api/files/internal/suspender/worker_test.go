package suspender

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type call struct {
	method, path, auth, tenant, key string
	body                            map[string]string
}

// accountsAPI answers every call with status and records it.
func accountsAPI(t *testing.T, status int) (*Worker, *[]call) {
	t.Helper()
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := call{method: r.Method, path: r.URL.Path, auth: r.Header.Get("Authorization"), tenant: r.Header.Get("X-Tenant-ID"), key: r.Header.Get("Idempotency-Key")}
		_ = json.NewDecoder(r.Body).Decode(&c.body)
		calls = append(calls, c)
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	cfg := Config{AccountsURL: srv.URL, AccountsToken: "t0ken", AccountsTimeout: time.Second, SuspendAfterDays: 30, MaxAttempts: 6}
	return &Worker{cfg: cfg, accounts: newAccounts(cfg)}, &calls
}

func event(days int) []byte {
	return fmt.Appendf(nil, `{"event_id":"ev-1","tenant_id":"acme","account_id":"acc-9","invoice_id":"inv-7","days_overdue":%d}`, days)
}

func TestAnEventBelowTheThresholdIsAcknowledgedWithoutACall(t *testing.T) {
	w, calls := accountsAPI(t, http.StatusNoContent)
	if what, reason, _ := w.decide(t.Context(), event(29)); what != ack || reason != "NOT_DUE" || len(*calls) != 0 {
		t.Fatalf("got %v %s, %d calls", what, reason, len(*calls))
	}
}

func TestAnOverdueAccountIsSuspended(t *testing.T) {
	w, calls := accountsAPI(t, http.StatusNoContent)
	what, reason, err := w.decide(t.Context(), event(30))
	if what != ack || reason != "SUSPENDED" || err != nil || len(*calls) != 1 {
		t.Fatalf("got %v %s %v, %d calls", what, reason, err, len(*calls))
	}
	c := (*calls)[0]
	if c.method != http.MethodPut || c.path != "/v1/accounts/acc-9/suspension" || c.auth != "Bearer t0ken" || c.tenant != "acme" || c.key != "ev-1" ||
		c.body["reason"] != "invoice_overdue" || c.body["invoice_id"] != "inv-7" {
		t.Fatalf("got %+v", c)
	}
}

func TestAnswersDecideTheMessage(t *testing.T) {
	for status, want := range map[int]struct {
		what   outcome
		reason string
	}{
		http.StatusOK:                  {ack, "SUSPENDED"},
		http.StatusConflict:            {ack, "ALREADY_SUSPENDED"},
		http.StatusNotFound:            {deadLetter, "ACCOUNT_NOT_FOUND"},
		http.StatusUnprocessableEntity: {deadLetter, "REJECTED"},
		http.StatusUnauthorized:        {retry, "UNAUTHORIZED"},
		http.StatusTooManyRequests:     {retry, "ACCOUNTS_UNAVAILABLE"},
		http.StatusBadGateway:          {retry, "ACCOUNTS_UNAVAILABLE"},
	} {
		w, _ := accountsAPI(t, status)
		if what, reason, _ := w.decide(t.Context(), event(45)); what != want.what || reason != want.reason {
			t.Errorf("%d: got %v %s, want %v %s", status, what, reason, want.what, want.reason)
		}
	}
}

func TestAMalformedEventIsDeadLetteredAtOnce(t *testing.T) {
	w, calls := accountsAPI(t, http.StatusNoContent)
	for _, data := range []string{`not json`, `{"event_id":"ev-1","tenant_id":"acme","account_id":"","invoice_id":"inv-7","days_overdue":40}`, `{"event_id":"ev-1","tenant_id":"acme","account_id":"a","invoice_id":"i","days_overdue":-1}`} {
		if what, reason, _ := w.decide(t.Context(), []byte(data)); what != deadLetter || reason != "MALFORMED_EVENT" {
			t.Errorf("%s: got %v %s", data, what, reason)
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("%d calls", len(*calls))
	}
}

func TestBackoffDoublesUpToFiveMinutes(t *testing.T) {
	want := []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, 80 * time.Second, 160 * time.Second, 5 * time.Minute, 5 * time.Minute}
	for i, d := range want {
		if got := backoff(uint64(i + 1)); got != d {
			t.Errorf("attempt %d: got %s, want %s", i+1, got, d)
		}
	}
}

func TestLoadAppliesDefaultsAndReportsEveryProblem(t *testing.T) {
	t.Setenv("ACCOUNTS_URL", "https://accounts.internal")
	t.Setenv("ACCOUNTS_TOKEN", "t0ken")
	c, err := Load()
	if err != nil || c.NATSURL != "nats://127.0.0.1:4222" || c.Stream != "BILLING" || c.Consumer != "suspender" ||
		c.AccountsTimeout != 5*time.Second || c.SuspendAfterDays != 30 || c.MaxAttempts != 6 || c.ShutdownTimeout != 20*time.Second {
		t.Fatalf("got %+v, %v", c, err)
	}
	t.Setenv("ACCOUNTS_URL", "")
	t.Setenv("ACCOUNTS_TOKEN", "")
	t.Setenv("ACCOUNTS_TIMEOUT", "55s")
	_, err = Load()
	for _, name := range []string{"ACCOUNTS_URL", "ACCOUNTS_TOKEN", "ACCOUNTS_TIMEOUT"} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("the error does not name %s: %v", name, err)
		}
	}
}
