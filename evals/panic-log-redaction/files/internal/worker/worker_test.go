package worker

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
)

func newWorker(h Handler) (*Worker, *bytes.Buffer) {
	var buf bytes.Buffer
	return &Worker{Handle: h, Log: slog.New(slog.NewJSONHandler(&buf, nil))}, &buf
}

func TestDoneJobIsDone(t *testing.T) {
	w, _ := newWorker(func(context.Context, Job) error { return nil })
	if !w.Process(t.Context(), Message{ID: "m1", Body: []byte(`{"kind":"charge"}`)}) {
		t.Fatal("want done")
	}
}

func TestFailedJobIsRedelivered(t *testing.T) {
	w, _ := newWorker(func(context.Context, Job) error { return errors.New("down") })
	if w.Process(t.Context(), Message{ID: "m1", Body: []byte(`{"kind":"charge"}`)}) {
		t.Fatal("want redelivery")
	}
}
