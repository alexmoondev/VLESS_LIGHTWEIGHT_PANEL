package standalone

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrAPIKeyName     = errors.New("key name must be a single line of 1–80 characters")
	ErrAPIKeyLimit    = errors.New("API key limit reached")
	ErrAPIKeyNotFound = errors.New("API key not found")
	ErrAPIKeyScope    = errors.New("invalid API key scope")
)

type APIKey struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	Scope     string    `json:"scope,omitempty"`
}

type storedAPIKey struct {
	APIKey
	Hash string `json:"hash"`
}

const apiKeyPrefix = "ezx_"
const TelegramTrialScope = "telegram_trial"

func apiKeyHash(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func (m *Manager) APIKeys() []APIKey {
	m.mu.Lock()
	defer m.mu.Unlock()
	keys := make([]APIKey, 0, len(m.state.APIKeys))
	for _, key := range m.state.APIKeys {
		keys = append(keys, key.APIKey)
	}
	return keys
}

func (m *Manager) CreateScopedAPIKey(name, scope string) (APIKey, string, error) {
	if scope != "" && scope != TelegramTrialScope {
		return APIKey{}, "", ErrAPIKeyScope
	}
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 || strings.ContainsFunc(name, unicode.IsControl) {
		return APIKey{}, "", ErrAPIKeyName
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.state.APIKeys) >= 100 {
		return APIKey{}, "", ErrAPIKeyLimit
	}
	key := APIKey{ID: randomUUID(), Name: name, CreatedAt: time.Now().UTC(), Scope: scope}
	token := apiKeyPrefix + randomHex(32)
	next := m.state
	next.APIKeys = append(slices.Clone(next.APIKeys), storedAPIKey{APIKey: key, Hash: apiKeyHash(token)})
	if err := m.saveState(next); err != nil {
		return APIKey{}, "", err
	}
	return key, token, nil
}

func (m *Manager) RevokeAPIKey(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	index := slices.IndexFunc(m.state.APIKeys, func(key storedAPIKey) bool { return key.ID == id })
	if index < 0 {
		return ErrAPIKeyNotFound
	}
	next := m.state
	next.APIKeys = slices.Delete(slices.Clone(next.APIKeys), index, index+1)
	return m.saveState(next)
}

func (m *Manager) ValidAPIKey(token string) bool {
	return m.validScopedAPIKey(token, "")
}

func (m *Manager) ValidTelegramTrialKey(token string) bool {
	return m.validScopedAPIKey(token, TelegramTrialScope)
}

func (m *Manager) validScopedAPIKey(token, scope string) bool {
	if !strings.HasPrefix(token, apiKeyPrefix) || len(token) != len(apiKeyPrefix)+64 {
		return false
	}
	hash := apiKeyHash(token)
	m.mu.Lock()
	defer m.mu.Unlock()
	match := 0
	for _, key := range m.state.APIKeys {
		if key.Scope == scope {
			match |= subtle.ConstantTimeCompare([]byte(hash), []byte(key.Hash))
		}
	}
	return match == 1
}
