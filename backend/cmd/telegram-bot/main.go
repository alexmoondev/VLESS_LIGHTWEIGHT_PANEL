package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"vlesspanel/backend/internal/addons"
	"vlesspanel/backend/internal/telegrambot"
)

func main() {
	configPath := flag.String("config", "telegram-bot.json", "Path to the add-on manifest")
	tokenPath := flag.String("token-file", "", "Path to the Telegram bot token")
	check := flag.Bool("check", false, "Validate the manifest without connecting to Telegram")
	registerDir := flag.String("register-dir", "", "Register the add-on in the panel's add-ons directory")
	flag.Parse()

	if *registerDir != "" {
		catalog := addons.Catalog{Dir: *registerDir}
		if err := catalog.RegisterTelegram(); err != nil {
			log.Fatal(err)
		}
		return
	}

	installed, err := addons.LoadTelegram(*configPath)
	if err != nil {
		log.Fatal(err)
	}
	if *check {
		log.Println("Telegram bot configuration is valid")
		return
	}
	token := os.Getenv("EZ_X_TELEGRAM_TOKEN")
	if *tokenPath != "" {
		raw, err := os.ReadFile(*tokenPath)
		if err != nil {
			log.Fatal(err)
		}
		token = string(raw)
	}
	if strings.TrimSpace(token) == "" {
		log.Fatal("set EZ_X_TELEGRAM_TOKEN or specify a token file with -token-file")
	}
	bot, err := telegrambot.New(strings.TrimSpace(token), installed.Settings)
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := bot.Run(ctx); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}
