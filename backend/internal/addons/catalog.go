package addons

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"vlesspanel/backend/internal/telegrambot"
)

const TelegramID = "telegram-bot"

const MaxManifestSize = 512 << 10

var addonID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

type Manifest struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

type Telegram struct {
	Manifest
	Registered bool               `json:"registered,omitempty"`
	Settings   telegrambot.Config `json:"settings"`
}

type Catalog struct {
	Dir string
}

func (c Catalog) List() ([]Manifest, error) {
	installed := []Manifest{}
	entries, err := os.ReadDir(c.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return installed, nil
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		id, found := strings.CutSuffix(entry.Name(), ".json")
		if !found || !addonID.MatchString(id) || !entry.Type().IsRegular() {
			continue
		}
		var metadata struct {
			Manifest
			Registered bool `json:"registered"`
		}
		if err := readManifest(filepath.Join(c.Dir, entry.Name()), &metadata); err != nil {
			return nil, fmt.Errorf("read add-on %s: %w", id, err)
		}
		manifest := metadata.Manifest
		if manifest.ID != id || strings.TrimSpace(manifest.Name) == "" || strings.TrimSpace(manifest.Version) == "" {
			return nil, fmt.Errorf("invalid manifest for add-on %s", id)
		}
		if id == TelegramID && !metadata.Registered {
			continue
		}
		installed = append(installed, manifest)
	}
	return installed, nil
}

func (c Catalog) Telegram() (Telegram, error) {
	installed, err := LoadTelegram(c.telegramPath())
	if err == nil && !installed.Registered {
		return Telegram{}, os.ErrNotExist
	}
	return installed, err
}

func (c Catalog) telegramPath() string { return filepath.Join(c.Dir, TelegramID+".json") }

func LoadTelegram(path string) (Telegram, error) {
	var installed Telegram
	if err := readManifest(path, &installed); err != nil {
		return Telegram{}, err
	}
	if installed.ID != TelegramID {
		return Telegram{}, errors.New("invalid Telegram add-on manifest ID")
	}
	if err := installed.Settings.Normalize(); err != nil {
		return Telegram{}, err
	}
	return installed, nil
}

func (c Catalog) RegisterTelegram() error {
	installed, err := LoadTelegram(c.telegramPath())
	create := errors.Is(err, os.ErrNotExist)
	if create {
		installed = Telegram{
			Manifest: Manifest{ID: TelegramID, Name: "Telegram Bot Builder", Version: "0.1.0"},
			Settings: telegrambot.Config{Welcome: "Привет! Введите /help, чтобы увидеть доступные команды.", Commands: []telegrambot.Command{}},
		}
	} else if err != nil || installed.Registered {
		return err
	}
	installed.Registered = true
	err = c.writeTelegram(installed, create)
	if create && errors.Is(err, os.ErrExist) {
		_, err = c.Telegram()
	}
	return err
}

func (c Catalog) SaveTelegram(settings telegrambot.Config) (Telegram, error) {
	installed, err := c.Telegram()
	if err != nil {
		return Telegram{}, err
	}
	installed.Settings = settings
	return installed, c.writeTelegram(installed, false)
}

func (c Catalog) writeTelegram(installed Telegram, create bool) error {
	raw, err := json.MarshalIndent(installed, "", "  ")
	if err != nil {
		return err
	}
	if create {
		if err := os.MkdirAll(c.Dir, 0o700); err != nil {
			return err
		}
	}
	file, err := os.CreateTemp(c.Dir, ".addon-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(raw)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	if create {
		return os.Link(file.Name(), c.telegramPath())
	}
	return os.Rename(file.Name(), c.telegramPath())
}

func readManifest(path string, value any) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, MaxManifestSize+1))
	if err != nil {
		return err
	}
	if len(raw) > MaxManifestSize {
		return errors.New("add-on manifest is too large")
	}
	return json.Unmarshal(raw, value)
}
