package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vlesspanel/backend/internal/auth"
	"vlesspanel/backend/internal/config"
	"vlesspanel/backend/web"
)

func TestExternalAddonPage(t *testing.T) {
	panel, err := New(&config.Config{
		Path: filepath.Join(t.TempDir(), "config.json"), AdminUsername: "admin",
		AdminPasswordEnv: "password-for-test", SessionSecret: "secret-for-test", SessionTTLHours: 1,
	}, web.Dist)
	if err != nil {
		t.Fatal(err)
	}
	session, err := panel.auth.Sign("admin")
	if err != nil {
		t.Fatal(err)
	}
	const api = "/api/addons"
	const page = api + "/community-example/page"
	request := func(path string, loggedIn bool, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if loggedIn {
			req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: session})
		}
		rec := httptest.NewRecorder()
		panel.mux.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("GET %s: got %d, want %d", path, rec.Code, want)
		}
		return rec
	}
	request(page, true, http.StatusNotFound)
	if err := os.MkdirAll(panel.addons.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	const body = "<!doctype html><h1>External page</h1>"
	files := map[string]string{
		"community-example.json": `{"id":"community-example","name":"Community example","version":"1.0","ui":"html"}`,
		"community-example.html": body,
		"metadata-only.json":     `{"id":"metadata-only","name":"Metadata only","version":"1.0"}`,
		"metadata-only.html":     body,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(panel.addons.Dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if catalog := request(api, true, http.StatusOK).Body.String(); !strings.Contains(catalog, `"ui":"html"`) ||
		!strings.Contains(catalog, `"id":"community-example"`) {
		t.Fatalf("HTML add-on absent from catalog: %s", catalog)
	}
	request(page, false, http.StatusUnauthorized)
	request(api+"/metadata-only/page", true, http.StatusNotFound)
	request(api+"/telegram-bot/page", true, http.StatusNotFound)
	request(api+"/%2e%2e%2fcommunity-example/page", true, http.StatusNotFound)
	got := request(page, true, http.StatusOK)
	if got.Body.String() != body || got.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("invalid page response: %s", got.Body)
	}
	if policy := got.Header().Get("Content-Security-Policy"); !strings.Contains(policy, "sandbox allow-scripts;") ||
		strings.Contains(policy, "allow-same-origin") || !strings.Contains(policy, "default-src 'none'") {
		t.Fatalf("page isolation is missing: %q", policy)
	}
	if err := os.Remove(filepath.Join(panel.addons.Dir, "community-example.json")); err != nil {
		t.Fatal(err)
	}
	request(page, true, http.StatusNotFound)
}
