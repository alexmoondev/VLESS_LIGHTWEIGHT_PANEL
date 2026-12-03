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
const MaxTelegramManifestSize = 8 << 20

var addonID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

type Manifest struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	UI      string `json:"ui,omitempty"`
}

type Telegram struct {
	Manifest
	Registered    bool               `json:"registered,omitempty"`
	SetupRequired bool               `json:"setup_required,omitempty"`
	SetupRevision string             `json:"setup_revision,omitempty"`
	BotUsername   string             `json:"bot_username,omitempty"`
	BotToken      string             `json:"bot_token,omitempty"`
	PanelKey      string             `json:"panel_key,omitempty"`
	PanelOrigin   string             `json:"panel_origin,omitempty"`
	PanelHost     string             `json:"panel_host,omitempty"`
	Settings      telegrambot.Config `json:"settings"`
}

type Catalog struct {
	Dir string
}

func (m Manifest) valid(id string) bool {
	return m.ID == id && strings.TrimSpace(m.Name) != "" && strings.TrimSpace(m.Version) != ""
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
		limit := int64(MaxManifestSize)
		if id == TelegramID {
			limit = MaxTelegramManifestSize
		}
		if err := readManifestLimit(filepath.Join(c.Dir, entry.Name()), &metadata, limit); err != nil {
			return nil, fmt.Errorf("read add-on %s: %w", id, err)
		}
		manifest := metadata.Manifest
		if !manifest.valid(id) {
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
	if err := readManifestLimit(path, &installed, MaxTelegramManifestSize); err != nil {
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
			Manifest:      Manifest{ID: TelegramID, Name: "Telegram Bot Builder", Version: "0.1.0"},
			SetupRequired: true,
			Settings:      telegrambot.Config{Welcome: "Привет! Введите /help, чтобы увидеть доступные команды.", Commands: []telegrambot.Command{}, Shop: &telegrambot.Shop{TrialHours: 24}},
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

func (c Catalog) SaveTelegramSetup(installed Telegram) error {
	return c.writeTelegram(installed, false)
}

func (c Catalog) writeTelegram(installed Telegram, create bool) error {
	raw, err := json.MarshalIndent(installed, "", "  ")
	if err != nil {
		return err
	}
	if len(raw) > MaxTelegramManifestSize {
		return errors.New("Telegram settings exceed the size limit")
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

func readManifestLimit(path string, value any, limit int64) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return decodeManifestLimit(file, value, limit)
}

func decodeManifest(reader io.Reader, value any) error {
	return decodeManifestLimit(reader, value, MaxManifestSize)
}

func decodeManifestLimit(reader io.Reader, value any, limit int64) error {
	raw, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return err
	}
	if int64(len(raw)) > limit {
		return errors.New("add-on manifest is too large")
	}
	return json.Unmarshal(raw, value)
}
