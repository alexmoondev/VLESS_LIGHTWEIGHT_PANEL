package server

import (
	"errors"
	"log"
	"net"
	"net/http"
	"os"

	"vlesspanel/backend/internal/standalone"
	"vlesspanel/backend/internal/telegrambot"
)

func (s *Server) telegramOrigin(shop *telegrambot.Shop) string {
	if shop != nil && shop.SubscriptionOrigin != "" {
		return shop.SubscriptionOrigin
	}
	settings := s.xray.PanelSettings()
	if domain := settings.Domain; domain != "" {
		if settings.DirectHTTPS {
			if _, port, err := net.SplitHostPort(s.cfg.Listen); err == nil && port != "443" {
				return "https://" + net.JoinHostPort(domain, port)
			}
		}
		return "https://" + domain
	}
	return ""
}

func (s *Server) handleTelegramStars(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request telegrambot.StarsRequest
	if err := readJSON(w, r, &request, 2048); err != nil || request.UserID <= 0 {
		httpError(w, http.StatusBadRequest, "invalid Telegram Stars request")
		return
	}
	action := r.PathValue("action")
	if action == "checkout" || action == "payment" {
		if request.Currency != telegrambot.StarsCurrency || len(request.Order) != 48 ||
			len(request.Checkout) > 256 || len(request.Charge) > 256 {
			httpError(w, http.StatusBadRequest, "invalid Telegram Stars payment")
			return
		}
	}
	installed, err := s.addons.Telegram()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		if action == "invoice" || action == "checkout" {
			s.telegramStarsError(w, err)
			return
		}
		log.Printf("read Telegram shop while handling payment: %v", err)
	}
	shop := installed.Settings.Shop
	origin := s.telegramOrigin(shop)
	switch action {
	case "invoice":
		if shop == nil || origin == "" {
			httpError(w, http.StatusConflict, "Telegram Stars store is unavailable")
			return
		}
		plan, ok := shop.FindPlan(request.PlanID)
		if !ok || !shop.StarsEnabled() || plan.Stars == 0 {
			httpError(w, http.StatusNotFound, "Telegram Stars plan not found")
			return
		}
		id, err := s.xray.CreateTelegramOrder(standalone.TelegramOrder{
			UserID: request.UserID, Stars: plan.Stars, Days: plan.Days,
			Input: telegramClientInput(shop, plan),
		})
		if err != nil {
			s.telegramStarsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, telegrambot.StarsInvoice{Order: id, Plan: plan, Description: shop.PlanDescription(plan)})
	case "checkout":
		if shop == nil || len(shop.Plans) == 0 || origin == "" {
			httpError(w, http.StatusConflict, "Telegram Stars store is unavailable")
			return
		}
		if err := s.xray.CheckTelegramOrder(request.Order, request.UserID, request.Amount, request.Checkout); err != nil {
			s.telegramStarsError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case "payment":
		if err := s.xray.RecordTelegramPayment(request.Order, request.UserID, request.Amount, request.Charge); err != nil {
			s.telegramStarsError(w, err)
			return
		}
		if origin == "" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		sub, err := s.xray.FulfillTelegramOrder(request.Order, request.UserID)
		if err != nil {
			log.Printf("fulfill Telegram Stars order: %v", err)
			w.WriteHeader(http.StatusAccepted)
			return
		}
		s.remotes.notify()
		sub.Subscription = origin + sub.Subscription
		writeJSON(w, http.StatusOK, sub)
	case "purchases":
		if origin == "" {
			httpError(w, http.StatusConflict, "configure the public subscription address")
			return
		}
		subscriptions, pending := s.xray.TelegramPurchases(request.UserID)
		s.remotes.notify()
		for i := range subscriptions {
			subscriptions[i].Subscription = origin + subscriptions[i].Subscription
		}
		writeJSON(w, http.StatusOK, map[string]any{"subscriptions": subscriptions, "pending": pending})
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) telegramStarsError(w http.ResponseWriter, err error) {
	if errors.Is(err, standalone.ErrTelegramOrder) {
		httpError(w, http.StatusConflict, err.Error())
		return
	}
	log.Printf("Telegram Stars order: %v", err)
	httpError(w, http.StatusInternalServerError, "could not process Telegram Stars order")
}
