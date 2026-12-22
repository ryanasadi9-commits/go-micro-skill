package application_test

import (
	"context"
	"encoding/json"
	"net"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	spb "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/yourorg/common/config"
	"github.com/yourorg/common/doccheck"
	"github.com/yourorg/common/errs"
	ordersv1 "github.com/yourorg/contracts/gen/orders/v1"
	"github.com/yourorg/orders/configs"
	"github.com/yourorg/orders/internal/adapter/inbound/grpcapi"
	"github.com/yourorg/orders/internal/adapter/inbound/httpapi"
	"github.com/yourorg/orders/internal/domain"
	"github.com/yourorg/orders/internal/port/inbound/commands"
	"github.com/yourorg/orders/internal/port/outbound/repository/repositorytest"
	"github.com/yourorg/orders/internal/service"
	"github.com/yourorg/orders/pkg/auth"
	"github.com/yourorg/orders/pkg/grpcserver"
)

var docTokens = map[string]struct {
	id          auth.Identity
	permissions []string
}{
	"alice-token": {
		auth.Identity{TenantID: "acme", Subject: "alice"},
		[]string{"orders.place", "orders.cancel", "orders.read"},
	},
	"bob-token": {auth.Identity{TenantID: "acme", Subject: "bob"}, []string{"orders.read"}},
}

type docVerifier struct{}

func (docVerifier) Verify(_ context.Context, credential, action string) (auth.Identity, error) {
	tok, ok := docTokens[credential]
	switch {
	case !ok:
		return auth.Identity{}, auth.ErrUnauthenticated
	case !slices.Contains(tok.permissions, action):
		return auth.Identity{}, auth.ErrPermissionDenied
	}
	return tok.id, nil
}

// docIDs are the order IDs that the examples show, in the order the
// service generates them. A rejected Place draws an ID too.
var docIDs = []string{"N7QK4XW2RZ5TBJ3MVE6HCYDAPL", "J5RB2W6TQXKM3HVZ4NCE7YDAGP", "X3MV7QA2KZ6RT4JWBN5HCEYDPL"}

func newDocService(t *testing.T) *service.OrderService {
	var mu sync.Mutex
	next := 0
	return service.NewOrderService(repositorytest.NewMemory(), func() string {
		mu.Lock()
		defer mu.Unlock()
		if next == len(docIDs) {
			t.Error("the examples place more orders than docIDs holds")
			return "EXHAUSTED"
		}
		next++
		return docIDs[next-1]
	})
}

func docConfig(t *testing.T) configs.Config {
	t.Helper()
	for name, value := range map[string]string{
		"AUTH_ISSUER": "https://issuer.example.com/", "AUTH_AUDIENCE": "orders",
		"AUTH_JWKS_URL": "https://issuer.example.com/jwks.json", "DB_URL": "postgres://localhost/orders",
	} {
		t.Setenv(name, value)
	}
	cfg, err := configs.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Shutdown = config.Shutdown{Timeout: time.Second}
	return cfg
}

func TestDocumentedHTTPExamples(t *testing.T) {
	for _, page := range []string{"README.md", "docs/api.md"} {
		t.Run(page, func(t *testing.T) {
			cfg := docConfig(t)
			srv := httpapi.NewServer(cfg.HTTP, cfg.Shutdown, docVerifier{}, newDocService(t))
			exchanges := doccheck.Exchanges(t, doccheck.Read(t, page))
			if len(exchanges) == 0 {
				t.Fatalf("%s shows no HTTP examples", page)
			}
			for _, e := range exchanges {
				doccheck.Replay(t, srv, e)
			}
		})
	}
}

func TestDocumentedRPCExamples(t *testing.T) {
	cfg := docConfig(t)
	conn := serveGRPC(t, grpcapi.NewServer(cfg.GRPC, cfg.Shutdown, docVerifier{}, newDocService(t)))
	calls := grpcurlCalls(t, doccheck.Section(t, doccheck.Read(t, "docs/api.md"), "RPC guide (gRPC)"))
	if len(calls) == 0 {
		t.Fatal("docs/api.md § RPC guide shows no examples")
	}
	for _, c := range calls {
		c.check(t, conn)
	}
}

func serveGRPC(t *testing.T, srv *grpcserver.Server) *grpc.ClientConn {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ctx, lis) }()
	conn, err := grpc.NewClient("passthrough:///docs",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = conn.Close()
		cancel()
		if err := <-served; err != nil {
			t.Error(err)
		}
	})
	return conn
}

