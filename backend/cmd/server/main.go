package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"vlesspanel/backend/internal/config"
	"vlesspanel/backend/internal/server"
	"vlesspanel/backend/web"
)

func main() {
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
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := srv.Run(ctx); err != nil {
		log.Fatal(err)
	}
}
