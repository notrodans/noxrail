// The example models a small presentation-only draft, not a commerce operation.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	"github.com/notrodans/noxrail/telegram/bot"
	"github.com/notrodans/noxrail/telegram/bot/callback"
	"github.com/notrodans/noxrail/telegram/bot/dialogue"
	"github.com/notrodans/noxrail/telegram/bot/dialogue/action"
	"github.com/notrodans/noxrail/telegram/bot/dialogue/memory"
	"github.com/notrodans/noxrail/telegram/bot/ingress/webhook"
	"github.com/notrodans/noxrail/telegram/bot/middleware"
	botruntime "github.com/notrodans/noxrail/telegram/bot/runtime"
	"github.com/notrodans/noxrail/telegram/bot/transport"
	"github.com/notrodans/noxrail/telegram/bot/ui"
)

type step string

const (
	awaitName    step = "name"
	awaitConfirm step = "confirm"
)

type draft struct{ Name string }

func main() {
	mode := flag.String("mode", "polling", "polling or webhook")
	listen := flag.String("listen", "127.0.0.1:8080", "webhook HTTP address")
	path := flag.String("path", "/telegram", "webhook path")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, botruntime.Options{Mode: botruntime.Mode(*mode), Listen: *listen, Path: *path, Webhook: webhook.Options{Secret: os.Getenv("TELEGRAM_WEBHOOK_SECRET")}}); err != nil {
		log.Fatal(transport.Diagnostic(err))
	}
}

func run(ctx context.Context, opts botruntime.Options) error {
	client, err := bot.New(os.Getenv("TELEGRAM_TOKEN"))
	if err != nil {
		return err
	}
	me, err := client.GetMe(ctx)
	if err != nil {
		return err
	}
	engine, err := dialogue.New[step, draft](memory.New(), 10*time.Minute)
	if err != nil {
		return err
	}
	root, err := newRouter(me.ID, engine)
	if err != nil {
		return err
	}
	return botruntime.Run(ctx, client, root, opts)
}

func newRouter(botID int64, engine *dialogue.Engine[step, draft]) (*telegohandler.HandlerGroup, error) {
	scope := dialogue.Scope{BotID: botID, Flow: "draft"}
	flow, err := dialogue.NewFlow(engine)
	if err != nil {
		return nil, err
	}
	begin, err := callback.Empty("draft-begin")
	if err != nil {
		return nil, err
	}
	button, err := begin.Button("Begin", struct{}{})
	if err != nil {
		return nil, err
	}
	confirm, err := action.String(engine, scope, "draft")
	if err != nil {
		return nil, err
	}
	root := &telegohandler.HandlerGroup{}
	root.Use(middleware.Recover)
	root.HandleMessage(func(c *telegohandler.Context, m telego.Message) error {
		return show(c, m, ui.Screen{Text: "Start a short draft", Keyboard: telego.InlineKeyboardMarkup{InlineKeyboard: [][]telego.InlineKeyboardButton{{button}}}})
	}, telegohandler.CommandEqual("start"))

	renderConfirmation := func(c *telegohandler.Context, m telego.Message, s dialogue.ActiveSession[step, draft]) error {
		yes, err := confirm.Button("Confirm", s, "yes")
		if err != nil {
			return err
		}
		no, err := confirm.Button("Cancel", s, "no")
		if err != nil {
			return err
		}
		return show(c, m, ui.Screen{
			Text:     "Confirm name: " + s.Data.Name,
			Keyboard: telego.InlineKeyboardMarkup{InlineKeyboard: [][]telego.InlineKeyboardButton{{yes, no}}},
		})
	}
	if err = flow.OnActive(awaitName, func(c *telegohandler.Context, u telego.Update, s dialogue.ActiveSession[step, draft]) error {
		if u.Message == nil {
			return nil
		}
		m := *u.Message
		name := strings.TrimSpace(m.Text)
		if name == "" || utf8.RuneCountInString(name) > 128 {
			return show(c, m, ui.Screen{Text: "Enter a name between 1 and 128 characters."})
		}
		next, applied, err := s.Transition(c, awaitConfirm, draft{Name: name})
		if err != nil {
			return err
		}
		if !applied {
			return show(c, m, ui.Screen{Text: "Dialogue changed; please use the current buttons."})
		}
		return renderConfirmation(c, m, next)
	}); err != nil {
		return nil, err
	}
	if err = flow.OnActive(awaitConfirm, func(c *telegohandler.Context, u telego.Update, s dialogue.ActiveSession[step, draft]) error {
		if u.Message == nil {
			return nil
		}
		// A retried text can render the current confirmation without advancing it.
		return renderConfirmation(c, *u.Message, s)
	}); err != nil {
		return nil, err
	}
	root.Handle(func(c *telegohandler.Context, u telego.Update) error {
		if u.Message == nil {
			return nil
		}
		handled, err := flow.HandleScoped(c, u, scope)
		if err != nil || handled {
			return err
		}
		return show(c, *u.Message, ui.Screen{Text: "Use /start to begin."})
	}, telegohandler.AnyMessageWithText())
	stale := func(c *telegohandler.Context, q telego.CallbackQuery) error {
		answer(c, q.ID, "This button is no longer available.")
		return nil
	}
	begin.Register(root, func(c *telegohandler.Context, q telego.CallbackQuery, _ struct{}) error {
		key, ok := scope.Callback(q)
		if !ok {
			return stale(c, q)
		}
		_, created, err := engine.StartActive(c, key, awaitName, draft{})
		if err != nil {
			return err
		}
		answer(c, q.ID, "")
		m := *q.Message.Message()
		if !created {
			session, ok, err := engine.LoadActive(c, key)
			if err != nil {
				return err
			}
			if !ok || session.Step != awaitName {
				return show(c, m, ui.Screen{Text: "A draft is already active. Use its current buttons."})
			}
		}
		return show(c, m, ui.Screen{Text: "What is your name?"})
	})
	confirm.Register(root, func(c *telegohandler.Context, q telego.CallbackQuery, s dialogue.ActiveSession[step, draft], choice string) error {
		if s.Step != awaitConfirm || (choice != "yes" && choice != "no") {
			return stale(c, q)
		}
		applied, err := s.Finish(c)
		if err != nil {
			return err
		}
		if !applied {
			return stale(c, q)
		}
		if choice == "yes" {
			answer(c, q.ID, "Draft confirmed.")
		} else {
			answer(c, q.ID, "Draft canceled.")
		}
		return nil
	}, stale)
	return root, nil
}

func show(c *telegohandler.Context, m telego.Message, screen ui.Screen) error {
	target, ok := ui.SendTarget(m)
	if !ok {
		return nil
	}
	_, err := screen.Show(c, c.Bot(), target)
	return err
}

// Callback UI feedback is best-effort, independent of ingress acknowledgement.
func answer(c *telegohandler.Context, id, text string) {
	ctx, cancel := context.WithTimeout(c, 2*time.Second)
	defer cancel()
	if err := c.Bot().AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{CallbackQueryID: id, Text: text}); err != nil {
		log.Printf("callback feedback failed: %s", transport.Diagnostic(err))
	}
}
