package telegrambot

import (
	"context"
	"errors"
	"fmt"
)

type GatewayRequest struct {
	UserID      int64  `json:"telegram_user_id"`
	BotUsername string `json:"bot_username,omitempty"`
	PlanID      string `json:"plan_id,omitempty"`
	Provider    string `json:"provider,omitempty"`
	Order       string `json:"order,omitempty"`
}

type GatewayLink struct {
	Order string `json:"order"`
	URL   string `json:"url"`
	Plan  Plan   `json:"plan"`
}

type PlanMethods struct {
	Plan        Plan            `json:"plan"`
	Methods     []PaymentMethod `json:"methods"`
	Description string          `json:"description,omitempty"`
}

func (b *Bot) showMethods(ctx context.Context, user int64, planID string) error {
	var view PlanMethods
	if err := b.panel.post(ctx, "gateways/methods", GatewayRequest{UserID: user, PlanID: planID}, &view); err != nil || len(view.Methods) == 0 {
		return b.sendText(ctx, user, "Для этого тарифа пока нет доступных способов оплаты.", nil, false)
	}
	buttons := make([][]map[string]string, 0, len(view.Methods))
	for _, method := range view.Methods {
		price := RUBPrice(view.Plan.RUBMinor) + " ₽"
		if method.ID == "stars" {
			price = fmt.Sprintf("%d ⭐", view.Plan.Stars)
		}
		buttons = append(buttons, []map[string]string{{"text": method.Name + " · " + price, "callback_data": method.ID + ":" + view.Plan.ID}})
	}
	return b.sendText(ctx, user, "Выберите способ оплаты — "+view.Plan.Name+"\n\n"+view.Description, map[string]any{"inline_keyboard": buttons}, false)
}

func (b *Bot) gatewayInvoice(ctx context.Context, user int64, provider, plan, username string) error {
	var invoice GatewayLink
	err := b.panel.post(ctx, "gateways/invoice", GatewayRequest{UserID: user, PlanID: plan, Provider: provider, BotUsername: username}, &invoice)
	if _, urlErr := parseHTTPS(invoice.URL); err != nil || urlErr != nil || len(invoice.Order) != 48 {
		return b.sendText(ctx, user, "Не удалось создать счёт. Выберите способ оплаты ещё раз или обратитесь в /paysupport.", nil, false)
	}
	keyboard := [][]map[string]string{
		{{"text": "Оплатить", "url": invoice.URL}},
		{{"text": "Проверить оплату", "callback_data": "check:" + invoice.Order}},
	}
	return b.sendText(ctx, user, fmt.Sprintf("%s · %s ₽\nПосле оплаты нажмите «Проверить оплату».", invoice.Plan.Name, RUBPrice(invoice.Plan.RUBMinor)), map[string]any{"inline_keyboard": keyboard}, false)
}

func (b *Bot) gatewayCheck(ctx context.Context, user int64, order string) error {
	var sub subscriptionResult
	err := b.panel.post(ctx, "gateways/check", GatewayRequest{UserID: user, Order: order}, &sub)
	if errors.Is(err, errPaymentPending) {
		return b.sendText(ctx, user, "Оплата получена. Подписку можно получить командой /subscription.", nil, false)
	}
	if err != nil {
		return b.sendText(ctx, user, "Не удалось проверить оплату. Повторите через несколько секунд или обратитесь в /paysupport.", nil, false)
	}
	if link := subscriptionText(sub); link != "" {
		return b.sendText(ctx, user, "Оплата получена. Ваша подписка\n\n"+link, nil, true)
	}
	return b.sendText(ctx, user, "Платёж пока не подтверждён шлюзом.", nil, false)
}
