package middleware

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	"github.com/notrodans/noxrail/telegram/bot/transport"
)

// Observation is an update processing event. Started is true for admission to
// this middleware and false for completion. InFlight is a concurrent snapshot
// after entering or leaving. Duration, Failed and Diagnostic describe completion
// only. Diagnostic omits arbitrary error messages, provider descriptions and
// payloads. Nil handler errors mean successful dispatch, not exactly-once effects
// or authorization success.
type Observation struct {
	Started    bool
	InFlight   int64
	Duration   time.Duration
	Failed     bool
	Diagnostic string
}

// Observer receives update processing events synchronously. It must be safe
// for concurrent use and return promptly without panicking. The context is
// supplied for correlation; do not use its values as unbounded metric labels.
type Observer func(context.Context, Observation)

// Observe tracks active updates and observes completion, preserving downstream
// errors and panics. Install before other middleware, including Recover, to
// observe the whole handler chain. No outgoing calls, retries or update IDs
// are generated. A nil observer is a registration error and panics.
func Observe(observer Observer) telegohandler.Handler {
	if observer == nil {
		panic("middleware: nil observer")
	}
	var active atomic.Int64
	return func(ctx *telegohandler.Context, update telego.Update) (err error) {
		started := time.Now()
		inFlight := active.Add(1)
		returned := false
		defer func() {
			event := Observation{
				InFlight: active.Add(-1),
				Duration: time.Since(started),
				Failed:   !returned || err != nil,
			}
			if !returned {
				event.Diagnostic = "handler did not return"
			} else if err != nil {
				event.Diagnostic = transport.Diagnostic(err)
			}
			observer(ctx, event)
		}()
		observer(ctx, Observation{Started: true, InFlight: inFlight})
		err = ctx.Next(update)
		returned = true
		return err
	}
}

// Log returns an Observer that writes safe structured completion diagnostics.
// Successful updates log at Debug, failures at Warn. It does not log update
// contents, identities or raw errors. A nil logger uses slog.Default.
func Log(logger *slog.Logger) Observer {
	if logger == nil {
		logger = slog.Default()
	}
	return func(ctx context.Context, event Observation) {
		if event.Started {
			return
		}
		if event.Failed {
			logger.WarnContext(ctx, "telegram update failed", "duration", event.Duration,
				"in_flight", event.InFlight, "diagnostic", event.Diagnostic)
		} else {
			logger.DebugContext(ctx, "telegram update completed", "duration", event.Duration,
				"in_flight", event.InFlight)
		}
	}
}
