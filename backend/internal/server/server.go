// Package server: маршруты API и раздача встроенного фронтенда.
package server

import (
	"context"
	"crypto/tls"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"vlesspanel/backend/internal/addons"
	"vlesspanel/backend/internal/auth"
	"vlesspanel/backend/internal/config"
	"vlesspanel/backend/internal/standalone"
	"vlesspanel/backend/internal/stats"

	"golang.org/x/crypto/bcrypt"
)

var ErrRestart = errors.New("panel restart requested")

type Server struct {
	restart       chan struct{}
	restartOnce   sync.Once
	cfg           *config.Config
	addons        addons.Catalog
	auth          *auth.Manager
	stats         *stats.Collector
	mux           http.Handler
	xray          *standalone.Manager
	remotes       *remoteNodes
	ipGeo         geoResolver
	credentialsMu sync.Mutex
	telegramMu    sync.Mutex
	tlsConfig     *tls.Config
}

func New(cfg *config.Config, dist embed.FS) (*Server, error) {
	statePath := cfg.StatePath
	if statePath == "" {
		statePath = filepath.Join(filepath.Dir(cfg.Path), "panel-state.json")
	}
	xray, err := standalone.New(statePath, cfg.PanelDomain, cfg.XrayBinary)
	if err != nil {
		return nil, err
	}
	s := &Server{
		cfg: cfg, restart: make(chan struct{}),
		addons:  addons.Catalog{Dir: filepath.Join(filepath.Dir(statePath), "addons")},
		auth:    auth.NewManager(cfg.AdminUsername, cfg.AdminPasswordHash, cfg.AdminPasswordEnv, cfg.SessionSecret, time.Duration(cfg.SessionTTLHours)*time.Hour, cfg.SecureCookies),
		stats:   stats.NewCollector(),
		xray:    xray,
		remotes: newRemoteNodes(),
	}
	panel := xray.PanelSettings()
	if (cfg.SecureCookies || panel.DirectHTTPS) && (cfg.UsesDefaultPassword() || s.auth.VerifyPassword("admin123")) {
		return nil, errors.New("set a unique administrator password before enabling HTTPS or secure cookies")
	}
	if panel.DirectHTTPS {
		cert, err := loadPanelCertificate(panel)
		if err != nil {
			return nil, err
		}
		s.tlsConfig = &tls.Config{Certificates: []tls.Certificate{cert}}
	}
	s.routes(dist)
	return s, nil
}

// Run запускает сборщик метрик и HTTP-сервер.
func (s *Server) Run(ctx context.Context) error {
	listener, err := net.Listen("tcp", s.cfg.Listen)
	if err != nil {
		return err
	}
	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.stats.Run(runCtx)
	nodesDone := make(chan struct{})
	go func() {
		defer close(nodesDone)
		s.runRemoteNodes(runCtx)
	}()
	coreDone := make(chan struct{})
	go func() {
		defer close(coreDone)
		s.xray.Run(runCtx)
	}()

	log.Printf("VLESS Panel listening on %s", s.cfg.Listen)
	srv := &http.Server{
		Addr:              s.cfg.Listen,
		Handler:           logMiddleware(http.NewCrossOriginProtection().Handler(s.mux)),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       60 * time.Second,
		TLSConfig:         s.tlsConfig,
	}
	shutdownDone := make(chan struct{})
	shutdownCtx, requestShutdown := context.WithCancel(ctx)
	defer requestShutdown()
	go func() {
		defer close(shutdownDone)
		select {
		case <-shutdownCtx.Done():
		case <-s.restart:
		}
		shutdown, stop := context.WithTimeout(context.Background(), 20*time.Second)
		defer stop()
		if err := srv.Shutdown(shutdown); err != nil {
			_ = srv.Close()
		}
	}()
	if s.tlsConfig != nil {
		err = srv.ServeTLS(listener, "", "")
	} else {
		err = srv.Serve(listener)
	}
	requestShutdown()
	<-shutdownDone
	cancel()
	<-coreDone
	<-nodesDone
	if errors.Is(err, http.ErrServerClosed) {
		select {
		case <-s.restart:
			return ErrRestart
		default:
		}
		return nil
	}
	return err
}

