package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vlesspanel/backend/internal/addons"
	"vlesspanel/backend/internal/auth"
	"vlesspanel/backend/internal/config"
	"vlesspanel/backend/internal/standalone"
	"vlesspanel/backend/internal/telegrambot"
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
	var bearer string
	request := func(method, path, body string, loggedIn bool, wantCode int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if loggedIn {
			req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: session})
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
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

	if err := panel.xray.AddNode(standalone.Node{
		Name: "Trial node", Origin: "https://node.example", Catalog: map[string]standalone.Inbound{"trial": {Tag: "trial"}},
	}); err != nil {
		t.Fatal(err)
	}
	inbound := "node:" + panel.xray.Nodes()[0].ID + ":trial"
	request("PUT", bot, fmt.Sprintf(`{"welcome":"Shop","shop":{"trial_inbound":%q,"trial_hours":24,"subscription_origin":"https://vpn.example:2040/"}}`, inbound), true, 200)
	var key struct{ ID, Token string }
	if err := json.Unmarshal([]byte(request("POST", "/api/keys", `{"name":"shop","scope":"telegram_trial"}`, true, 201)), &key); err != nil {
		t.Fatal(err)
	}
	const claim = `{"telegram_user_id":4321}`
	request("POST", bot+"/trial", claim, true, 401)
	bearer = key.Token
	request("GET", "/api/clients", "", false, 401)
	request("GET", bot, "", false, 401)
	first := request("POST", bot+"/trial", claim, false, 200)
	if !strings.Contains(first, `"subscription":"https://vpn.example:2040/sub/`) {
		t.Fatalf("expected public subscription link: %s", first)
	}
	panel, err = New(cfg, web.Dist)
	if err != nil {
		t.Fatal(err)
	}
	if repeated := request("POST", bot+"/trial", claim, false, 200); repeated != first {
		t.Fatalf("repeated trial did not return the same subscription: %s", repeated)
	}
	if clients := panel.xray.Clients(); len(clients) != 1 || clients[0].ExpiresAt == nil {
		t.Fatalf("expected exactly one expiring client: %+v", clients)
	}
	bearer = ""
	clientPath := "/api/clients/" + panel.xray.Clients()[0].ID
	request("PUT", clientPath, fmt.Sprintf(`{"name":"Telegram trial 4321","expires_at":"2000-01-01T00:00:00Z","inbounds":[%q]}`, inbound), true, 200)
	bearer = key.Token
	request("POST", bot+"/trial", claim, false, 410)
	bearer = ""
	request("DELETE", clientPath, "", true, 200)
	bearer = key.Token
	request("POST", bot+"/trial", claim, false, 410)
	bearer = ""
	request("DELETE", "/api/keys/"+key.ID, "", true, 200)
	bearer = key.Token
	request("POST", bot+"/trial", claim, false, 401)
}

