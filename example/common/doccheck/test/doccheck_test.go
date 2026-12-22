package doccheck_test

import (
	"context"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yourorg/common/doccheck"

	"github.com/yourorg/common/errs"
)

const doc = "# Title\n\n" +
	"## Limits\n\n" +
	"| Limit | Value |\n|---|---|\n| Items | `100` |\n| Pipe | `a\\|b` or `c|d` |\n\n" +
	"```text\n## not a heading\n```\n\n" +
	"### Detail\n\nstill in Limits\n\n" +
	"## Examples\n\n" +
	"```http\nPOST /v1/orders HTTP/1.1\nIdempotency-Key: k1\n\n{\"items\": []}\n```\n\n" +
	"```http\nHTTP/1.1 400 Bad Request\nContent-Type: application/json\n\n{\"error\": {}}\n```\n"

func TestSectionEndsAtTheNextHeadingOfItsLevel(t *testing.T) {
	s := doccheck.Section(t, doc, "Limits")
	if !strings.Contains(s, "still in Limits") || strings.Contains(s, "POST") {
		t.Fatalf("section: %q", s)
	}
	if got := doccheck.Headings(doc, 2); !slices.Equal(got, []string{"Limits", "Examples"}) {
		t.Fatalf("headings: %q", got)
	}
}

func TestTableKeepsPipesInCodeSpans(t *testing.T) {
	rows := doccheck.Table(t, doccheck.Section(t, doc, "Limits"))
	if len(rows) != 2 || rows[0]["Value"] != "`100`" || rows[1]["Value"] != "`a|b` or `c|d`" {
		t.Fatalf("rows: %q", rows)
	}
	if got := doccheck.CodeSpans(rows[1]["Value"]); !slices.Equal(got, []string{"a|b", "c|d"}) {
		t.Fatalf("code spans: %q", got)
	}
}

func TestExchangesPairRequestsWithResponses(t *testing.T) {
	ex := doccheck.Exchanges(t, doc)
	if len(ex) != 1 {
		t.Fatalf("%d exchanges", len(ex))
	}
	e := ex[0]
	if e.Method != "POST" || e.Target != "/v1/orders" || e.Header.Get("Idempotency-Key") != "k1" ||
		e.Body != `{"items": []}` {
		t.Fatalf("request: %+v", e)
	}
	if e.Status != 400 || e.WantHeader.Get("Content-Type") != "application/json" || e.WantBody != `{"error": {}}` {
		t.Fatalf("response: %+v", e)
	}
}

func TestReasonsFindsDeclaredAndSharedReasons(t *testing.T) {
	t.Chdir("testdata/svc/internal")
	got := doccheck.Reasons(t)
	want := []doccheck.Reason{
		{Name: "BROKEN", Kind: errs.Internal, Dir: "internal/domain"},
		{Name: "INVALID_ITEMS", Kind: errs.Invalid, Dir: "internal/domain"},
		{Name: "TOO_LARGE", Kind: errs.Invalid, Dir: "../shared/web"},
		{Name: "UNAVAILABLE", Kind: errs.Unavailable, Dir: "internal/store"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("reasons:\n got %+v\nwant %+v", got, want)
	}
}

func TestConstsKeepsTheTypeOfARun(t *testing.T) {
	t.Chdir("testdata/svc")
	got := doccheck.Consts(t, "internal/domain")
	want := []doccheck.Const{
		{
			Name: "MaxItems",
		},
		{Name: "Open", Type: "Status"},
		{Name: "Closed", Type: "Status"},
		{Name: "first"},
		{Name: "second"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("consts:\n got %+v\nwant %+v", got, want)
	}
}

type recorder struct {
	testing.TB
	failures []string
}

func (r *recorder) Helper() {}

func (r *recorder) Errorf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}

func TestReplayComparesStatusHeadersAndJSON(t *testing.T) {
	e := doccheck.Exchanges(t, doc)[0]
	answer := func(code int, contentType, body string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Idempotency-Key") != "k1" {
				t.Errorf("the request lost its headers: %v", r.Header)
			}
			w.Header().Set("Content-Type", contentType)
			w.WriteHeader(code)
			_, _ = io.WriteString(w, body)
		})
	}

	ok := &recorder{TB: t}
	doccheck.Replay(ok, answer(400, "application/json", "{ \"error\" : { } }\n"), e)
	if len(ok.failures) != 0 {
		t.Fatalf("a matching response failed: %q", ok.failures)
	}

	bad := &recorder{TB: t}
	doccheck.Replay(bad, answer(200, "text/plain", `{"error": {"reason": "X"}}`), e)
	if len(bad.failures) != 3 {
		t.Fatalf("want a failure each for the status, the header and the body, got %q", bad.failures)
	}
}

