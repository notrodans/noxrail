package middleware

import (
	"context"
	"errors"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

// StartTrace creates a child context and a completion function for a single
// update. It can adapt a tracer such as OpenTelemetry without making it a
// dependency. Preserve parent cancellation and avoid recording raw errors.
type StartTrace func(context.Context) (context.Context, func(error))

// Trace passes a trace context to the native handler chain and completes it
// with the handler's original error. Install before Recover so panics become
// observable errors. Without Recover an escaping panic still completes the
// trace, but no return error is available. No retry or acknowledgement occurs here.
func Trace(start StartTrace) telegohandler.Handler {
	if start == nil {
		panic("middleware: nil trace starter")
	}
	return func(c *telegohandler.Context, update telego.Update) (err error) {
		ctx, end := start(c.Context())
		if ctx == nil || end == nil {
			return errors.New("middleware: invalid trace")
		}
		defer func() { end(err) }()
		return c.WithContext(ctx).Next(update)
	}
}
