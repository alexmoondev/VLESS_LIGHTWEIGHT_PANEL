package main

import (
	"crypto/rand"
	"encoding/hex"
	"log"

	"vlesspanel/backend/internal/config"
	"vlesspanel/backend/internal/server"
	"vlesspanel/backend/web"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	if cfg.SessionSecret == "" {
		// Секрет не задан — генерируем на время работы процесса.
		b := make([]byte, 32)
		if _, err := rand.Read(b); err == nil {
			cfg.SessionSecret = hex.EncodeToString(b)
		}
		log.Println("WARNING: session_secret не задан в config.json — сессии будут сбрасываться при перезапуске")
	}
	if cfg.UsesDefaultPassword() {
		log.Printf("WARNING: используется пароль администратора по умолчанию (%s). Задайте admin_password_hash или PLP_ADMIN_PASSWORD", cfg.DefaultAdminPassword)
	}

	srv := server.New(cfg, web.Dist)
	if err := srv.Run(); err != nil {
		log.Fatal(err)
	}
}
