package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"vlesspanel/backend/internal/config"
	"vlesspanel/backend/internal/standalone"
	"vlesspanel/backend/web"
)

func TestPresentationAndExternalSubscription(t *testing.T) {
	cfg := &config.Config{
		Path: filepath.Join(t.TempDir(), "config.json"), AdminUsername: "admin",
		AdminPasswordEnv: "test-password", SessionSecret: "test-secret", SessionTTLHours: 1,
	}
	panel, err := New(cfg, web.Dist)
	if err != nil {
		t.Fatal(err)
	}
	var cookie *http.Cookie
	request := func(method, path, accept, hwid string, data any, status int) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		r.Header.Set("Accept", accept)
		r.Header.Set("X-HWID", hwid)
		w := httptest.NewRecorder()
		panel.mux.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: got %d, want %d, body: %s", method, path, w.Code, status, w.Body.String())
		}
		return w
	}
	const (
		branding   = "/api/branding"
		selfSNI    = "/api/settings/self-sni"
		external   = "/api/inbounds/external"
		appearance = "/api/settings/subscription"
	)
	request("PUT", selfSNI, "", "", map[string]string{"html": "<p>Unauthenticated</p>"}, 401)
	request("GET", external, "", "", nil, 401)
	login := request("POST", "/api/auth/login", "", "", map[string]string{"username": "admin", "password": "test-password"}, 200)
	cookie = login.Result().Cookies()[0]
	request("PUT", branding, "", "", map[string]string{"name": "Test VPN"}, 200)
	request("PUT", selfSNI, "", "", map[string]string{"html": "<main>Custom HTML</main>"}, 200)
	request("PUT", appearance, "", "", standalone.SubscriptionAppearance{
		Title: "Default title", Description: "Use <script> tags as plain text", Accent: "#127abc", SupportURL: "https://support.example.com",
	}, 200)

	const proxy = "vless://c6fda596-f715-4fe0-8341-0ef59ffbb12f@external.example:443#North%20Zone"
	source := base64.RawStdEncoding.EncodeToString([]byte("# comment\r\n" + strings.ReplaceAll(proxy, "%20", " ")))
	parsed := request("POST", external+"/import", "", "", map[string]string{"source": source}, 200)
	if !strings.Contains(parsed.Body.String(), proxy) {
		t.Fatalf("unexpected import result: %s", parsed.Body)
	}
	request("POST", external+"/import", "", "", map[string]string{"source": "https://127.0.0.1/sub"}, 400)
	updated := request("PUT", external, "", "", map[string]any{"entries": []standalone.ExternalInbound{
		{Name: "North", Links: []string{proxy}},
	}}, 200)
	var externalList struct{ Entries []standalone.ExternalInbound }
	if err := json.Unmarshal(updated.Body.Bytes(), &externalList); err != nil || len(externalList.Entries) != 1 {
		t.Fatalf("invalid external list: %s", updated.Body)
	}
	key := "external:" + externalList.Entries[0].ID
	summary := request("GET", "/api/inbounds?summary", "", "", nil, 200)
	if !strings.Contains(summary.Body.String(), key) {
		t.Fatalf("missing external choice: %s", summary.Body)
	}
	request("POST", "/api/clients", "", "", standalone.ClientInput{
		Name: "client", SubscriptionTitle: "Личный профиль", HWIDLimit: 1, Inbounds: []string{key},
	}, 200)
	request("PUT", external, "", "", map[string]any{"entries": []standalone.ExternalInbound{}}, 400)

	// Reopen the panel from disk to exercise the stored settings and assignments.
	panel, err = New(cfg, web.Dist)
	if err != nil {
		t.Fatal(err)
	}
	root := request("GET", "/", "text/html", "", nil, 200)
	if root.Body.String() != "<main>Custom HTML</main>" || !strings.Contains(root.Header().Get("Content-Security-Policy"), "sandbox;") {
		t.Fatalf("unexpected Self-SNI response: %s, %v", root.Body, root.Header())
	}
	if response := request("GET", branding, "", "", nil, 200); !strings.Contains(response.Body.String(), "Test VPN") {
		t.Fatalf("custom brand missing: %s", response.Body)
	}
	sub := panel.xray.Clients()[0].Subscription
	page := request("GET", sub, "text/html,application/xhtml+xml,*/*;q=0.8", "", nil, 200)
	for _, expected := range []string{"Личный профиль", "Use &lt;script&gt; tags", "--accent: #127abc", "https://support.example.com", "X-HWID"} {
		if !strings.Contains(page.Body.String(), expected) {
			t.Errorf("HTML subscription missing %q", expected)
		}
	}
	if panel.xray.Clients()[0].DeviceCount != 0 || strings.Contains(page.Body.String(), proxy) {
		t.Fatal("opening the HTML subscription provisioned or leaked a VPN profile")
	}
	request("GET", sub, "text/plain", "", nil, 403)
	raw := request("GET", sub+"?format=raw", "text/html", "device-one", nil, 200)
	if body, err := base64.StdEncoding.DecodeString(raw.Body.String()); err != nil || string(body) != proxy {
		t.Fatalf("unexpected subscription profiles: %q, %v", body, err)
	}
	if title := raw.Header().Get("Profile-Title"); title != "base64:"+base64.StdEncoding.EncodeToString([]byte("Личный профиль")) {
		t.Fatalf("unexpected profile title: %q", title)
	}
	if response := request("GET", sub, "text/html;q=0, */*", "device-one", nil, 200); response.Body.String() != raw.Body.String() {
		t.Fatal("Accept with text/html;q=0 must return the Base64 subscription")
	}
	request("GET", sub, "*/*", "device-two", nil, 403)
	request("PUT", selfSNI, "", "", map[string]string{"html": ""}, 200)
	if _, custom := panel.xray.SelfSNIHTML(); custom {
		t.Fatal("default Self-SNI page was not restored")
	}
}

func TestSubscriptionImportAddressFilter(t *testing.T) {
	for _, address := range []string{"127.0.0.1", "::ffff:10.0.0.1", "169.254.169.254", "100.100.100.200", "fd00::1", "64:ff9b::a00:1", "192.0.2.1"} {
		if publicSubscriptionIP(netip.MustParseAddr(address)) {
			t.Errorf("allowed non-public IP %s", address)
		}
	}
	for _, address := range []string{"1.1.1.1", "2606:4700:4700::1111"} {
		if !publicSubscriptionIP(netip.MustParseAddr(address)) {
			t.Errorf("rejected public IP %s", address)
		}
	}
}
