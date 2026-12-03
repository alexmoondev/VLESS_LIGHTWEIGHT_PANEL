package server

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vlesspanel/backend/internal/auth"
	"vlesspanel/backend/internal/config"
	"vlesspanel/backend/internal/standalone"
	"vlesspanel/backend/web"
)

func TestDirectPanelPortChecksLocalSocketAndSavesConfig(t *testing.T) {
	addr, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer addr.Close()
	port := addr.Addr().(*net.TCPAddr).Port
	cfg := &config.Config{
		Path: filepath.Join(t.TempDir(), "config.json"), Listen: "127.0.0.1:61337",
		AdminUsername: "admin", AdminPasswordEnv: "test-password", SessionSecret: "test-secret", SessionTTLHours: 1,
	}
	panel, err := New(cfg, web.Dist)
	if err != nil {
		t.Fatal(err)
	}
	session, err := panel.auth.Sign("admin")
	if err != nil {
		t.Fatal(err)
	}
	request := func() int {
		req := httptest.NewRequest(http.MethodPut, "/api/settings/port", strings.NewReader(fmt.Sprintf(`{"port":%d}`, port)))
		req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: session})
		w := httptest.NewRecorder()
		panel.mux.ServeHTTP(w, req)
		return w.Code
	}
	if got := request(); got != http.StatusConflict {
		t.Fatalf("occupied port returned %d", got)
	}
	_ = addr.Close()
	if got := request(); got != http.StatusOK {
		t.Fatalf("free port returned %d", got)
	}
	raw, err := os.ReadFile(cfg.Path)
	if err != nil || !bytes.Contains(raw, []byte(addr.Addr().String())) {
		t.Fatalf("the new listening address was not persisted: %v", err)
	}
	select {
	case <-panel.restart:
	default:
		t.Fatal("restart was not requested")
	}
}

func TestDomainOnly(t *testing.T) {
	s, err := New(&config.Config{StatePath: filepath.Join(t.TempDir(), "state.json")}, web.Dist)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.xray.SetPanelSettings(standalone.PanelSettings{
		Domain: "panel.example.com", PanelTLS: standalone.PanelTLS{DomainOnly: true},
	}); err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]int{"PANEL.example.com.:8443": 200, "127.0.0.1": 404, "[::1]:8443": 404, "other.example.com": 404} {
		req := httptest.NewRequest("GET", "/api/health", nil)
		req.Host = host
		req.Header.Set("X-Forwarded-Host", "panel.example.com")
		res := httptest.NewRecorder()
		s.mux.ServeHTTP(res, req)
		if res.Code != want {
			t.Errorf("host %s: got %d, want %d", host, res.Code, want)
		}
	}
}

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
