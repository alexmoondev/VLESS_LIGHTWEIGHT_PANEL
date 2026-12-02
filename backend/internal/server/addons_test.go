package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vlesspanel/backend/internal/addons"
	"vlesspanel/backend/internal/auth"
	"vlesspanel/backend/internal/config"
	"vlesspanel/backend/web"
)

func TestAddonCatalogAndTelegramSettings(t *testing.T) {
	cfg := &config.Config{
		Path: filepath.Join(t.TempDir(), "config.json"), AdminUsername: "admin",
		AdminPasswordEnv: "password-for-test", SessionSecret: "secret-for-test", SessionTTLHours: 1,
	}
	panel, err := New(cfg, web.Dist)
	if err != nil {
		t.Fatal(err)
	}
	session, err := panel.auth.Sign("admin")
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body string, loggedIn bool, wantCode int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if loggedIn {
			req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: session})
		}
		res := httptest.NewRecorder()
		panel.mux.ServeHTTP(res, req)
		if res.Code != wantCode {
			t.Fatalf("%s %s got %d, want %d: %s", method, path, res.Code, wantCode, res.Body)
		}
		return res.Body.String()
	}
	const (
		catalog = "/api/addons"
		bot     = catalog + "/telegram-bot"
	)
	request("GET", catalog, "", false, 401)
	if got := request("GET", catalog, "", true, 200); got != "{\"addons\":[]}\n" {
		t.Fatalf("new installation has a nonempty catalog: %s", got)
	}
	request("GET", bot, "", true, 404)
	request("PUT", bot, `{"welcome":"No","commands":[]}`, false, 401)
	request("PUT", bot, `{"welcome":"Cannot install from the API","commands":[]}`, true, 404)
	if err := os.MkdirAll(panel.addons.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(panel.addons.Dir, addons.TelegramID+".json")
	if err := os.WriteFile(legacy, []byte(`{"id":"telegram-bot","name":"Telegram Bot Builder","version":"0.1.0","settings":{"welcome":"Existing welcome","commands":[]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := request("GET", catalog, "", true, 200); got != "{\"addons\":[]}\n" {
		t.Fatalf("unregistered legacy settings appeared in the catalog: %s", got)
	}
	request("GET", bot, "", true, 404)
	if err := panel.addons.RegisterTelegram(); err != nil {
		t.Fatal(err)
	}
	if got := request("GET", bot, "", true, 200); !strings.Contains(got, "Existing welcome") {
		t.Fatalf("registration changed the saved welcome: %s", got)
	}
	request("PUT", bot, `{"welcome":"Hello","commands":[{"name":"/SUPPORT","description":"Links","reply":"Go here"}]}`, true, 200)
	request("PUT", bot, `{"welcome":"Rejected","commands":[{"name":"help","description":"Reserved","reply":"Bad"}]}`, true, 400)
	request("PUT", bot, `{"welcome":"Updated","commands":[{"name":"support","description":"Links","reply":"Go here"}]}`, true, 200)
	if err := panel.addons.RegisterTelegram(); err != nil {
		t.Fatal(err)
	}

	panel, err = New(cfg, web.Dist)
	if err != nil {
		t.Fatal(err)
	}
	if got := request("GET", catalog, "", true, 200); !strings.Contains(got, `"id":"telegram-bot"`) || strings.Contains(got, "Go here") {
		t.Fatalf("catalog must show metadata only: %s", got)
	}
	if got := request("GET", bot, "", true, 200); !strings.Contains(got, `"welcome":"Updated"`) || !strings.Contains(got, `"name":"support"`) {
		t.Fatalf("unexpected stored configuration: %s", got)
	}
}
