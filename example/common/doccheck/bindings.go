package doccheck

import (
	"maps"
	"reflect"
	"slices"
	"testing"
)

// Bindings reads one column of a use-case table, such as docs/domain.md §
// "Use cases from entry point to outcome". The table has a row per use case
// and a column per kind of entry point (HTTP, gRPC, an event subject), whose
// cells name the bound operations as code spans. A cell may name several
// operations, such as a route and the legacy route it replaced, and a cell
// without code spans names none: a use case need not have every kind of
// entry point. Bindings returns the use case of each operation the column
// names, and reports an operation bound to two use cases.
func Bindings(t testing.TB, rows []map[string]string, column string) map[string]string {
	t.Helper()
	bound := map[string]string{}
	for _, row := range rows {
		useCase := Text(row["Use case"])
		for _, op := range CodeSpans(row[column]) {
			if other, ok := bound[op]; ok && other != useCase {
				Errorf(t, "the use-case table binds %s %s to both %s and %s", column, op, other, useCase)
			}
			bound[op] = useCase
		}
	}
	return bound
}

// CompareBindings checks what an entry point registers against the use-case
// table. observed holds each registered operation with the use case that
// calling it invoked; documented is what Bindings read. Every registered
// operation must be bound to the use case it invokes, and every bound one
// must be registered. Names are free: an operation called VoidOrder may
// invoke CancelOrder, as long as the table says so.
func CompareBindings(t testing.TB, column string, observed, documented map[string]string) {
	t.Helper()
	for _, op := range slices.Sorted(maps.Keys(observed)) {
		got := observed[op]
		switch want, ok := documented[op]; {
		case !ok:
			Errorf(t, "%s %s invokes %s, but the use-case table does not bind it", column, op, got)
		case got != want:
			Errorf(t, "%s %s invokes %s, but the use-case table binds it to %s", column, op, got, want)
		}
	}
	for _, op := range slices.Sorted(maps.Keys(documented)) {
		if _, ok := observed[op]; !ok {
			Errorf(t, "the use-case table binds %s %s to %s, but nothing registers it", column, op, documented[op])
		}
	}
}

// UseCaseOf returns the method of port whose command parameter has the type
// of cmd, such as "CancelOrder" for a CancelOrderCommand, or "" if none
// does. A probe calls an operation with a fake that records the command it
// receives, and UseCaseOf names the use case that ran.
func UseCaseOf(port reflect.Type, cmd any) string {
	for m := range port.Methods() {
		if m.Type.NumIn() > 1 && m.Type.In(1) == reflect.TypeOf(cmd) {
			return m.Name
		}
	}
	return ""
}
