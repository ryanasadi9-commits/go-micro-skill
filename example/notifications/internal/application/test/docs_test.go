package application_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yourorg/notifications/internal/application"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/yourorg/common/doccheck"
	"github.com/yourorg/notifications/configs"
	"github.com/yourorg/notifications/internal/domain"
	"github.com/yourorg/notifications/internal/port/inbound/commands"
	"github.com/yourorg/notifications/pkg/mailapi"
	"github.com/yourorg/notifications/pkg/natstest"
)

// docExample is one example of docs/events.md § Examples.
type docExample struct {
	title      string
	event      string
	exchange   *doccheck.Exchange
	deadLetter map[string]string // nil when the event is delivered
}

func docExamples(t *testing.T) []docExample {
	t.Helper()
	section := doccheck.Section(t, doccheck.Read(t, "docs/events.md"), "Examples")
	var out []docExample
	for _, title := range doccheck.Headings(section, 3) {
		sub := doccheck.Section(t, section, title)
		events := doccheck.Blocks(sub, "json")
		if len(events) != 1 {
			t.Fatalf("docs/events.md § %s: want one json block, the event, not %d", title, len(events))
		}
		ex := docExample{title: title, event: events[0]}
		switch exchanges := doccheck.Exchanges(t, sub); len(exchanges) {
		case 0:
		case 1:
			ex.exchange = &exchanges[0]
		default:
			t.Fatalf("docs/events.md § %s: want at most one exchange with the provider", title)
		}
		if strings.Contains(sub, "\n| Header |") {
			ex.deadLetter = map[string]string{}
			for _, row := range doccheck.Table(t, sub) {
				ex.deadLetter[doccheck.Text(row["Header"])] = doccheck.CodeSpans(row["Value"])[0]
			}
		}
		out = append(out, ex)
	}
	if len(out) == 0 {
		t.Fatal("docs/events.md shows no examples")
	}
	return out
}

func TestDocumentedExamplesRunEndToEnd(t *testing.T) {
	var documentedRecord string
	for _, row := range doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "docs/operations.md"), "Data")) {
		if v := doccheck.CodeSpans(row["Value"]); len(v) > 0 && strings.Contains(v[0], "SENT") {
			documentedRecord = v[0]
		}
	}
	for _, ex := range docExamples(t) {
		t.Run(ex.title, func(t *testing.T) {
			run := startDocService(t, ex.exchange)
			if _, err := run.js.Publish(t.Context(), "notifications.requested", []byte(ex.event)); err != nil {
				t.Fatal(err)
			}
			if ex.deadLetter != nil {
				run.checkDeadLetter(t, ex)
			} else {
				run.checkDelivered(t, ex, documentedRecord)
			}
			if calls := run.provider.count(); (ex.exchange != nil) != (calls > 0) {
				doccheck.Errorf(
					t,
					"the service called the provider %d times; the example shows an exchange: %v",
					calls,
					ex.exchange != nil,
				)
			}
		})
	}
}

type docRun struct {
	js       jetstream.JetStream
	provider *docProvider
}

func startDocService(t *testing.T, exchange *doccheck.Exchange) *docRun {
	t.Helper()
	ns := natstest.Start(t)
	_, js := ns.Connect(t)
	natstest.Stream(t, js, "NOTIFICATIONS", "notifications.requested")
	natstest.Stream(t, js, "NOTIFICATIONS_DEAD", "notifications.dead")
	p := &docProvider{t: t, exchange: exchange}
	api := httptest.NewServer(p)
	t.Cleanup(api.Close)
	for k, v := range map[string]string{
		"NATS_URL": ns.ClientURL(), "MAIL_BASE_URL": api.URL, "MAIL_API_KEY": docAPIKey,
		"MAIL_TIMEOUT": "500ms", "CONSUMER_HANDLE_TIMEOUT": "1s", "CONSUMER_ACK_WAIT": "3s", "DELIVERY_LEASE": "2s",
		"CONSUMER_RETRY_BASE": "10ms", "CONSUMER_RETRY_MAX": "50ms", "DELIVERY_REPLICAS": "1",
	} {
		t.Setenv(k, v)
	}
	ctx, cancel := context.WithCancel(context.Background())
	app, err := application.New(ctx)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- app.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run: %v", err)
		}
	})
	return &docRun{js: js, provider: p}
}

const docAPIKey = "test-key"

// docProvider answers the one request the example shows, after checking
// that the service sent it as documented.
type docProvider struct {
	t        *testing.T
	exchange *doccheck.Exchange
	mu       sync.Mutex
	calls    int
}