func (s *Server) routes(dist embed.FS) {
	mux := http.NewServeMux()

	// Публичные
	mux.HandleFunc("POST /api/auth/login", s.auth.HandleLogin)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// Только с валидной сессией
	mux.HandleFunc("POST /api/auth/logout", s.auth.Require(s.auth.HandleLogout))
	mux.HandleFunc("GET /api/auth/me", s.auth.Require(s.auth.HandleMe))
	mux.HandleFunc("POST /api/auth/credentials", s.auth.Require(s.handleCredentials))
	mux.HandleFunc("GET /api/keys", s.auth.Require(s.handleAPIKeys))
	mux.HandleFunc("POST /api/keys", s.auth.Require(s.handleCreateAPIKey))
	mux.HandleFunc("DELETE /api/keys/{id}", s.auth.Require(s.handleRevokeAPIKey))
	mux.HandleFunc("GET /api/addons", s.auth.Require(s.handleAddons))
	mux.HandleFunc("GET /api/addons/{id}/page", s.auth.Require(s.handleAddonPage))
	mux.HandleFunc("GET /api/addons/telegram-bot", s.auth.Require(s.handleTelegramAddon))
	mux.HandleFunc("PUT /api/addons/telegram-bot", s.auth.Require(s.handleTelegramAddon))
	mux.HandleFunc("POST /api/addons/telegram-bot/ready", s.auth.RequireBearer(s.xray.ValidTelegramTrialKey, s.handleTelegramReady))
	mux.HandleFunc("POST /api/addons/telegram-bot/setup", s.auth.Require(s.handleTelegramSetup))
	mux.HandleFunc("POST /api/addons/telegram-bot/preview", s.auth.Require(s.handleTelegramPreview))
	mux.HandleFunc("POST /api/addons/telegram-bot/gateways/{action}", s.auth.RequireBearer(s.xray.ValidTelegramTrialKey, s.handleTelegramGateway))
	mux.HandleFunc("POST /api/addons/telegram-bot/stars/{action}", s.auth.RequireBearer(s.xray.ValidTelegramTrialKey, s.handleTelegramStars))
	mux.HandleFunc("POST /api/addons/telegram-bot/trial", s.auth.RequireBearer(s.xray.ValidTelegramTrialKey, s.handleTelegramTrial))

	requireAPI := s.auth.RequireAPI(s.xray.ValidAPIKey)
	mux.HandleFunc("GET /api/stats/system", requireAPI(s.handleStats))

	mux.HandleFunc("GET /api/nodes", requireAPI(s.handleNodes))
	mux.HandleFunc("POST /api/nodes", requireAPI(s.handleAddNode))
	mux.HandleFunc("DELETE /api/nodes/{id}", requireAPI(s.handleRemoveNode))
	mux.HandleFunc("PUT /api/nodes/{id}/port", s.auth.Require(s.handleNodePort))
	mux.HandleFunc("PUT /api/nodes/{id}/xhttp-port", s.auth.Require(s.handleNodeXHTTPPort))
	mux.HandleFunc("GET /api/nodes/{id}/inbounds", requireAPI(s.handleNodeConfiguration))
	mux.HandleFunc("PUT /api/nodes/{id}/inbounds", requireAPI(s.handleNodeConfiguration))
	mux.HandleFunc("GET /api/inbounds", requireAPI(s.handleInbounds))
	mux.HandleFunc("PUT /api/inbounds", requireAPI(s.handleSetInbounds))
	mux.HandleFunc("POST /api/inbounds/reality", requireAPI(s.handleRealityKeys))
	mux.HandleFunc("GET /api/clients", requireAPI(s.handleClients))
	mux.HandleFunc("POST /api/clients", requireAPI(s.handleSaveClient))
	mux.HandleFunc("PUT /api/clients/{id}", requireAPI(s.handleSaveClient))
	mux.HandleFunc("DELETE /api/clients/{id}", requireAPI(s.handleClientAction("delete")))
	mux.HandleFunc("POST /api/clients/{id}/reset-traffic", requireAPI(s.handleClientAction("traffic")))
	mux.HandleFunc("PUT /api/clients/blocked-ip", requireAPI(s.handleSetIPBlocked))
	mux.HandleFunc("GET /api/dashboard/ips", requireAPI(s.handleDashboardIPs))
	mux.HandleFunc("PUT /api/dashboard/ips/{id}/block", requireAPI(s.handleBlockIPGroup))
	mux.HandleFunc("PUT /api/dashboard/country-blocks", requireAPI(s.handleCountryBlocks))
	mux.HandleFunc("POST /api/dashboard/ips/{id}/geo", requireAPI(s.handleScanIPGeo))
	mux.HandleFunc("POST /api/clients/{id}/reset-devices", requireAPI(s.handleClientAction("devices")))
	mux.HandleFunc("GET /sub/{token}", s.handleSubscription)
	mux.HandleFunc("GET /api/branding", s.handleBranding)
	mux.HandleFunc("PUT /api/branding", requireAPI(s.handleSetBranding))
	mux.HandleFunc("GET /api/settings/self-sni", requireAPI(s.handleSelfSNISettings))
	mux.HandleFunc("PUT /api/settings/self-sni", requireAPI(s.handleSelfSNISettings))
	mux.HandleFunc("GET /api/settings/subscription", requireAPI(s.handleSubscriptionSettings))
	mux.HandleFunc("PUT /api/settings/subscription", requireAPI(s.handleSubscriptionSettings))
	mux.HandleFunc("GET /api/inbounds/external", requireAPI(s.handleExternalInbounds))
	mux.HandleFunc("PUT /api/inbounds/external", requireAPI(s.handleExternalInbounds))
	mux.HandleFunc("POST /api/inbounds/external/import", requireAPI(s.handleImportExternal))
	mux.HandleFunc("GET /api/settings", requireAPI(s.handleSettings))
	mux.HandleFunc("PUT /api/settings", requireAPI(s.handleSetSettings))
	mux.HandleFunc("PUT /api/settings/port", s.auth.Require(s.handlePanelPort))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		httpError(w, http.StatusNotFound, "endpoint not found")
	})

	mux.HandleFunc("POST /api/settings/restart", requireAPI(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusAccepted, map[string]bool{"restarting": true})
		s.restartOnce.Do(func() { close(s.restart) })
	}))
	mux.HandleFunc("GET /{$}", s.handleSelfSNI)
	mux.Handle("GET /panel/", http.StripPrefix("/panel", spaHandler(dist)))
	s.mux = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panel := s.xray.PanelSettings()
		if panel.DomainOnly {
			host := r.Host
			if name, _, err := net.SplitHostPort(host); err == nil {
				host = name
			}
			matches := func(name string) bool {
				return strings.EqualFold(strings.TrimSuffix(name, "."), panel.Domain)
			}
			if !matches(host) || (r.TLS != nil && !matches(r.TLS.ServerName)) {
				http.NotFound(w, r)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

// --- Обработчики ---

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.stats.Snapshot())
}

