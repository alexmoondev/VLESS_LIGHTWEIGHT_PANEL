package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vlesspanel/backend/internal/auth"
	"vlesspanel/backend/internal/config"
	"vlesspanel/backend/internal/standalone"
	"vlesspanel/backend/internal/telegrambot"
	"vlesspanel/backend/web"
)

type testGatewayTransport func(*http.Request) (*http.Response, error)

func (f testGatewayTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTelegramGatewayAccessAndRedactedCredentials(t *testing.T) {
	panel, err := New(&config.Config{Path: filepath.Join(t.TempDir(), "config.json"), AdminUsername: "admin",
		AdminPasswordEnv: "for-test", SessionSecret: "test-secret", SessionTTLHours: 1}, web.Dist)
	if err != nil {
		t.Fatal(err)
	}
	if err := panel.addons.RegisterTelegram(); err != nil {
		t.Fatal(err)
	}
	installed, err := panel.addons.Telegram()
	if err != nil || installed.Settings.Shop == nil {
		t.Fatalf("default shop missing: %v", err)
	}
	if err := panel.xray.AddNode(standalone.Node{Name: "Gateway node", Origin: "https://node.example",
		Catalog: map[string]standalone.Inbound{"paid": {Tag: "paid"}}}); err != nil {
		t.Fatal(err)
	}
	inbound := "node:" + panel.xray.Nodes()[0].ID + ":paid"
	_, token, err := panel.xray.CreateScopedAPIKey("telegram", standalone.TelegramTrialScope)
	if err != nil {
		t.Fatal(err)
	}
	session, err := panel.auth.Sign("admin")
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, body any, admin bool, want int) []byte {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "/api/addons/telegram-bot"+path, strings.NewReader(string(raw)))
		if admin {
			req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: session})
		} else {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		recorder := httptest.NewRecorder()
		panel.mux.ServeHTTP(recorder, req)
		if recorder.Code != want {
			t.Fatalf("%s %s => %d, want %d: %s", method, path, recorder.Code, want, recorder.Body)
		}
		return recorder.Body.Bytes()
	}
	deadline := time.Now().UTC().Add(72 * time.Hour).Truncate(time.Second)
	shop := &telegrambot.Shop{TrialHours: 24, SubscriptionOrigin: "https://vpn.example",
		Access: &telegrambot.ShopAccess{ExpiresAt: &deadline, Inbounds: []string{inbound}, TrafficLimit: 12 << 30, IPLimit: 2, HWIDLimit: 4, ResetDays: 1},
		Plans:  []telegrambot.Plan{{ID: "paid", Name: "Paid", RUBMinor: 12345, Days: 30}},
		Payments: &telegrambot.PaymentSettings{Gateways: map[string]telegrambot.GatewaySettings{
			"yookassa": {Enabled: true, Merchant: "merchant", Secret: "provider-secret"},
		}},
	}
	settings := telegrambot.Config{Welcome: "Shop", Shop: shop}
	saved := string(call("PUT", "", settings, true, 200))
	if strings.Contains(saved, "provider-secret") || !strings.Contains(saved, `"has_secret":true`) {
		t.Fatal("saved secret was not redacted")
	}
	if got := string(call("GET", "", nil, true, 200)); strings.Contains(got, "provider-secret") {
		t.Fatal("secret leaked in GET")
	}
	order := telegrambot.GatewayRequest{UserID: 123, PlanID: "paid", Provider: "yookassa", BotUsername: "test_paid_bot"}
	if got := string(call("POST", "/gateways/methods", order, false, 200)); !strings.Contains(got, "yookassa") || strings.Contains(got, "provider-secret") {
		t.Fatalf("unexpected method list: %s", got)
	}
	original := http.DefaultTransport
	defer func() { http.DefaultTransport = original }()
	http.DefaultTransport = testGatewayTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.yookassa.ru" {
			t.Fatalf("unexpected checkout origin: %s", r.URL.Host)
		}
		if name, secret, ok := r.BasicAuth(); !ok || name != "merchant" || secret != "provider-secret" {
			t.Fatal("gateway credentials absent")
		}
		var body string
		switch r.URL.Path {
		case "/v3/payments":
			request, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(request), "https://t.me/test_paid_bot") {
				t.Errorf("wrong return URL: %s", request)
			}
			body = `{"id":"test-id","confirmation":{"confirmation_url":"https://pay.example/checkout"}}`
		case "/v3/payments/test-id":
			body = `{"id":"test-id","status":"succeeded","paid":true,"amount":{"value":"123.45","currency":"RUB"}}`
		default:
			t.Fatalf("unexpected checkout path: %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	var invoice telegrambot.GatewayLink
	if err := json.Unmarshal(call("POST", "/gateways/invoice", order, false, 200), &invoice); err != nil {
		t.Fatal(err)
	}
	shop.Payments.Gateways["yookassa"] = telegrambot.GatewaySettings{Enabled: false, Merchant: "merchant"}
	call("PUT", "", settings, true, 200)
	if got := string(call("POST", "/gateways/methods", order, false, 200)); strings.Contains(got, "yookassa") {
		t.Fatal("disabled gateway remained selectable")
	}
	call("POST", "/gateways/invoice", order, false, 404)
	order.Order = invoice.Order
	wrongUser := order
	wrongUser.UserID++
	call("POST", "/gateways/check", wrongUser, false, 409)
	first := string(call("POST", "/gateways/check", order, false, 200))
	if second := string(call("POST", "/gateways/check", order, false, 200)); first != second {
		t.Fatal("replayed payment returned a different subscription")
	}
	clients := panel.xray.Clients()
	if len(clients) != 1 || clients[0].ExpiresAt == nil || !clients[0].ExpiresAt.Equal(deadline) || clients[0].ResetAt.IsZero() ||
		clients[0].TrafficLimit != 12<<30 || clients[0].IPLimit != 2 || clients[0].HWIDLimit != 4 {
		t.Fatalf("unexpected subscription after confirmed payment: %s", fmt.Sprint(clients))
	}
}
