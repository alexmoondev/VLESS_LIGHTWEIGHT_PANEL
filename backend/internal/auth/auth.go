package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"context"
	"crypto/subtle"

	"golang.org/x/crypto/bcrypt"
)

const sessionCookie = "plp_session"

var ErrInvalidCredentials = errors.New("invalid username or password")

type tokenPayload struct {
	User string `json:"u"`
	Exp  int64  `json:"exp"`
}

// Manager управляет аутентификацией администратора и подписанными сессиями
// (HMAC-SHA256 cookie, stateless).
type Manager struct {
	username     string
	passwordHash []byte
	envPassword  string
	secret       []byte
	ttl          time.Duration
}

func NewManager(username, passwordHash, envPassword, secret string, ttl time.Duration) *Manager {
	return &Manager{
		username:     username,
		passwordHash: []byte(passwordHash),
		envPassword:  envPassword,
		secret:       []byte(secret),
		ttl:          ttl,
	}
}

// Login проверяет учётные данные и возвращает подписанный токен сессии.
func (m *Manager) Login(user, pass string) (string, error) {
	userOK := subtle.ConstantTimeCompare([]byte(user), []byte(m.username)) == 1
	if !userOK {
		return "", ErrInvalidCredentials
	}

	var passOK bool
	if m.envPassword != "" {
		passOK = subtle.ConstantTimeCompare([]byte(pass), []byte(m.envPassword)) == 1
	} else {
		passOK = bcrypt.CompareHashAndPassword(m.passwordHash, []byte(pass)) == nil
	}
	if !passOK {
		return "", ErrInvalidCredentials
	}
	return m.sign(user)
}

func (m *Manager) sign(user string) (string, error) {
	payload, err := json.Marshal(tokenPayload{User: user, Exp: time.Now().Add(m.ttl).Unix()})
	if err != nil {
		return "", err
	}
	b64 := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(b64))
	return b64 + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

// Verify проверяет подпись и срок действия токена, возвращает имя пользователя.
func (m *Manager) Verify(token string) (string, bool) {
	b64, sig, ok := splitToken(token)
	if !ok {
		return "", false
	}
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(b64))
	want := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(want)) {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(b64)
	if err != nil {
		return "", false
	}
	var p tokenPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.Exp < time.Now().Unix() {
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
		c, err := r.Cookie(sessionCookie)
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

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	w.Write([]byte(`{"error":"unauthorized"}`))
}

func (m *Manager) HandleLogin(w http.ResponseWriter, r *http.Request) {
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
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(m.ttl.Seconds()),
	})
	writeJSON(w, http.StatusOK, map[string]string{"username": m.username})
}

func (m *Manager) HandleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		MaxAge:   -1,
	})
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
