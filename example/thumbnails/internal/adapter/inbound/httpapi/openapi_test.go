package httpapi

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/yourorg/common/doccheck"
	"github.com/yourorg/common/errs"
	"github.com/yourorg/thumbnails/configs"
	"github.com/yourorg/thumbnails/internal/port/inbound/commands"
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

func TestRoutesMatchTheOpenAPIContract(t *testing.T) {
	ops := operations(t, openAPI(t))
	s := &Server{}
	for _, rt := range s.routes(thumbnailHandler{}) {
		op, ok := ops[rt.pattern]
		if !ok {
			doccheck.Errorf(t, "route %s is not in api/openapi.yaml", rt.pattern)
			continue
		}
		delete(ops, rt.pattern)
		if reqs, ok := op["security"].([]any); !ok || len(reqs) != 0 {
			doccheck.Errorf(t, "%s: api/openapi.yaml must state `security: []`, because every route is public", rt.pattern)
		}
	}
	for pattern := range ops {
		doccheck.Errorf(t, "api/openapi.yaml documents %s, which the server does not route", pattern)
	}
}

func TestRoutesInvokeTheirUseCases(t *testing.T) {
	port := reflect.TypeFor[commands.ThumbnailCommands]()
	useCaseByRoute := map[string]string{}
	for _, rt := range (&Server{}).routes(thumbnailHandler{}) {
		f := &fakeThumbnails{}
		method, path, _ := strings.Cut(rt.pattern, " ")
		rec := send(t, NewServer(testConfig, configs.Shutdown{}, f).srv.Handler, method, path+"?width=120&height=80", strings.NewReader("IMAGE"))
		switch useCase := doccheck.UseCaseOf(port, f.lastCommand); {
		case useCase != "":
			useCaseByRoute[rt.pattern] = useCase
		case rt.pattern != "GET /livez" && rt.pattern != "GET /readyz":
			t.Errorf("route %s invoked no use case of commands.ThumbnailCommands (does fakeThumbnails implement it?): it answered %d",
				rt.pattern, rec.Code)
		}
	}
	rows := doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "README.md"), "Use cases from entry point to outcome"))
	doccheck.CompareBindings(t, "HTTP", useCaseByRoute, doccheck.Bindings(t, rows, "HTTP"))
}

func TestJSONTypesMatchTheSchemas(t *testing.T) {
	doc := openAPI(t)
	for _, c := range []struct {
		schema string
		value  any
	}{
		{"ErrorResponse", errorBody{}},
		{"ErrorDetail", errorDetail{}},
	} {
		props, _ := doccheck.Lookup(t, doc, "components", "schemas", c.schema, "properties").(map[string]any)
		fields := jsonFields(reflect.TypeOf(c.value))
		for name := range props {
			if !slices.Contains(fields, name) {
				doccheck.Errorf(t, "schema %s has property %s, which %T does not have", c.schema, name, c.value)
			}
		}
		for _, name := range fields {
			if _, ok := props[name]; !ok {
				doccheck.Errorf(t, "%T has field %s, which schema %s does not have", c.value, name, c.schema)
			}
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

// local holds this package's own errors, which toResponse may treat
// specially: a copy with the same kind and reason would not match them.
var local = map[string]error{
	errBodyTooLarge.Reason():   errBodyTooLarge,
	errIncompleteBody.Reason(): errIncompleteBody,
}

func TestReasonsTableMatchesTheStatusCodes(t *testing.T) {
	rows := doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "README.md"), "Errors"))
	reasons := map[string]doccheck.Reason{}
	for _, r := range doccheck.Reasons(t) {
		reasons[r.Name] = r
		if r.Dir == "internal/adapter/inbound/httpapi" && local[r.Name] == nil {
			t.Fatalf("add %s to local, so this test checks its status code", r.Name)
		}
	}
	for _, row := range rows {
		name, cell := doccheck.Text(row["Reason"]), row["HTTP"]
		r, ok := reasons[name]
		if !ok {
			continue // TestReasonsAreDocumented reports it
		}
		err := local[name]
		if err == nil {
			err = errs.New(r.Kind, r.Name, "the message")
		}
		if code, _ := toResponse(err); cell != strconv.Itoa(code) {
			doccheck.Errorf(t, "README.md § Errors: %s is HTTP %d, not %q", name, code, cell)
		}
	}
}

func TestFailuresWithoutAReasonMatchTheCode(t *testing.T) {
	rows := doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "README.md"), "Failures without a reason"))
	messageByStatus := map[string]string{}
	for _, err := range []error{context.DeadlineExceeded, errors.New("anything unexpected"), errPanic} {
		code, body := toResponse(err)
		messageByStatus[strconv.Itoa(code)] = body.Error.Message
	}
	for _, row := range rows {
		code := row["HTTP"]
		if msg := doccheck.Text(row["Message"]); messageByStatus[code] != msg {
			doccheck.Errorf(t, "README.md § Failures without a reason: HTTP %s says %q, not %q", code, messageByStatus[code], msg)
		}
		delete(messageByStatus, code)
	}
	for code, msg := range messageByStatus {
		doccheck.Errorf(t, "README.md § Failures without a reason does not list HTTP %s %q", code, msg)
	}
}
