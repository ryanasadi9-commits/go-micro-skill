package httpapi_test

import (
	"context"
	"errors"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/yourorg/common/doccheck"
	"github.com/yourorg/common/errs"
	"github.com/yourorg/common/httpserver"
	"github.com/yourorg/orders/internal/adapter/inbound/httpapi"
	"github.com/yourorg/orders/internal/port/inbound/commands"
	"github.com/yourorg/orders/pkg/auth"
	"github.com/yourorg/orders/pkg/jsonbody"
)

func openAPI(t *testing.T) map[string]any {
	t.Helper()
	var doc map[string]any
	doccheck.YAML(t, "api/openapi.yaml", &doc)
	return doc
}

func operations(t *testing.T, doc map[string]any) map[string]map[string]any {
	t.Helper()
	ops := map[string]map[string]any{}
	paths, _ := doccheck.Lookup(t, doc, "paths").(map[string]any)
	for path, item := range paths {
		methods, _ := item.(map[string]any)
		for method, op := range methods {
			if method == "parameters" {
				continue
			}
			ops[strings.ToUpper(method)+" "+path], _ = op.(map[string]any)
		}
	}
	return ops
}

// access is the access rule as the contract states it: "public" for
// `security: []`, otherwise the scheme and its scopes.
func access(op map[string]any) string {
	reqs, ok := op["security"].([]any)
	if !ok {
		return "not stated"
	}
	if len(reqs) == 0 {
		return "public"
	}
	var rules []string
	for _, req := range reqs {
		schemes, _ := req.(map[string]any)
		for scheme, scopes := range schemes {
			list, _ := scopes.([]any)
			for _, scope := range list {
				rules = append(rules, scheme+": "+scope.(string))
			}
		}
	}
	return strings.Join(rules, ", ")
}

// contractAccess is how the contract states a policy.
func contractAccess(p auth.Policy) string {
	if p.Public {
		return "public"
	}
	return "bearerAuth: " + p.Action
}

func routes() []httpapi.Route {
	return httpapi.Routes(&httpserver.Health{}, nil, 0)
}

func TestRoutesMatchTheOpenAPIContract(t *testing.T) {
	ops := operations(t, openAPI(t))
	for _, rt := range routes() {
		op, ok := ops[rt.Pattern]
		if !ok {
			doccheck.Errorf(t, "route %s is not in api/openapi.yaml", rt.Pattern)
			continue
		}
		delete(ops, rt.Pattern)
		if got, want := access(op), contractAccess(rt.Policy); got != want {
			doccheck.Errorf(t, "%s: api/openapi.yaml says %q, the route's policy is %q", rt.Pattern, got, want)
		}
	}
	for pattern := range ops {
		doccheck.Errorf(t, "api/openapi.yaml documents %s, which the server does not route", pattern)
	}
}

func TestRoutesInvokeTheirUseCases(t *testing.T) {
	doc := openAPI(t)
	ops := operations(t, doc)
	port := reflect.TypeFor[commands.OrderCommands]()
	wildcard := regexp.MustCompile(`\{[^}]+\}`)
	useCaseByRoute := map[string]string{}
	for _, rt := range routes() {
		fake := &fakeOrders{}
		method, path, _ := strings.Cut(rt.Pattern, " ")
		rec := send(
			t,
			newTestServer(fake),
			apiCall{method: method, path: wildcard.ReplaceAllString(path, "o1"), token: "alice", body: validBody},
		)
		useCase := doccheck.UseCaseOf(port, fake.last)
		switch {
		case rt.Policy.Public && fake.last != nil:
			t.Errorf("public route %s invoked a use case", rt.Pattern)
		case rt.Policy.Public:
		case useCase == "":
			t.Errorf(
				"route %s invoked no use case of commands.OrderCommands (does fakeOrders implement it?): it answered %d",
				rt.Pattern,
				rec.Code,
			)
		default:
			useCaseByRoute[rt.Pattern] = useCase
			_, keyed := reflect.TypeOf(fake.last).FieldByName("IdempotencyKey")
			if op, ok := ops[rt.Pattern]; ok && requiresHeader(t, doc, op, "Idempotency-Key") != keyed {
				doccheck.Errorf(t, "%s: api/openapi.yaml requires Idempotency-Key: %v; %s takes a key: %v",
					rt.Pattern, !keyed, useCase, keyed)
			}
		}
	}
	rows := doccheck.Table(
		t,
		doccheck.Section(t, doccheck.Read(t, "docs/domain.md"), "Use cases from entry point to outcome"),
	)
	doccheck.CompareBindings(t, "HTTP", useCaseByRoute, doccheck.Bindings(t, rows, "HTTP"))
}

func requiresHeader(t *testing.T, doc map[string]any, op map[string]any, name string) bool {
	t.Helper()
	params, _ := op["parameters"].([]any)
	for _, p := range params {
		param, _ := p.(map[string]any)
		if ref, ok := param["$ref"].(string); ok {
			param, _ = doccheck.Lookup(t, doc, strings.Split(strings.TrimPrefix(ref, "#/"), "/")...).(map[string]any)
		}
		if param["in"] == "header" && param["name"] == name && param["required"] == true {
			return true
		}
	}
	return false
}

