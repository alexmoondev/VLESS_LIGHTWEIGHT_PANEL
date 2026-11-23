package config

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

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
	defaultPassword  bool

	SessionSecret        string `json:"session_secret"`
	SessionTTLHours      int    `json:"session_ttl_hours"`
	DefaultAdminPassword string `json:"default_admin_password"`
	PanelDomain          string `json:"panel_domain,omitempty"`
	XrayBinary           string `json:"xray_binary,omitempty"`
	StatePath            string `json:"state_path,omitempty"`
	SecureCookies        bool   `json:"secure_cookies,omitempty"`

	// Path — путь файла, из которого загружена конфигурация (для Save).
	Path string `json:"-"`
}

func defaults() Config {
	return Config{
		Listen:               "127.0.0.1:61337",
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

	if cfg.SessionSecret == "" && os.Getenv("PLP_SESSION_SECRET") == "" {
		cfg.SessionSecret = rand.Text()
		if err := cfg.Save(); err != nil {
			return nil, fmt.Errorf("save session secret: %w", err)
		}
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
	if v := os.Getenv("PLP_PANEL_DOMAIN"); v != "" {
		cfg.PanelDomain = v
	}
	if v := os.Getenv("PLP_XRAY_BINARY"); v != "" {
		cfg.XrayBinary = v
	}
	if v := os.Getenv("PLP_STATE"); v != "" {
		cfg.StatePath = v
	}

	if cfg.Listen == "" {
		cfg.Listen = defaults().Listen
	}
	if cfg.SessionTTLHours <= 0 {
		cfg.SessionTTLHours = 24
	}

	// Пароль по умолчанию: хешируем при первом запуске,
	// если не задан ни хеш, ни пароль через переменную окружения.
	if cfg.AdminPasswordEnv == "" && cfg.AdminPasswordHash == "" {
		cfg.defaultPassword = true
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
	return c.defaultPassword
}

// Save сохраняет конфигурацию в файл, без окружения-секретов.
func (c *Config) Save() error {
	persisted := *c
	if secret := os.Getenv("PLP_SESSION_SECRET"); secret != "" && secret == persisted.SessionSecret {
		persisted.SessionSecret = ""
	}
	out, err := json.MarshalIndent(persisted, "", "  ")
	if err != nil {
		return err
	}
	path := c.Path
	if path == "" {
		path = "config.json"
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".panel-config-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(out)
	if err == nil {
		err = file.Sync()
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
