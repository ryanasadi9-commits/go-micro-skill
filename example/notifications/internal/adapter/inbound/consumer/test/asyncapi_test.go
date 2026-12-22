package consumer_test

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yourorg/common/doccheck"
	"github.com/yourorg/common/errs"
	"github.com/yourorg/notifications/internal/adapter/inbound/consumer"
	"github.com/yourorg/notifications/pkg/jetconsumer"
	"github.com/yourorg/notifications/pkg/natstest"
)

func asyncAPI(t *testing.T) map[string]any {
	t.Helper()
	var doc map[string]any
	doccheck.YAML(t, "api/asyncapi.yaml", &doc)
	return doc
}

func jsonFields(t reflect.Type) []string {
	var names []string
	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		names = append(names, name)
	}
	return names
}

func TestEventMatchesTheContract(t *testing.T) {
	schema, _ := doccheck.Lookup(t, asyncAPI(t), "components", "schemas", "NotificationRequested").(map[string]any)
	props, _ := schema["properties"].(map[string]any)
	fields := jsonFields(reflect.TypeFor[consumer.Event]())
	if got := slices.Sorted(maps.Keys(props)); !slices.Equal(got, slices.Sorted(slices.Values(fields))) {
		doccheck.Errorf(t, "api/asyncapi.yaml NotificationRequested has %v, the event type %v", got, fields)
	}
	// The domain refuses an empty string, so every string field is required.
	var required []string
	for f := range reflect.TypeFor[consumer.Event]().Fields() {
		if f.Type.Kind() == reflect.String {
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			required = append(required, name)
		}
	}
	var documented []string
	for _, r := range schema["required"].([]any) {
		documented = append(documented, r.(string))
	}
	if !slices.Equal(slices.Sorted(slices.Values(documented)), slices.Sorted(slices.Values(required))) {
		doccheck.Errorf(t, "api/asyncapi.yaml requires %v, the event's string fields are %v", documented, required)
	}
	// Unknown fields are ignored, so the contract must not close the object.
	if v, ok := schema["additionalProperties"]; ok && v == false {
		doccheck.Errorf(t, "api/asyncapi.yaml closes NotificationRequested, but the consumer ignores unknown fields")
	}

	rows := doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "docs/events.md"), "Fields"))
	var listed []string
	for _, row := range rows {
		listed = append(listed, doccheck.Text(row["Field"]))
	}
	if !slices.Equal(slices.Sorted(slices.Values(listed)), slices.Sorted(slices.Values(fields))) {
		doccheck.Errorf(t, "docs/events.md § Fields lists %v, the event type has %v", listed, fields)
	}
}

// TestDeadLetterHeadersMatchTheContract runs this adapter on a real broker and
// reads the dead letter it produces.
func TestDeadLetterHeadersMatchTheContract(t *testing.T) {
	ns := natstest.Start(t)
	_, js := ns.Connect(t)
	natstest.Stream(t, js, "NOTIFICATIONS", "notifications.requested")
	natstest.Stream(t, js, "NOTIFICATIONS_DEAD", "notifications.dead")
	invalid := errs.New(errs.Invalid, "INVALID_RECIPIENT", "bad recipient")
	c, err := jetconsumer.New(t.Context(), js, jetconsumer.Config{
		Stream: "NOTIFICATIONS", Durable: "notifications", Subject: "notifications.requested",
		DeadSubject: "notifications.dead", Workers: 1, AckWait: 3 * time.Second, HandleTimeout: time.Second,
		MaxAttempts: 3, RetryBase: 10 * time.Millisecond, RetryMax: 50 * time.Millisecond,
	}, consumer.Handler(&fakeCommands{err: invalid}))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run: %v", err)
		}
	})
	if _, err := js.Publish(t.Context(), "notifications.requested", []byte(validEvent)); err != nil {
		t.Fatal(err)
	}
	got := slices.Sorted(maps.Keys(natstest.Fetch(t, js, "NOTIFICATIONS_DEAD", 1)[0].Headers()))

	headers, _ := doccheck.Lookup(t, asyncAPI(t), "components", "messages", "DeadLetter", "headers").(map[string]any)
	props, _ := headers["properties"].(map[string]any)
	var required []string
	for _, r := range headers["required"].([]any) {
		required = append(required, r.(string))
	}
	if want := slices.Sorted(maps.Keys(props)); !slices.Equal(got, want) {
		doccheck.Errorf(t, "a dead letter has the headers %v, api/asyncapi.yaml declares %v", got, want)
	}
	if !slices.Equal(got, slices.Sorted(slices.Values(required))) {
		doccheck.Errorf(t, "a dead letter always has %v, api/asyncapi.yaml requires %v", got, required)
	}
}

