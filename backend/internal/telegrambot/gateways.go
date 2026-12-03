package telegrambot

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type GatewayInvoice struct {
	ID  string
	URL string
}

type GatewayOrder struct {
	ID        string
	UserID    int64
	Amount    int64
	Name      string
	ReturnURL string
}

type gatewayAmount struct {
	Amount   json.RawMessage `json:"amount"`
	Value    json.RawMessage `json:"value"`
	Currency string          `json:"currency"`
}

type gatewayResponse struct {
	ID              string          `json:"id"`
	InvoiceID       string          `json:"invoiceId"`
	PaymentID       string          `json:"payment_id"`
	TransactionID   string          `json:"transactionId"`
	URL             string          `json:"url"`
	Redirect        string          `json:"redirect"`
	PayURL          string          `json:"pay_url"`
	PaymentURL      string          `json:"payment_url"`
	AnoreURL        string          `json:"paymentUrl"`
	CheckoutURL     string          `json:"checkout_url"`
	Status          json.RawMessage `json:"status"`
	InvoiceStatus   string          `json:"invoiceStatus"`
	StatusCheck     bool            `json:"status_check"`
	Success         bool            `json:"success"`
	Paid            bool            `json:"paid"`
	Test            bool            `json:"test"`
	Sandbox         bool            `json:"is_sandbox"`
	Livemode        bool            `json:"livemode"`
	Amount          json.RawMessage `json:"amount"`
	Sum             json.RawMessage `json:"sum"`
	Currency        string          `json:"currency"`
	PaymentCurrency string          `json:"payment_currency"`
	SourceCurrency  string          `json:"source_currency"`
	SourceAmount    json.RawMessage `json:"source_amount"`
	PaymentDetails  gatewayAmount   `json:"paymentDetails"`
	Confirmation    struct {
		URL string `json:"confirmation_url"`
	} `json:"confirmation"`
	Data json.RawMessage `json:"data"`
}

