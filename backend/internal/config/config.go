package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"golang.org/x/crypto/bcrypt"
)

// Config — конфигурация панели. Хранится в config.json рядом с бинарником,
// может быть переопределена переменными окружения PLP_*.
type Config struct {
	Listen            string `json:"listen"`
	AdminUsername     string `json:"admin_username"`
	AdminPasswordHash string `json:"admin_password_hash"`

	// AdminPasswordEnv задаётся только через переменную окружения,
	// в файл конфигурации не пишется.
	AdminPasswordEnv string `json:"-"`

	SessionSecret        string `json:"session_secret"`
	SessionTTLHours      int    `json:"session_ttl_hours"`
	DefaultAdminPassword string `json:"default_admin_password"`

	// Path — путь файла, из которого загружена конфигурация (для Save).
	Path string `json:"-"`
}

func defaults() Config {
	return Config{
		Listen:               ":8080",
		AdminUsername:        "admin",
		SessionTTLHours:      24,
		DefaultAdminPassword: "admin123",
	}
}

// Load читает конфигурацию: файл config.json (создаётся с дефолтами при
// первом запуске), затем переменные окружения PLP_ADMIN_USERNAME,
// PLP_ADMIN_PASSWORD, PLP_SESSION_SECRET.
func Load() (*Config, error) {
	cfg := defaults()

	path := os.Getenv("PLP_CONFIG")
	if path == "" {
		path = "config.json"
	}
	cfg.Path = path

	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := json.Unmarshal(data, &cfg); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
	case errors.Is(err, fs.ErrNotExist):
		// Файла нет — создаём с дефолтами.
		out, _ := json.MarshalIndent(cfg, "", "  ")
		if werr := os.WriteFile(path, out, 0o600); werr != nil {
			return nil, fmt.Errorf("write default %s: %w", path, werr)
		}
	default:
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	if v := os.Getenv("PLP_ADMIN_USERNAME"); v != "" {
		cfg.AdminUsername = v
	}
	if v := os.Getenv("PLP_ADMIN_PASSWORD"); v != "" {
		cfg.AdminPasswordEnv = v
	}
	if v := os.Getenv("PLP_SESSION_SECRET"); v != "" {
		cfg.SessionSecret = v
	}

	if cfg.Listen == "" {
		cfg.Listen = ":8080"
	}
	if cfg.SessionTTLHours <= 0 {
		cfg.SessionTTLHours = 24
	}

	// Пароль по умолчанию: хешируем при первом запуске,
	// если не задан ни хеш, ни пароль через переменную окружения.
	if cfg.AdminPasswordEnv == "" && cfg.AdminPasswordHash == "" {
		h, err := bcrypt.GenerateFromPassword([]byte(cfg.DefaultAdminPassword), bcrypt.DefaultCost)
		if err != nil {
			return nil, fmt.Errorf("hash default password: %w", err)
		}
		cfg.AdminPasswordHash = string(h)
	}
	return &cfg, nil
}

// UsesDefaultPassword сообщает, что администратор ещё не задал свой пароль.
func (c *Config) UsesDefaultPassword() bool {
	return c.AdminPasswordEnv == "" && c.AdminPasswordHash == ""
}

// Save сохраняет конфигурацию в файл, без окружения-секретов.
func (c *Config) Save() error {
	out, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	path := c.Path
	if path == "" {
		path = "config.json"
	}
	return os.WriteFile(path, out, 0o600)
}