// absorbed holds the reasons that never reach this adapter as a failure.
var absorbed = map[string]string{
	"ALREADY_DELIVERED": "the service acknowledges a delivered event instead of failing",
}

func retriedByDeadLetterReason(t *testing.T) map[string]bool {
	t.Helper()
	unclassified := errors.New("unclassified")
	retried := map[string]bool{jetconsumer.Reason(unclassified): jetconsumer.Retryable(unclassified)}
	for _, r := range doccheck.Reasons(t) {
		if _, ok := absorbed[r.Name]; ok {
			continue
		}
		err := errs.New(r.Kind, r.Name, "the message")
		retried[jetconsumer.Reason(err)] = jetconsumer.Retryable(err)
	}
	return retried
}

func TestDeadLetterReasonsAreDocumented(t *testing.T) {
	want := retriedByDeadLetterReason(t)

	enum, _ := doccheck.Lookup(t, asyncAPI(t), "components", "messages", "DeadLetter", "headers",
		"properties", "Dead-Letter-Reason", "enum").([]any)
	var declared []string
	for _, v := range enum {
		declared = append(declared, v.(string))
	}
	if got := slices.Sorted(maps.Keys(want)); !slices.Equal(slices.Sorted(slices.Values(declared)), got) {
		doccheck.Errorf(
			t,
			"api/asyncapi.yaml Dead-Letter-Reason lists %v, the code gives %v",
			slices.Sorted(slices.Values(declared)),
			got,
		)
	}

	documented := map[string]bool{}
	for _, row := range doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "docs/events.md"), "Dead letters")) {
		name, cell := doccheck.Text(row["Reason"]), doccheck.Text(row["Retried"])
		documented[name] = true
		retried, ok := want[name]
		switch {
		case !ok:
			doccheck.Errorf(t, "docs/events.md § Dead letters lists %s, which no dead letter can carry", name)
		case cell != map[bool]string{true: "yes", false: "no"}[retried]:
			doccheck.Errorf(t, "docs/events.md § Dead letters: %s is retried: %v, not %q", name, retried, cell)
		}
	}
	for name := range want {
		if !documented[name] {
			doccheck.Errorf(t, "a dead letter can carry %s, which docs/events.md § Dead letters does not list", name)
		}
	}
}

var number = regexp.MustCompile(`\d+`)

func TestEventSizeLimitIsDocumented(t *testing.T) {
	var cell string
	for _, row := range doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "docs/events.md"), "Limits")) {
		if doccheck.Text(row["Constant"]) == "MaxEventBytes" {
			cell = row["Value"]
		}
	}
	schema := []string{"components", "schemas", "NotificationRequested", "description"}
	description, _ := doccheck.Lookup(t, asyncAPI(t), schema...).(string)
	places := map[string]string{"docs/events.md § Limits": cell, "api/asyncapi.yaml NotificationRequested": description}
	for place, text := range places {
		if !slices.Contains(number.FindAllString(text, -1), strconv.Itoa(consumer.MaxEventBytes)) {
			doccheck.Errorf(t, "%s does not state the event size limit, %d bytes", place, consumer.MaxEventBytes)
		}
	}
}
