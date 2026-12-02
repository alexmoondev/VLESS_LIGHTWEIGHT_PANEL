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
	Settings telegrambot.Config `json:"settings"`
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
		var manifest Manifest
		if err := readManifest(filepath.Join(c.Dir, entry.Name()), &manifest); err != nil {
			return nil, fmt.Errorf("read add-on %s: %w", id, err)
		}
		if manifest.ID != id || strings.TrimSpace(manifest.Name) == "" || strings.TrimSpace(manifest.Version) == "" {
			return nil, fmt.Errorf("invalid manifest for add-on %s", id)
		}
		installed = append(installed, manifest)
	}
	return installed, nil
}

func (c Catalog) Telegram() (Telegram, error) {
	return LoadTelegram(filepath.Join(c.Dir, TelegramID+".json"))
}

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

func (c Catalog) SaveTelegram(settings telegrambot.Config) (Telegram, error) {
	installed := Telegram{
		Manifest: Manifest{ID: TelegramID, Name: "Telegram Bot Builder", Version: "0.1.0"},
		Settings: settings,
	}
	raw, err := json.MarshalIndent(installed, "", "  ")
	if err != nil {
		return Telegram{}, err
	}
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		return Telegram{}, err
	}
	file, err := os.CreateTemp(c.Dir, ".addon-*")
	if err != nil {
		return Telegram{}, err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(raw)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return Telegram{}, err
	}
	if err := os.Rename(file.Name(), filepath.Join(c.Dir, TelegramID+".json")); err != nil {
		return Telegram{}, err
	}
	return installed, nil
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
