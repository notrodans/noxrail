// The media group bot sends one photo or an album from HTTPS image URLs.
package bot

import (
	"context"
	"net/url"
	"strings"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	"github.com/mymmrac/telego/telegoutil"
	noxrail "github.com/notrodans/noxrail/telegram/bot"
	"github.com/notrodans/noxrail/telegram/bot/command"
	"github.com/notrodans/noxrail/telegram/bot/middleware"
	botruntime "github.com/notrodans/noxrail/telegram/bot/runtime"
	"github.com/notrodans/noxrail/telegram/bot/ui"
)

const instructions = "Send one to ten HTTPS photo URLs, separated by spaces or newlines."

// Run starts the media group bot.
func Run(ctx context.Context, token string, opts botruntime.Options) error {
	client, err := noxrail.New(token)
	if err != nil {
		return err
	}
	me, err := client.GetMe(ctx)
	if err != nil {
		return err
	}
	root, err := newRouter(me.Username)
	if err != nil {
		return err
	}
	return botruntime.Run(ctx, client, root, opts)
}

func newRouter(username string) (*telegohandler.HandlerGroup, error) {
	root := &telegohandler.HandlerGroup{}
	root.Use(middleware.Recover)
	commands := command.Set{{BotCommand: telego.BotCommand{Command: "start", Description: "Show photo instructions"}, Handler: help}}
	if err := commands.Register(root, username); err != nil {
		return nil, err
	}
	root.HandleMessage(sendPhotos, telegohandler.AnyMessageWithText())
	return root, nil
}

func help(c *telegohandler.Context, m telego.Message) error {
	target, ok := ui.SendTarget(m)
	if !ok {
		return nil
	}
	_, err := (ui.Screen{Text: instructions}).Show(c, c.Bot(), target)
	return err
}

func sendPhotos(c *telegohandler.Context, m telego.Message) error {
	if m.Chat.Type != telego.ChatTypePrivate || strings.HasPrefix(strings.TrimSpace(m.Text), "/") {
		return nil
	}
	target, ok := ui.SendTarget(m)
	if !ok {
		return nil
	}
	fields := strings.Fields(m.Text)
	if len(fields) == 0 || len(fields) > 10 {
		return help(c, m)
	}
	media := make([]telego.InputMedia, 0, len(fields))
	// Telegram retrieves these URLs; the application never downloads user input.
	for _, raw := range fields {
		u, err := url.ParseRequestURI(raw)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return help(c, m)
		}
		media = append(media, telegoutil.MediaPhoto(telegoutil.FileFromURL(raw)))
	}
	if len(media) == 1 {
		_, err := (ui.MediaScreen{Media: media[0]}).Show(c, c.Bot(), target)
		return err
	}
	_, err := c.Bot().SendMediaGroup(c, &telego.SendMediaGroupParams{
		ChatID: target.ChatID, MessageThreadID: target.MessageThreadID, Media: media,
	})
	return err
}