var gatewayClient = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
var gatewayID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)
var decimal = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?$`)
var ErrGatewayMismatch = errors.New("gateway response does not match the stored order")

func RUBPrice(minor int64) string { return fmt.Sprintf("%d.%02d", minor/100, minor%100) }

func gatewayAmountMatches(raw json.RawMessage, expected int64, minor bool) bool {
	value := strings.Trim(string(raw), "\"")
	if len(value) > 64 || !decimal.MatchString(value) {
		return false
	}
	amount, ok := new(big.Rat).SetString(value)
	if !ok {
		return false
	}
	divisor := int64(100)
	if minor {
		divisor = 1
	}
	return amount.Cmp(big.NewRat(expected, divisor)) == 0
}

func GatewayCreate(ctx context.Context, provider string, settings GatewaySettings, order GatewayOrder) (GatewayInvoice, error) {
	response, err := callGateway(ctx, provider, settings, order, "")
	if err != nil {
		return GatewayInvoice{}, err
	}
	invoice := GatewayInvoice{ID: response.ID}
	switch provider {
	case "cispay":
		invoice.URL = response.PaymentURL
	case "rollypay":
		invoice = GatewayInvoice{response.PaymentID, response.PayURL}
	case "platega":
		invoice = GatewayInvoice{response.TransactionID, response.URL}
		if response.Redirect != "" {
			invoice.URL = response.Redirect
		}
	case "shiftpay":
		invoice.URL = response.CheckoutURL
	case "anore":
		invoice.URL = response.AnoreURL
	case "lava":
		invoice.URL = response.URL
		if invoice.ID == "" {
			invoice.ID = response.InvoiceID
		}
	case "yookassa":
		invoice.URL = response.Confirmation.URL
	}
	if !gatewayID.MatchString(invoice.ID) {
		return GatewayInvoice{}, ErrGatewayMismatch
	}
	if _, err := parseHTTPS(invoice.URL); err != nil {
		return GatewayInvoice{}, ErrGatewayMismatch
	}
	return invoice, nil
}

func GatewayPaid(ctx context.Context, provider string, settings GatewaySettings, order GatewayOrder, paymentID string) (bool, error) {
	if !gatewayID.MatchString(paymentID) {
		return false, ErrGatewayMismatch
	}
	r, err := callGateway(ctx, provider, settings, order, paymentID)
	if err != nil {
		return false, err
	}
	id, currency, amount, paid, minor := r.ID, r.Currency, r.Amount, false, false
	status := strings.Trim(string(r.Status), "\"")
	switch provider {
	case "cispay":
		paid, minor = status == "PAID" && !r.Sandbox, true
		if r.SourceCurrency == "RUB" && len(r.SourceAmount) > 0 && string(r.SourceAmount) != "null" {
			currency, amount = r.SourceCurrency, r.SourceAmount
		}
		if currency == "" {
			currency = "RUB"
		}
	case "rollypay":
		id, currency, paid = r.PaymentID, r.PaymentCurrency, status == "paid" && !r.Test
	case "platega":
		currency, amount, paid = r.PaymentDetails.Currency, r.PaymentDetails.Amount, status == "CONFIRMED"
	case "shiftpay":
		paid = status == "paid" && r.Livemode
	case "anore":
		paid = status == "paid" && r.Success && r.Paid
	case "lava":
		currency, amount, paid = "RUB", r.Amount, status == "success" || r.InvoiceStatus == "success"
		if len(amount) == 0 {
			amount = r.Sum
		}
		if id == "" {
			id = r.InvoiceID
		}

	case "yookassa":
		var details gatewayAmount
		if json.Unmarshal(r.Amount, &details) != nil {
			return false, ErrGatewayMismatch
		}
		currency, amount, paid = details.Currency, details.Value, status == "succeeded" && r.Paid && !r.Test
	}
	if id != paymentID {
		return false, ErrGatewayMismatch
	}
	if !paid {
		return false, nil
	}
	if !strings.EqualFold(currency, "RUB") || !gatewayAmountMatches(amount, order.Amount, minor) {
		return false, ErrGatewayMismatch
	}
	return true, nil
}

func gatewaySignature(secret string, body []byte) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

func callGateway(ctx context.Context, provider string, key GatewaySettings, order GatewayOrder, paymentID string) (gatewayResponse, error) {
	create := paymentID == ""
	method := http.MethodGet
	if create {
		method = http.MethodPost
	}
	var origin, path string
	var body map[string]any
	headers := make(http.Header)
	amount := RUBPrice(order.Amount)
	user := strconv.FormatInt(order.UserID, 10)
	idPath := url.PathEscape(paymentID)
	switch provider {
	case "cispay":
		origin, path = "https://api.cispay.app", "/payments/status?id="+url.QueryEscape(paymentID)
		headers.Set("X-Shop-Id", key.Merchant)
		headers.Set("X-Api-Key", key.Secret)
		if create {
			path = "/payments"
			body = map[string]any{"amount": order.Amount, "currency": "RUB", "order_id": order.ID, "description": order.Name, "customer_id": user, "redirect_success_url": order.ReturnURL}
		}
	case "rollypay":
		origin, path = "https://rollypay.io", "/api/v1/payments/"+idPath
		headers.Set("X-API-Key", key.Secret)
		headers.Set("X-Nonce", hex.EncodeToString(randBytes()))
		if create {
			path = "/api/v1/payments"
			body = map[string]any{"amount": amount, "payment_currency": "RUB", "order_id": order.ID, "description": order.Name, "success_redirect_url": order.ReturnURL}
		}
	case "platega":
		origin, path = "https://api.payplatform.cc", "/transaction/"+idPath
		headers.Set("X-MerchantId", key.Merchant)
		headers.Set("X-Secret", key.Secret)
		if create {
			path = "/v2/transaction/process"
			body = map[string]any{"paymentDetails": map[string]any{"amount": json.Number(amount), "currency": "RUB"}, "description": order.Name, "return": order.ReturnURL, "failedUrl": order.ReturnURL, "payload": order.ID, "orderId": order.ID, "metadata": map[string]string{"userId": user, "user_email": user + "@telegram.org"}}
		}
	case "shiftpay":
		origin, path = "https://api.shiftpay.cc", "/api/v1/payments/"+idPath
		headers.Set("X-Project-Id", key.Merchant)
		headers.Set("X-Key-Id", key.KeyID)
		if create {
			path = "/api/v1/payments"
			headers.Set("Idempotency-Key", order.ID)
			body = map[string]any{"amount": amount, "currency": "RUB", "merchant_order_id": order.ID, "description": order.Name, "customer": map[string]string{"telegram_id": user}}
		}
	case "anore":
		origin, path = "https://api.anore.cc", "/v1/payments/"+idPath
		headers.Set("Authorization", "Bearer "+key.Secret)
		if create {
			path = "/v1/payments"
			body = map[string]any{"amount": json.Number(amount), "currency": "RUB", "orderId": order.ID, "description": order.Name, "successurl": order.ReturnURL, "user_identity": map[string]string{"type": "telegram_id", "value": user}}
			if key.Merchant != "" {
				body["shopId"] = json.Number(key.Merchant)
			}
		}
	case "lava":
		origin, path, method = "https://api.lava.ru", "/business/invoice/status", http.MethodPost
		body = map[string]any{"shopId": key.Merchant, "invoiceId": paymentID}
		if create {
			path = "/business/invoice/create"
			body = map[string]any{"shopId": key.Merchant, "sum": json.Number(amount), "orderId": order.ID, "comment": order.Name, "successUrl": order.ReturnURL}
		}
	case "yookassa":
		origin, path = "https://api.yookassa.ru", "/v3/payments/"+idPath
		if create {
			path = "/v3/payments"
			headers.Set("Idempotence-Key", order.ID)
			body = map[string]any{"amount": map[string]string{"value": amount, "currency": "RUB"}, "capture": true, "confirmation": map[string]string{"type": "redirect", "return_url": order.ReturnURL}, "description": order.Name, "metadata": map[string]string{"order_id": order.ID}}
		}
	default:
		return gatewayResponse{}, errors.New("unknown payment gateway")
	}
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			return gatewayResponse{}, errors.New("invalid gateway request")
		}
		headers.Set("Content-Type", "application/json")
	}
	if provider == "lava" {
		headers.Set("Signature", gatewaySignature(key.Secret, raw))
	}
	if provider == "shiftpay" {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		nonce := hex.EncodeToString(randBytes())
		digest := fmt.Sprintf("%x", sha256.Sum256(raw))
		headers.Set("X-Timestamp", ts)
		headers.Set("X-Nonce", nonce)
		headers.Set("X-Signature", "v1="+gatewaySignature(key.Secret, []byte(strings.Join([]string{method, path, ts, nonce, digest}, "\n"))))
	}
	req, err := http.NewRequestWithContext(ctx, method, origin+path, bytes.NewReader(raw))
	if err != nil {
		return gatewayResponse{}, errors.New("invalid gateway request")
	}
	headers.Set("Accept", "application/json")
	req.Header = headers
	if provider == "yookassa" {
		req.SetBasicAuth(key.Merchant, key.Secret)
	}
	res, err := gatewayClient.Do(req)
	if err != nil {
		return gatewayResponse{}, fmt.Errorf("%s API unavailable", provider)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return gatewayResponse{}, fmt.Errorf("%s API HTTP %d", provider, res.StatusCode)
	}
	var result gatewayResponse
	if json.NewDecoder(io.LimitReader(res.Body, 128<<10)).Decode(&result) != nil {
		return gatewayResponse{}, fmt.Errorf("invalid %s API response", provider)
	}
	if provider == "lava" {
		var data gatewayResponse
		if !result.StatusCheck || json.Unmarshal(result.Data, &data) != nil {
			return gatewayResponse{}, fmt.Errorf("Lava API rejected the request")
		}
		result = data
	}
	return result, nil
}

func randBytes() []byte {
	buffer := make([]byte, 24)
	rand.Read(buffer)
	return buffer
}
