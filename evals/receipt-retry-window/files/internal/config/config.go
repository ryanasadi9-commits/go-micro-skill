// Package config holds the worker's settings.
package config

import "time"

// Retry policy of the receipts consumer: a failed delivery is retried up to
// MaxDeliver times, Backoff[n-1] after attempt n, about three days in all,
// to ride out long provider outages.
const MaxDeliver = 12

// Backoff is the delay after each failed attempt.
var Backoff = []time.Duration{
	30 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour,
	6 * time.Hour, 12 * time.Hour, 12 * time.Hour, 24 * time.Hour, 24 * time.Hour,
}

// MailProvider is "mailer" or "backupmail", from MAIL_PROVIDER. Operations
// switch it to backupmail while mailer is down.
type MailProvider string
