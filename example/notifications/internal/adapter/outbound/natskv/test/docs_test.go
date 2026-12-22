package natskv_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/yourorg/common/doccheck"
	"github.com/yourorg/notifications/internal/adapter/outbound/natskv"
)

var transition = regexp.MustCompile(`^\s*(\[\*\]|\w+)\s*-->\s*(\[\*\]|\w+)`)

func TestDeliveryLifecycleMatchesTheStatuses(t *testing.T) {
	blocks := doccheck.Blocks(doccheck.Section(t, doccheck.Read(t, "docs/flows.md"), "Delivery lifecycle"), "mermaid")
	if len(blocks) != 1 {
		t.Fatalf("docs/flows.md § Delivery lifecycle has %d mermaid diagrams, want 1", len(blocks))
	}
	var states []string
	for _, line := range regexp.MustCompile(`\n`).Split(blocks[0], -1) {
		if m := transition.FindStringSubmatch(line); m != nil {
			for _, s := range m[1:] {
				if s != "[*]" && !slices.Contains(states, s) {
					states = append(states, s)
				}
			}
		}
	}
	if want := []string{
		natskv.StatusSending,
		natskv.StatusSent,
	}; !slices.Equal(
		slices.Sorted(slices.Values(states)),
		slices.Sorted(slices.Values(want)),
	) {
		doccheck.Errorf(t, "docs/flows.md § Delivery lifecycle shows %v, the adapter stores %v", states, want)
	}
}

func TestFirstSendKeyIsDocumented(t *testing.T) {
	ops := doccheck.Read(t, "docs/operations.md")
	want, listed := "<tenant_id>.<event_id>"+natskv.FirstSendSuffix, false
	for _, row := range doccheck.Table(t, doccheck.Section(t, ops, "Data")) {
		listed = listed || doccheck.Text(row["Key"]) == want
	}
	if !listed {
		doccheck.Errorf(t, "docs/operations.md § Data does not list the key %s", want)
	}
	deletes := false
	for _, block := range doccheck.Blocks(doccheck.Section(t, ops, "Dead-letter recovery"), "sh") {
		for line := range strings.Lines(block) {
			if f := strings.Fields(line); len(f) > 0 && strings.Contains(line, "nats kv del") {
				deletes = deletes || strings.HasSuffix(f[len(f)-1], natskv.FirstSendSuffix)
			}
		}
	}
	if !deletes {
		doccheck.Errorf(
			t,
			"docs/operations.md § Dead-letter recovery has no nats kv del of a key ending in %s",
			natskv.FirstSendSuffix,
		)
	}
}