func TestJSONTypesMatchTheSchemas(t *testing.T) {
	doc := openAPI(t)
	for _, c := range []struct {
		schema string
		value  any
		subset bool // the schema may leave out fields of the type
	}{
		{"PlaceOrderRequest", httpapi.PlaceOrderRequest{}, false},
		{"OrderItem", httpapi.OrderItem{}, false},
		{"Order", httpapi.Order{}, false},
		{"OrderOutcome", httpapi.Order{}, true}, // Place and Cancel answer without the items
		{"ErrorResponse", httpserver.ErrorBody{}, false},
		{"ErrorDetail", httpserver.ErrorDetail{}, false},
	} {
		props, _ := doccheck.Lookup(t, doc, "components", "schemas", c.schema, "properties").(map[string]any)
		fields := jsonFields(reflect.TypeOf(c.value))
		for name := range props {
			if !slices.Contains(fields, name) {
				doccheck.Errorf(t, "schema %s has property %s, which %T does not have", c.schema, name, c.value)
			}
		}
		for _, name := range fields {
			if _, ok := props[name]; !ok && !c.subset {
				doccheck.Errorf(t, "%T has field %s, which schema %s does not have", c.value, name, c.schema)
			}
		}
	}
	// jsonbody.Decode rejects unknown fields, so the contract closes what it reads.
	for _, path := range [][]string{
		{"components", "schemas", "PlaceOrderRequest", "additionalProperties"},
		{"components", "schemas", "PlaceOrderRequest", "properties", "items", "items", "unevaluatedProperties"},
	} {
		if doccheck.Lookup(t, doc, path...) != false {
			doccheck.Errorf(
				t,
				"api/openapi.yaml: %s must be false, because the server rejects unknown fields",
				strings.Join(path, "."),
			)
		}
	}
}

func jsonFields(t reflect.Type) []string {
	var names []string
	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		names = append(names, name)
	}
	return names
}

func TestPermissionsTableMatchesTheRoutes(t *testing.T) {
	rows := doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "docs/api.md"), "Permissions"))
	permissionByRoute := map[string]string{}
	for _, row := range rows {
		if route := doccheck.Text(row["HTTP"]); route != "" {
			permissionByRoute[route] = doccheck.Text(row["Permission"])
		}
	}
	for _, rt := range routes() {
		want := rt.Policy.String()
		got, ok := permissionByRoute[rt.Pattern]
		switch {
		case !ok:
			doccheck.Errorf(t, "docs/api.md § Permissions does not list %s", rt.Pattern)
		case got != want:
			doccheck.Errorf(t, "docs/api.md § Permissions: %s needs %q, not %q", rt.Pattern, want, got)
		}
		delete(permissionByRoute, rt.Pattern)
	}
	for route := range permissionByRoute {
		doccheck.Errorf(t, "docs/api.md § Permissions lists %s, which the server does not route", route)
	}
}

// local holds the transport's own errors, which Respond may treat specially: a
// copy with the same kind and reason would not match them.
var local = map[string]error{
	httpserver.ErrBodyTooLarge.Reason(): httpserver.ErrBodyTooLarge,
	jsonbody.ErrBadJSON.Reason():        jsonbody.ErrBadJSON,
}

func TestReasonsTableMatchesTheStatusCodes(t *testing.T) {
	rows := doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "docs/api.md"), "Errors"))
	reasons := map[string]doccheck.Reason{}
	for _, r := range doccheck.Reasons(t) {
		reasons[r.Name] = r
		if (r.Dir == "pkg/jsonbody" || r.Dir == "../common/httpserver") && local[r.Name] == nil {
			t.Fatalf("add %s to local, so this test checks its status code", r.Name)
		}
	}
	for _, row := range rows {
		name, cell := doccheck.Text(row["Reason"]), row["HTTP"]
		r, ok := reasons[name]
		if !ok {
			continue // TestReasonsAreDocumented, in internal/application, reports it
		}
		if r.Dir == "pkg/grpcserver" {
			if cell != "" {
				doccheck.Errorf(t, "docs/api.md § Errors: %s exists only over gRPC, yet shows HTTP %s", name, cell)
			}
			continue
		}
		err := local[name]
		if err == nil {
			err = errs.New(r.Kind, r.Name, "the message")
		}
		if code, _ := auth.Respond(err); cell != strconv.Itoa(code) {
			doccheck.Errorf(t, "docs/api.md § Errors: %s is HTTP %d, not %q", name, code, cell)
		}
	}
}

func TestFailuresWithoutAReasonMatchTheCode(t *testing.T) {
	rows := doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "docs/api.md"), "Failures without a reason"))
	messageByStatus := map[string]string{}
	for _, err := range []error{
		auth.ErrUnauthenticated, auth.ErrPermissionDenied, auth.ErrUnavailable,
		context.DeadlineExceeded, errors.New("anything unexpected"),
	} {
		code, body := auth.Respond(err)
		messageByStatus[strconv.Itoa(code)] = body.Error.Message
	}
	for _, row := range rows {
		code := row["HTTP"]
		if msg := doccheck.Text(row["Message"]); messageByStatus[code] != msg {
			doccheck.Errorf(
				t,
				"docs/api.md § Failures without a reason: HTTP %s says %q, not %q",
				code,
				messageByStatus[code],
				msg,
			)
		}
		delete(messageByStatus, code)
	}
	for code, msg := range messageByStatus {
		doccheck.Errorf(t, "docs/api.md § Failures without a reason does not list HTTP %s %q", code, msg)
	}
}
