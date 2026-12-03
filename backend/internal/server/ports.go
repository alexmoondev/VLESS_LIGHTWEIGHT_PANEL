package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const managedPortStatus = "/var/lib/ez-x-network/port.json"
const managedPortRequest = "/var/lib/ez-x/port-request"

type publicPortStatus struct {
	Port    int    `json:"port"`
	ID      string `json:"id,omitempty"`
	Error   string `json:"error,omitempty"`
	Restart bool   `json:"restart,omitempty"`
}

func readPublicPort() publicPortStatus {
	var out publicPortStatus
	if raw, err := os.ReadFile(managedPortStatus); err == nil {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

func (s *Server) handlePanelPort(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Port int `json:"port"`
	}
	if err := readJSON(w, r, &input, 256); err != nil || input.Port < 1024 || input.Port > 65535 {
		httpError(w, http.StatusBadRequest, "enter a TCP port between 1024 and 65535")
		return
	}
	if managed := readPublicPort(); managed.Port != 0 {
		s.changePublicPort(w, r, managed.Port, input.Port)
		return
	}
	configPath, _ := filepath.Abs(s.cfg.Path)
	if filepath.Dir(configPath) == filepath.Dir(managedPortRequest) || r.Header.Get("X-Forwarded-Proto") != "" {
		httpError(w, http.StatusConflict, "the reverse proxy port is not managed by this installation")
		return
	}
	s.credentialsMu.Lock()
	defer s.credentialsMu.Unlock()
	host, port, err := net.SplitHostPort(s.cfg.Listen)
	if err != nil {
		httpError(w, http.StatusConflict, "could not read the current listening address")
		return
	}
	if strconv.Itoa(input.Port) == port {
		writeJSON(w, http.StatusOK, publicPortStatus{Port: input.Port})
		return
	}
	address := net.JoinHostPort(host, strconv.Itoa(input.Port))
	listener, err := net.Listen("tcp", address)
	if err != nil {
		httpError(w, http.StatusConflict, "the requested TCP port is unavailable")
		return
	}
	_ = listener.Close()
	next := *s.cfg
	next.Listen = address
	if err := next.Save(); err != nil {
		httpError(w, http.StatusInternalServerError, "could not save the panel port")
		return
	}
	writeJSON(w, http.StatusOK, publicPortStatus{Port: input.Port, Restart: true})
	s.restartOnce.Do(func() { close(s.restart) })
}

func (s *Server) changePublicPort(w http.ResponseWriter, r *http.Request, oldPort, port int) {
	if oldPort == port {
		writeJSON(w, http.StatusOK, publicPortStatus{Port: port})
		return
	}
	var id [16]byte
	rand.Read(id[:])
	request := publicPortStatus{Port: port, ID: hex.EncodeToString(id[:])}
	file, err := os.CreateTemp(filepath.Dir(managedPortRequest), ".port-request-*")
	if err != nil {
		httpError(w, http.StatusInternalServerError, "could not stage the port change")
		return
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(request)
	if err = errors.Join(err, file.Close()); err != nil {
		httpError(w, http.StatusInternalServerError, "could not stage the port change")
		return
	}
	if err = os.Link(file.Name(), managedPortRequest); err != nil {
		httpError(w, http.StatusConflict, "another port change is pending or unavailable")
		return
	}
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(45 * time.Second)
	defer timeout.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-timeout.C:
			httpError(w, http.StatusGatewayTimeout, "port change is still pending")
			return
		case <-ticker.C:
			status := readPublicPort()
			if status.ID != request.ID {
				continue
			}
			if status.Error != "" {
				httpError(w, http.StatusConflict, status.Error)
			} else {
				writeJSON(w, http.StatusOK, status)
			}
			return
		}
	}
}
