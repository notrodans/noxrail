// The toolbox example composes ordinary native handlers into a localized FAQ.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	"github.com/notrodans/noxrail/telegram/bot"
	"github.com/notrodans/noxrail/telegram/bot/callback"
	"github.com/notrodans/noxrail/telegram/bot/command"
	"github.com/notrodans/noxrail/telegram/bot/i18n"
	"github.com/notrodans/noxrail/telegram/bot/middleware"
	"github.com/notrodans/noxrail/telegram/bot/transport"
	"github.com/notrodans/noxrail/telegram/bot/ui"
)

type handlers struct {
	catalog *i18n.Catalog
	topics  []string
	page    callback.Codec[int]
	topic   callback.Codec[int]
}

func newRouter(username string) (*telegohandler.HandlerGroup, command.Set, error) {
	catalog, err := i18n.New("en", map[string]map[string]string{
		"en": {"title": "FAQ", "delivery": "Delivery", "payment": "Payment", "contact": "Contact",
			"back": "Back", "delivery.detail": "Delivery takes two days.", "payment.detail": "Pay on checkout.",
			"contact.detail": "Contact our help desk."},
		"ru": {"title": "Частые вопросы", "delivery": "Доставка", "payment": "Оплата", "contact": "Контакты",
			"back": "Назад", "delivery.detail": "Доставка занимает два дня.", "payment.detail": "Оплата при оформлении.",
			"contact.detail": "Обратитесь в службу поддержки."},
	})
	if err != nil {
		return nil, nil, err
	}
	page, err := callback.Int("faq-page")
	if err != nil {
		return nil, nil, err
	}
	topic, err := callback.Int("faq-topic")
	if err != nil {
		return nil, nil, err
	}
	h := handlers{catalog: catalog, topics: []string{"delivery", "payment", "contact"}, page: page, topic: topic}
	root := &telegohandler.HandlerGroup{}
	root.Use(middleware.Observe(middleware.Log(nil)))
	root.Use(middleware.Recover)
	root.Use(middleware.Guard(privateUser, nil))
	// The FAQ is read-only, so deliberate quota denial may consume an update.
	limit, err := middleware.Throttle(middleware.ThrottleOptions{
		Requests: 20, Window: time.Minute, MaxKeys: 4096,
		Key: func(_ *telegohandler.Context, u telego.Update) (string, bool) {
			if u.Message != nil {
				return strconv.FormatInt(u.Message.From.ID, 10), true
			}
			return strconv.FormatInt(u.CallbackQuery.From.ID, 10), true
		},
		OnLimited: func(*telegohandler.Context, telego.Update) error { return nil },
	})
	if err != nil {
		return nil, nil, err
	}
	root.Use(limit)
	commands := command.Set{{
		BotCommand:   telego.BotCommand{Command: "start", Description: "Browse frequently asked questions"},
		Translations: map[string]string{"ru": "Частые вопросы"},
		Handler: func(c *telegohandler.Context, m telego.Message) error {
			target, ok := ui.SendTarget(m)
			if !ok {
				return nil
			}
			return h.showPage(c, target, m.From.LanguageCode, 0)
		},
	}}
	if err := commands.Register(root, username); err != nil {
		return nil, nil, err
	}
	page.Register(root, func(c *telegohandler.Context, q telego.CallbackQuery, n int) error {
		if n < 0 || n >= (len(h.topics)+1)/2 {
			return nil
		}
		target, ok := ui.EditTarget(q)
		if !ok {
			return nil
		}
		if err := h.showPage(c, target, q.From.LanguageCode, n); err != nil {
			return err
		}
		answer(c, q.ID)
		return nil
	})
	topic.Register(root, func(c *telegohandler.Context, q telego.CallbackQuery, n int) error {
		if n < 0 || n >= len(h.topics) {
			return nil
		}
		back, err := h.page.Button(h.text(q.From.LanguageCode, "back"), n/2)
		if err != nil {
			return err
		}
		screen := ui.Screen{
			Text:     h.text(q.From.LanguageCode, h.topics[n]+".detail"),
			Keyboard: telego.InlineKeyboardMarkup{InlineKeyboard: [][]telego.InlineKeyboardButton{{back}}},
		}
		target, ok := ui.EditTarget(q)
		if !ok {
			return nil
		}
		if _, err = screen.Show(c, c.Bot(), target); err != nil {
			return err
		}
		answer(c, q.ID)
		return nil
	})
	return root, commands, nil
}

func privateUser(_ *telegohandler.Context, u telego.Update) (bool, error) {
	if m := u.Message; m != nil {
		return m.From != nil && !m.From.IsBot && m.From.ID > 0 && m.Chat.Type == telego.ChatTypePrivate && m.Chat.ID == m.From.ID, nil
	}
	if q := u.CallbackQuery; q != nil && q.Message != nil && q.Message.IsAccessible() && q.Message.GetMessageID() > 0 {
		chat := q.Message.GetChat()
		return !q.From.IsBot && q.From.ID > 0 && chat.Type == telego.ChatTypePrivate && chat.ID == q.From.ID, nil
	}
	return false, nil
}

func (h handlers) text(locale, key string) string {
	text, ok := h.catalog.Lookup(locale, key)
	if !ok {
		return key
	}
	return text
}

func (h handlers) showPage(c *telegohandler.Context, target ui.Target, locale string, page int) error {
	start, end, pages, err := ui.PageBounds(len(h.topics), page, 2)
	if err != nil {
		return err
	}
	choices := make([]ui.Choice[int], 0, end-start)
	for i := start; i < end; i++ {
		choices = append(choices, ui.Choice[int]{Text: h.text(locale, h.topics[i]), Value: i})
	}
	keys, err := ui.SelectionPage(choices, page, pages, h.topic, h.page)
	if err != nil {
		return err
	}
	_, err = (ui.Screen{Text: h.text(locale, "title"), Keyboard: keys}).Show(c, c.Bot(), target)
	return err
}

func answer(c *telegohandler.Context, id string) {
	ctx, cancel := context.WithTimeout(c, 2*time.Second)
	defer cancel()
	if err := c.Bot().AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{CallbackQueryID: id}); err != nil {
		slog.Debug("callback feedback failed", "diagnostic", transport.Diagnostic(err))
	}
}

func run(ctx context.Context, syncCommands bool) error {
	client, err := bot.New(os.Getenv("TELEGRAM_TOKEN"))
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
		for _, locale := range []string{"", "ru"} {
			if err := commands.Sync(ctx, client, &telego.BotCommandScopeAllPrivateChats{Type: "all_private_chats"}, locale); err != nil {
				return err
			}
		}
	}
	return bot.RunPolling(ctx, client, root)
}

func main() {
	syncCommands := flag.Bool("sync-commands", false, "explicitly synchronize command menus")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *syncCommands); err != nil {
		fmt.Fprintln(os.Stderr, transport.Diagnostic(err))
		os.Exit(1)
	}
}
