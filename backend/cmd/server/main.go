package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"syscall"

	"vlesspanel/backend/internal/config"
	"vlesspanel/backend/internal/server"
	"vlesspanel/backend/web"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	for ctx.Err() == nil {
		cfg, err := config.Load()
		if err != nil {
			log.Fatalf("config: %v", err)
		}

		if cfg.UsesDefaultPassword() {
			log.Print("WARNING: используется пароль администратора по умолчанию. Задайте PLP_ADMIN_PASSWORD")
		}

		srv, err := server.New(cfg, web.Dist)
		if err != nil {
			log.Fatal(err)
		}

		if err := srv.Run(ctx); errors.Is(err, server.ErrRestart) {
			continue
		} else if err != nil {
			log.Fatal(err)
		}
		return
	}
}
