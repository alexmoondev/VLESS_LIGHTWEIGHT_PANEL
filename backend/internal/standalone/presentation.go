package standalone

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"vlesspanel/backend/internal/article"
)

const DefaultPanelName = "EZ-X"
const MaxSelfSNIHTML = 256 << 10

type SubscriptionAppearance struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Accent      string `json:"accent"`
	SupportURL  string `json:"support_url"`
}

var accentColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func validateTitle(value string) bool {
	return utf8.RuneCountInString(value) <= 80 && !strings.ContainsAny(value, "\r\n\x00")
}

func (m *Manager) PanelName() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state.panelName()
}

func (data state) panelName() string {
	if data.PanelName == "" {
		return DefaultPanelName
	}
	return data.PanelName
}

type SubscriptionDetails struct {
	SubscriptionAppearance
	ClientName   string
	Status       string
	Traffic      int64
	TrafficLimit int64
	ExpiresAt    *time.Time
	HWIDRequired bool
	RotateUID    bool
}

func (m *Manager) SubscriptionDetails(token string) (SubscriptionDetails, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, client := range m.state.Clients {
		if client.Token != token {
			continue
		}
		appearance := m.state.SubscriptionAppearance
		switch {
		case client.SubscriptionTitle != "":
			appearance.Title = client.SubscriptionTitle
		case appearance.Title == "":
			appearance.Title = m.state.panelName()
		}
		return SubscriptionDetails{
			SubscriptionAppearance: appearance,
			ClientName:             client.Name, Status: client.status(time.Now()),
			Traffic: client.Traffic, TrafficLimit: client.TrafficLimit, ExpiresAt: client.ExpiresAt,
			HWIDRequired: client.HWIDLimit > 0, RotateUID: m.state.RotateUID,
		}, nil
	}
	return SubscriptionDetails{}, ErrNotFound
}

func (m *Manager) SetPanelName(name string) error {
	name = strings.TrimSpace(name)
	if !validateTitle(name) {
		return errors.New("panel name must be a single line of up to 80 characters")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.state
	next.PanelName = name
	return m.saveState(next)
}

func (m *Manager) SubscriptionAppearance() SubscriptionAppearance {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state.SubscriptionAppearance
}

func (m *Manager) SetSubscriptionAppearance(settings SubscriptionAppearance) error {
	settings.Title = strings.TrimSpace(settings.Title)
	settings.Description = strings.TrimSpace(settings.Description)
	settings.Accent = strings.TrimSpace(settings.Accent)
	settings.SupportURL = strings.TrimSpace(settings.SupportURL)
	if !validateTitle(settings.Title) || utf8.RuneCountInString(settings.Description) > 400 {
		return errors.New("subscription title and description are limited to 80 and 400 characters")
	}
	if settings.Accent != "" && !accentColor.MatchString(settings.Accent) {
		return errors.New("accent must be a hex color such as #6366f1")
	}
	if settings.SupportURL != "" {
		u, err := url.Parse(settings.SupportURL)
		if err != nil || len(settings.SupportURL) > 2048 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return errors.New("support URL must be an HTTPS address")
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.state
	next.SubscriptionAppearance = settings
	return m.saveState(next)
}

func (m *Manager) SelfSNIHTML() (html string, custom bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state.SelfSNIHTML == "" {
		return article.HTML, false
	}
	return m.state.SelfSNIHTML, true
}

func (m *Manager) SetSelfSNIHTML(html string) error {
	if len(html) > MaxSelfSNIHTML {
		return errors.New("HTML must be at most 256 KiB")
	}
	if strings.TrimSpace(html) == "" {
		html = ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.state
	next.SelfSNIHTML = html
	return m.saveState(next)
}
