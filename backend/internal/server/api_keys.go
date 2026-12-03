package server

import (
	"errors"
	"net/http"

	"vlesspanel/backend/internal/standalone"
)

func (s *Server) handleAPIKeys(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"keys": s.xray.APIKeys()})
}

func (s *Server) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var input struct {
		Name  string `json:"name"`
		Scope string `json:"scope"`
	}
	if err := readJSON(w, r, &input, 4096); err != nil {
		httpError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	key, token, err := s.xray.CreateScopedAPIKey(input.Name, input.Scope)
	switch {
	case errors.Is(err, standalone.ErrAPIKeyName), errors.Is(err, standalone.ErrAPIKeyScope):
		httpError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, standalone.ErrAPIKeyLimit):
		httpError(w, http.StatusConflict, err.Error())
	case err != nil:
		httpError(w, http.StatusInternalServerError, "could not save API key")
	default:
		writeJSON(w, http.StatusCreated, struct {
			standalone.APIKey
			Token string `json:"token"`
		}{key, token})
	}
}

func (s *Server) handleRevokeAPIKey(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	err := s.xray.RevokeAPIKey(r.PathValue("id"))
	switch {
	case errors.Is(err, standalone.ErrAPIKeyNotFound):
		httpError(w, http.StatusNotFound, err.Error())
	case err != nil:
		httpError(w, http.StatusInternalServerError, "could not revoke API key")
	default:
		writeJSON(w, http.StatusOK, map[string]any{"keys": s.xray.APIKeys()})
	}
}
