package server

import (
	"errors"
	"log"
	"net/http"
	"os"
	"time"

	"vlesspanel/backend/internal/addons"
	"vlesspanel/backend/internal/standalone"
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

func (s *Server) handleAddonPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	page, err := s.addons.Page(r.PathValue("id"))
	switch {
	case errors.Is(err, os.ErrNotExist):
		http.NotFound(w, r)
	case err != nil:
		log.Printf("read add-on page: %v", err)
		httpError(w, http.StatusInternalServerError, "could not load add-on page")
	default:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "sandbox allow-scripts; default-src 'none'; "+
			"script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; "+
			"base-uri 'none'; form-action 'none'; frame-ancestors 'self'")
		_, _ = w.Write(page)
	}
}

func (s *Server) handleTelegramTrial(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request struct {
		TelegramUserID int64 `json:"telegram_user_id"`
	}
	if err := readJSON(w, r, &request, 1024); err != nil || request.TelegramUserID <= 0 {
		httpError(w, http.StatusBadRequest, "invalid Telegram user ID")
		return
	}
	addon, err := s.addons.Telegram()
	if errors.Is(err, os.ErrNotExist) || (err == nil && addon.Settings.Shop == nil) {
		httpError(w, http.StatusNotFound, "Telegram shop is not enabled")
		return
	}
	if err != nil {
		log.Printf("read Telegram shop: %v", err)
		httpError(w, http.StatusInternalServerError, "could not read Telegram shop")
		return
	}
	shop := addon.Settings.Shop
	origin := s.telegramOrigin(shop)
	if origin == "" {
		httpError(w, http.StatusConflict, "configure the public subscription address")
		return
	}
	trial, err := s.xray.GrantTelegramTrial(request.TelegramUserID, telegramClientInput(shop, telegrambot.Plan{}), time.Duration(shop.TrialHours)*time.Hour)
	switch {
	case errors.Is(err, standalone.ErrTrialUsed):
		httpError(w, http.StatusGone, err.Error())
	case errors.Is(err, standalone.ErrTrialUnavailable):
		httpError(w, http.StatusConflict, err.Error())
	case err != nil:
		log.Printf("grant Telegram trial: %v", err)
		httpError(w, http.StatusInternalServerError, "could not grant trial")
	default:
		s.remotes.notify()
		trial.Subscription = origin + trial.Subscription
		writeJSON(w, http.StatusOK, trial)
	}
}

func (s *Server) handleTelegramPreview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request struct {
		Script string `json:"script"`
		Text   string `json:"text"`
	}
	if err := readJSON(w, r, &request, 32768); err != nil || len(request.Text) > 16000 {
		httpError(w, http.StatusBadRequest, "invalid Telegram preview")
		return
	}
	reply, err := telegrambot.PreviewScript(r.Context(), request.Script, request.Text)
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"reply": reply})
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
			writeJSON(w, http.StatusOK, telegramView(installed))
		}
		return
	}
	var settings telegrambot.Config
	if err := readJSON(w, r, &settings, addons.MaxTelegramManifestSize); err != nil {
		httpError(w, http.StatusBadRequest, "invalid Telegram add-on settings")
		return
	}
	s.telegramMu.Lock()
	defer s.telegramMu.Unlock()
	prior, err := s.addons.Telegram()
	if err == nil {
		mergeTelegramSecrets(settings.Shop, prior.Settings.Shop)
		if settings.Shop != nil && prior.Settings.Shop != nil && settings.Shop.SubscriptionOrigin == "" {
			settings.Shop.SubscriptionOrigin = prior.Settings.Shop.SubscriptionOrigin
		}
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
	writeJSON(w, http.StatusOK, telegramView(installed))
}