// handleCredentials меняет логин и/или пароль администратора.
// Требует текущий пароль; новая учётная запись сохраняется в config.json,
// после чего клиенту выдаётся свежая сессия с новым логином.
func (s *Server) handleCredentials(w http.ResponseWriter, r *http.Request) {
	s.credentialsMu.Lock()
	defer s.credentialsMu.Unlock()
	var req struct {
		CurrentPassword string  `json:"current_password"`
		NewUsername     *string `json:"new_username"`
		NewPassword     *string `json:"new_password"`
	}
	if err := readJSON(w, r, &req, 8192); err != nil {
		httpError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if !s.auth.VerifyPassword(req.CurrentPassword) {
		httpError(w, http.StatusForbidden, "wrong current password")
		return
	}

	newUser := strings.TrimSpace(s.auth.Username())
	if req.NewUsername != nil && strings.TrimSpace(*req.NewUsername) != "" {
		if len(strings.TrimSpace(*req.NewUsername)) < 3 {
			httpError(w, http.StatusBadRequest, "username too short (min 3)")
			return
		}
		newUser = strings.TrimSpace(*req.NewUsername)
	}

	newPass := req.CurrentPassword
	if req.NewPassword != nil && *req.NewPassword != "" {
		newPass = *req.NewPassword
	}
	if len(newPass) < 6 {
		httpError(w, http.StatusBadRequest, "password too short (min 6)")
		return
	}
	if newPass == "admin123" && (s.cfg.SecureCookies || s.tlsConfig != nil || s.xray.PanelSettings().DirectHTTPS) {
		httpError(w, http.StatusBadRequest, "choose a unique administrator password")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPass), bcrypt.DefaultCost)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "hash error")
		return
	}

	cfg := *s.cfg
	cfg.AdminUsername = newUser
	cfg.AdminPasswordHash = string(hash)
	if err := cfg.Save(); err != nil {
		httpError(w, http.StatusInternalServerError, "save config: "+err.Error())
		return
	}
	s.cfg.AdminUsername = cfg.AdminUsername
	s.cfg.AdminPasswordHash = cfg.AdminPasswordHash
	s.auth.SetCredentials(newUser, hash)

	// Перевыпускаем сессию с новым логином, чтобы пользователя не разлогинило.
	token, err := s.auth.Sign(newUser)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "session error")
		return
	}
	s.auth.SetSessionCookie(w, r, token, s.cfg.SessionTTLHours*3600)
	writeJSON(w, http.StatusOK, map[string]string{"username": newUser})
}

