// Package server: маршруты API и раздача встроенного фронтенда.
package server

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"time"

	"vlesspanel/backend/internal/auth"
	"vlesspanel/backend/internal/config"
	"vlesspanel/backend/internal/stats"

	"golang.org/x/crypto/bcrypt"
)

type Server struct {
	cfg   *config.Config
	auth  *auth.Manager
	stats *stats.Collector
	mux   *http.ServeMux
}

func New(cfg *config.Config, dist embed.FS) *Server {
	s := &Server{
		cfg:   cfg,
		auth:  auth.NewManager(cfg.AdminUsername, cfg.AdminPasswordHash, cfg.AdminPasswordEnv, cfg.SessionSecret, time.Duration(cfg.SessionTTLHours)*time.Hour),
		stats: stats.NewCollector(),
	}
	s.routes(dist)
	return s
}

// Run запускает сборщик метрик и HTTP-сервер.
func (s *Server) Run() error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.stats.Run(ctx)

	log.Printf("VLESS Panel listening on %s", s.cfg.Listen)
	srv := &http.Server{
		Addr:              s.cfg.Listen,
		Handler:           logMiddleware(s.mux),
		ReadHeaderTimeout: 10 * time.Second,
	}
	return srv.ListenAndServe()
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
	mux.HandleFunc("GET /api/stats/system", s.auth.Require(s.handleStats))

	// Заглушки под будущие разделы (Standalone)
	mux.HandleFunc("GET /api/nodes", s.auth.Require(s.handleNodes))
	mux.HandleFunc("GET /api/inbounds", s.auth.Require(s.handleEmptyList("inbounds")))
	mux.HandleFunc("GET /api/clients", s.auth.Require(s.handleEmptyList("clients")))
	mux.HandleFunc("GET /api/settings", s.auth.Require(s.handleSettings))

	mux.Handle("/", spaHandler(dist))
	s.mux = mux
}

// --- Обработчики ---

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.stats.Snapshot())
}

// handleCredentials меняет логин и/или пароль администратора.
// Требует текущий пароль; новая учётная запись сохраняется в config.json,
// после чего клиенту выдаётся свежая сессия с новым логином.
func (s *Server) handleCredentials(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CurrentPassword string  `json:"current_password"`
		NewUsername     *string `json:"new_username"`
		NewPassword     *string `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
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
	hash, err := bcrypt.GenerateFromPassword([]byte(newPass), bcrypt.DefaultCost)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "hash error")
		return
	}

	s.cfg.AdminUsername = newUser
	s.cfg.AdminPasswordHash = string(hash)
	if err := s.cfg.Save(); err != nil {
		httpError(w, http.StatusInternalServerError, "save config: "+err.Error())
		return
	}
	s.auth.SetCredentials(newUser, hash)

	// Перевыпускаем сессию с новым логином, чтобы пользователя не разлогинило.
	token, err := s.auth.Sign(newUser)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "session error")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int((time.Duration(s.cfg.SessionTTLHours) * time.Hour).Seconds()),
	})
	writeJSON(w, http.StatusOK, map[string]string{"username": newUser})
}

// handleNodes: пока Standalone — единственная локальная нода.
func (s *Server) handleNodes(w http.ResponseWriter, r *http.Request) {
	snap := s.stats.Snapshot()
	node := map[string]any{
		"id":        "local",
		"name":      snap.Hostname,
		"type":      "standalone",
		"status":    "online",
		"host":      "127.0.0.1",
		"cpu_model": snap.CPUModel,
		"cpu_cores": snap.CPUCores,
		"os":        snap.OSName,
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": []any{node}})
}

func (s *Server) handleEmptyList(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{kind: []any{}, "note": "Standalone: раздел будет реализован позднее"})
	}
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"panel": map[string]any{
			"name":           "VLESS Panel",
			"listen":         s.cfg.Listen,
			"admin_username": s.cfg.AdminUsername,
		},
		"xray": map[string]any{
			"installed": false,
			"version":   "",
		},
	})
}

// --- Раздача SPA (встроенный фронтенд) ---

func spaHandler(dist embed.FS) http.HandlerFunc {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		log.Fatalf("embed dist: %v", err)
	}
	fileServer := http.FileServer(http.FS(sub))

	return func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			r.URL.Path = strings.TrimSuffix(r.URL.Path, "/")
		}
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" {
			path = "index.html"
		}
		// Нет такого файла — отдаём index.html (SPA-роутинг)
		if _, err := fs.Stat(sub, path); err != nil {
			data, rerr := fs.ReadFile(sub, "index.html")
			if rerr != nil {
				http.Error(w, "Frontend is not built: run `npm run build` in frontend/", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(data)
			return
		}
		fileServer.ServeHTTP(w, r)
	}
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
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}
