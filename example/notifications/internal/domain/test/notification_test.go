package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/yourorg/notifications/internal/domain"
)

func TestNotificationCheck(t *testing.T) {
	valid := domain.Notification{
		TenantID: "t1",
		EventID:  "evt_01",
		To:       "ana@example.com",
		Template: "order_shipped",
		Params:   map[string]string{"order_id": "o-1"},
	}
	many := map[string]string{}
	for i := range domain.MaxParams + 1 {
		many[strings.Repeat("p", i+1)] = "v"
	}
	tests := []struct {
		name   string
		change func(*domain.Notification)
		want   error
	}{
		{"valid", func(*domain.Notification) {}, nil},
		{"no params", func(n *domain.Notification) { n.Params = nil }, nil},
		{"empty tenant", func(n *domain.Notification) { n.TenantID = "" }, domain.ErrInvalidID},
		{"dot in event ID", func(n *domain.Notification) { n.EventID = "a.b" }, domain.ErrInvalidID},
		{
			"long event ID",
			func(n *domain.Notification) { n.EventID = strings.Repeat("e", domain.MaxIDBytes+1) },
			domain.ErrInvalidID,
		},
		{"NUL in tenant", func(n *domain.Notification) { n.TenantID = "t\x00" }, domain.ErrInvalidID},
		{"display name", func(n *domain.Notification) { n.To = "Ana <ana@example.com>" }, domain.ErrInvalidRecipient},
		{"spaces", func(n *domain.Notification) { n.To = " ana@example.com" }, domain.ErrInvalidRecipient},
		{"no domain", func(n *domain.Notification) { n.To = "ana" }, domain.ErrInvalidRecipient},
		{
			"long address",
			func(n *domain.Notification) { n.To = strings.Repeat("a", 250) + "@example.com" },
			domain.ErrInvalidRecipient,
		},
		{"template with a slash", func(n *domain.Notification) { n.Template = "../admin" }, domain.ErrInvalidTemplate},
		{"too many params", func(n *domain.Notification) { n.Params = many }, domain.ErrInvalidParams},
		{
			"param name",
			func(n *domain.Notification) { n.Params = map[string]string{"Order-ID": "o-1"} },
			domain.ErrInvalidParams,
		},
		{"long value", func(n *domain.Notification) {
			n.Params = map[string]string{"p": strings.Repeat("v", domain.MaxParamValueBytes+1)}
		}, domain.ErrInvalidParams},
		{
			"invalid UTF-8",
			func(n *domain.Notification) { n.Params = map[string]string{"p": "\xff"} },
			domain.ErrInvalidParams,
		},
	}
	for _, tt := range tests {
		n := valid
		tt.change(&n)
		if err := n.Check(); !errors.Is(err, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, err, tt.want)
		}
	}
}

func TestKeyJoinsTenantAndEvent(t *testing.T) {
	n := domain.Notification{TenantID: "t1", EventID: "evt_01"}
	if n.Key() != "t1.evt_01" {
		t.Errorf("key %q", n.Key())
	}
}
