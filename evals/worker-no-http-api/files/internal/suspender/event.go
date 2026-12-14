package suspender

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
)

// Event is billing's invoice_overdue event. Fields this worker does not know
// are ignored.
type Event struct {
	EventID     string `json:"event_id"`
	TenantID    string `json:"tenant_id"`
	AccountID   string `json:"account_id"`
	InvoiceID   string `json:"invoice_id"`
	DaysOverdue int    `json:"days_overdue"`
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func decodeEvent(data []byte) (Event, error) {
	var e Event
	if err := json.Unmarshal(data, &e); err != nil {
		return Event{}, fmt.Errorf("not an event: %w", err)
	}
	for _, f := range []struct{ name, value string }{
		{"event_id", e.EventID}, {"tenant_id", e.TenantID}, {"account_id", e.AccountID}, {"invoice_id", e.InvoiceID},
	} {
		if !idPattern.MatchString(f.value) {
			return Event{}, fmt.Errorf("%s must be 1 to 64 letters, digits, '-' or '_'", f.name)
		}
	}
	if e.DaysOverdue < 0 {
		return Event{}, errors.New("days_overdue must not be negative")
	}
	return e, nil
}
