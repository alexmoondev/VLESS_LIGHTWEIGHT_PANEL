package nodeapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"vlesspanel/backend/internal/standalone"
)

const (
	ConfigPath = "/v1/config"
	SyncPath   = "/v1/sync"
	MaxConfig  = 1 << 20
	MaxSync    = 16 << 20
)

type Inventory struct {
	standalone.Configuration
	Catalog  map[string]standalone.Inbound `json:"catalog"`
	Inbounds []standalone.Inbound          `json:"inbounds"`
	Core     standalone.Status             `json:"core"`
}

type SyncResult struct {
	Catalog map[string]standalone.Inbound `json:"catalog"`
	Core    standalone.Status             `json:"core"`
	Links   []string                      `json:"links,omitempty"`
}

func Handler(manager *standalone.Manager, token string) http.Handler {
	return HandlerWithPorts(manager, token, nil)
}

func HandlerWithPorts(manager *standalone.Manager, token string, ports *Ports) http.Handler {
	inventory := func(w http.ResponseWriter) {
		cfg := manager.Configuration()
		var list struct {
			Inbounds []standalone.Inbound `json:"inbounds"`
		}
		_ = json.Unmarshal(cfg.Config, &list)
		respond(w, http.StatusOK, Inventory{
			Configuration: cfg, Catalog: manager.NodeCatalog(), Inbounds: list.Inbounds, Core: manager.Status(),
		})
	}
	mux := http.NewServeMux()
	if ports != nil {
		changePort := func(w http.ResponseWriter, r *http.Request) {
			var input struct {
				Port int `json:"port"`
			}
			if err := decode(w, r, &input, 256); err != nil || input.Port < 1 || input.Port > 65535 {
				failure(w, http.StatusBadRequest, errors.New("invalid TCP port"))
				return
			}
			var err error
			if r.Method == http.MethodPut {
				err = ports.Stage(input.Port)
			} else {
				err = ports.Confirm(input.Port)
			}
			if err != nil {
				failure(w, http.StatusConflict, err)
				return
			}
			respond(w, http.StatusOK, map[string]int{"port": input.Port})
		}
		mux.HandleFunc("PUT "+PortPath, changePort)
		mux.HandleFunc("POST "+PortPath, changePort)
	}
	mux.HandleFunc("GET "+ConfigPath, func(w http.ResponseWriter, r *http.Request) {
		inventory(w)
	})
	mux.HandleFunc("PUT "+ConfigPath, func(w http.ResponseWriter, r *http.Request) {
		var cfg standalone.Configuration
		if err := decode(w, r, &cfg, MaxConfig); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		if err := manager.SetConfiguration(cfg); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		inventory(w)
	})
	mux.HandleFunc("PUT "+SyncPath, func(w http.ResponseWriter, r *http.Request) {
		var input standalone.NodeSnapshot
		if err := decode(w, r, &input, MaxSync); err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		links, err := manager.ApplyNodeSnapshot(r.Context(), input)
		if err != nil {
			failure(w, http.StatusServiceUnavailable, err)
			return
		}
		respond(w, http.StatusOK, SyncResult{Catalog: manager.NodeCatalog(), Core: manager.Status(), Links: links})
	})
	expected := sha256.Sum256([]byte("Bearer " + token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received := sha256.Sum256([]byte(r.Header.Get("Authorization")))
		if subtle.ConstantTimeCompare(expected[:], received[:]) != 1 {
			failure(w, http.StatusUnauthorized, errors.New("invalid node token"))
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func decode(w http.ResponseWriter, r *http.Request, value any, limit int64) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("only one JSON object is allowed")
	}
	return nil
}

func respond(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func failure(w http.ResponseWriter, status int, err error) {
	respond(w, status, map[string]string{"error": err.Error()})
}
