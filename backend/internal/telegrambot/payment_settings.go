package telegrambot

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type GatewaySettings struct {
	Enabled   bool   `json:"enabled"`
	Merchant  string `json:"merchant,omitempty"`
	KeyID     string `json:"key_id,omitempty"`
	Secret    string `json:"secret,omitempty"`
	HasSecret bool   `json:"has_secret,omitempty"`
}

type PaymentSettings struct {
	Stars    bool                       `json:"stars"`
	Gateways map[string]GatewaySettings `json:"gateways,omitempty"`
}

type PaymentMethod struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var GatewayMethods = []PaymentMethod{
	{"cispay", "cisPay"}, {"rollypay", "RollyPay"}, {"platega", "Platega"}, {"shiftpay", "ShiftPay"},
	{"anore", "anore"}, {"lava", "Lava.ru"}, {"yookassa", "ЮKassa"},
}

func (s *Shop) StarsEnabled() bool { return s.Payments == nil || s.Payments.Stars }

func (s *Shop) normalizePayments() error {
	if s.Payments == nil {
		return nil
	}
	for id, settings := range s.Payments.Gateways {
		known := false
		for _, method := range GatewayMethods {
			if id == method.ID {
				known = true
				break
			}
		}
		if !known {
			return fmt.Errorf("unknown payment gateway: %s", id)
		}
		for _, value := range []*string{&settings.Merchant, &settings.KeyID, &settings.Secret} {
			*value = strings.TrimSpace(*value)
			if len(*value) > 512 || strings.ContainsFunc(*value, unicode.IsControl) {
				return fmt.Errorf("invalid credentials for %s", id)
			}
		}
		settings.HasSecret = false
		if settings.Enabled {
			if settings.Secret == "" || (id != "rollypay" && id != "anore" && settings.Merchant == "") ||
				(id == "shiftpay" && settings.KeyID == "") {
				return fmt.Errorf("enter credentials for %s", id)
			}
			if id == "anore" && settings.Merchant != "" {
				if n, err := strconv.ParseInt(settings.Merchant, 10, 64); err != nil || n <= 0 {
					return fmt.Errorf("anore Shop ID must be a positive number")
				}
			}
			if id == "anore" && strings.HasPrefix(settings.Secret, "an_test_") {
				return fmt.Errorf("anore requires a live API key")
			}
		}
		s.Payments.Gateways[id] = settings
	}
	return nil
}

type ShopAccess struct {
	ExpiresAt    *time.Time `json:"expires_at"`
	TrafficLimit int64      `json:"traffic_limit"`
	IPLimit      int        `json:"ip_limit"`
	HWIDLimit    int        `json:"hwid_limit"`
	ResetDays    int        `json:"reset_days"`
	Inbounds     []string   `json:"inbounds"`
}

func (s *Shop) Inbounds() []string {
	if s.Access != nil {
		return s.Access.Inbounds
	}
	if s.TrialInbound != "" {
		return []string{s.TrialInbound}
	}
	return nil
}

func (s *Shop) normalizeAccess() error {
	if s.Access != nil {
		a := s.Access
		if len(a.Inbounds) > 64 || a.TrafficLimit < 0 || a.TrafficLimit > 1_000_000<<30 || a.IPLimit < 0 || a.IPLimit > 1000 ||
			a.HWIDLimit < 0 || a.HWIDLimit > 1000 || a.ResetDays < 0 || a.ResetDays > 3650 || (a.ExpiresAt != nil && a.ExpiresAt.IsZero()) {
			return fmt.Errorf("invalid subscription settings")
		}
		seen := make(map[string]bool)
		for i, key := range a.Inbounds {
			key = strings.TrimSpace(key)
			if key == "" || len(key) > 256 || seen[key] {
				return fmt.Errorf("invalid subscription inbound")
			}
			seen[key] = true
			a.Inbounds[i] = key
		}
		s.TrialInbound = ""
	}
	if len(s.Plans) > 0 && len(s.Inbounds()) == 0 {
		return fmt.Errorf("select at least one managed inbound for the shop")
	}
	return nil
}

func (s *Shop) PlanDescription(plan Plan) string {
	a := s.Access
	if a == nil {
		return plan.Description()
	}
	traffic := "без лимита"
	if a.TrafficLimit > 0 {
		traffic = strconv.FormatFloat(float64(a.TrafficLimit)/(1<<30), 'f', 2, 64) + " ГиБ"
	}
	description := plan.formatDetails(traffic, a.IPLimit, a.HWIDLimit)
	if a.ExpiresAt != nil {
		description += "\nДо: " + a.ExpiresAt.UTC().Format("02.01.2006 15:04 UTC")
	}
	if a.ResetDays > 0 {
		description += fmt.Sprintf("\nСброс трафика: каждые %d дн.", a.ResetDays)
	}
	return description
}

func (s *Shop) Methods(plan Plan) []PaymentMethod {
	methods := []PaymentMethod{}
	if s.StarsEnabled() && plan.Stars > 0 {
		methods = append(methods, PaymentMethod{"stars", "Telegram Stars"})
	}
	if s.Payments != nil && plan.RUBMinor > 0 {
		for _, method := range GatewayMethods {
			if s.Payments.Gateways[method.ID].Enabled {
				methods = append(methods, method)
			}
		}
	}
	return methods
}
