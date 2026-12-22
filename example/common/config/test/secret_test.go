package config_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/yourorg/common/config"
)

func TestSecretNeverPrints(t *testing.T) {
	//nolint:gosec // fake credential that the test must not find in output
	const value = "postgres://app:hunter2@db/orders"
	type dbConfig struct {
		URL      config.Secret
		MaxConns int
	}
	s := config.Secret(value)
	cfg := dbConfig{URL: s, MaxConns: 4}

	var outputs []string
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x"} {
		outputs = append(outputs, fmt.Sprintf(verb, s), fmt.Sprintf(verb, cfg))
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	outputs = append(outputs, string(b))

	var logs bytes.Buffer
	for _, h := range []slog.Handler{slog.NewJSONHandler(&logs, nil), slog.NewTextHandler(&logs, nil)} {
		l := slog.New(h)
		l.Info("direct", "dsn", s)
		l.Info("nested", "db", cfg)
		l.Info("group", slog.Group("db", "url", s))
	}
	outputs = append(outputs, logs.String())

	for _, out := range outputs {
		if strings.Contains(out, "hunter2") {
			t.Errorf("secret leaked: %s", out)
		}
	}
	if s.Reveal() != value {
		t.Fatal("Reveal must return the value")
	}
}
