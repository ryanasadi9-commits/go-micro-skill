package configs

import (
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/yourorg/common/config"
)

type Config struct {
	NATS     NATS
	Consumer Consumer
	Mail     Mail
	Delivery Delivery
}

type NATS struct {
	URL       string `env:"NATS_URL"`
	CredsFile string `env:"NATS_CREDS_FILE"` // optional; the file holds the credentials, its path is no secret
}

// Consumer settings must fit the platform: AckWait outlasts an attempt, because
// the broker redelivers a message that is not acknowledged within it, and the
// termination grace period exceeds HandleTimeout, because shutdown waits for the
// messages in hand.
type Consumer struct {
	Stream        string        `env:"CONSUMER_STREAM"`
	Durable       string        `env:"CONSUMER_DURABLE"`
	Subject       string        `env:"CONSUMER_SUBJECT"`
	DeadSubject   string        `env:"CONSUMER_DEAD_SUBJECT"`
	Workers       int           `env:"CONSUMER_WORKERS"`
	AckWait       time.Duration `env:"CONSUMER_ACK_WAIT"`
	HandleTimeout time.Duration `env:"CONSUMER_HANDLE_TIMEOUT"`
	MaxAttempts   uint64        `env:"CONSUMER_MAX_ATTEMPTS"`
	RetryBase     time.Duration `env:"CONSUMER_RETRY_BASE"`
	RetryMax      time.Duration `env:"CONSUMER_RETRY_MAX"`
}

type Mail struct {
	BaseURL string `env:"MAIL_BASE_URL"`
	// Provider names the account whose idempotency keys protect the
	// deliveries. A delivery whose first send went to another provider is
	// not sent again.
	Provider string        `env:"MAIL_PROVIDER"`
	APIKey   config.Secret `env:"MAIL_API_KEY"`
	Timeout  time.Duration `env:"MAIL_TIMEOUT"`
	// IdempotencyWindow must not exceed what the provider documents: a resend
	// after the provider forgets the key sends a second message.
	IdempotencyWindow time.Duration `env:"MAIL_IDEMPOTENCY_WINDOW"`
}

// ClockSkew is how far the clocks of the replicas and the provider may
// disagree. The service assumes they keep to it.
const ClockSkew = time.Minute

// ResendWithin leaves out the longest send and the clocks' disagreement, so that
// the provider still recognizes a resend within it.
func (m Mail) ResendWithin() time.Duration {
	return m.IdempotencyWindow - m.Timeout - ClockSkew
}

// Delivery settings: Retain bounds how late a republished event is still
// recognized, so keep it longer than producers may republish.
type Delivery struct {
	Bucket   string        `env:"DELIVERY_BUCKET"`
	Replicas int           `env:"DELIVERY_REPLICAS"`
	Lease    time.Duration `env:"DELIVERY_LEASE"`
	Retain   time.Duration `env:"DELIVERY_RETAIN"`
}

// maxAttempts keeps the retry arithmetic far from overflow.
const maxAttempts = 100

// Load returns errors that name settings, never their values.
func Load() (Config, error) {
	var c Config
	if err := config.Load(&c, config.Env()); err != nil {
		return Config{}, fmt.Errorf("load config: %w", err)
	}
	setDefault(&c.Consumer.Stream, "NOTIFICATIONS")
	setDefault(&c.Consumer.Durable, "notifications")
	setDefault(&c.Consumer.Subject, "notifications.requested")
	setDefault(&c.Consumer.DeadSubject, "notifications.dead")
	setDefault(&c.Consumer.Workers, 8)
	setDefault(&c.Consumer.AckWait, time.Minute)
	setDefault(&c.Consumer.HandleTimeout, 20*time.Second)
	setDefault(&c.Consumer.MaxAttempts, 8)
	setDefault(&c.Consumer.RetryBase, time.Second)
	setDefault(&c.Consumer.RetryMax, 5*time.Minute)
	setDefault(&c.Mail.Provider, host(c.Mail.BaseURL))
	setDefault(&c.Mail.Timeout, 10*time.Second)
	setDefault(&c.Mail.IdempotencyWindow, 24*time.Hour)
	setDefault(&c.Delivery.Bucket, "notification_deliveries")
	setDefault(&c.Delivery.Replicas, 3)
	setDefault(&c.Delivery.Lease, 30*time.Second)
	setDefault(&c.Delivery.Retain, 7*24*time.Hour)
	if err := c.validate(); err != nil {
		return Config{}, fmt.Errorf("invalid config: %w", err)
	}
	return c, nil
}