func TestTelegramStarsCheckoutAndFulfilment(t *testing.T) {
	cfg := &config.Config{
		Path: filepath.Join(t.TempDir(), "config.json"), AdminUsername: "admin",
		AdminPasswordEnv: "password-for-test", SessionSecret: "secret-for-test", SessionTTLHours: 1,
	}
	panel, err := New(cfg, web.Dist)
	if err != nil {
		t.Fatal(err)
	}
	if err := panel.addons.RegisterTelegram(); err != nil {
		t.Fatal(err)
	}
	if err := panel.xray.AddNode(standalone.Node{
		Name: "Paid node", Origin: "https://node.example", Catalog: map[string]standalone.Inbound{"paid": {Tag: "paid"}},
	}); err != nil {
		t.Fatal(err)
	}
	inbound := "node:" + panel.xray.Nodes()[0].ID + ":paid"
	shop := &telegrambot.Shop{
		TrialInbound: inbound, TrialHours: 24, SubscriptionOrigin: "https://vpn.example",
		Plans: []telegrambot.Plan{{ID: "pro", Name: "Pro", Stars: 100, Days: 30, TrafficGiB: 10, IPLimit: 3, HWIDLimit: 2}},
	}
	if _, err := panel.addons.SaveTelegram(telegrambot.Config{Welcome: "Shop", Shop: shop}); err != nil {
		t.Fatal(err)
	}
	_, key, err := panel.xray.CreateScopedAPIKey("telegram", standalone.TelegramTrialScope)
	if err != nil {
		t.Fatal(err)
	}
	call := func(action, token string, input telegrambot.StarsRequest, want int) []byte {
		t.Helper()
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/addons/telegram-bot/stars/"+action, strings.NewReader(string(raw)))
		req.Header.Set("Authorization", "Bearer "+token)
		res := httptest.NewRecorder()
		panel.mux.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s: HTTP %d, want %d: %s", action, res.Code, want, res.Body)
		}
		return res.Body.Bytes()
	}

	order := telegrambot.StarsRequest{UserID: 4321, PlanID: "pro"}
	call("invoice", "wrong", order, http.StatusUnauthorized)
	var invoice telegrambot.StarsInvoice
	if err := json.Unmarshal(call("invoice", key, order, http.StatusOK), &invoice); err != nil || invoice.Plan.Stars != 100 {
		t.Fatalf("invalid invoice: %+v, %v", invoice, err)
	}

	// Editing the plan after an invoice must not change its price or entitlements.
	shop.Plans[0].Stars, shop.Plans[0].TrafficGiB = 200, 20
	if _, err := panel.addons.SaveTelegram(telegrambot.Config{Welcome: "Shop", Shop: shop}); err != nil {
		t.Fatal(err)
	}
	request := telegrambot.StarsRequest{UserID: 1000, Checkout: "checkout",
		StarsPayment: telegrambot.StarsPayment{Order: invoice.Order, Currency: "XTR", Amount: 100}}
	call("checkout", key, request, http.StatusConflict)
	request.UserID, request.Currency = order.UserID, "RUB"
	call("checkout", key, request, http.StatusBadRequest)
	request.Currency, request.Amount = "XTR", 200
	call("checkout", key, request, http.StatusConflict)
	request.Amount = 100
	payment := request
	payment.Charge = "charge"
	call("payment", key, payment, http.StatusConflict)
	call("checkout", key, request, http.StatusNoContent)
	if len(panel.xray.Clients()) != 0 {
		t.Fatal("checkout issued a subscription before payment")
	}
	request.Checkout = "duplicate-checkout"
	call("checkout", key, request, http.StatusConflict)
	payment.Checkout = ""
	shop.SubscriptionOrigin = ""
	if _, err := panel.addons.SaveTelegram(telegrambot.Config{Welcome: "Shop", Shop: shop}); err != nil {
		t.Fatal(err)
	}
	call("payment", key, payment, http.StatusAccepted)

	panel, err = New(cfg, web.Dist)
	if err != nil {
		t.Fatal(err)
	}
	shop.SubscriptionOrigin = "https://vpn.example"
	if _, err := panel.addons.SaveTelegram(telegrambot.Config{Welcome: "Shop", Shop: shop}); err != nil {
		t.Fatal(err)
	}
	if got := string(call("purchases", key, order, http.StatusOK)); !strings.Contains(got, "https://vpn.example/sub/") {
		t.Fatalf("paid order was not recovered after restart: %s", got)
	}
	first := string(call("payment", key, payment, http.StatusOK))
	if !strings.Contains(first, "https://vpn.example/sub/") {
		t.Fatalf("subscription URL missing: %s", first)
	}

	panel, err = New(cfg, web.Dist)
	if err != nil {
		t.Fatal(err)
	}
	if replay := string(call("payment", key, payment, http.StatusOK)); replay != first {
		t.Fatalf("payment replay changed the subscription: %s", replay)
	}
	if clients := panel.xray.Clients(); len(clients) != 1 || clients[0].TrafficLimit != 10<<30 ||
		clients[0].IPLimit != 3 || clients[0].HWIDLimit != 2 || clients[0].ExpiresAt == nil {
		t.Fatalf("stored plan was not applied exactly once: %+v", clients)
	}
	if got := string(call("purchases", key, order, http.StatusOK)); !strings.Contains(got, "https://vpn.example/sub/") {
		t.Fatalf("buyer cannot retrieve subscription: %s", got)
	}
	order.UserID = 1000
	if got := string(call("purchases", key, order, http.StatusOK)); strings.Contains(got, "/sub/") {
		t.Fatalf("subscription exposed to another account: %s", got)
	}
}
