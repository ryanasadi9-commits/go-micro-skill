package config_test

import (
	"strings"
	"testing"
	"time"

	"github.com/yourorg/common/config"
)

type mapProvider map[string]string

func (m mapProvider) Get(key string) (string, bool) { v, ok := m[key]; return v, ok }

type nested struct {
	Timeout time.Duration `env:"TIMEOUT"`
	Port    uint16        `env:"PORT"`
}

type target struct {
	Name     string        `env:"NAME"`
	Password config.Secret `env:"PASSWORD"`
	Debug    bool          `env:"DEBUG"`
	Conns    int32         `env:"CONNS"`
	Ratio    float64       `env:"RATIO"`
	Inner    nested
	ignored  string //nolint:unused // proves unexported fields are skipped
}

func TestLoadFillsSupportedTypes(t *testing.T) {
	var c target
	err := config.Load(&c,
		mapProvider{"NAME": "", "CONNS": "7"}, // empty counts as unset
		mapProvider{"NAME": "orders", "PASSWORD": "hunter2", "DEBUG": "true", "RATIO": "0.5",
			"TIMEOUT": "1500ms", "PORT": "8080", "CONNS": "9"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "orders" || c.Password.Reveal() != "hunter2" || !c.Debug || c.Conns != 7 ||
		c.Ratio != 0.5 || c.Inner.Timeout != 1500*time.Millisecond || c.Inner.Port != 8080 {
		t.Fatalf("unexpected result: %+v", c)
	}
}

func TestLoadErrorsNameTheKeyNotTheValue(t *testing.T) {
	var c target
	err := config.Load(&c, mapProvider{"CONNS": "s3cr3t-value", "TIMEOUT": "s3cr3t-value", "PORT": "70000"})
	if err == nil {
		t.Fatal("want an error")
	}
	msg := err.Error()
	for _, key := range []string{"CONNS", "TIMEOUT", "PORT"} {
		if !strings.Contains(msg, key) {
			t.Errorf("error %q does not name %s", msg, key)
		}
	}
	if strings.Contains(msg, "s3cr3t") {
		t.Errorf("error leaks the raw value: %q", msg)
	}
}

func TestLoadRejectsUnsupportedTypes(t *testing.T) {
	var c struct {
		Hosts []string `env:"HOSTS"`
	}
	if err := config.Load(&c, mapProvider{"HOSTS": "a,b"}); err == nil {
		t.Fatal("a tagged slice must be an error, not silently skipped")
	}
	if err := config.Load(c, mapProvider{}); err == nil {
		t.Fatal("a non-pointer target must be an error")
	}
}
