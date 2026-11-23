package server

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"vlesspanel/backend/internal/auth"
	"vlesspanel/backend/internal/config"
	"vlesspanel/backend/internal/standalone"
	"vlesspanel/backend/web"
)

func TestPanelSettings(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		AdminUsername: "admin", AdminPasswordEnv: "test-only-admin-password", SessionSecret: "test-only",
		SessionTTLHours: 1, StatePath: filepath.Join(dir, "panel-state.json"),
	}
	s, err := New(cfg, web.Dist)
	if err != nil {
		t.Fatal(err)
	}
	token, err := s.auth.Login(cfg.AdminUsername, cfg.AdminPasswordEnv)
	if err != nil {
		t.Fatal(err)
	}
	panel := standalone.PanelSettings{Domain: "panel.example.com"}
	send := func(settings standalone.PanelSettings, session string) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(settings)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPut, "/api/settings", bytes.NewReader(body))
		if session != "" {
			req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: session})
		}
		res := httptest.NewRecorder()
		s.mux.ServeHTTP(res, req)
		return res
	}
	check := func(res *httptest.ResponseRecorder, code int) {
		t.Helper()
		if res.Code != code {
			t.Fatalf("got %d, want %d: %s", res.Code, code, res.Body.String())
		}
	}

	for _, test := range []struct{ path, contains string }{{"/", "<article>"}, {"/panel/", "id=\"app\""}} {
		if test.path == "/panel/" {
			if _, err := web.Dist.ReadFile("dist/index.html"); os.IsNotExist(err) {
				continue
			}
		}
		res := httptest.NewRecorder()
		s.mux.ServeHTTP(res, httptest.NewRequest("GET", test.path, nil))
		check(res, 200)
		if !bytes.Contains(res.Body.Bytes(), []byte(test.contains)) {
			t.Fatalf("unexpected response at %s", test.path)
		}
	}
	for _, session := range []string{"", token} {
		req := httptest.NewRequest("POST", "/api/settings/restart", nil)
		res := httptest.NewRecorder()
		if session != "" {
			req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: session})
		}
		s.mux.ServeHTTP(res, req)
		if session == "" {
			check(res, 401)
		} else {
			check(res, 202)
			select {
			case <-s.restart:
			default:
				t.Fatal("restart was not requested")
			}
		}
	}
	check(send(panel, ""), http.StatusUnauthorized)
	check(send(panel, token), http.StatusOK)
	panel.Domain = "https://invalid.example.com"
	check(send(panel, token), http.StatusBadRequest)
	panel.Domain = "panel.example.com"
	panel.CertificatePath = filepath.Join(dir, "fullchain.pem")
	check(send(panel, token), http.StatusBadRequest)
	panel.PrivateKeyPath = filepath.Join(dir, "privkey.pem")
	check(send(panel, token), http.StatusBadRequest)
	writePanelCertificate(t, panel)
	panel.Domain = "other.example.com"
	check(send(panel, token), http.StatusOK)
	panel.DirectHTTPS = true
	check(send(panel, token), http.StatusBadRequest)
	panel.Domain = "panel.example.com"
	check(send(panel, token), http.StatusOK)
	if s.tlsConfig != nil {
		t.Fatal("HTTPS changed before restart")
	}
	restarted, err := New(cfg, web.Dist)
	if err != nil {
		t.Fatal(err)
	}
	if restarted.xray.PanelSettings() != panel || restarted.tlsConfig == nil {
		t.Fatal("panel TLS settings were not restored at startup")
	}
}

func writePanelCertificate(t *testing.T, panel standalone.PanelSettings) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := x509.Certificate{
		DNSNames: []string{panel.Domain}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
	}
	cert, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	privateKey, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	for path, block := range map[string]*pem.Block{
		panel.CertificatePath: {Type: "CERTIFICATE", Bytes: cert},
		panel.PrivateKeyPath:  {Type: "PRIVATE KEY", Bytes: privateKey},
	} {
		if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
