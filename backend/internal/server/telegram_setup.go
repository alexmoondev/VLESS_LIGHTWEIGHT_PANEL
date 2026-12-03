package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"vlesspanel/backend/internal/addons"
	"vlesspanel/backend/internal/standalone"
	"vlesspanel/backend/internal/telegrambot"
)

func telegramView(installed addons.Telegram) addons.Telegram {
	stripTelegramSecrets(installed.Settings.Shop)
	installed.BotToken = ""
	installed.PanelKey = ""
	installed.PanelOrigin = ""
	installed.PanelHost = ""
	installed.SetupRevision = ""
	return installed
}

func (s *Server) handleTelegramSetup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request struct {
		Token string `json:"token"`
	}
	if err := readJSON(w, r, &request, 1024); err != nil || strings.TrimSpace(request.Token) == "" {
		httpError(w, http.StatusBadRequest, "enter a Telegram bot token")
		return
	}
	token := strings.TrimSpace(request.Token)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	username, err := telegrambot.CheckToken(ctx, token)
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.telegramMu.Lock()
	defer s.telegramMu.Unlock()
	installed, err := s.addons.Telegram()
	if errors.Is(err, os.ErrNotExist) {
		httpError(w, http.StatusNotFound, "Telegram add-on is not installed")
		return
	}
	if err != nil {
		httpError(w, http.StatusInternalServerError, "could not load Telegram settings")
		return
	}
	key, created := installed.PanelKey, ""
	if !s.xray.ValidTelegramTrialKey(key) {
		record, value, err := s.xray.CreateScopedAPIKey("Telegram bot add-on", standalone.TelegramTrialScope)
		if err != nil {
			httpError(w, http.StatusConflict, "could not provision Telegram panel access: "+err.Error())
			return
		}
		key, created = value, record.ID
	}
	installed.BotToken = token
	installed.BotUsername = username
	installed.PanelKey = key
	installed.PanelOrigin = s.telegramLocalOrigin()
	settings := s.xray.PanelSettings()
	if settings.DomainOnly && strings.HasPrefix(installed.PanelOrigin, "http://") {
		installed.PanelHost = settings.Domain
	}
	installed.SetupRequired = true
	installed.SetupRevision = rand.Text()
	if err := s.addons.SaveTelegramSetup(installed); err != nil {
		if created != "" {
			_ = s.xray.RevokeAPIKey(created)
		}
		httpError(w, http.StatusInternalServerError, "could not save Telegram setup")
		return
	}
	writeJSON(w, http.StatusOK, telegramView(installed))
}

func (s *Server) handleTelegramReady(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Username string `json:"username"`
		Revision string `json:"revision"`
	}
	if err := readJSON(w, r, &request, 1024); err != nil || request.Username == "" {
		httpError(w, http.StatusBadRequest, "invalid bot identity")
		return
	}
	s.telegramMu.Lock()
	defer s.telegramMu.Unlock()
	installed, err := s.addons.Telegram()
	if err != nil || installed.BotToken == "" || !strings.EqualFold(installed.BotUsername, request.Username) || installed.SetupRevision != request.Revision ||
		subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+installed.PanelKey)) != 1 {
		httpError(w, http.StatusConflict, "this setup is no longer active")
		return
	}
	if installed.SetupRequired {
		installed.SetupRequired = false
		if err := s.addons.SaveTelegramSetup(installed); err != nil {
			httpError(w, http.StatusInternalServerError, "could not confirm Telegram startup")
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) telegramLocalOrigin() string {
	settings := s.xray.PanelSettings()
	if settings.DirectHTTPS {
		return s.telegramOrigin(nil)
	}
	host, port, err := net.SplitHostPort(s.cfg.Listen)
	if err != nil {
		return ""
	}
	ip := net.ParseIP(host)
	if ip != nil && !ip.IsUnspecified() && !ip.IsLoopback() {
		return ""
	}
	if ip != nil && ip.IsLoopback() {
		return "http://" + net.JoinHostPort(host, port)
	}
	return "http://" + net.JoinHostPort("127.0.0.1", port)
}
