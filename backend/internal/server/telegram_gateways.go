package server

import (
	"log"
	"net/http"
	"regexp"

	"vlesspanel/backend/internal/standalone"
	"vlesspanel/backend/internal/telegrambot"
)

var telegramUsername = regexp.MustCompile(`^[A-Za-z0-9_]{5,32}$`)

func telegramClientInput(shop *telegrambot.Shop, plan telegrambot.Plan) standalone.ClientInput {
	input := standalone.ClientInput{
		SubscriptionTitle: plan.Name, TrafficLimit: plan.TrafficGiB << 30, IPLimit: plan.IPLimit,
		HWIDLimit: plan.HWIDLimit, Inbounds: shop.Inbounds(),
	}
	if a := shop.Access; a != nil {
		input.ExpiresAt = a.ExpiresAt
		input.TrafficLimit = a.TrafficLimit
		input.IPLimit = a.IPLimit
		input.HWIDLimit = a.HWIDLimit
		input.ResetDays = a.ResetDays
	}
	return input
}

func (s *Server) handleTelegramGateway(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request telegrambot.GatewayRequest
	if err := readJSON(w, r, &request, 2048); err != nil || request.UserID <= 0 {
		httpError(w, http.StatusBadRequest, "invalid Telegram payment request")
		return
	}
	addon, err := s.addons.Telegram()
	if err != nil || addon.Settings.Shop == nil {
		httpError(w, http.StatusConflict, "Telegram shop is unavailable")
		return
	}
	shop := addon.Settings.Shop
	origin := s.telegramOrigin(shop)
	switch r.PathValue("action") {
	case "methods":
		plan, ok := shop.FindPlan(request.PlanID)
		if !ok {
			httpError(w, http.StatusNotFound, "Telegram plan not found")
			return
		}
		writeJSON(w, http.StatusOK, telegrambot.PlanMethods{Plan: plan, Methods: shop.Methods(plan), Description: shop.PlanDescription(plan)})
	case "invoice":
		if shop.Payments == nil || origin == "" {
			httpError(w, http.StatusConflict, "Telegram payment gateway is unavailable")
			return
		}
		plan, ok := shop.FindPlan(request.PlanID)
		key := shop.Payments.Gateways[request.Provider]
		if !ok || !key.Enabled || plan.RUBMinor <= 0 {
			httpError(w, http.StatusNotFound, "Telegram plan or payment method is unavailable")
			return
		}
		order := standalone.TelegramOrder{UserID: request.UserID, Days: plan.Days, Provider: request.Provider,
			RUBMinor: plan.RUBMinor, Input: telegramClientInput(shop, plan)}
		id, err := s.xray.CreateTelegramOrder(order)
		if err != nil {
			s.telegramStarsError(w, err)
			return
		}
		returnURL := origin + "/"
		if telegramUsername.MatchString(request.BotUsername) {
			returnURL = "https://t.me/" + request.BotUsername
		}
		invoice, err := telegrambot.GatewayCreate(r.Context(), order.Provider, key, telegrambot.GatewayOrder{
			ID: id, Amount: order.RUBMinor, UserID: request.UserID, Name: plan.Name, ReturnURL: returnURL,
		})
		if err != nil {
			log.Printf("create Telegram gateway invoice: %v", err)
			httpError(w, http.StatusBadGateway, "payment gateway could not create an invoice")
			return
		}
		if err := s.xray.BindTelegramGatewayOrder(id, request.UserID, invoice.ID); err != nil {
			s.telegramStarsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, telegrambot.GatewayLink{Order: id, URL: invoice.URL, Plan: plan})
	case "check":
		id := request.Order
		order, err := s.xray.TelegramGatewayOrder(id, request.UserID)
		if err != nil {
			s.telegramStarsError(w, err)
			return
		}
		if order.Charge == "" {
			if shop.Payments == nil || shop.Payments.Gateways[order.Provider].Secret == "" {
				httpError(w, http.StatusConflict, "payment gateway credentials are unavailable")
				return
			}
			paid, err := telegrambot.GatewayPaid(r.Context(), order.Provider, shop.Payments.Gateways[order.Provider], telegrambot.GatewayOrder{
				ID: id, Amount: order.RUBMinor, UserID: order.UserID,
			}, order.GatewayID)
			if err != nil {
				log.Printf("verify Telegram gateway invoice: %v", err)
				httpError(w, http.StatusBadGateway, "payment gateway could not verify the invoice")
				return
			}
			if !paid {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if err := s.xray.RecordTelegramGatewayPayment(id, request.UserID, order.GatewayID); err != nil {
				s.telegramStarsError(w, err)
				return
			}
		}
		if origin == "" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		sub, err := s.xray.FulfillTelegramOrder(id, request.UserID)
		if err != nil {
			log.Printf("fulfill Telegram gateway order: %v", err)
			w.WriteHeader(http.StatusAccepted)
			return
		}
		s.remotes.notify()
		sub.Subscription = origin + sub.Subscription
		writeJSON(w, http.StatusOK, sub)
	default:
		http.NotFound(w, r)
	}
}

func mergeTelegramSecrets(next *telegrambot.Shop, previous *telegrambot.Shop) {
	if next == nil || next.Payments == nil || previous == nil || previous.Payments == nil {
		return
	}
	for id, settings := range next.Payments.Gateways {
		old := previous.Payments.Gateways[id]
		if settings.Secret == "" && settings.Merchant == old.Merchant && settings.KeyID == old.KeyID {
			settings.Secret = old.Secret
		}
		next.Payments.Gateways[id] = settings
	}
}

func stripTelegramSecrets(shop *telegrambot.Shop) {
	if shop == nil || shop.Payments == nil {
		return
	}
	for id, settings := range shop.Payments.Gateways {
		settings.HasSecret = settings.Secret != ""
		settings.Secret = ""
		shop.Payments.Gateways[id] = settings
	}
}
