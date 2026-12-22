package configs_test

import (
	"strings"
	"testing"

	"github.com/yourorg/notifications/configs"
)

func required(t *testing.T) {
	t.Setenv("NATS_URL", "nats://127.0.0.1:4222")
	t.Setenv("MAIL_BASE_URL", "https://mail.example.com")
	t.Setenv("MAIL_API_KEY", "key")
}

func TestDefaultsAreValid(t *testing.T) {
	required(t)
	c, err := configs.Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Consumer.Workers != 8 || c.Delivery.Replicas != 3 || c.Consumer.MaxAttempts != 8 {
		t.Fatalf("defaults: %+v", c)
	}
}

func TestRequiredSettings(t *testing.T) {
	_, err := configs.Load()
	for _, name := range []string{"NATS_URL", "MAIL_BASE_URL", "MAIL_API_KEY"} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("missing %s not reported: %v", name, err)
		}
	}
}

func TestInvalidSettings(t *testing.T) {
	tests := []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"MAIL_BASE_URL": "mail.example.com"}, "MAIL_BASE_URL"},
		{map[string]string{"MAIL_BASE_URL": "https://user@mail.example.com"}, "MAIL_BASE_URL"},
		{map[string]string{"CONSUMER_DEAD_SUBJECT": "notifications.requested"}, "CONSUMER_DEAD_SUBJECT"},
		{map[string]string{"CONSUMER_HANDLE_TIMEOUT": "1m"}, "CONSUMER_ACK_WAIT"},
		{map[string]string{"MAIL_TIMEOUT": "20s"}, "MAIL_TIMEOUT"},
		{map[string]string{"DELIVERY_LEASE": "15s"}, "DELIVERY_LEASE"},
		{map[string]string{"CONSUMER_RETRY_MAX": "500ms"}, "CONSUMER_RETRY_MAX"},
		{map[string]string{"CONSUMER_MAX_ATTEMPTS": "300"}, "at most 100"},
		// 8 attempts of up to 6 minutes do not fit in 30 minutes.
		{map[string]string{"MAIL_IDEMPOTENCY_WINDOW": "30m"}, "MAIL_IDEMPOTENCY_WINDOW"},
		// They fit in 49, but not once the send and a minute of clock skew
		// come off: the service would stop repeating before they end.
		{map[string]string{"MAIL_IDEMPOTENCY_WINDOW": "49m"}, "MAIL_IDEMPOTENCY_WINDOW"},
		{map[string]string{"DELIVERY_RETAIN": "10s"}, "DELIVERY_RETAIN"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			required(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			if _, err := configs.Load(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("%v: got %v", tt.env, err)
			}
		})
	}
}

func TestErrorsNeverShowTheKey(t *testing.T) {
	required(t)
	t.Setenv("MAIL_API_KEY", "s3cr3t")
	t.Setenv("MAIL_TIMEOUT", "1h")
	_, err := configs.Load()
	if err == nil || strings.Contains(err.Error(), "s3cr3t") {
		t.Fatalf("got %v", err)
	}
}
