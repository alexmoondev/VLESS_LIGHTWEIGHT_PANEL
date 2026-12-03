package telegrambot

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStarsBotInvoiceAndCheckout(t *testing.T) {
	panelRequests := 0
	order := strings.Repeat("b", 48)
	panelServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panelRequests++
		var data StarsRequest
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil || data.UserID != 4321 ||
			r.Header.Get("Authorization") != "Bearer bot-key" {
			t.Errorf("unexpected panel request: %+v, %v", data, err)
		}
		switch r.URL.Path {
		case "/api/addons/telegram-bot/stars/invoice":
			if data.PlanID != "pro" {
				t.Errorf("wanted Pro plan: %+v", data)
			}
			_ = json.NewEncoder(w).Encode(StarsInvoice{Order: order, Plan: Plan{ID: "pro", Name: "Pro", Stars: 100, Days: 30}})
		case "/api/addons/telegram-bot/stars/checkout":
			if data.Order != order || data.Checkout != "check-id" || data.Amount != 100 || data.Currency != StarsCurrency {
				t.Errorf("unexpected checkout: %+v", data)
			}
			w.WriteHeader(http.StatusNoContent)
		case "/api/addons/telegram-bot/stars/payment":
			if data.Order != order || data.Charge != "charge-id" {
				t.Errorf("unexpected payment: %+v", data)
			}
			fmt.Fprintln(w, `{"subscription":"https://vpn.example/sub/paid","expires_at":"2027-01-01T00:00:00Z"}`)
		default:
			t.Errorf("unexpected route: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer panelServer.Close()
	var methods []string
	botServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.URL.Path)
		var data map[string]any
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
			t.Error(err)
		}
		switch r.URL.Path {
		case "/sendInvoice":
			want := `[{"amount":100,"label":"Pro"}]`
			raw, _ := json.Marshal(data["prices"])
			if data["currency"] != "XTR" || data["payload"] != order || data["provider_token"] != "" || string(raw) != want {
				t.Errorf("invalid Stars invoice: %+v", data)
			}
		case "/answerPreCheckoutQuery":
			if data["ok"] != true {
				t.Errorf("valid checkout denied: %+v", data)
			}
		case "/sendMessage":
			if !strings.Contains(fmt.Sprint(data["text"]), "https://vpn.example/sub/paid") || data["link_preview_options"] == nil {
				t.Errorf("invalid subscription message: %+v", data)
			}
		}
		fmt.Fprintln(w, `{"ok":true,"result":true}`)
	}))
	defer botServer.Close()
	panel, err := NewPanelClient(panelServer.URL, "bot-key")
	if err != nil {
		t.Fatal(err)
	}
	bot := Bot{panel: panel, config: Config{Shop: &Shop{}}, baseURL: botServer.URL + "/", client: botServer.Client()}
	var event update
	if err := json.Unmarshal([]byte(`{"callback_query":{"id":"callback","from":{"id":4321},"data":"stars:pro","message":{"chat":{"type":"private","id":4321}}}}`), &event); err != nil {
		t.Fatal(err)
	}
	if err := bot.reply(t.Context(), event, "ShopBot"); err != nil {
		t.Fatal(err)
	}
	payment := StarsPayment{Order: order, Currency: "XTR", Amount: 100}
	if err := bot.preCheckout(t.Context(), &checkoutQuery{ID: "check-id", From: telegramUser{ID: 4321}, StarsPayment: payment}); err != nil {
		t.Fatal(err)
	}
	event = update{}
	raw := fmt.Sprintf(`{"message":{"from":{"id":4321},"chat":{"type":"private","id":4321},"successful_payment":{"currency":"XTR","total_amount":100,"invoice_payload":%q,"telegram_payment_charge_id":"charge-id"}}}`, order)
	if err := json.Unmarshal([]byte(raw), &event); err != nil {
		t.Fatal(err)
	}
	if err := bot.reply(t.Context(), event, "ShopBot"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(methods, " "); panelRequests != 3 || got != "/answerCallbackQuery /sendInvoice /answerPreCheckoutQuery /sendMessage" {
		t.Fatalf("unexpected calls: %s, %d panel requests", got, panelRequests)
	}
}

func TestCommandScript(t *testing.T) {
	reply, err := PreviewScript(t.Context(), `size(args) == 0 ? command : args[0] + " " + string(user_id)`, "/hello Ada")
	if err != nil || reply != "Ada 123456789" {
		t.Fatalf("script returned %q, %v", reply, err)
	}
	if _, err := PreviewScript(t.Context(), `user_id`, "/hello"); err == nil {
		t.Fatal("accepted a non-string result")
	}
	if _, err := PreviewScript(t.Context(), `args[0]`, "/hello"); err == nil {
		t.Fatal("accepted a runtime error")
	}
}