// rpcCall is a documented grpcurl command and the JSON shown after it: the
// response message, or the google.rpc.Status of a failed call.
type rpcCall struct {
	method   string // such as /orders.v1.OrderService/PlaceOrder
	header   metadata.MD
	request  string
	response string
}

var grpcurlFlag = regexp.MustCompile(`(-H|-d) '([^']*)'`)

func grpcurlCalls(t *testing.T, doc string) []rpcCall {
	t.Helper()
	var calls []rpcCall
	fences := doccheck.Fences(doc)
	for i, f := range fences {
		if f.Lang != "sh" || !strings.HasPrefix(f.Body, "grpcurl ") {
			continue
		}
		if i+1 == len(fences) || fences[i+1].Lang != "json" {
			t.Fatalf("a grpcurl example needs a json block after it:\n%s", f.Body)
		}
		cmd := strings.ReplaceAll(f.Body, "\\\n", " ")
		c := rpcCall{header: metadata.MD{}, response: fences[i+1].Body}
		for _, m := range grpcurlFlag.FindAllStringSubmatch(cmd, -1) {
			if m[1] == "-d" {
				c.request = m[2]
				continue
			}
			name, value, _ := strings.Cut(m[2], ":")
			c.header.Append(strings.TrimSpace(name), strings.TrimSpace(value))
		}
		args := strings.Fields(cmd)
		c.method = "/" + args[len(args)-1]
		calls = append(calls, c)
	}
	return calls
}

func (c rpcCall) check(t *testing.T, conn *grpc.ClientConn) {
	t.Helper()
	svcName, methodName, _ := strings.Cut(strings.TrimPrefix(c.method, "/"), "/")
	svc := ordersv1.File_orders_v1_orders_proto.Services().
		ByName(protoreflect.Name(strings.TrimPrefix(svcName, "orders.v1.")))
	if svc == nil || svc.Methods().ByName(protoreflect.Name(methodName)) == nil {
		doccheck.Errorf(t, "%s: no such RPC", c.method)
		return
	}
	m := svc.Methods().ByName(protoreflect.Name(methodName))
	req := dynamicpb.NewMessage(m.Input())
	if err := protojson.Unmarshal([]byte(c.request), req); err != nil {
		doccheck.Errorf(t, "%s: the documented request does not parse: %v", c.method, err)
		return
	}
	res := dynamicpb.NewMessage(m.Output())
	callErr := conn.Invoke(metadata.NewOutgoingContext(t.Context(), c.header), c.method, req, res)

	var shape map[string]any
	if err := json.Unmarshal([]byte(c.response), &shape); err != nil {
		t.Fatalf("%s: the documented response is not JSON: %v", c.method, err)
	}
	if _, failed := shape["code"]; failed {
		want := &spb.Status{}
		if err := protojson.Unmarshal([]byte(c.response), want); err != nil {
			t.Fatalf("%s: the documented status does not parse: %v", c.method, err)
		}
		if got := status.Convert(callErr).Proto(); !proto.Equal(got, want) {
			doccheck.Errorf(t, "%s: the service answered %v, the documentation shows %v", c.method, got, want)
		}
		return
	}
	want := dynamicpb.NewMessage(m.Output())
	if err := protojson.Unmarshal([]byte(c.response), want); err != nil {
		t.Fatalf("%s: the documented response does not parse: %v", c.method, err)
	}
	if callErr != nil || !proto.Equal(res, want) {
		doccheck.Errorf(
			t,
			"%s: the service answered %v (error %v), the documentation shows %v",
			c.method,
			res,
			callErr,
			want,
		)
	}
}

func TestReasonsAreDocumented(t *testing.T) {
	visible, internal := map[string]bool{}, map[string]bool{}
	for _, r := range doccheck.Reasons(t) {
		if r.Kind == errs.Internal {
			internal[r.Name] = true
		} else {
			visible[r.Name] = true
		}
	}
	compareReasons(t, "docs/api.md", "Errors", visible)
	compareReasons(t, "docs/operations.md", "Internal reasons", internal)
}

