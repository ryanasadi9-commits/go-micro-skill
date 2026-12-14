package suspender

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"time"
)

// Secret is a credential. It prints and logs as [REDACTED].
type Secret string

func (Secret) String() string       { return "[REDACTED]" }
func (Secret) LogValue() slog.Value { return slog.StringValue("[REDACTED]") }

// Config is read from the environment by Load.
type Config struct {
	NATSURL       string
	NATSCredsFile string // optional
	Stream        string
	Consumer      string

	AccountsURL     string
	AccountsToken   Secret
	AccountsTimeout time.Duration

	SuspendAfterDays int
	MaxAttempts      int
	ShutdownTimeout  time.Duration
}

// Load reads the configuration and reports every problem at once.
func Load() (Config, error) {
	c := Config{
		NATSURL:       env("NATS_URL", "nats://127.0.0.1:4222"),
		NATSCredsFile: os.Getenv("NATS_CREDS_FILE"),
		Stream:        env("STREAM_NAME", "BILLING"),
		Consumer:      env("CONSUMER_NAME", "suspender"),
		AccountsURL:   os.Getenv("ACCOUNTS_URL"),
		AccountsToken: Secret(os.Getenv("ACCOUNTS_TOKEN")),
	}
	var problems []error
	var err error
	if c.AccountsTimeout, err = time.ParseDuration(env("ACCOUNTS_TIMEOUT", "5s")); err != nil || c.AccountsTimeout <= 0 {
		problems = append(problems, errors.New("ACCOUNTS_TIMEOUT must be a positive duration, such as 5s"))
	} else if c.AccountsTimeout >= ackWait-10*time.Second {
		problems = append(problems, fmt.Errorf("ACCOUNTS_TIMEOUT must be under %s, so that a call ends before the consumer's ack wait", ackWait-10*time.Second))
	}
	if c.SuspendAfterDays, err = strconv.Atoi(env("SUSPEND_AFTER_DAYS", "30")); err != nil || c.SuspendAfterDays < 1 {
		problems = append(problems, errors.New("SUSPEND_AFTER_DAYS must be a whole number of days, at least 1"))
	}
	if c.MaxAttempts, err = strconv.Atoi(env("MAX_ATTEMPTS", "6")); err != nil || c.MaxAttempts < 1 {
		problems = append(problems, errors.New("MAX_ATTEMPTS must be at least 1"))
	}
	if c.ShutdownTimeout, err = time.ParseDuration(env("SHUTDOWN_TIMEOUT", "20s")); err != nil || c.ShutdownTimeout <= 0 {
		problems = append(problems, errors.New("SHUTDOWN_TIMEOUT must be a positive duration, such as 20s"))
	}
	if u, err := url.Parse(c.AccountsURL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		problems = append(problems, errors.New("ACCOUNTS_URL is required: the accounts API's absolute URL"))
	}
	if c.AccountsToken == "" {
		problems = append(problems, errors.New("ACCOUNTS_TOKEN is required"))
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