func TestTestNamesReportsATestThatIsGone(t *testing.T) {
	t.Chdir("testdata/svc")
	r := &recorder{TB: t}
	doccheck.TestNames(r)
	if len(r.failures) != 1 || !strings.Contains(r.failures[0], "TestThatWasDeleted") {
		t.Fatalf("failures: %q", r.failures)
	}
}

func TestPlaceholderMarksBinaryBodies(t *testing.T) {
	if got, ok := doccheck.Placeholder("<PNG 640x480>"); !ok || got != "PNG 640x480" {
		t.Fatalf("placeholder: %q %v", got, ok)
	}
	if _, ok := doccheck.Placeholder(`{"a": "<b>"}`); ok {
		t.Fatal("a JSON body is not a placeholder")
	}
}

// useCaseTable binds use cases in every valid shape: on both transports, on
// one only, through an event alone, and under a legacy name.
const useCaseTable = "| Use case | HTTP | gRPC | Event |\n|---|---|---|---|\n" +
	"| `PlaceOrder` | `POST /v1/orders` | `PlaceOrder` | |\n" +
	"| `CancelOrder` | `POST /v1/orders/{id}/cancel`, legacy `POST /v1/orders/{id}/void` " +
	"| `CancelOrder`, legacy `VoidOrder` | |\n" +
	"| `MarkOrderPaid` | none | `MarkOrderPaid` | |\n" +
	"| `ExportOrders` | `GET /v1/exports` | | |\n" +
	"| `ExpireOrder` | | | `orders.expiry_due` |\n"

func TestBindingsAcceptEveryShapeOfEntryPoint(t *testing.T) {
	rows := doccheck.Table(t, useCaseTable)
	for _, tc := range []struct {
		column   string
		observed map[string]string
	}{
		{"HTTP", map[string]string{
			"POST /v1/orders": "PlaceOrder", "POST /v1/orders/{id}/cancel": "CancelOrder",
			"POST /v1/orders/{id}/void": "CancelOrder", "GET /v1/exports": "ExportOrders",
		}},
		{"gRPC", map[string]string{
			"PlaceOrder": "PlaceOrder", "CancelOrder": "CancelOrder", "VoidOrder": "CancelOrder",
			"MarkOrderPaid": "MarkOrderPaid",
		}},
		{"Event", map[string]string{"orders.expiry_due": "ExpireOrder"}},
	} {
		r := &recorder{TB: t}
		doccheck.CompareBindings(r, tc.column, tc.observed, doccheck.Bindings(r, rows, tc.column))
		if len(r.failures) > 0 {
			t.Errorf("%s: a valid binding failed: %v", tc.column, r.failures)
		}
	}
}

func TestBindingsRejectWhatTheCodeDoesNotDo(t *testing.T) {
	grpc := map[string]string{
		"PlaceOrder":    "PlaceOrder",
		"CancelOrder":   "CancelOrder",
		"VoidOrder":     "CancelOrder",
		"MarkOrderPaid": "MarkOrderPaid",
	}
	for _, tc := range []struct {
		name  string
		table string
		edit  func(observed map[string]string)
		want  string
	}{
		{"the legacy name invokes another use case", useCaseTable,
			func(o map[string]string) { o["VoidOrder"] = "GetOrder" }, "VoidOrder invokes GetOrder"},
		{"a registered operation is not bound", useCaseTable,
			func(o map[string]string) { o["RefundOrder"] = "CancelOrder" }, "does not bind it"},
		{"a bound operation is not registered", useCaseTable,
			func(o map[string]string) { delete(o, "MarkOrderPaid") }, "nothing registers it"},
		{"an operation bound twice", useCaseTable + "| `GetOrder` | | `VoidOrder` | |\n",
			func(map[string]string) {}, "to both CancelOrder and GetOrder"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			observed := maps.Clone(grpc)
			tc.edit(observed)
			r := &recorder{TB: t}
			doccheck.CompareBindings(r, "gRPC", observed, doccheck.Bindings(r, doccheck.Table(t, tc.table), "gRPC"))
			if !slices.ContainsFunc(r.failures, func(f string) bool { return strings.Contains(f, tc.want) }) {
				t.Fatalf("want a failure with %q, got %v", tc.want, r.failures)
			}
		})
	}
}

