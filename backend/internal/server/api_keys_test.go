package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vlesspanel/backend/internal/config"
	"vlesspanel/backend/internal/standalone"
	"vlesspanel/backend/web"
)

func TestAPIKeyLifecycleAndClientRetries(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		Path: filepath.Join(dir, "config.json"), PanelDomain: "panel.example",
		AdminUsername: "admin", AdminPasswordEnv: "test-password", SessionSecret: "test-secret", SessionTTLHours: 1,
	}
	panel, err := New(cfg, web.Dist)
	if err != nil {
		t.Fatal(err)
	}
	var cookie *http.Cookie
	var token string
	request := func(method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		panel.mux.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: got %d, want %d, body: %s", method, path, w.Code, status, w.Body)
		}
		return w
	}

	request("GET", "/api/keys", "", 401)
	cookie = request("POST", "/api/auth/login", `{"username":"admin","password":"test-password"}`, 200).Result().Cookies()[0]
	created := request("POST", "/api/keys", `{"name":"automation"}`, 201)
	var key struct {
		standalone.APIKey
		Token string `json:"token"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &key); err != nil || key.ID == "" || key.Token == "" {
		t.Fatalf("invalid create response: %v", err)
	}
	if created.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("key creation response is cacheable")
	}
	list := request("GET", "/api/keys", "", 200)
	if !strings.Contains(list.Body.String(), key.ID) || strings.Contains(list.Body.String(), "hash") || strings.Contains(list.Body.String(), key.Token) {
		t.Fatal("key list must expose only metadata")
	}
	state, err := os.ReadFile(filepath.Join(dir, "panel-state.json"))
	if err != nil || bytes.Contains(state, []byte(key.Token)) {
		t.Fatalf("state must omit the plaintext key: %v", err)
	}
	panel, err = New(cfg, web.Dist)
	if err != nil {
		t.Fatal(err)
	}
	session := cookie
	cookie, token = nil, key.Token
	request("GET", "/api/clients", "", 200)
	request("GET", "/api/keys", "", 401)
	request("POST", "/api/auth/credentials", "", 401)

	const input = `{"name":"alice","inbounds":["VLESS_XHTTP_REALITY"]}`
	first := request("POST", "/api/clients", input, 200)
	second := request("POST", "/api/clients", input, 200)
	if first.Body.String() != second.Body.String() {
		t.Fatal("an identical create request changed the client")
	}
	request("POST", "/api/clients", `{"name":"alice","ip_limit":2,"inbounds":["VLESS_XHTTP_REALITY"]}`, 409)
	var snapshot struct {
		Clients []standalone.ClientView `json:"clients"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &snapshot); err != nil || len(snapshot.Clients) != 1 {
		t.Fatalf("expected one client: %v", err)
	}
	clientPath := "/api/clients/" + snapshot.Clients[0].ID
	request("DELETE", clientPath, "", 200)
	request("DELETE", clientPath, "", 200)
	request("POST", clientPath+"/reset-traffic", "", 404)

	cookie, token = session, ""
	request("DELETE", "/api/keys/"+key.ID, "", 200)
	cookie, token = nil, key.Token
	request("GET", "/api/clients", "", 401)
}