func compareReasons(t *testing.T, page, section string, want map[string]bool) {
	t.Helper()
	documented := map[string]bool{}
	for _, row := range doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, page), section)) {
		documented[doccheck.Text(row["Reason"])] = true
	}
	for name := range want {
		if !documented[name] {
			doccheck.Errorf(t, "the code returns %s, which %s § %s does not list", name, page, section)
		}
	}
	for name := range documented {
		if !want[name] {
			doccheck.Errorf(t, "%s § %s lists %s, which the code does not return here", page, section, name)
		}
	}
}

// limits are the domain's limits. Consts finds every Max constant, so a new
// one fails the test until it is added here, to docs/api.md § Limits and to
// api/openapi.yaml.
var limits = map[string]struct {
	value   int
	openAPI []string // where api/openapi.yaml states it
}{
	"MaxIdempotencyKeyBytes": {
		domain.MaxIdempotencyKeyBytes,
		[]string{"components", "parameters", "IdempotencyKey", "schema", "maxLength"},
	},
	"MaxOrderIDBytes": {
		domain.MaxOrderIDBytes,
		[]string{"components", "parameters", "OrderID", "schema", "maxLength"},
	},
	"MaxItemsPerOrder": {
		domain.MaxItemsPerOrder,
		[]string{"components", "schemas", "PlaceOrderRequest", "properties", "items", "maxItems"},
	},
	"MaxSKUBytes": {
		domain.MaxSKUBytes,
		[]string{"components", "schemas", "OrderItem", "properties", "sku", "maxLength"},
	},
	"MaxQuantity": {
		domain.MaxQuantity,
		[]string{"components", "schemas", "OrderItem", "properties", "quantity", "maximum"},
	},
}

var number = regexp.MustCompile(`\d[\d,]*`)

func TestLimitsAreDocumented(t *testing.T) {
	for _, c := range doccheck.Consts(t, "internal/domain") {
		if _, ok := limits[c.Name]; strings.HasPrefix(c.Name, "Max") && !ok {
			t.Errorf("add domain.%s to limits in this test, to docs/api.md § Limits and to api/openapi.yaml", c.Name)
		}
	}
	documentedValue := map[string]string{}
	for _, row := range doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "docs/api.md"), "Limits")) {
		if name := doccheck.Text(row["Constant"]); name != "" {
			documentedValue[name] = row["Value"]
		}
	}
	var openAPI map[string]any
	doccheck.YAML(t, "api/openapi.yaml", &openAPI)
	for name, limit := range limits {
		cell, ok := documentedValue[name]
		if !ok {
			doccheck.Errorf(t, "docs/api.md § Limits has no row for %s", name)
		}
		var shown []int
		for _, n := range number.FindAllString(cell, -1) {
			v, _ := strconv.Atoi(strings.ReplaceAll(n, ",", ""))
			shown = append(shown, v)
		}
		if ok && !slices.Contains(shown, limit.value) {
			doccheck.Errorf(t, "docs/api.md § Limits shows %q for %s, which is %d", cell, name, limit.value)
		}
		if got := doccheck.Lookup(t, openAPI, limit.openAPI...); got != any(limit.value) {
			doccheck.Errorf(
				t,
				"api/openapi.yaml %s is %v, domain.%s is %d",
				strings.Join(limit.openAPI, "."),
				got,
				name,
				limit.value,
			)
		}
	}
}

// statuses are the domain's order statuses, completed by a scan like limits.
var statuses = map[string]domain.OrderStatus{
	"OrderPlaced":    domain.OrderPlaced,
	"OrderPaid":      domain.OrderPaid,
	"OrderCancelled": domain.OrderCancelled,
}

func orderStatuses(t *testing.T) []domain.OrderStatus {
	t.Helper()
	for _, c := range doccheck.Consts(t, "internal/domain") {
		if _, ok := statuses[c.Name]; c.Type == "OrderStatus" && !ok {
			t.Fatalf("add domain.%s to statuses in this test", c.Name)
		}
	}
	var all []domain.OrderStatus
	for _, s := range statuses {
		all = append(all, s)
	}
	slices.Sort(all)
	return all
}

var transition = regexp.MustCompile(`^\s*(\[\*\]|\w+)\s*-->\s*(\[\*\]|\w+)`)

