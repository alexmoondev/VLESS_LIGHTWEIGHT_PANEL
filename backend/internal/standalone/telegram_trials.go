package standalone

import (
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"
)

var (
	ErrTrialUsed        = errors.New("trial already used")
	ErrTrialUnavailable = errors.New("trial inbound is unavailable")
)

type TelegramSubscription struct {
	Subscription string    `json:"subscription"`
	ExpiresAt    time.Time `json:"expires_at"`
}

func (m *Manager) GrantTelegramTrial(telegramID int64, input ClientInput, duration time.Duration) (TelegramSubscription, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	if id, used := m.state.TelegramTrials[telegramID]; used {
		index := clientIndex(m.state.Clients, id)
		if index < 0 {
			return TelegramSubscription{}, ErrTrialUsed
		}
		client := m.state.Clients[index]
		if client.ExpiresAt == nil || !client.active(now) {
			return TelegramSubscription{}, ErrTrialUsed
		}
		return TelegramSubscription{"/sub/" + client.Token, *client.ExpiresAt}, nil
	}
	if telegramID <= 0 || duration < time.Hour || duration > 7*24*time.Hour ||
		len(input.Inbounds) == 0 {
		return TelegramSubscription{}, ErrTrialUnavailable
	}
	expires := now.Add(duration)
	if cutoff := input.ExpiresAt; cutoff != nil && cutoff.Before(expires) {
		expires = *cutoff
	}
	if !now.Before(expires) {
		return TelegramSubscription{}, ErrTrialUnavailable
	}
	input.Name = fmt.Sprintf("Telegram trial %d", telegramID)
	input.ExpiresAt = &expires
	client := Client{
		ID: randomUUID(), Token: randomHex(24),
		ClientInput: input,
	}
	if err := validateClient(m.state.Configuration, m.state.Nodes, nil, &client.ClientInput); err != nil {
		return TelegramSubscription{}, ErrTrialUnavailable
	}
	if client.ResetDays > 0 {
		client.ResetAt = now.AddDate(0, 0, client.ResetDays)
	}
	if !allTelegramInboundsRemote(input.Inbounds) {
		links, err := proxyLinksAt(m.state, client, client.ID, now)
		if err != nil || len(links) == 0 {
			return TelegramSubscription{}, ErrTrialUnavailable
		}
	}
	for _, existing := range m.state.Clients {
		if strings.EqualFold(existing.Name, client.Name) {
			return TelegramSubscription{}, ErrTrialUnavailable
		}
	}
	if err := m.refresh(false); err != nil {
		return TelegramSubscription{}, err
	}
	next := cloneState(m.state)
	next.Clients = append(next.Clients, client)
	next.TelegramTrials = maps.Clone(next.TelegramTrials)
	if next.TelegramTrials == nil {
		next.TelegramTrials = make(map[int64]string)
	}
	next.TelegramTrials[telegramID] = client.ID
	if err := m.commit(next, false); err != nil {
		return TelegramSubscription{}, err
	}
	return TelegramSubscription{"/sub/" + client.Token, expires}, nil
}
