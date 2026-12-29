package middleware

import (
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

// Authorize decides whether an update may reach the protected handlers.
// False with nil error is a denial, while a non-nil error means that the
// authorization decision failed and must not be treated as a denial.
type Authorize func(*telegohandler.Context, telego.Update) (bool, error)

// Guard delegates authorization to the application. Denied updates stop
// routing; a nil onDenied deliberately consumes them. An optional denial
// handler can send feedback (without calling Next) and its error is propagated.
// A failed authority check always propagates the original error. Register on the protected group.
func Guard(authorize Authorize, onDenied telegohandler.Handler) telegohandler.Handler {
	if authorize == nil {
		panic("middleware: nil authorize")
	}
	return func(ctx *telegohandler.Context, update telego.Update) error {
		allowed, err := authorize(ctx, update)
		if err != nil {
			return err
		}
		if allowed {
			return ctx.Next(update)
		}
		if onDenied != nil {
			return onDenied(ctx, update)
		}
		return nil
	}
}
