package server

import (
	"crypto/rand"
	_ "embed"
	"fmt"
	"html/template"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"vlesspanel/backend/internal/standalone"
)

//go:embed subscription.html
var subscriptionHTML string

var subscriptionPage = template.Must(template.New("subscription").Parse(subscriptionHTML))

func acceptsSubscriptionHTML(headers []string) bool {
	html, plain := 0.0, 0.0
	for _, header := range headers {
		for _, raw := range strings.Split(header, ",") {
			media, params, err := mime.ParseMediaType(strings.TrimSpace(raw))
			if err != nil {
				continue
			}
			weight := 1.0
			if q, exists := params["q"]; exists {
				weight, err = strconv.ParseFloat(q, 64)
				if err != nil || weight < 0 || weight > 1 {
					continue
				}
			}
			switch media {
			case "text/html":
				html = max(html, weight)
			case "text/plain", "application/octet-stream":
				plain = max(plain, weight)
			}
		}
	}
	return html > 0 && html >= plain
}

func subscriptionUserinfo(details standalone.SubscriptionDetails) string {
	value := fmt.Sprintf("upload=0; download=%d; total=%d", details.Traffic, details.TrafficLimit)
	if details.ExpiresAt != nil {
		value += fmt.Sprintf("; expire=%d", details.ExpiresAt.Unix())
	}
	return value
}

type subscriptionLabels struct {
	Type, Account, Status, Traffic, Expires, Unlimited, Never, Copy, Copied, Support, HowTo, HWID string
	Statuses                                                                                      map[string]string
}

var subscriptionEN = subscriptionLabels{
	Type: "VPN subscription", Account: "Account", Status: "Status", Traffic: "Traffic", Expires: "Expires (UTC)",
	Unlimited: "Unlimited", Never: "No expiration", Copy: "Copy URL", Copied: "Copied", Support: "Support",
	HowTo:    "Copy the subscription URL and add it in your VPN app.",
	HWID:     "Your VPN app must support device identification (X-HWID).",
	Statuses: map[string]string{"active": "Active", "expired": "Expired", "traffic_limit": "Traffic limit reached", "ip_limit": "IP limit reached"},
}

var subscriptionRU = subscriptionLabels{
	Type: "VPN-подписка", Account: "Аккаунт", Status: "Статус", Traffic: "Трафик", Expires: "Действует до (UTC)",
	Unlimited: "Без лимита", Never: "Без срока", Copy: "Скопировать URL", Copied: "Скопировано", Support: "Поддержка",
	HowTo:    "Скопируйте URL подписки и добавьте его в VPN-приложении.",
	HWID:     "VPN-приложение должно поддерживать идентификацию устройства (X-HWID).",
	Statuses: map[string]string{"active": "Активна", "expired": "Истекла", "traffic_limit": "Лимит трафика исчерпан", "ip_limit": "Достигнут лимит IP"},
}

func (s *Server) handleSubscriptionPage(w http.ResponseWriter, r *http.Request) {
	details, err := s.xray.SubscriptionDetails(r.PathValue("token"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	lang, labels := "en", subscriptionEN
	if preference := strings.TrimSpace(strings.ToLower(r.Header.Get("Accept-Language"))); preference == "ru" ||
		strings.HasPrefix(preference, "ru-") || strings.HasPrefix(preference, "ru,") || strings.HasPrefix(preference, "ru;") {
		lang, labels = "ru", subscriptionRU
	}
	if details.Accent == "" {
		details.Accent = "#6366f1"
	}
	expiry := labels.Never
	if details.ExpiresAt != nil {
		expiry = details.ExpiresAt.UTC().Format("2006-01-02 15:04")
	}
	traffic := fmt.Sprintf("%.2f GiB / %s", float64(details.Traffic)/(1<<30), labels.Unlimited)
	if details.TrafficLimit > 0 {
		traffic = fmt.Sprintf("%.2f / %.2f GiB", float64(details.Traffic)/(1<<30), float64(details.TrafficLimit)/(1<<30))
	}
	nonce := rand.Text()
	w.Header().Add("Vary", "Accept-Language")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+nonce+"'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	_ = subscriptionPage.Execute(w, struct {
		standalone.SubscriptionDetails
		Labels                                         subscriptionLabels
		Lang, Nonce, Expiry, TrafficLabel, StatusLabel string
	}{details, labels, lang, nonce, expiry, traffic, labels.Statuses[details.Status]})
}
