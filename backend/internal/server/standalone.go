package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"vlesspanel/backend/internal/standalone"
)

func (s *Server) handleInbounds(w http.ResponseWriter, r *http.Request) {
	cfg := s.xray.Configuration()
	var list struct {
		Inbounds []standalone.Inbound `json:"inbounds"`
	}
	if err := json.Unmarshal(cfg.Config, &list); err != nil {
		httpError(w, http.StatusInternalServerError, "invalid stored inbounds")
		return
	}
	if r.URL.Query().Has("summary") {
		writeJSON(w, http.StatusOK, map[string]any{
			"domain": cfg.Domain, "inbounds": list.Inbounds, "choices": s.xray.InboundChoices(list.Inbounds),
		})
		return
	}
	writeJSON(w, http.StatusOK, struct {
		standalone.Configuration
		Inbounds []standalone.Inbound `json:"inbounds"`
		Core     standalone.Status    `json:"core"`
	}{cfg, list.Inbounds, s.xray.Status()})
}

func (s *Server) handleSetInbounds(w http.ResponseWriter, r *http.Request) {
	var cfg standalone.Configuration
	if err := readJSON(w, r, &cfg, 1<<20); err != nil {
		httpError(w, http.StatusBadRequest, "invalid configuration JSON")
		return
	}
	if err := s.xray.SetConfiguration(cfg); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.handleInbounds(w, r)
}

func (s *Server) handleRealityKeys(w http.ResponseWriter, r *http.Request) {
	key, id, err := standalone.GenerateReality()
	if err != nil {
		httpError(w, http.StatusInternalServerError, "could not generate REALITY keys")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"private_key": key, "short_id": id})
}

func (s *Server) handleClients(w http.ResponseWriter, r *http.Request) {
	clients, blocked := s.xray.ClientSnapshot()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"clients": clients, "blocked_ips": blocked})
}

func (s *Server) handleSetIPBlocked(w http.ResponseWriter, r *http.Request) {
	var input struct {
		IP      string `json:"ip"`
		Blocked *bool  `json:"blocked"`
	}
	if err := readJSON(w, r, &input, 4096); err != nil || input.Blocked == nil {
		httpError(w, http.StatusBadRequest, "IP address and blocked status are required")
		return
	}
	s.clientResult(w, r, s.xray.SetIPBlocked(input.IP, *input.Blocked))
}

func (s *Server) handleSaveClient(w http.ResponseWriter, r *http.Request) {
	var input standalone.ClientInput
	if err := readJSON(w, r, &input, 64<<10); err != nil {
		httpError(w, http.StatusBadRequest, "invalid client JSON")
		return
	}
	s.clientResult(w, r, s.xray.SaveClient(r.PathValue("id"), input))
}

func (s *Server) handleClientAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.clientResult(w, r, s.xray.ChangeClient(r.PathValue("id"), action))
	}
}

func (s *Server) clientResult(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, standalone.ErrNotFound):
		httpError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, standalone.ErrClientNameTaken):
		httpError(w, http.StatusConflict, err.Error())
	case err != nil:
		httpError(w, http.StatusBadRequest, err.Error())
	default:
		s.remotes.notify()
		s.handleClients(w, r)
	}
}

func (s *Server) handleSubscription(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Vary", "Accept")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Query().Get("format") != "raw" && acceptsSubscriptionHTML(r.Header.Values("Accept")) {
		s.handleSubscriptionPage(w, r)
		return
	}
	subscription, err := s.xray.CombinedSubscription(r.PathValue("token"), r.Header.Get("X-HWID"))
	links := subscription.Links
	remoteFailed := false
	if err == nil && len(subscription.Nodes) > 0 {
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		remoteLinks, failed := s.syncNodes(ctx, subscription.Nodes, subscription.ClientID, subscription.DeviceID)
		links = append(links, remoteLinks...)
		remoteFailed = failed
	}
	switch {
	case errors.Is(err, standalone.ErrNotFound):
		httpError(w, http.StatusNotFound, "subscription not found")
	case errors.Is(err, standalone.ErrAccess), errors.Is(err, standalone.ErrHWID):
		httpError(w, http.StatusForbidden, err.Error())
	case err != nil || (remoteFailed && len(links) == 0):
		httpError(w, http.StatusServiceUnavailable, "subscription temporarily unavailable")
	case len(links) == 0:
		httpError(w, http.StatusNotFound, "no configured inbound available for this subscription")
	default:
		if details, err := s.xray.SubscriptionDetails(r.PathValue("token")); err == nil {
			w.Header().Set("Profile-Title", "base64:"+base64.StdEncoding.EncodeToString([]byte(details.Title)))
			w.Header().Set("Subscription-Userinfo", subscriptionUserinfo(details))
			if details.RotateUID {
				w.Header().Set("Profile-Update-Interval", "1")
			}
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, base64.StdEncoding.EncodeToString([]byte(strings.Join(links, "\n"))))
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, value any, limit int64) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("only one JSON value is allowed")
	}
	return nil
}
