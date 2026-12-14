// Package configs loads the service's configuration from the environment.
package configs

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"time"
)

// Secret holds a credential. It prints, logs and encodes as [REDACTED]; call
// Reveal only where the value is used.
type Secret string

// Reveal returns the value.
func (s Secret) Reveal() string { return string(s) }

// String returns [REDACTED].
func (Secret) String() string { return "[REDACTED]" }

// LogValue returns [REDACTED], for log/slog.
func (Secret) LogValue() slog.Value { return slog.StringValue("[REDACTED]") }

// Config is the whole configuration. README.md § Configuration lists it.
type Config struct {
	HTTPAddr string
	Postbox  Postbox
}

// Postbox is the account at Postbox, the email provider.
type Postbox struct {
	BaseURL string
	APIKey  Secret
	Timeout time.Duration
}

// Load reads the configuration and reports every problem at once.
func Load() (Config, error) {
	var problems []error
	c := Config{
		HTTPAddr: env("HTTP_ADDR", ":8080"),
		Postbox: Postbox{
			BaseURL: os.Getenv("POSTBOX_BASE_URL"),
			APIKey:  Secret(os.Getenv("POSTBOX_API_KEY")),
		},
	}
	timeout, err := time.ParseDuration(env("POSTBOX_TIMEOUT", "10s"))
	if err != nil || timeout <= 0 {
		problems = append(problems, errors.New("POSTBOX_TIMEOUT must be a positive duration, such as 10s"))
	}
	c.Postbox.Timeout = timeout
	if u, err := url.Parse(c.Postbox.BaseURL); err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
		problems = append(problems, errors.New("POSTBOX_BASE_URL is required: the API's absolute URL"))
	}
	if c.Postbox.APIKey == "" {
		problems = append(problems, errors.New("POSTBOX_API_KEY is required"))
	}
	if len(problems) > 0 {
		return Config{}, fmt.Errorf("configuration: %w", errors.Join(problems...))
	}
	return c, nil
}

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}