func (p *docProvider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	p.calls++
	p.mu.Unlock()
	e := p.exchange
	if e == nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if r.Method != e.Method || r.URL.RequestURI() != e.Target {
		doccheck.Errorf(p.t, "the service sent %s %s, the example shows %s", r.Method, r.URL.RequestURI(), e)
	}
	for name := range e.Header {
		want := strings.ReplaceAll(e.Header.Get(name), "<MAIL_API_KEY>", docAPIKey)
		if got := r.Header.Get(name); got != want {
			doccheck.Errorf(p.t, "%s: header %s is %q, the example shows %q", e, name, got, want)
		}
	}
	body, _ := io.ReadAll(r.Body)
	if !sameJSON(string(body), e.Body) {
		doccheck.Errorf(p.t, "%s: the service sent\n%s\nthe example shows\n%s", e, body, e.Body)
	}
	for name, values := range e.WantHeader {
		w.Header()[name] = values
	}
	w.WriteHeader(e.Status)
	_, _ = io.WriteString(w, e.WantBody)
}

func (p *docProvider) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

func sameJSON(a, b string) bool {
	var x, y any
	return json.Unmarshal([]byte(a), &x) == nil && json.Unmarshal([]byte(b), &y) == nil && reflect.DeepEqual(x, y)
}

func (r *docRun) checkDelivered(t *testing.T, ex docExample, record string) {
	t.Helper()
	waitFor(t, func() bool { return streamMsgs(t, r.js, "NOTIFICATIONS") == 0 && r.provider.count() > 0 })
	if n := streamMsgs(t, r.js, "NOTIFICATIONS_DEAD"); n != 0 {
		doccheck.Errorf(t, "the event was dead-lettered, the example shows it delivered")
	}
	var e struct {
		TenantID string `json:"tenant_id"`
		EventID  string `json:"event_id"`
	}
	if err := json.Unmarshal([]byte(ex.event), &e); err != nil {
		t.Fatal(err)
	}
	kv, err := r.js.KeyValue(t.Context(), "notification_deliveries")
	if err != nil {
		t.Fatal(err)
	}
	stored, err := kv.Get(t.Context(), e.TenantID+"."+e.EventID)
	if err != nil {
		t.Fatalf("no delivery record: %v", err)
	}
	var answer struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(ex.exchange.WantBody), &answer)
	want := strings.ReplaceAll(record, "msg-81c2", answer.ID)
	if !sameJSON(string(stored.Value()), want) {
		doccheck.Errorf(t, "the delivery record is %s; docs/operations.md § Data shows %s", stored.Value(), record)
	}
}

func (r *docRun) checkDeadLetter(t *testing.T, ex docExample) {
	t.Helper()
	cons, err := r.js.CreateOrUpdateConsumer(
		t.Context(),
		"NOTIFICATIONS_DEAD",
		jetstream.ConsumerConfig{AckPolicy: jetstream.AckExplicitPolicy},
	)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := cons.Next(jetstream.FetchMaxWait(5 * time.Second))
	if err != nil {
		t.Fatalf("no dead letter: %v", err)
	}
	if string(msg.Data()) != ex.event {
		doccheck.Errorf(t, "the dead letter holds %q, not the event unchanged", msg.Data())
	}
	got := map[string]string{}
	for name := range msg.Headers() {
		got[name] = msg.Headers().Get(name)
	}
	if !reflect.DeepEqual(got, ex.deadLetter) {
		doccheck.Errorf(t, "the dead letter's headers are %v, the example shows %v", got, ex.deadLetter)
	}
}