func (s *Server) handleNodes(w http.ResponseWriter, r *http.Request) {
	snap := s.stats.Snapshot()
	status := s.xray.Status()
	node := map[string]any{
		"id":        "local",
		"name":      snap.Hostname,
		"type":      "standalone",
		"status":    status.State,
		"error":     status.Error,
		"host":      "127.0.0.1",
		"cpu_model": snap.CPUModel,
		"cpu_cores": snap.CPUCores,
		"os":        snap.OSName,
	}
	nodes := []any{node}
	for _, remote := range s.xray.Nodes() {
		status := standalone.Status{State: "unconfigured"}
		if value, ok := s.remotes.health.Load(remote.ID); ok {
			status = value.(standalone.Status)
		}
		nodes = append(nodes, map[string]any{
			"id": remote.ID, "name": remote.Name, "type": "remote", "host": remote.Origin,
			"status": status.State, "error": status.Error, "inbound_count": len(remote.Catalog),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes})
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"panel": struct {
			standalone.PanelSettings
			Name          string `json:"name"`
			Listen        string `json:"listen"`
			AdminUsername string `json:"admin_username"`
			HTTPSActive   bool   `json:"https_active"`
			PublicPort    int    `json:"public_port,omitempty"`
		}{
			PanelSettings: s.xray.PanelSettings(),
			Name:          s.xray.PanelName(), Listen: s.cfg.Listen, AdminUsername: s.auth.Username(),
			HTTPSActive: s.tlsConfig != nil,
			PublicPort:  readPublicPort().Port,
		},
		"xray": s.xray.Status(),
	})
}

// --- Раздача SPA (встроенный фронтенд) ---

func spaHandler(dist embed.FS) http.HandlerFunc {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		log.Fatalf("embed dist: %v", err)
	}
	return http.FileServerFS(sub).ServeHTTP
}

// --- Утилиты ---

func logMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		next.ServeHTTP(rec, r)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			log.Printf("%s %s -> %d (%s)", r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Millisecond))
		}
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func httpError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}
