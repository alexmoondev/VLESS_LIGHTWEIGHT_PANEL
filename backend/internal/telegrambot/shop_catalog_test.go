package telegrambot

import (
	"strings"
	"testing"
)

func TestShopListsPlansWithoutPanelKey(t *testing.T) {
	bot := Bot{config: Config{Shop: &Shop{Plans: []Plan{{ID: "monthly", Name: "Monthly VPN", Days: 30, RUBMinor: 12345, Stars: 100}}}}}
	reply, markup := bot.shopReply(t.Context(), 42, "/shop", "test_bot")
	if markup != nil || !strings.Contains(reply, "Monthly VPN") || !strings.Contains(reply, "123.45 ₽") ||
		!strings.Contains(reply, "100 ⭐") || !strings.Contains(reply, "Оплата пока недоступна") ||
		!strings.Contains(reply, "Срок: 30 дн.\nТрафик: без лимита\nIP: без лимита\nУстройства: без лимита") {
		t.Fatalf("unexpected catalog without panel access: %q, %v", reply, markup)
	}
}

func TestShopPayButtonsAndPlanDetails(t *testing.T) {
	shop := &Shop{Access: &ShopAccess{HWIDLimit: 6, ResetDays: 14}, Plans: []Plan{{ID: "main", Name: "Main", Days: 30, Stars: 100}}}
	bot := Bot{panel: &PanelClient{}, config: Config{Shop: shop}}
	reply, markup := bot.shopReply(t.Context(), 42, "/shop", "test_bot")
	if !strings.Contains(reply, "Main\nСрок: 30 дн.\nТрафик: без лимита\nIP: без лимита\nУстройства: 6\nСброс трафика: каждые 14 дн.") {
		t.Fatalf("plan details lost their line breaks: %q", reply)
	}
	button := markup.(map[string]any)["inline_keyboard"].([][]map[string]string)[0][0]
	if button["text"] != "Оплатить" || button["callback_data"] != "plan:main" {
		t.Fatalf("invalid payment button: %v", button)
	}
	shop.Plans = append(shop.Plans, Plan{ID: "plus", Name: "Plus", Days: 60, Stars: 200})
	_, markup = bot.shopReply(t.Context(), 42, "/shop", "test_bot")
	buttons := markup.(map[string]any)["inline_keyboard"].([][]map[string]string)
	if len(buttons) != 2 || buttons[0][0]["text"] != "Оплатить — Main" || buttons[1][0]["text"] != "Оплатить — Plus" {
		t.Fatalf("payment buttons do not distinguish plans: %v", buttons)
	}
}