func TestLifecycleMatchesTheDomain(t *testing.T) {
	section := doccheck.Section(t, doccheck.Read(t, "docs/flows.md"), "Order lifecycle")
	diagrams := doccheck.Blocks(section, "mermaid")
	if len(diagrams) != 1 {
		t.Fatalf("docs/flows.md § Order lifecycle needs one state diagram, has %d", len(diagrams))
	}
	states, edges := map[domain.OrderStatus]bool{}, map[[2]domain.OrderStatus]bool{}
	for line := range strings.Lines(diagrams[0]) {
		m := transition.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		from, to := domain.OrderStatus(m[1]), domain.OrderStatus(m[2])
		for _, s := range []domain.OrderStatus{from, to} {
			if s != "[*]" {
				states[s] = true
			}
		}
		if from != "[*]" && to != "[*]" {
			edges[[2]domain.OrderStatus{from, to}] = true
		}
	}
	all := orderStatuses(t)
	for s := range states {
		if !slices.Contains(all, s) {
			doccheck.Errorf(t, "the lifecycle diagram shows %s, which is not a status of the domain", s)
		}
	}
	for _, from := range all {
		if !states[from] {
			doccheck.Errorf(t, "the lifecycle diagram does not show the status %s", from)
		}
		for _, to := range all {
			if allowed := from.CanMoveTo(to); allowed != edges[[2]domain.OrderStatus{from, to}] {
				doccheck.Errorf(
					t,
					"%s to %s: the domain allows it: %v; the lifecycle diagram shows it: %v",
					from,
					to,
					allowed,
					!allowed,
				)
			}
		}
	}
}

func TestStatusesMatchTheContracts(t *testing.T) {
	var want []string
	for _, s := range orderStatuses(t) {
		want = append(want, string(s))
	}
	var openAPI map[string]any
	doccheck.YAML(t, "api/openapi.yaml", &openAPI)
	var enum []string
	values, _ := doccheck.Lookup(t, openAPI, "components", "schemas", "OrderStatus", "enum").([]any)
	for _, v := range values {
		enum = append(enum, v.(string))
	}
	slices.Sort(enum)
	if !slices.Equal(enum, want) {
		doccheck.Errorf(t, "api/openapi.yaml OrderStatus is %v, the domain's statuses are %v", enum, want)
	}
	var proto []string
	for name := range ordersv1.OrderStatus_value {
		if name != "ORDER_STATUS_UNSPECIFIED" {
			proto = append(proto, strings.TrimPrefix(name, "ORDER_STATUS_"))
		}
	}
	slices.Sort(proto)
	if !slices.Equal(proto, want) {
		t.Errorf(
			"orders.v1.OrderStatus has %v, the domain's statuses are %v; change the proto and the domain together",
			proto,
			want,
		)
	}
}

func useCases() []string {
	var names []string
	for m := range reflect.TypeFor[commands.OrderCommands]().Methods() {
		names = append(names, m.Name)
	}
	return names
}

// TestEveryUseCaseHasAFlow requires a diagram only for writes, which have an
// atomic boundary and a retry to show; a read may be described in words.
func TestEveryUseCaseHasAFlow(t *testing.T) {
	flows := doccheck.Read(t, "docs/flows.md")
	sections := doccheck.Headings(flows, 2)
	for _, name := range useCases() {
		switch {
		case !slices.Contains(sections, name):
			doccheck.Errorf(t, "docs/flows.md has no section %q for the use case", name)
		case isWrite(name) && len(doccheck.Blocks(doccheck.Section(t, flows, name), "mermaid")) == 0:
			doccheck.Errorf(t, "docs/flows.md § %s has no diagram, which a write needs", name)
		}
	}
}

func isWrite(useCase string) bool {
	m, _ := reflect.TypeFor[commands.OrderCommands]().MethodByName(useCase)
	_, keyed := m.Type.In(1).FieldByName("IdempotencyKey")
	return keyed
}

func useCaseTable(t *testing.T) []map[string]string {
	t.Helper()
	return doccheck.Table(
		t,
		doccheck.Section(t, doccheck.Read(t, "docs/domain.md"), "Use cases from entry point to outcome"),
	)
}

// entryPoints are the columns of the use-case table that bind operations.
// A service with an event-driven use case adds an Event column, which its
// consumer's tests check the way the adapters below check theirs.
var entryPoints = []string{"HTTP", "gRPC", "Event"}

