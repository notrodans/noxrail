package middleware

import (
	"errors"
	"sync"
	"time"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

// ThrottleOptions configures one in-process fixed-window inbound quota.
// Key selects the quota partition; false bypasses the limiter. Use bounded,
// canonical keys such as a bot and user ID, not arbitrary message content.
// OnLimited is required and decides whether to consume the update (nil error)
// or preserve it for redelivery (non-nil error). It must not call Next.
type ThrottleOptions struct {
	Requests  int
	Window    time.Duration
	MaxKeys   int
	Key       func(*telegohandler.Context, telego.Update) (string, bool)
	OnLimited telegohandler.Handler
}

// Throttle creates a concurrency-safe bounded inbound limiter. All keys share
// a window starting at the first applicable request; counters reset when it
// expires. When MaxKeys is reached, new keys are denied until the next window,
// rather than evicting existing quotas. A reservation is made before dispatch
// and released after a handler error or panic in the same window. A subsequent
// replay can still encounter a full quota, so callers requiring retry must not
// consume that denial. This is neither a durable quota nor Bot API flood control.
// A denial handler's error propagates without retry or sleeping.
func Throttle(opts ThrottleOptions) (telegohandler.Handler, error) {
	if opts.Requests <= 0 || opts.Window <= 0 || opts.MaxKeys <= 0 || opts.Key == nil || opts.OnLimited == nil {
		return nil, errors.New("middleware: invalid throttle options")
	}
	var mu sync.Mutex
	var expires time.Time
	counts := make(map[string]int)
	return func(ctx *telegohandler.Context, update telego.Update) (err error) {
		key, applies := opts.Key(ctx, update)
		if !applies {
			return ctx.Next(update)
		}
		mu.Lock()
		now := time.Now()
		if !now.Before(expires) {
			clear(counts)
			expires = now.Add(opts.Window)
		}
		count, exists := counts[key]
		allowed := count < opts.Requests && (exists || len(counts) < opts.MaxKeys)
		window := expires
		if allowed {
			counts[key] = count + 1
		}
		mu.Unlock()
		if !allowed {
			return opts.OnLimited(ctx, update)
		}

		completed := false
		defer func() {
			if completed {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if expires.Equal(window) {
				counts[key]--
				if counts[key] == 0 {
					delete(counts, key)
				}
			}
		}()
		err = ctx.Next(update)
		completed = err == nil
		return err
	}, nil
}
