package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"vlesspanel/backend/internal/addons"
	"vlesspanel/backend/internal/telegrambot"
)

func setupRevision(installed addons.Telegram, tokenPath string) string {
	if tokenPath != "" || installed.BotToken == "" {
		return ""
	}
	return installed.SetupRevision
}

func main() {
	configPath := flag.String("config", "telegram-bot.json", "Path to the add-on manifest")
	tokenPath := flag.String("token-file", "", "Path to the Telegram bot token")
	runtimeConfig := flag.Bool("runtime-config", false, "Write bot manifest without panel-only credentials")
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
	if *runtimeConfig {
		if installed.BotToken != "" {
			installed.SetupRequired = false
		}
		if installed.Settings.Shop != nil {
			installed.Settings.Shop.Payments = nil
		}
		if err := json.NewEncoder(os.Stdout).Encode(installed); err != nil {
			log.Fatal(err)
		}
		return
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
	if installed.BotToken != "" && *tokenPath == "" {
		token = installed.BotToken
	}
	if strings.TrimSpace(token) == "" && installed.SetupRequired {
		log.Print("waiting for Telegram bot setup in the panel")
		return
	}
	if strings.TrimSpace(token) == "" {
		log.Fatal("set EZ_X_TELEGRAM_TOKEN or specify a token file with -token-file")
	}
	var panel *telegrambot.PanelClient
	key := strings.TrimSpace(installed.PanelKey)
	if key == "" {
		key = strings.TrimSpace(os.Getenv("EZ_X_PANEL_API_KEY"))
	}
	if key != "" {
		origin := strings.TrimSpace(os.Getenv("EZ_X_PANEL_API_ORIGIN"))
		if origin == "" {
			origin = installed.PanelOrigin
			if origin == "" {
				origin = "http://127.0.0.1:61337"
			}
		}
		panel, err = telegrambot.NewPanelClient(origin, key)
		if err != nil {
			log.Fatal(err)
		}
		panel.SetLoopbackHost(installed.PanelHost)
	} else if installed.Settings.Shop != nil {
		log.Print("EZ_X_PANEL_API_KEY is missing; trials and Telegram Stars are unavailable")
	}
	bot, err := telegrambot.New(strings.TrimSpace(token), installed.Settings, panel)
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := bot.RunConfigured(ctx, setupRevision(installed, *tokenPath)); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}
