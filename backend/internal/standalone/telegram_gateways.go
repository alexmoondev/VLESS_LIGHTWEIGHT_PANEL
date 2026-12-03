package standalone

import (
	"time"
)

// Gateway orders share the fulfilment path with Stars, but only the panel can
// record a gateway charge after reading the provider's authenticated status.
func (m *Manager) BindTelegramGatewayOrder(id string, userID int64, paymentID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	order, ok := m.state.TelegramOrders[id]
	if !ok || order.UserID != userID || order.Provider == "" || order.GatewayID != "" || paymentID == "" {
		return ErrTelegramOrder
	}
	order.GatewayID = paymentID
	return m.saveTelegramOrder(id, order)
}

func (m *Manager) TelegramGatewayOrder(id string, userID int64) (TelegramOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	order, ok := m.state.TelegramOrders[id]
	if !ok || order.UserID != userID || order.Provider == "" || order.GatewayID == "" {
		return TelegramOrder{}, ErrTelegramOrder
	}
	if order.Charge == "" {
		now := time.Now().UTC()
		if now.Sub(order.LastCheck) < 3*time.Second {
			return TelegramOrder{}, ErrTelegramOrder
		}
		order.LastCheck = now
		if err := m.saveTelegramOrder(id, order); err != nil {
			return TelegramOrder{}, err
		}
	}
	return order, nil
}

func (m *Manager) RecordTelegramGatewayPayment(id string, userID int64, paymentID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	order, ok := m.state.TelegramOrders[id]
	if !ok || order.UserID != userID || order.Provider == "" || order.GatewayID == "" || order.GatewayID != paymentID {
		return ErrTelegramOrder
	}
	charge := order.Provider + ":" + paymentID
	if order.Charge == charge {
		return nil
	}
	if order.Charge != "" {
		return ErrTelegramOrder
	}
	for _, existing := range m.state.TelegramOrders {
		if existing.Provider == order.Provider && existing.Charge == charge {
			return ErrTelegramOrder
		}
	}
	order.Charge = charge
	return m.saveTelegramOrder(id, order)
}