func TestUseCaseTableMatchesTheContracts(t *testing.T) {
	var openAPI map[string]any
	doccheck.YAML(t, "api/openapi.yaml", &openAPI)
	routes := map[string]bool{}
	paths, _ := doccheck.Lookup(t, openAPI, "paths").(map[string]any)
	for path, item := range paths {
		methods, _ := item.(map[string]any)
		for method := range methods {
			routes[strings.ToUpper(method)+" "+path] = true
		}
	}
	rpcs := ordersv1.File_orders_v1_orders_proto.Services().ByName("OrderService").Methods()

	rows := useCaseTable(t)
	listed := map[string]bool{}
	for _, row := range rows {
		name := doccheck.Text(row["Use case"])
		if listed[name] {
			doccheck.Errorf(t, "docs/domain.md § Use cases lists %s twice", name)
		}
		listed[name] = true
		if !slices.ContainsFunc(entryPoints, func(c string) bool { return len(doccheck.CodeSpans(row[c])) > 0 }) {
			doccheck.Errorf(
				t,
				"docs/domain.md § Use cases: %s has no entry point; bind a route, an RPC or an event",
				name,
			)
		}
	}
	for _, name := range useCases() {
		if !listed[name] {
			doccheck.Errorf(t, "docs/domain.md § Use cases does not list %s", name)
		}
		delete(listed, name)
	}
	for name := range listed {
		doccheck.Errorf(t, "docs/domain.md § Use cases lists %s, which commands.OrderCommands does not have", name)
	}
	for route, useCase := range doccheck.Bindings(t, rows, "HTTP") {
		if !routes[route] {
			doccheck.Errorf(
				t,
				"docs/domain.md § Use cases binds %s to %s, but api/openapi.yaml does not declare it",
				route,
				useCase,
			)
		}
	}
	for rpc, useCase := range doccheck.Bindings(t, rows, "gRPC") {
		if rpcs.ByName(protoreflect.Name(rpc)) == nil {
			doccheck.Errorf(
				t,
				"docs/domain.md § Use cases binds the RPC %s to %s, but OrderService does not declare it",
				rpc,
				useCase,
			)
		}
	}
}

func TestFlowsShowTheirOwnUseCase(t *testing.T) {
	page := doccheck.FlowPage{
		Name:           "docs/flows.md",
		Text:           doccheck.Read(t, "docs/flows.md"),
		UseCaseByRoute: doccheck.Bindings(t, useCaseTable(t), "HTTP"),
		KnownNames:     doccheck.Names(t, configs.Config{}),
	}
	for _, name := range useCases() {
		if slices.Contains(doccheck.Headings(page.Text, 2), name) { // else TestEveryUseCaseHasAFlow reports it
			doccheck.Flow(t, page, name)
		}
	}
}

var codeSpan = regexp.MustCompile("`[^`]*`")

// TestGlossaryMatchesTheCode checks the numbers of docs/domain.md §
// Glossary. A row that states a limit names its constant among its code
// spans, such as `MaxQuantity`, and states its value. Every other number
// above 1 outside code spans is an error: a limit whose constant the row
// does not name cannot be checked. Bounds of 0 and 1, as in "1 to 10000",
// say nothing on their own.
func TestGlossaryMatchesTheCode(t *testing.T) {
	for _, row := range doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "docs/domain.md"), "Glossary")) {
		term := doccheck.Text(row["Term"])
		constantByValue := map[int]string{}
		var stated []int
		for _, cell := range row {
			for _, span := range doccheck.CodeSpans(cell) {
				if l, ok := limits[strings.TrimPrefix(span, "domain.")]; ok {
					constantByValue[l.value] = span
				}
			}
			for _, n := range number.FindAllString(codeSpan.ReplaceAllString(cell, " "), -1) {
				v, _ := strconv.Atoi(strings.ReplaceAll(n, ",", ""))
				stated = append(stated, v)
			}
		}
		for _, v := range stated {
			if _, ok := constantByValue[v]; v > 1 && !ok {
				doccheck.Errorf(
					t,
					"docs/domain.md § Glossary: %s says %d, which no constant the row names holds",
					term,
					v,
				)
			}
		}
		for v, constant := range constantByValue {
			if !slices.Contains(stated, v) {
				doccheck.Errorf(
					t,
					"docs/domain.md § Glossary: %s names %s but does not state its value, %d",
					term,
					constant,
					v,
				)
			}
		}
	}
}

func TestNamedFilesAndTestsExist(t *testing.T) {
	doccheck.GoFiles(t)
	doccheck.TestNames(t)
}

func TestLintRulesCoverTheService(t *testing.T) {
	doccheck.LintCoversService(t)
}