type (
	placeCommand  struct{ Key string }
	cancelCommand struct{ OrderID string }
	examplePort   interface {
		Place(ctx context.Context, cmd placeCommand) error
		Cancel(ctx context.Context, cmd cancelCommand) error
	}
)

func TestUseCaseOfNamesTheMethodByItsCommand(t *testing.T) {
	port := reflect.TypeFor[examplePort]()
	if got := doccheck.UseCaseOf(port, cancelCommand{}); got != "Cancel" {
		t.Errorf("got %q, want Cancel", got)
	}
	if got := doccheck.UseCaseOf(port, "not a command"); got != "" {
		t.Errorf("got %q for a value no method takes", got)
	}
}

const flowSection = "```mermaid\nsequenceDiagram\n" +
	"    C->>A: POST /v1/orders/N7QK4XW2/cancel\n" +
	"    A->>S: CancelOrder(tenant, order ID)\n" +
	"    S-->>A: ORDER_NOT_FOUND, or the order after WAIT_LIMIT\n```\n"

func TestFlowChecksTheNamesItsDiagramsShow(t *testing.T) {
	routes := map[string]string{"POST /v1/orders/{id}/cancel": "CancelOrder", "GET /v1/orders/{id}": "GetOrder"}
	known := map[string]bool{"ORDER_NOT_FOUND": true, "WAIT_LIMIT": true}
	edit := func(old, with string) string { return strings.Replace(flowSection, old, with, 1) }
	for _, tc := range []struct {
		name, section, useCase, want string
	}{
		{"its own flow", flowSection, "CancelOrder", ""},
		{"another use case's flow", flowSection, "GetOrder", "no diagram names GetOrder"},
		{"a route bound elsewhere", edit("POST /v1/orders/N7QK4XW2/cancel", "GET /v1/orders/N7QK4XW2"),
			"CancelOrder", "belongs to GetOrder"},
		{"a route nothing binds", edit("/cancel", "/void"), "CancelOrder", "not a route that CancelOrder is served by"},
		{"an unknown reason", edit("ORDER_NOT_FOUND", "ORDER_MISSING"), "CancelOrder", "ORDER_MISSING"},
		{"the common path, in words", "A customer reads one of their orders.\n", "GetOrder", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &recorder{TB: t}
			page := doccheck.FlowPage{
				Name:           "flows",
				Text:           "## " + tc.useCase + "\n\n" + tc.section,
				UseCaseByRoute: routes,
				KnownNames:     known,
			}
			doccheck.Flow(r, page, tc.useCase)
			switch {
			case tc.want == "" && len(r.failures) > 0:
				t.Fatalf("a valid flow failed: %v", r.failures)
			case tc.want != "" && !slices.ContainsFunc(r.failures, func(f string) bool { return strings.Contains(f, tc.want) }):
				t.Fatalf("want a failure with %q, got %v", tc.want, r.failures)
			}
		})
	}
}

func TestLintCoversServiceReportsAServiceTheConfigForgot(t *testing.T) {
	dir := t.TempDir()
	config := "linters:\n  settings:\n    depguard:\n      rules:\n        cmd:\n" +
		"          allow:\n            - example.com/listed/internal/application\n"
	files := map[string]string{
		".golangci.yml":   config,
		"missing/go.mod":  "module example.com/missing\n",
		"missing/main.go": "package main\n",
	}
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(filepath.Join(dir, "missing"))
	rec := &recorder{TB: t}
	doccheck.LintCoversService(rec)
	const want = "depguard rule cmd does not name example.com/missing/internal/application"
	if got := strings.Join(rec.failures, "\n"); !strings.Contains(got, want) ||
		strings.Contains(got, "example.com/listed") {
		t.Errorf("got %q", got)
	}
}
