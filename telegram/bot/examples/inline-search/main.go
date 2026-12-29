// The inline search bot shares matching phrases in any chat.
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	"github.com/notrodans/noxrail/telegram/bot"
	"github.com/notrodans/noxrail/telegram/bot/middleware"
	"github.com/notrodans/noxrail/telegram/bot/transport"
	"github.com/notrodans/noxrail/telegram/bot/ui"
)

type phrase struct{ id, title, text string }

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	client, err := bot.New(os.Getenv("TELEGRAM_TOKEN"))
	if err != nil {
		log.Fatal(transport.Diagnostic(err))
	}
	root := newRouter([]phrase{
		{"hello", "Hello", "Привет"},
		{"goodbye", "Goodbye", "До свидания"},
		{"thanks", "Thank you", "Спасибо"},
		{"please", "Please", "Пожалуйста"},
		{"morning", "Good morning", "Доброе утро"},
	})
	if err := bot.RunPolling(ctx, client, root); err != nil {
		log.Fatal(transport.Diagnostic(err))
	}
}

func newRouter(phrases []phrase) *telegohandler.HandlerGroup {
	root := &telegohandler.HandlerGroup{}
	root.Use(middleware.Recover)
	root.HandleInlineQuery(func(c *telegohandler.Context, q telego.InlineQuery) error {
		query := strings.ToLower(strings.TrimSpace(q.Query))
		matches := make([]phrase, 0, len(phrases))
		for _, p := range phrases {
			if strings.Contains(strings.ToLower(p.title+" "+p.text), query) {
				matches = append(matches, p)
			}
		}
		page := 0
		var err error
		if q.Offset != "" {
			page, err = strconv.Atoi(q.Offset)
		}
		reply := telego.AnswerInlineQueryParams{InlineQueryID: q.ID, Results: []telego.InlineQueryResult{}}
		if err == nil {
			start, end, pages, boundsErr := ui.PageBounds(len(matches), page, 2)
			if boundsErr == nil {
				for _, p := range matches[start:end] {
					reply.Results = append(reply.Results, &telego.InlineQueryResultArticle{
						Type: telego.ResultTypeArticle, ID: p.id, Title: p.title, Description: p.text,
						InputMessageContent: &telego.InputTextMessageContent{MessageText: p.text},
					})
				}
				if page+1 < pages {
					reply.NextOffset = strconv.Itoa(page + 1)
				}
			}
		}
		return c.Bot().AnswerInlineQuery(c, &reply)
	})
	return root
}
