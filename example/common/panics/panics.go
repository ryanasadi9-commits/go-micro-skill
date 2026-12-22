// Package panics logs a recovered panic without leaking request data: only a
// runtime error's text is logged, because any other value may hold what the
// caller sent.
package panics

import (
	"context"
	"fmt"
	"log/slog"
	"runtime"
	"runtime/debug"
)

func Log(ctx context.Context, message string, value any, attrs ...any) {
	all := append(attrs, "panic_type", fmt.Sprintf("%T", value), "stack", string(debug.Stack()))
	if re, ok := value.(runtime.Error); ok {
		all = append(all, "panic", re.Error())
	}
	slog.ErrorContext(ctx, message, all...)
}
