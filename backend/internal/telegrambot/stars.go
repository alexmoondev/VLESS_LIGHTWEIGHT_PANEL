package telegrambot

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode"
)

var errRetryPayment = errors.New("Telegram payment could not be recorded; retrying")

const StarsCurrency = "XTR"
const MaxPlans = 12

type Plan struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Stars      int    `json:"stars"`
	RUBMinor   int64  `json:"rub_minor,omitempty"`
	Days       int    `json:"days"`
	TrafficGiB int64  `json:"traffic_gib"`
	IPLimit    int    `json:"ip_limit"`
	HWIDLimit  int    `json:"hwid_limit"`
}

func (p Plan) Description() string {
	traffic := "без лимита"
	if p.TrafficGiB > 0 {
		traffic = fmt.Sprintf("%d ГиБ", p.TrafficGiB)
	}
	return p.formatDetails(traffic, p.IPLimit, p.HWIDLimit)
}

func (p Plan) formatDetails(traffic string, ipLimit, deviceLimit int) string {
	return fmt.Sprintf("Срок: %d дн.\nТрафик: %s\nIP: %s\nУстройства: %s", p.Days, traffic, limitLabel(ipLimit), limitLabel(deviceLimit))
}

func limitLabel(limit int) string {
	if limit == 0 {
		return "без лимита"
	}
	return fmt.Sprint(limit)
}

func (s *Shop) normalizePlans() error {
	if len(s.Plans) > MaxPlans {
		return fmt.Errorf("at most %d Telegram plans are supported", MaxPlans)
	}
	seen := map[string]bool{}
	for i := range s.Plans {
		p := &s.Plans[i]
		p.ID = strings.TrimSpace(p.ID)
		p.Name = strings.TrimSpace(p.Name)
		if !commandName.MatchString(p.ID) || seen[p.ID] {
			return errors.New("Telegram plan IDs must be unique and use 1–32 Latin lowercase letters, digits or underscores")
		}
		if !validText(p.Name, 32) || strings.ContainsFunc(p.Name, unicode.IsControl) || p.Stars < 0 || p.Stars > 10000 || p.RUBMinor < 0 || p.RUBMinor > 100000000 || (p.Stars == 0 && p.RUBMinor == 0) ||
			p.Days < 1 || p.Days > 3650 || p.TrafficGiB < 0 || p.TrafficGiB > 1000000 ||
			p.IPLimit < 0 || p.IPLimit > 1000 || p.HWIDLimit < 0 || p.HWIDLimit > 1000 {
			return fmt.Errorf("invalid name, price, duration or limits for Telegram plan %d", i+1)
		}
		seen[p.ID] = true
	}
	return nil
}

func (s *Shop) FindPlan(id string) (Plan, bool) {
	for _, plan := range s.Plans {
		if plan.ID == id {
			return plan, true
		}
	}
	return Plan{}, false
}

type StarsPayment struct {
	Currency string `json:"currency"`
	Amount   int    `json:"total_amount"`
	Order    string `json:"invoice_payload"`
	Charge   string `json:"telegram_payment_charge_id,omitempty"`
}

type StarsRequest struct {
	UserID   int64  `json:"telegram_user_id"`
	PlanID   string `json:"plan_id,omitempty"`
	Checkout string `json:"checkout_id,omitempty"`
	StarsPayment
}

type StarsInvoice struct {
	Order       string `json:"order"`
	Plan        Plan   `json:"plan"`
	Description string `json:"description,omitempty"`
}

type telegramUser struct {
	ID    int64 `json:"id"`
	IsBot bool  `json:"is_bot"`
}

type checkoutQuery struct {
	ID   string       `json:"id"`
	From telegramUser `json:"from"`
	StarsPayment
}

type callbackQuery struct {
	ID      string       `json:"id"`
	From    telegramUser `json:"from"`
	Data    string       `json:"data"`
	Message *struct {
		Chat struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		} `json:"chat"`
	} `json:"message"`
}