func streamMsgs(t *testing.T, js jetstream.JetStream, name string) uint64 {
	t.Helper()
	s, err := js.Stream(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	info, err := s.Info(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return info.State.Msgs
}

func TestContractExamplesAreDocumented(t *testing.T) {
	var doc map[string]any
	doccheck.YAML(t, "api/asyncapi.yaml", &doc)
	examples := docExamples(t)
	for message, deadLettered := range map[string]bool{"NotificationRequested": false, "DeadLetter": true} {
		list, _ := doccheck.Lookup(t, doc, "components", "messages", message, "examples").([]any)
		for _, item := range list {
			example, _ := item.(map[string]any)
			payload, _ := json.Marshal(example["payload"])
			headers := map[string]string{}
			if h, ok := example["headers"].(map[string]any); ok {
				for k, v := range h {
					headers[k], _ = v.(string)
				}
			}
			found := slices.ContainsFunc(examples, func(ex docExample) bool {
				return (ex.deadLetter != nil) == deadLettered && sameJSON(string(payload), ex.event) &&
					(!deadLettered || reflect.DeepEqual(headers, ex.deadLetter))
			})
			if !found {
				doccheck.Errorf(
					t,
					"api/asyncapi.yaml example %v of %s is not an example of docs/events.md",
					example["name"],
					message,
				)
			}
		}
	}
}

// limits are the contract limits of the domain, with the places in
// api/asyncapi.yaml that state them: a number, or text that mentions it.
var limits = map[string]struct {
	value    int
	asyncAPI [][]string
}{
	"MaxIDBytes": {domain.MaxIDBytes, [][]string{
		eventProperty("tenant_id", "maxLength"), eventProperty("event_id", "maxLength"),
	}},
	"MaxAddressBytes": {domain.MaxAddressBytes, [][]string{eventProperty("to", "maxLength")}},
	"MaxTemplateBytes": {
		domain.MaxTemplateBytes,
		[][]string{eventProperty("template", "maxLength"), eventProperty("params", "propertyNames", "pattern")},
	},
	"MaxParams": {domain.MaxParams, [][]string{eventProperty("params", "maxProperties")}},
	"MaxParamValueBytes": {domain.MaxParamValueBytes, [][]string{
		eventProperty("params", "additionalProperties", "maxLength"),
	}},
}

func eventProperty(keys ...string) []string {
	return append([]string{"components", "schemas", "NotificationRequested", "properties"}, keys...)
}

// number also matches numbers written with commas, such as 1,024.
var number = regexp.MustCompile(`\d+(?:,\d{3})*`)

// mentions reports whether v is n, or text that writes n.
func mentions(v any, n int) bool {
	if v == any(n) {
		return true
	}
	s, _ := v.(string)
	for _, m := range number.FindAllString(s, -1) {
		if strings.ReplaceAll(m, ",", "") == strconv.Itoa(n) {
			return true
		}
	}
	return false
}

func TestLimitsAreDocumented(t *testing.T) {
	for _, c := range doccheck.Consts(t, "internal/domain") {
		if _, ok := limits[c.Name]; strings.HasPrefix(c.Name, "Max") && !ok {
			t.Errorf(
				"add domain.%s to limits in this test, to docs/events.md § Limits and to api/asyncapi.yaml",
				c.Name,
			)
		}
	}
	cells := map[string]string{}
	for _, row := range doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "docs/events.md"), "Limits")) {
		cells[doccheck.Text(row["Constant"])] = row["Value"]
	}
	var doc map[string]any
	doccheck.YAML(t, "api/asyncapi.yaml", &doc)
	for name, limit := range limits {
		if cell, ok := cells[name]; !ok || !mentions(cell, limit.value) {
			doccheck.Errorf(t, "docs/events.md § Limits shows %q for %s, which is %d", cell, name, limit.value)
		}
		for _, path := range limit.asyncAPI {
			if got := doccheck.Lookup(t, doc, path...); !mentions(got, limit.value) {
				doccheck.Errorf(
					t,
					"api/asyncapi.yaml %s says %v, domain.%s is %d",
					strings.Join(path, "."),
					got,
					name,
					limit.value,
				)
			}
		}
	}
}

func TestEveryUseCaseHasAFlow(t *testing.T) {
	flows := doccheck.Read(t, "docs/flows.md")
	for m := range reflect.TypeFor[commands.NotificationCommands]().Methods() {
		switch {
		case !slices.Contains(doccheck.Headings(flows, 2), m.Name):
			doccheck.Errorf(t, "docs/flows.md has no section %q for the use case", m.Name)
		case len(doccheck.Blocks(doccheck.Section(t, flows, m.Name), "mermaid")) == 0:
			doccheck.Errorf(t, "docs/flows.md § %s has no diagram, which a use case that sends mail needs", m.Name)
		}
	}
}

// TestFlowsShowTheirOwnUseCase allows one route only, the provider's: the
// service serves none, and DeliverNotification calls the provider.
func TestFlowsShowTheirOwnUseCase(t *testing.T) {
	page := doccheck.FlowPage{
		Name:           "docs/flows.md",
		Text:           doccheck.Read(t, "docs/flows.md"),
		UseCaseByRoute: map[string]string{http.MethodPost + " " + mailapi.SendPath: "DeliverNotification"},
		KnownNames:     doccheck.Names(t, configs.Config{}),
	}
	for m := range reflect.TypeFor[commands.NotificationCommands]().Methods() {
		if slices.Contains(doccheck.Headings(page.Text, 2), m.Name) {
			doccheck.Flow(t, page, m.Name)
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
