package server

import (
	"errors"
	"log"
	"net/http"
	"os"

	"vlesspanel/backend/internal/addons"
	"vlesspanel/backend/internal/telegrambot"
)

func (s *Server) handleAddons(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	installed, err := s.addons.List()
	if err != nil {
		log.Printf("read add-ons: %v", err)
		httpError(w, http.StatusInternalServerError, "could not read add-ons")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"addons": installed})
}

func (s *Server) handleTelegramAddon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		installed, err := s.addons.Telegram()
		switch {
		case errors.Is(err, os.ErrNotExist):
			httpError(w, http.StatusNotFound, "Telegram add-on is not installed")
		case err != nil:
			log.Printf("read Telegram add-on: %v", err)
			httpError(w, http.StatusInternalServerError, "could not read Telegram add-on")
		default:
			writeJSON(w, http.StatusOK, installed)
		}
		return
	}
	var settings telegrambot.Config
	if err := readJSON(w, r, &settings, addons.MaxManifestSize); err != nil {
		httpError(w, http.StatusBadRequest, "invalid Telegram add-on settings")
		return
	}
	if err := settings.Normalize(); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	installed, err := s.addons.SaveTelegram(settings)
	if errors.Is(err, os.ErrNotExist) {
		httpError(w, http.StatusNotFound, "Telegram add-on is not installed")
		return
	}
	if err != nil {
		log.Printf("save Telegram add-on: %v", err)
		httpError(w, http.StatusInternalServerError, "could not save Telegram add-on")
		return
	}
	writeJSON(w, http.StatusOK, installed)
}
