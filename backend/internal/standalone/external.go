package standalone

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode"
)

const externalInboundPrefix = "external:"
const MaxExternalSubscriptionSize = 1 << 20

type ExternalInbound struct {
	ID    string   `json:"id,omitempty"`
	Name  string   `json:"name"`
	Links []string `json:"links"`
}

func externalInboundKey(id string) string { return externalInboundPrefix + id }

func (m *Manager) ExternalInbounds() []ExternalInbound {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Link slices are immutable once stored.
	return append([]ExternalInbound{}, m.state.ExternalInbounds...)
}

func (m *Manager) SetExternalInbounds(entries []ExternalInbound) error {
	if len(entries) > 64 {
		return errors.New("a maximum of 64 external inbounds is supported")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	existing := make(map[string]bool, len(m.state.ExternalInbounds))
	for _, entry := range m.state.ExternalInbounds {
		existing[entry.ID] = true
	}
	keys := make(map[string]bool, len(entries))
	clean := make([]ExternalInbound, 0, len(entries))
	size := 0
	for _, entry := range entries {
		if entry.ID == "" {
			entry.ID = randomUUID()
		} else if !existing[entry.ID] || keys[externalInboundKey(entry.ID)] {
			return errors.New("unknown or duplicate external inbound ID")
		}
		entry.Name = strings.TrimSpace(entry.Name)
		if entry.Name == "" || !validateTitle(entry.Name) {
			return errors.New("external inbound name must be a single line of 1 to 80 characters")
		}
		links, err := parseExternalLinks(strings.Join(entry.Links, "\n"))
		if err != nil {
			return fmt.Errorf("%s: %w", entry.Name, err)
		}
		entry.Links = links
		for _, link := range links {
			size += len(link) + 1
		}
		keys[externalInboundKey(entry.ID)] = true
		clean = append(clean, entry)
	}
	if size > MaxExternalSubscriptionSize {
		return errors.New("all external links together must be at most 1 MiB")
	}
	for _, client := range m.state.Clients {
		for _, key := range client.Inbounds {
			if strings.HasPrefix(key, externalInboundPrefix) && !keys[key] {
				return fmt.Errorf("unassign the external inbound from client %q before removing it", client.Name)
			}
		}
	}
	next := m.state
	next.ExternalInbounds = clean
	return m.saveState(next)
}

func (data state) externalLinks(keys []string) []string {
	var links []string
	for _, entry := range data.ExternalInbounds {
		if slices.Contains(keys, externalInboundKey(entry.ID)) {
			links = append(links, entry.Links...)
		}
	}
	return links
}

// ParseExternalSubscription accepts a line-based share list or its Base64 encoding.
func ParseExternalSubscription(body string) ([]string, error) {
	if len(body) > MaxExternalSubscriptionSize {
		return nil, errors.New("subscription exceeds 1 MiB")
	}
	body = strings.TrimSpace(strings.TrimPrefix(body, "\ufeff"))
	if !strings.Contains(body, "://") {
		encoded := strings.Join(strings.Fields(body), "")
		for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
			if decoded, err := encoding.DecodeString(encoded); err == nil {
				body = string(decoded)
				break
			}
		}
	}
	return parseExternalLinks(strings.TrimPrefix(body, "\ufeff"))
}

func parseExternalLinks(body string) ([]string, error) {
	var links []string
	seen := make(map[string]bool)
	for i, line := range strings.Split(body, "\n") {
		link := strings.TrimSpace(line)
		if link == "" || strings.HasPrefix(link, "#") {
			continue
		}
		if address, fragment, ok := strings.Cut(link, "#"); ok && strings.ContainsFunc(fragment, unicode.IsSpace) {
			decoded, err := url.PathUnescape(fragment)
			if err == nil {
				fragment = decoded
			}
			link = address + "#" + (&url.URL{Fragment: fragment}).EscapedFragment()
		}
		if !validExternalLink(link) {
			return nil, fmt.Errorf("line %d must be a supported proxy share link", i+1)
		}
		if !seen[link] {
			links = append(links, link)
			seen[link] = true
		}
	}
	if len(links) == 0 || len(links) > 256 {
		return nil, errors.New("an external inbound must contain 1 to 256 proxy links")
	}
	return links, nil
}

func validExternalLink(link string) bool {
	if len(link) > 8192 || strings.ContainsFunc(link, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return false
	}
	scheme, payload, ok := strings.Cut(link, "://")
	if !ok || payload == "" {
		return false
	}
	switch strings.ToLower(scheme) {
	case "vmess", "ss", "ssr":
		// These formats can encode the whole authority, including Base64 slashes.
		return !strings.HasPrefix(payload, "#")
	case "vless", "trojan", "hysteria2", "hy2", "hysteria", "tuic":
		u, err := url.Parse(link)
		return err == nil && u.Hostname() != "" && u.User != nil && u.User.Username() != ""
	default:
		return false
	}
}