func setDefault[T comparable](field *T, value T) {
	var zero T
	if *field == zero {
		*field = value
	}
}

func (c Config) validate() error {
	var problems []error
	check := func(ok bool, msg string) {
		if !ok {
			problems = append(problems, errors.New(msg))
		}
	}
	check(c.NATS.URL != "", "NATS_URL is required")
	check(c.Consumer.DeadSubject != c.Consumer.Subject, "CONSUMER_DEAD_SUBJECT must differ from CONSUMER_SUBJECT")
	check(c.Consumer.Workers > 0, "CONSUMER_WORKERS must be positive")
	check(c.Consumer.MaxAttempts <= maxAttempts, "CONSUMER_MAX_ATTEMPTS must be at most 100")
	check(c.Consumer.RetryBase > 0 && c.Consumer.RetryMax >= c.Consumer.RetryBase,
		"CONSUMER_RETRY_BASE must be positive and CONSUMER_RETRY_MAX at least CONSUMER_RETRY_BASE")
	check(c.Consumer.HandleTimeout < c.Consumer.AckWait,
		"CONSUMER_HANDLE_TIMEOUT must be shorter than CONSUMER_ACK_WAIT, so the broker does not redeliver a message in hand")
	check(validBaseURL(c.Mail.BaseURL), "MAIL_BASE_URL must be an http or https URL")
	check(c.Mail.Provider != "", "MAIL_PROVIDER is required when MAIL_BASE_URL names no host")
	check(c.Mail.APIKey != "", "MAIL_API_KEY is required")
	check(c.Mail.Timeout > 0 && c.Mail.Timeout < c.Consumer.HandleTimeout,
		"MAIL_TIMEOUT must be positive and shorter than CONSUMER_HANDLE_TIMEOUT, so an attempt can still record or release its claim")
	// An attempt takes at most AckWait (a worker that dies is noticed then)
	// and waits at most RetryMax before the next one. The service refuses a
	// send after ResendWithin whatever this says; the check keeps ordinary
	// retries from reaching that limit.
	attempt := c.Consumer.AckWait + c.Consumer.RetryMax
	check(attempt > 0 && c.Consumer.MaxAttempts <= maxAttempts &&
		time.Duration(c.Consumer.MaxAttempts)*attempt < c.Mail.ResendWithin(),
		"CONSUMER_MAX_ATTEMPTS × (CONSUMER_ACK_WAIT + CONSUMER_RETRY_MAX) must be shorter than MAIL_IDEMPOTENCY_WINDOW "+
			"less MAIL_TIMEOUT and a minute, so that an event's retries end while the provider still recognizes its key")
	check(c.Delivery.Replicas > 0, "DELIVERY_REPLICAS must be positive")
	check(c.Delivery.Lease >= time.Second && c.Delivery.Lease > c.Consumer.HandleTimeout,
		"DELIVERY_LEASE must be at least 1s and longer than CONSUMER_HANDLE_TIMEOUT, so no other worker claims a delivery in hand")
	check(c.Delivery.Retain > c.Delivery.Lease, "DELIVERY_RETAIN must be longer than DELIVERY_LEASE")
	return errors.Join(problems...)
}

func host(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	return u.Host
}

func validBaseURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" &&
		u.RawQuery == "" && u.Fragment == "" && u.User == nil
}
