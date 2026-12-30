// The dice bot demonstrates command routing, menus and start payloads.
package bot

import (
	"context"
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

// Run starts the bot, optionally synchronizing its command menu.
func Run(ctx context.Context, token string, opts botruntime.Options, syncCommands bool) error {
	client, err := noxrail.New(token)
	if err != nil {
		return err
	}
	me, err := client.GetMe(ctx)
	if err != nil {
		return err
	}
	root, commands, err := newRouter(me.Username)
	if err != nil {
		return err
	}
	if syncCommands {
		if err := commands.Sync(ctx, client, nil, ""); err != nil {
			return err
		}
	}
	return botruntime.Run(ctx, client, root, opts)
}

func newRouter(username string) (*telegohandler.HandlerGroup, command.Set, error) {
	root := &telegohandler.HandlerGroup{}
	root.Use(middleware.Recover)
	commands := command.Set{
		{BotCommand: telego.BotCommand{Command: "start", Description: "Start the dice bot"}, Handler: greet},
		{BotCommand: telego.BotCommand{Command: "help", Description: "Show instructions"}, Handler: greet},
		{BotCommand: telego.BotCommand{Command: "dice", Description: "Roll a die"}, Handler: roll},
	}
	return root, commands, commands.Register(root, username)
}

func greet(c *telegohandler.Context, m telego.Message) error {
	target, ok := ui.SendTarget(m)
	if !ok {
		return nil
	}
	text := "Use /dice to roll a die."
	name, _, payload := telegoutil.ParseCommandPayload(m.Text)
	if strings.EqualFold(name, "start") && payload != "" {
		text = "Start payload: " + payload + "\n" + text
	}
	_, err := (ui.Screen{Text: text}).Show(c, c.Bot(), target)
	return err
}

func roll(c *telegohandler.Context, m telego.Message) error {
	target, ok := ui.SendTarget(m)
	if !ok {
		return nil
	}
	_, err := c.Bot().SendDice(c, &telego.SendDiceParams{
		ChatID: target.ChatID, MessageThreadID: target.MessageThreadID,
	})
	return err
}
