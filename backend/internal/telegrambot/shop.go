package telegrambot

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"
)

type Shop struct {
	Access             *ShopAccess      `json:"access,omitempty"`
	Payments           *PaymentSettings `json:"payments,omitempty"`
	Plans              []Plan           `json:"plans,omitempty"`
	TrialInbound       string           `json:"trial_inbound"`
	TrialHours         int              `json:"trial_hours"`
	SubscriptionOrigin string           `json:"subscription_origin,omitempty"`
	SupportURL         string           `json:"support_url,omitempty"`
	PrivacyURL         string           `json:"privacy_url,omitempty"`
	TermsURL           string           `json:"terms_url,omitempty"`
	OfferURL           string           `json:"offer_url,omitempty"`
}

func (s *Shop) normalize() error {
	s.TrialInbound = strings.TrimSpace(s.TrialInbound)
	if s.TrialHours < 1 || s.TrialHours > 168 {
		return errors.New("set a trial duration of 1–168 hours")
	}
	s.SubscriptionOrigin = strings.TrimSpace(s.SubscriptionOrigin)
	if s.SubscriptionOrigin != "" {
		origin, err := parseHTTPS(s.SubscriptionOrigin)
		if err != nil || (origin.Path != "" && origin.Path != "/") || origin.RawQuery != "" || origin.ForceQuery || origin.Fragment != "" {
			return errors.New("subscription origin must be an HTTPS address without a path, query or fragment")
		}
		s.SubscriptionOrigin = origin.Scheme + "://" + origin.Host
	}
	for _, field := range []*string{&s.SupportURL, &s.PrivacyURL, &s.TermsURL, &s.OfferURL} {
		*field = strings.TrimSpace(*field)
		if *field != "" {
			if _, err := parseHTTPS(*field); err != nil {
				return errors.New("support and document links must be valid HTTPS URLs")
			}
		}
	}
	if err := s.normalizeAccess(); err != nil {
		return err
	}
	if err := s.normalizePayments(); err != nil {
		return err
	}
	return s.normalizePlans()
}

func parseHTTPS(value string) (*url.URL, error) {
	u, err := url.Parse(value)
	if err != nil || len(value) > 2048 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return nil, errors.New("invalid HTTPS URL")
	}
	return u, nil
}

const (
	trialButton   = "Получить триал"
	shopButton    = "Магазин"
	supportButton = "Поддержка"
)

func (b *Bot) shopReply(ctx context.Context, userID int64, text, username string) (string, any) {
	shop := b.config.Shop
	command := commandFrom(text, username)
	if command == "" {
		command = b.config.buttonCommand(text)
	}
	switch {
	case command == "trial":
		if b.panel == nil {
			return "Выдача триала пока недоступна.", nil
		}
		trial, err := b.panel.grantTrial(ctx, userID)
		if errors.Is(err, errTrialUsed) {
			return "Триал для этого аккаунта уже использован.", nil
		}
		if err != nil {
			log.Printf("could not grant Telegram trial: %v", err)
			return "Сейчас не удалось выдать триал. Попробуйте позже или обратитесь в поддержку.", nil
		}
		return fmt.Sprintf("Ваш триал действует до %s.\n\n%s", trial.ExpiresAt.UTC().Format("02.01.2006 15:04 UTC"), trial.Subscription), nil
	case command == "shop" && len(shop.Plans) > 0:
		var reply strings.Builder
		if b.panel == nil {
			reply.WriteString("Тарифы\nОплата пока недоступна.")
		} else {
			reply.WriteString("⚡ Выберите тариф и способ оплаты.")
		}
		buttons := make([][]map[string]string, 0, len(shop.Plans))
		for _, plan := range shop.Plans {
			description := shop.PlanDescription(plan)
			fmt.Fprintf(&reply, "\n\n%s\n%s", plan.Name, description)
			if b.panel == nil {
				if plan.RUBMinor > 0 {
					fmt.Fprintf(&reply, "\n%s ₽", RUBPrice(plan.RUBMinor))
				}
				if plan.Stars > 0 {
					fmt.Fprintf(&reply, "\n%d ⭐", plan.Stars)
				}
				continue
			}
			label := "Оплатить"
			if len(shop.Plans) > 1 {
				label += " — " + plan.Name
			}
			buttons = append(buttons, []map[string]string{{"text": label, "callback_data": "plan:" + plan.ID}})
		}
		if len(buttons) == 0 {
			return reply.String(), nil
		}
		if shop.TermsURL != "" || shop.OfferURL != "" {
			reply.WriteString("\n\nПеред оплатой ознакомьтесь с условиями в /support.")
		}
		return reply.String(), map[string]any{"inline_keyboard": buttons}
	case command == "shop":
		return "Тарифы пока не настроены. Оплата недоступна. Вы можете получить бесплатный триал.", nil
	case command == "paysupport" && (len(shop.Plans) > 0 || shop.SupportURL != "" &&
		b.config.Reply(text, username) == "" && b.scripts[command] == nil):
		reply := fmt.Sprintf("По вопросам оплаты обратитесь в поддержку. Укажите свой Telegram ID %d и дату платежа.", userID)
		if shop.SupportURL != "" {
			reply += "\n" + shop.SupportURL
		} else {
			reply = "Поддержка по оплате пока не настроена владельцем бота."
		}
		return reply, nil
	case command == "support":
		buttons := [][]map[string]string{}
		for _, link := range []struct{ label, url string }{
			{"Написать в поддержку", shop.SupportURL},
			{"Политика конфиденциальности", shop.PrivacyURL},
			{"Пользовательское соглашение", shop.TermsURL},
			{"Публичная оферта", shop.OfferURL},
		} {
			if link.url != "" {
				buttons = append(buttons, []map[string]string{{"text": link.label, "url": link.url}})
			}
		}
		if len(buttons) == 0 {
			return "Ссылки на поддержку и документы пока не настроены.", nil
		}
		return "Поддержка и документы", map[string]any{"inline_keyboard": buttons}
	}
	if command == "start" {
		return b.config.Reply(text, username), map[string]any{
			"keyboard": [][]map[string]string{
				{{"text": b.config.builtin("trial").Label}, {"text": b.config.builtin("shop").Label}}, {{"text": b.config.builtin("support").Label}},
			},
			"resize_keyboard": true,
		}
	}
	return "", nil
}
