package server

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"vlesspanel/backend/internal/auth"
	"vlesspanel/backend/internal/config"
	"vlesspanel/backend/internal/standalone"
	"vlesspanel/backend/web"
)

func TestTelegramSetupWaitsForRuntimeAndRedactsSecrets(t *testing.T) {
	panel, err := New(&config.Config{Path: filepath.Join(t.TempDir(), "config.json"), Listen: "127.0.0.1:62001",
		AdminUsername: "admin", AdminPasswordEnv: "for-test", SessionSecret: "test-secret", SessionTTLHours: 1}, web.Dist)
	if err != nil {
		t.Fatal(err)
	}
	if err := panel.addons.RegisterTelegram(); err != nil {
		t.Fatal(err)
	}
	session, err := panel.auth.Sign("admin")
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body, bearer string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/addons/telegram-bot"+path, strings.NewReader(body))
		if bearer == "" {
			req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: session})
		} else {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		rec := httptest.NewRecorder()
		panel.mux.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s got %d, want %d: %s", method, path, rec.Code, want, rec.Body)
		}
		return rec.Body.String()
	}
	if got := request("GET", "", "", "", 200); !strings.Contains(got, `"setup_required":true`) {
		t.Fatal("initial setup was not required")
	}
	original := http.DefaultTransport
	defer func() { http.DefaultTransport = original }()
	const token = "12345:mock_setup_token"
	http.DefaultTransport = testGatewayTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		if r.URL.Host != "api.telegram.org" {
			t.Fatalf("unexpected Telegram URL host %s", r.URL.Host)
		}
		switch r.URL.Path {
		case "/bot" + token + "/getMe":
			body = `{"ok":true,"result":{"username":"configured_test_bot"}}`
		case "/bot" + token + "/getWebhookInfo":
			body = `{"ok":true,"result":{"url":""}}`
		default:
			return &http.Response{StatusCode: 401, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	if got := request("POST", "/setup", fmt.Sprintf(`{"token":%q}`, token), "", 200); strings.Contains(got, token) ||
		!strings.Contains(got, `"setup_required":true`) || !strings.Contains(got, "configured_test_bot") {
		t.Fatalf("invalid pending setup response: %s", got)
	}
	stored, err := panel.addons.Telegram()
	if err != nil || stored.BotToken != token || !panel.xray.ValidTelegramTrialKey(stored.PanelKey) || stored.PanelOrigin != "http://127.0.0.1:62001" {
		t.Fatal("working service credentials were not saved")
	}
	if got := request("GET", "", "", "", 200); strings.Contains(got, stored.PanelKey) || strings.Contains(got, stored.SetupRevision) {
		t.Fatal("service credentials leaked in settings")
	}
	_, otherKey, err := panel.xray.CreateScopedAPIKey("another test key", standalone.TelegramTrialScope)
	if err != nil {
		t.Fatal(err)
	}
	ready := fmt.Sprintf(`{"username":"configured_test_bot","revision":%q}`, stored.SetupRevision)
	request("POST", "/ready", ready, otherKey, 409)
	request("POST", "/ready", `{"username":"configured_test_bot","revision":"old"}`, stored.PanelKey, 409)
	request("POST", "/ready", ready, stored.PanelKey, 204)
	if got := request("GET", "", "", "", 200); strings.Contains(got, `"setup_required":true`) {
		t.Fatal("confirmed bot is still pending")
	}
	request("POST", "/setup", `{"token":"12345:invalid_token"}`, "", 400)
	after, err := panel.addons.Telegram()
	if err != nil || after.BotToken != token || after.SetupRequired {
		t.Fatal("failed token replacement changed the active setup")
	}
	request("POST", "/setup", fmt.Sprintf(`{"token":%q}`, token), "", 200)
	after, err = panel.addons.Telegram()
	if err != nil || !after.SetupRequired || after.SetupRevision == stored.SetupRevision || after.PanelKey != stored.PanelKey {
		t.Fatal("restarting the same token did not create an independent startup check")
	}
}
