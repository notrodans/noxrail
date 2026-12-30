// Package bot composes Telegram handlers with the application runtime.
package bot

import (
	"context"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	noxrail "github.com/notrodans/noxrail/telegram/bot"
	"github.com/notrodans/noxrail/telegram/bot/middleware"
	botruntime "github.com/notrodans/noxrail/telegram/bot/runtime"
	"github.com/notrodans/noxrail/telegram/bot/ui"
)

// Run starts the bot until cancellation or a runtime error.
func Run(ctx context.Context, token string, opts botruntime.Options) error {
	client, err := noxrail.New(token)
	if err != nil {
		return err
	}
	return botruntime.Run(ctx, client, newRouter(), opts)
}

func newRouter() *telegohandler.HandlerGroup {
	root := &telegohandler.HandlerGroup{}
	root.Use(middleware.Recover)
	root.HandleMessage(func(c *telegohandler.Context, m telego.Message) error {
		target, ok := ui.SendTarget(m)
		if !ok {
			return nil
		}
		_, err := (ui.Screen{Text: "Echo: " + m.Text}).Show(c, c.Bot(), target)
		return err
	}, telegohandler.AnyMessageWithText())
	return root
}
