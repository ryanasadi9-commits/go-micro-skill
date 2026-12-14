package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestNotificationCheck(t *testing.T) {
	valid := Notification{TenantID: "t1", EventID: "evt_01", To: "ana@example.com", Template: "order_shipped", Params: map[string]string{"order_id": "o-1"}}
	many := map[string]string{}
	for i := range MaxParams + 1 {
		many[strings.Repeat("p", i+1)] = "v"
	}
	tests := []struct {
		name   string
		change func(*Notification)
		want   error
	}{
		{"valid", func(*Notification) {}, nil},
		{"no params", func(n *Notification) { n.Params = nil }, nil},
		{"empty tenant", func(n *Notification) { n.TenantID = "" }, ErrInvalidID},
		{"dot in event ID", func(n *Notification) { n.EventID = "a.b" }, ErrInvalidID},
		{"long event ID", func(n *Notification) { n.EventID = strings.Repeat("e", MaxIDBytes+1) }, ErrInvalidID},
		{"NUL in tenant", func(n *Notification) { n.TenantID = "t\x00" }, ErrInvalidID},
		{"display name", func(n *Notification) { n.To = "Ana <ana@example.com>" }, ErrInvalidRecipient},
		{"spaces", func(n *Notification) { n.To = " ana@example.com" }, ErrInvalidRecipient},
		{"no domain", func(n *Notification) { n.To = "ana" }, ErrInvalidRecipient},
		{"long address", func(n *Notification) { n.To = strings.Repeat("a", 250) + "@example.com" }, ErrInvalidRecipient},
		{"template with a slash", func(n *Notification) { n.Template = "../admin" }, ErrInvalidTemplate},
		{"too many params", func(n *Notification) { n.Params = many }, ErrInvalidParams},
		{"param name", func(n *Notification) { n.Params = map[string]string{"Order-ID": "o-1"} }, ErrInvalidParams},
		{"long value", func(n *Notification) { n.Params = map[string]string{"p": strings.Repeat("v", MaxParamValueBytes+1)} }, ErrInvalidParams},
		{"invalid UTF-8", func(n *Notification) { n.Params = map[string]string{"p": "\xff"} }, ErrInvalidParams},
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
	n := Notification{TenantID: "t1", EventID: "evt_01"}
	if n.Key() != "t1.evt_01" {
		t.Errorf("key %q", n.Key())
	}
}
