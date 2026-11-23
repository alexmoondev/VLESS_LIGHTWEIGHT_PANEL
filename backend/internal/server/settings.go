package server

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"vlesspanel/backend/internal/standalone"
)

func (s *Server) handleSetSettings(w http.ResponseWriter, r *http.Request) {
	var panel standalone.PanelSettings
	if err := readJSON(w, r, &panel, 16<<10); err != nil {
		httpError(w, http.StatusBadRequest, "invalid panel settings JSON")
		return
	}
	panel.CertificatePath = strings.TrimSpace(panel.CertificatePath)
	panel.PrivateKeyPath = strings.TrimSpace(panel.PrivateKeyPath)
	if panel.DirectHTTPS || panel.CertificatePath != "" || panel.PrivateKeyPath != "" {
		if _, err := loadPanelCertificate(panel); err != nil {
			httpError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	s.credentialsMu.Lock()
	defer s.credentialsMu.Unlock()
	if panel.DirectHTTPS && (s.cfg.UsesDefaultPassword() && s.auth.VerifyPassword(s.cfg.DefaultAdminPassword) || s.auth.VerifyPassword("admin123")) {
		httpError(w, http.StatusBadRequest, "set a unique administrator password before enabling HTTPS")
		return
	}
	if err := s.xray.SetPanelSettings(panel); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.handleSettings(w, r)
}

func loadPanelCertificate(panel standalone.PanelSettings) (tls.Certificate, error) {
	if panel.CertificatePath == "" || panel.PrivateKeyPath == "" {
		return tls.Certificate{}, errors.New("both certificate and private key paths are required")
	}
	if !filepath.IsAbs(panel.CertificatePath) || !filepath.IsAbs(panel.PrivateKeyPath) {
		return tls.Certificate{}, errors.New("certificate and private key paths must be absolute")
	}
	cert, err := tls.LoadX509KeyPair(panel.CertificatePath, panel.PrivateKeyPath)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("load panel TLS certificate: %w", err)
	}
	if panel.DirectHTTPS {
		domain := strings.TrimSuffix(strings.TrimSpace(panel.Domain), ".")
		if err := cert.Leaf.VerifyHostname(domain); err != nil {
			return tls.Certificate{}, errors.New("panel TLS certificate must cover the panel domain")
		}
	}
	return cert, nil
}
