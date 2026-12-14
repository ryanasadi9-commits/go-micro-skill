package config

import "log/slog"

// Secret holds a credential, such as a password or a connection string that
// contains one. Every printing path shows [REDACTED]: slog attributes
// (LogValue), fmt verbs including %v inside structs (String, GoString), and
// JSON or text encoding (MarshalJSON, MarshalText). Call Reveal only where
// the value is used.
type Secret string

const redacted = "[REDACTED]"

func (s Secret) Reveal() string { return string(s) }

func (Secret) String() string { return redacted }

func (Secret) GoString() string { return redacted }

func (Secret) LogValue() slog.Value { return slog.StringValue(redacted) }

func (Secret) MarshalJSON() ([]byte, error) { return []byte(`"` + redacted + `"`), nil }

func (Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }
