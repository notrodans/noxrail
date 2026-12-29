// Package bot provides a small entry point for native Telego applications.
package bot

import (
	"context"
	"net/http"
	"time"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	botruntime "github.com/notrodans/noxrail/telegram/bot/runtime"
)

// New constructs a native Telego bot with a context-aware HTTP client, a
// 45-second request timeout, no redirects and SDK logging disabled. Native
// options are applied afterwards in the supplied order and can override these
// defaults, including the caller. Use a longer timeout for longer polls or
// transfers. Errors are native; sanitize sensitive details before logging.
// Construction makes no Telegram request unless a supplied option performs one.
func New(token string, options ...telego.BotOption) (*telego.Bot, error) {
	client := &http.Client{
		Timeout: 45 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	defaults := []telego.BotOption{telego.WithHTTPClient(client), telego.WithDiscardLogger()}
	return telego.NewBot(token, append(defaults, options...)...)
}

// RunPolling starts the default synchronous polling runtime on the supplied
// native router. The caller owns registration, cancellation and application
// state. Use runtime.Run for custom ingress options or webhook mode.
func RunPolling(ctx context.Context, bot *telego.Bot, root *telegohandler.HandlerGroup) error {
	return botruntime.Run(ctx, bot, root, botruntime.Options{Mode: botruntime.Polling})
}
