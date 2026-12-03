package standalone

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
)

var ErrTelegramOrder = errors.New("Telegram Stars order is unavailable")

type TelegramOrder struct {
	Provider  string      `json:"provider,omitempty"`
	GatewayID string      `json:"gateway_id,omitempty"`
	RUBMinor  int64       `json:"rub_minor,omitempty"`
	LastCheck time.Time   `json:"last_check,omitzero"`
	UserID    int64       `json:"user_id"`
	Stars     int         `json:"stars"`
	Days      int         `json:"days"`
	Input     ClientInput `json:"input"`
	Created   time.Time   `json:"created"`
	Checkout  string      `json:"checkout,omitempty"`
	Charge    string      `json:"charge,omitempty"`
	ClientID  string      `json:"client_id,omitempty"`
}

func (m *Manager) saveTelegramOrder(id string, order TelegramOrder) error {
	next := m.state
	next.TelegramOrders = maps.Clone(next.TelegramOrders)
	if next.TelegramOrders == nil {
		next.TelegramOrders = make(map[string]TelegramOrder)
	}
	for id, existing := range next.TelegramOrders {
		if existing.Checkout == "" && existing.GatewayID == "" && existing.Created.Before(order.Created.Add(-time.Hour)) {
			delete(next.TelegramOrders, id)
		}
	}
	next.TelegramOrders[id] = order
	return m.saveState(next)
}

func (m *Manager) CreateTelegramOrder(order TelegramOrder) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	order.Created = time.Now().UTC()
	order.Input.Name = "Telegram Stars " + randomHex(10)
	if err := m.validateTelegramOrder(order, order.Created); err != nil {
		return "", err
	}
	id := randomHex(24)
	return id, m.saveTelegramOrder(id, order)
}

func (m *Manager) validateTelegramOrder(order TelegramOrder, now time.Time) error {
	if order.UserID <= 0 || (order.Provider == "" && (order.Stars < 1 || order.Stars > 10000)) || (order.Provider != "" && order.RUBMinor <= 0) || order.Days < 1 || order.Days > 3650 {
		return ErrTelegramOrder
	}
	input := order.Input
	if input.ExpiresAt != nil && !now.Before(*input.ExpiresAt) {
		return ErrTelegramOrder
	}
	input.Inbounds = slices.Clone(input.Inbounds)
	if err := validateClient(m.state.Configuration, m.state.Nodes, nil, &input); err != nil {
		return ErrTelegramOrder
	}
	if !allTelegramInboundsRemote(input.Inbounds) {
		client := Client{ID: randomUUID(), ClientInput: input}
		links, err := proxyLinksAt(m.state, client, client.ID, now)
		if err != nil || len(links) == 0 {
			return ErrTelegramOrder
		}
	}
	return nil
}

func (m *Manager) CheckTelegramOrder(id string, userID int64, stars int, checkout string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	order, ok := m.state.TelegramOrders[id]
	now := time.Now().UTC()
	if !ok || order.Provider != "" || order.UserID != userID || order.Stars != stars || checkout == "" || order.Charge != "" ||
		(order.Checkout != "" && order.Checkout != checkout) || now.Sub(order.Created) >= time.Hour {
		return ErrTelegramOrder
	}
	if err := m.validateTelegramOrder(order, now); err != nil {
		return err
	}
	if order.Checkout == checkout {
		return nil
	}
	order.Checkout = checkout
	return m.saveTelegramOrder(id, order)
}

func (m *Manager) RecordTelegramPayment(id string, userID int64, stars int, charge string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	order, ok := m.state.TelegramOrders[id]
	if !ok || order.Provider != "" || order.UserID != userID || order.Stars != stars || order.Checkout == "" || charge == "" {
		return ErrTelegramOrder
	}
	if order.Charge != "" {
		if order.Charge == charge {
			return nil
		}
		return ErrTelegramOrder
	}
	for _, existing := range m.state.TelegramOrders {
		if existing.Charge == charge {
			return ErrTelegramOrder
		}
	}
	order.Charge = charge
	return m.saveTelegramOrder(id, order)
}

func (m *Manager) FulfillTelegramOrder(id string, userID int64) (TelegramSubscription, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	order, ok := m.state.TelegramOrders[id]
	if !ok || order.UserID != userID || order.Charge == "" {
		return TelegramSubscription{}, ErrTelegramOrder
	}
	if order.ClientID != "" {
		return m.telegramSubscription(order.ClientID)
	}
	if err := m.validateTelegramOrder(order, now); err != nil {
		return TelegramSubscription{}, err
	}
	if err := m.refresh(false); err != nil {
		return TelegramSubscription{}, err
	}
	expires := now.Add(time.Duration(order.Days) * 24 * time.Hour)
	if cutoff := order.Input.ExpiresAt; cutoff != nil && cutoff.Before(expires) {
		expires = *cutoff
	}
	client := Client{ID: randomUUID(), Token: randomHex(24), ClientInput: order.Input}
	client.ExpiresAt = &expires
	if client.ResetDays > 0 {
		client.ResetAt = now.AddDate(0, 0, client.ResetDays)
	}
	next := cloneState(m.state)
	next.Clients = append(next.Clients, client)
	next.TelegramOrders = maps.Clone(next.TelegramOrders)
	order.ClientID = client.ID
	next.TelegramOrders[id] = order
	if err := m.commit(next, false); err != nil {
		return TelegramSubscription{}, err
	}
	return TelegramSubscription{"/sub/" + client.Token, expires}, nil
}

func allTelegramInboundsRemote(inbounds []string) bool {
	for _, inbound := range inbounds {
		if !strings.HasPrefix(inbound, nodeInboundPrefix) {
			return false
		}
	}
	return true
}

func (m *Manager) telegramSubscription(clientID string) (TelegramSubscription, error) {
	index := clientIndex(m.state.Clients, clientID)
	if index < 0 || m.state.Clients[index].ExpiresAt == nil {
		return TelegramSubscription{}, ErrTelegramOrder
	}
	client := m.state.Clients[index]
	return TelegramSubscription{"/sub/" + client.Token, *client.ExpiresAt}, nil
}

func (m *Manager) TelegramPurchases(userID int64) ([]TelegramSubscription, bool) {
	m.mu.Lock()
	var pending []string
	subscriptions := []TelegramSubscription{}
	now := time.Now().UTC()
	for id, order := range m.state.TelegramOrders {
		if order.UserID != userID || order.Charge == "" {
			continue
		}
		if order.ClientID == "" {
			pending = append(pending, id)
		} else if sub, err := m.telegramSubscription(order.ClientID); err == nil && now.Before(sub.ExpiresAt) {
			subscriptions = append(subscriptions, sub)
		}
	}
	m.mu.Unlock()
	unavailable := false
	for _, id := range pending {
		sub, err := m.FulfillTelegramOrder(id, userID)
		if err == nil {
			subscriptions = append(subscriptions, sub)
			continue
		}
		unavailable = true
	}
	slices.SortFunc(subscriptions, func(a, b TelegramSubscription) int { return b.ExpiresAt.Compare(a.ExpiresAt) })
	return subscriptions[:min(len(subscriptions), 10)], unavailable
}
