// Package drift_test keeps the use cases, the transports and docs/domain.md
// in step.
package drift_test

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"example.com/orders/internal/commands"
	"example.com/orders/internal/httpapi"
	"example.com/orders/internal/rpcapi"
)

// TestOperationsAreTheUseCases requires every use case to have an HTTP
// operation and an RPC of its own name, and the table to list both.
func TestOperationsAreTheUseCases(t *testing.T) {
	table := useCaseTable(t)
	byOperation := map[string]string{} // operation → pattern
	for pattern, op := range httpapi.Operations() {
		byOperation[op] = pattern
	}
	useCases := map[string]bool{}
	for m := range reflect.TypeFor[commands.OrderCommands]().Methods() {
		useCases[m.Name] = true
		pattern, ok := byOperation[lowerFirst(m.Name)]
		if !ok {
			t.Errorf("use case %s has no HTTP operation %q", m.Name, lowerFirst(m.Name))
		}
		if _, ok := rpcapi.Methods[m.Name]; !ok {
			t.Errorf("use case %s has no RPC %s", m.Name, m.Name)
		}
		row, ok := table[m.Name]
		if !ok {
			t.Errorf("docs/domain.md § Use cases has no row for %s", m.Name)
			continue
		}
		if row[0] != pattern || row[1] != m.Name {
			t.Errorf("docs/domain.md § Use cases: %s is %q and %q, not %q", m.Name, pattern, m.Name, row)
		}
	}
	for op := range byOperation {
		if !useCases[upperFirst(op)] {
			t.Errorf("HTTP operation %s is not a use case", op)
		}
	}
	for name := range rpcapi.Methods {
		if !useCases[name] {
			t.Errorf("RPC %s is not a use case", name)
		}
	}
}

// useCaseTable returns the HTTP and RPC cells of each row, by use case.
func useCaseTable(t *testing.T) map[string][2]string {
	t.Helper()
	doc, err := os.ReadFile("../../docs/domain.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(string(doc), "\n## Use cases\n")
	rows := map[string][2]string{}
	for line := range strings.Lines(section) {
		cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
		if len(cells) != 3 || !strings.Contains(cells[0], "`") {
			continue
		}
		for i := range cells {
			cells[i] = strings.Trim(strings.TrimSpace(cells[i]), "`")
		}
		rows[cells[0]] = [2]string{cells[1], cells[2]}
	}
	return rows
}

func lowerFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToLower(r)) + s[n:]
}

func upperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}
