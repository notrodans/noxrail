package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/notrodans/noxrail/telegram/bot/examples/dice/bot"
	"github.com/notrodans/noxrail/telegram/bot/ingress/webhook"
	botruntime "github.com/notrodans/noxrail/telegram/bot/runtime"
	"github.com/notrodans/noxrail/telegram/bot/transport"
)

func main() {
	mode := flag.String("mode", "polling", "polling or webhook")
	listen := flag.String("listen", "127.0.0.1:8080", "webhook HTTP address")
	path := flag.String("path", "/telegram", "webhook path")
	syncCommands := flag.Bool("sync-commands", false, "publish the command menu")
	flag.Parse()
	token := os.Getenv("TELEGRAM_TOKEN")
	if token == "" {
		log.Fatal("TELEGRAM_TOKEN is required")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := bot.Run(ctx, token, botruntime.Options{
		Mode: botruntime.Mode(*mode), Listen: *listen, Path: *path,
		Webhook: webhook.Options{Secret: os.Getenv("TELEGRAM_WEBHOOK_SECRET")},
	}, *syncCommands); err != nil {
		log.Fatal(transport.Diagnostic(err))
	}
}
