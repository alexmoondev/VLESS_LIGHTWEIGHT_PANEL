package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"context"
	"crypto/subtle"

	"golang.org/x/crypto/bcrypt"
)

const SessionCookie = "plp_session"

var ErrInvalidCredentials = errors.New("invalid username or password")

type tokenPayload struct {
	User string `json:"u"`
	Exp  int64  `json:"exp"`
}

// Manager управляет аутентификацией администратора и подписанными сессиями
// (HMAC-SHA256 cookie, stateless).
type Manager struct {
	mu           sync.RWMutex
	username     string
	passwordHash []byte
	envPassword  string
	secret       []byte
	ttl          time.Duration
	secure       bool
}

func NewManager(username, passwordHash, envPassword, secret string, ttl time.Duration, secure bool) *Manager {
	return &Manager{
		username:     username,
		passwordHash: []byte(passwordHash),
		envPassword:  envPassword,
		secret:       []byte(secret),
		ttl:          ttl,
		secure:       secure,
	}
}

// VerifyPassword проверяет текущий пароль администратора (для смены учётных данных).
func (m *Manager) VerifyPassword(pass string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.passwordHash) > 0 {
		return bcrypt.CompareHashAndPassword(m.passwordHash, []byte(pass)) == nil
	}
	return subtle.ConstantTimeCompare([]byte(pass), []byte(m.envPassword)) == 1
}

// Username возвращает текущий логин администратора.
func (m *Manager) Username() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.username
}

// SetCredentials обновляет учётные данные в памяти (вызывается после
// успешной смены логина/пароля; сам вызов подтверждает знание текущего пароля).
func (m *Manager) SetCredentials(username string, passwordHash []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.username = username
	m.passwordHash = passwordHash
}

// Login проверяет учётные данные и возвращает подписанный токен сессии.
func (m *Manager) Login(user, pass string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	userOK := subtle.ConstantTimeCompare([]byte(user), []byte(m.username)) == 1
	if !userOK {
		return "", ErrInvalidCredentials
	}

	var passOK bool
	if len(m.passwordHash) > 0 {
		passOK = bcrypt.CompareHashAndPassword(m.passwordHash, []byte(pass)) == nil
	} else {
		passOK = subtle.ConstantTimeCompare([]byte(pass), []byte(m.envPassword)) == 1
	}
	if !passOK {
		return "", ErrInvalidCredentials
	}
	return m.sign(user)
}

// Sign выдаёт подписанный токен сессии для указанного пользователя.
func (m *Manager) Sign(user string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.sign(user)
}

func (m *Manager) sign(user string) (string, error) {
	payload, err := json.Marshal(tokenPayload{User: user, Exp: time.Now().Add(m.ttl).Unix()})
	if err != nil {
		return "", err
	}
	b64 := base64.RawURLEncoding.EncodeToString(payload)
	return b64 + "." + m.signature(b64), nil
}

func (m *Manager) signature(payload string) string {
	mac := hmac.New(sha256.New, m.secret)
	mac.Write(m.passwordHash)
	if len(m.passwordHash) == 0 {
		mac.Write([]byte(m.envPassword))
	}
	mac.Write([]byte{0})
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// Verify проверяет подпись и срок действия токена, возвращает имя пользователя.
func (m *Manager) Verify(token string) (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	b64, sig, ok := splitToken(token)
	if !ok {
		return "", false
	}
	want := m.signature(b64)
	if !hmac.Equal([]byte(sig), []byte(want)) {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(b64)
	if err != nil {
		return "", false
	}
	var p tokenPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.Exp < time.Now().Unix() || p.User != m.username {
		return "", false
	}
	return p.User, true
}

// splitToken разбивает "payload.signature" на части.
func splitToken(s string) (payload, sig string, ok bool) {
	for i := 0; i < len(s); i++ {
		if s[i] == '.' {
			return s[:i], s[i+1:], true
		}
	}
	return "", "", false
}

// --- HTTP ---

type ctxKey int

const userKey ctxKey = 1

// Require — middleware: пропускает только запросы с валидной сессией.
func (m *Manager) Require(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(SessionCookie)
		if err != nil {
			unauthorized(w)
			return
		}
		user, ok := m.Verify(c.Value)
		if !ok {
			unauthorized(w)
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), userKey, user)))
	}
}

// RequireAPI accepts either a browser session or an explicitly supplied Bearer key.
func (m *Manager) RequireAPI(validKey func(string) bool) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		session := m.Require(next)
		bearer := m.RequireBearer(validKey, next)
		return func(w http.ResponseWriter, r *http.Request) {
			if len(r.Header.Values("Authorization")) == 0 {
				session(w, r)
				return
			}
			bearer(w, r)
		}
	}
}

func (m *Manager) RequireBearer(validKey func(string) bool, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		headers := r.Header.Values("Authorization")
		if len(headers) == 1 {
			scheme, token, ok := strings.Cut(headers[0], " ")
			if ok && strings.EqualFold(scheme, "Bearer") && validKey(strings.TrimSpace(token)) {
				next(w, r.WithContext(context.WithValue(r.Context(), userKey, m.Username())))
				return
			}
		}
		unauthorized(w)
	}
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	w.Write([]byte(`{"error":"unauthorized"}`))
}

func (m *Manager) HandleLogin(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "invalid json")
		return
	}
	token, err := m.Login(req.Username, req.Password)
	if err != nil {
		httpError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	m.SetSessionCookie(w, r, token, int(m.ttl.Seconds()))
	writeJSON(w, http.StatusOK, map[string]string{"username": req.Username})
}

func (m *Manager) SetSessionCookie(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   m.secure || r.TLS != nil,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
}

func (m *Manager) HandleLogout(w http.ResponseWriter, r *http.Request) {
	m.SetSessionCookie(w, r, "", -1)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (m *Manager) HandleMe(w http.ResponseWriter, r *http.Request) {
	user, _ := r.Context().Value(userKey).(string)
	writeJSON(w, http.StatusOK, map[string]string{"username": user})
}

func httpError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}
