package telegrambot

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type gatewayTransport func(*http.Request) (*http.Response, error)

func (f gatewayTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGatewayInvoicesAndVerifiedAmounts(t *testing.T) {
	previous := gatewayClient
	defer func() { gatewayClient = previous }()
	tests := []struct {
		provider, host, createPath, statusPath, created, paid string
	}{
		{"cispay", "api.cispay.app", "/payments", "/payments/status?id=test-id",
			`{"id":"test-id","payment_url":"https://checkout.example/pay"}`, `{"id":"test-id","status":"PAID","currency":"RUB","amount":12345}`},
		{"rollypay", "rollypay.io", "/api/v1/payments", "/api/v1/payments/test-id",
			`{"payment_id":"test-id","pay_url":"https://checkout.example/pay"}`, `{"payment_id":"test-id","status":"paid","payment_currency":"RUB","amount":"123.45"}`},
		{"platega", "api.payplatform.cc", "/v2/transaction/process", "/transaction/test-id",
			`{"transactionId":"test-id","url":"https://checkout.example/pay"}`, `{"id":"test-id","status":"CONFIRMED","paymentDetails":{"currency":"RUB","amount":123.45}}`},
		{"shiftpay", "api.shiftpay.cc", "/api/v1/payments", "/api/v1/payments/test-id",
			`{"id":"test-id","checkout_url":"https://checkout.example/pay"}`, `{"id":"test-id","status":"paid","currency":"RUB","amount":"123.45","livemode":true}`},
		{"anore", "api.anore.cc", "/v1/payments", "/v1/payments/test-id",
			`{"success":true,"id":"test-id","paymentUrl":"https://checkout.example/pay"}`, `{"success":true,"id":"test-id","status":"paid","paid":true,"currency":"rub","amount":123.45}`},
		{"lava", "api.lava.ru", "/business/invoice/create", "/business/invoice/status",
			`{"status_check":true,"status":200,"data":{"id":"test-id","status":0,"url":"https://checkout.example/pay"}}`, `{"status_check":true,"status":200,"data":{"id":"test-id","status":"success","amount":123.45}}`},
		{"yookassa", "api.yookassa.ru", "/v3/payments", "/v3/payments/test-id",
			`{"id":"test-id","confirmation":{"confirmation_url":"https://checkout.example/pay"}}`, `{"id":"test-id","status":"succeeded","paid":true,"test":false,"amount":{"value":"123.45","currency":"RUB"}}`},
	}
	key := GatewaySettings{Merchant: "42", KeyID: "key-id", Secret: "key-secret"}
	for _, test := range tests {
		t.Run(test.provider, func(t *testing.T) {
			gatewayClient = &http.Client{Transport: gatewayTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != test.host {
					t.Errorf("wrong API host: %s", r.URL.Host)
				}
				path := r.URL.RequestURI()
				payload := test.paid
				if path == test.createPath {
					payload = test.created
					if r.Method != "POST" {
						t.Errorf("create must use POST")
					}
				} else if path != test.statusPath {
					t.Errorf("bad endpoint: %s", path)
				}
				if test.provider == "lava" || test.provider == "shiftpay" {
					raw, err := io.ReadAll(r.Body)
					if err != nil {
						t.Fatal(err)
					}
					if test.provider == "lava" && r.Header.Get("Signature") != gatewaySignature(key.Secret, raw) {
						t.Error("Lava body signature mismatch")
					}
					if test.provider == "shiftpay" {
						digest := fmt.Sprintf("%x", sha256.Sum256(raw))
						canonical := strings.Join([]string{r.Method, path, r.Header.Get("X-Timestamp"), r.Header.Get("X-Nonce"), digest}, "\n")
						if r.Header.Get("X-Signature") != "v1="+gatewaySignature(key.Secret, []byte(canonical)) {
							t.Error("ShiftPay request signature mismatch")
						}
					}
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload))}, nil
			})}
			order := GatewayOrder{ID: "order-12345", Amount: 12345, UserID: 1, Name: "Plan", ReturnURL: "https://vpn.example/"}
			invoice, err := GatewayCreate(t.Context(), test.provider, key, order)
			if err != nil || invoice.ID != "test-id" || invoice.URL != "https://checkout.example/pay" {
				t.Fatalf("unexpected invoice: %+v, %v", invoice, err)
			}
			if paid, err := GatewayPaid(t.Context(), test.provider, key, order, invoice.ID); err != nil || !paid {
				t.Fatalf("valid payment rejected: %v", err)
			}
			order.Amount++
			if paid, err := GatewayPaid(t.Context(), test.provider, key, order, invoice.ID); paid || err != ErrGatewayMismatch {
				t.Fatalf("amount mismatch was not rejected: %v", err)
			}
		})
	}
}