func (b *Bot) buyPlan(ctx context.Context, query *callbackQuery, username string) error {
	if err := b.call(ctx, "answerCallbackQuery", map[string]string{"callback_query_id": query.ID}, nil); err != nil {
		return err
	}
	if query.Message == nil || query.Message.Chat.Type != "private" ||
		query.From.IsBot || query.From.ID <= 0 || query.Message.Chat.ID != query.From.ID {
		return nil
	}
	if b.panel == nil {
		return b.sendText(ctx, query.From.ID, "Покупка пока недоступна.", nil, false)
	}
	method, id, found := strings.Cut(query.Data, ":")
	if !found {
		return nil
	}
	switch method {
	case "plan":
		return b.showMethods(ctx, query.From.ID, id)
	case "check":
		return b.gatewayCheck(ctx, query.From.ID, id)
	case "stars":
	default:
		return b.gatewayInvoice(ctx, query.From.ID, method, id, username)
	}
	var invoice StarsInvoice
	if err := b.panel.post(ctx, "invoice", StarsRequest{UserID: query.From.ID, PlanID: id}, &invoice); err != nil {
		return b.sendText(ctx, query.From.ID, "Не удалось создать счёт. Откройте /shop ещё раз или обратитесь в /paysupport.", nil, false)
	}
	description := invoice.Description
	if description == "" {
		description = invoice.Plan.Description()
	}
	return b.call(ctx, "sendInvoice", map[string]any{
		"chat_id": query.From.ID, "title": invoice.Plan.Name, "description": description,
		"payload": invoice.Order, "provider_token": "", "currency": StarsCurrency,
		"start_parameter": "shop", "prices": []map[string]any{{"label": invoice.Plan.Name, "amount": invoice.Plan.Stars}},
	}, nil)
}

func (b *Bot) finishPayment(ctx context.Context, userID int64, payment StarsPayment) error {
	if b.panel == nil {
		return errRetryPayment
	}
	var sub subscriptionResult
	err := b.panel.post(ctx, "payment", StarsRequest{UserID: userID, StarsPayment: payment}, &sub)
	if errors.Is(err, errPaymentPending) {
		return b.sendText(ctx, userID, "Оплата получена. Ссылка появится в /subscription. Если нужна помощь, напишите в /paysupport.", nil, false)
	}
	if err != nil {
		var status panelStatus
		if errors.As(err, &status) && (status == http.StatusBadRequest || status == http.StatusConflict) {
			log.Printf("paid Telegram Stars event did not match an order for user %d", userID)
			return b.sendText(ctx, userID, "Не удалось сопоставить оплату со счётом. Обратитесь в /paysupport.", nil, false)
		}
		return errRetryPayment
	}
	link := subscriptionText(sub)
	if link == "" {
		return b.sendText(ctx, userID, "Оплата получена. Ссылка доступна в /subscription.", nil, false)
	}
	return b.sendText(ctx, userID, "Оплата получена. Ваша подписка\n\n"+link, nil, true)
}

func subscriptionText(sub subscriptionResult) string {
	if _, err := parseHTTPS(sub.Subscription); err != nil || sub.ExpiresAt.IsZero() {
		return ""
	}
	return fmt.Sprintf("До %s\n%s", sub.ExpiresAt.UTC().Format("02.01.2006 15:04 UTC"), sub.Subscription)
}

func (b *Bot) starsSubscriptions(ctx context.Context, userID int64) string {
	var result struct {
		Subscriptions []subscriptionResult `json:"subscriptions"`
		Pending       bool                 `json:"pending"`
	}
	if b.panel == nil || b.panel.post(ctx, "purchases", StarsRequest{UserID: userID}, &result) != nil {
		return "Сейчас не удалось получить подписки. Попробуйте позже или обратитесь в /paysupport."
	}
	var reply strings.Builder
	for _, sub := range result.Subscriptions {
		link := subscriptionText(sub)
		if link != "" && reply.Len()+len(link) < 3800 {
			reply.WriteString(link + "\n\n")
		}
	}
	if result.Pending {
		reply.WriteString("Одна из оплаченных подписок ещё готовится. Попробуйте позже или обратитесь в /paysupport.")
	}
	if reply.Len() == 0 {
		return "У вас пока нет активных оплаченных подписок."
	}
	return strings.TrimSpace(reply.String())
}

func (b *Bot) preCheckout(ctx context.Context, query *checkoutQuery) error {
	check, cancel := context.WithTimeout(ctx, 3*time.Second)
	ok := !query.From.IsBot && b.panel != nil && b.panel.post(check, "checkout",
		StarsRequest{UserID: query.From.ID, Checkout: query.ID, StarsPayment: query.StarsPayment}, nil) == nil
	cancel()
	answer, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	params := map[string]any{"pre_checkout_query_id": query.ID, "ok": ok}
	if !ok {
		params["error_message"] = "Этот счёт недоступен. Создайте новый через /shop."
	}
	return b.call(answer, "answerPreCheckoutQuery", params, nil)
}
