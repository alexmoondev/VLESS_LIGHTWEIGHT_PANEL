package standalone

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"
)

var (
	ErrNotFound        = errors.New("client not found")
	ErrClientNameTaken = errors.New("username already exists")
	ErrAccess          = errors.New("subscription unavailable or device limit reached")
	ErrHWID            = errors.New("X-HWID header is required for this subscription")
)

type ClientInput struct {
	Name              string     `json:"name"`
	SubscriptionTitle string     `json:"subscription_title,omitempty"`
	TrafficLimit      int64      `json:"traffic_limit"`
	IPLimit           int        `json:"ip_limit"`
	HWIDLimit         int        `json:"hwid_limit"`
	ExpiresAt         *time.Time `json:"expires_at"`
	ResetDays         int        `json:"reset_days"`
	Inbounds          []string   `json:"inbounds"`
}

type device struct {
	ID   string `json:"id"`
	Hash string `json:"hash"`
}

type Client struct {
	ClientInput
	ID           string    `json:"id"`
	Token        string    `json:"token"`
	Traffic      int64     `json:"traffic"`
	ResetAt      time.Time `json:"reset_at,omitzero"`
	BlockedUntil time.Time `json:"blocked_until,omitzero"`
	Devices      []device  `json:"devices,omitempty"`
	ObservedIPs  []string  `json:"observed_ips,omitempty"`
	TrafficReset string    `json:"traffic_reset,omitempty"`
}

type ClientView struct {
	ClientInput
	ID           string    `json:"id"`
	Traffic      int64     `json:"traffic"`
	ResetAt      time.Time `json:"reset_at,omitzero"`
	Status       string    `json:"status"`
	DeviceCount  int       `json:"device_count"`
	Subscription string    `json:"subscription"`
	OnlineIPs    []string  `json:"online_ips"`
	IPCount      int       `json:"ip_count"`
}

func (c Client) status(now time.Time) string {
	switch {
	case c.expired(now):
		return "expired"
	case c.TrafficLimit > 0 && c.Traffic >= c.TrafficLimit:
		return "traffic_limit"
	case now.Before(c.BlockedUntil):
		return "ip_limit"
	default:
		return "active"
	}
}

func (c Client) active(now time.Time) bool {
	return c.status(now) == "active"
}

func (c Client) expired(now time.Time) bool {
	return c.ExpiresAt != nil && !now.Before(*c.ExpiresAt)
}

type state struct {
	TemplateVersion   int       `json:"template_version"`
	RotationKey       string    `json:"rotation_key,omitempty"`
	RotationChangedAt time.Time `json:"rotation_changed_at,omitempty"`
	Configuration
	PanelTLS
	PanelName              string                   `json:"panel_name,omitempty"`
	SelfSNIHTML            string                   `json:"self_sni_html,omitempty"`
	SubscriptionAppearance SubscriptionAppearance   `json:"subscription_appearance,omitzero"`
	ExternalInbounds       []ExternalInbound        `json:"external_inbounds,omitempty"`
	APIKeys                []storedAPIKey           `json:"api_keys,omitempty"`
	TelegramOrders         map[string]TelegramOrder `json:"telegram_orders,omitempty"`
	TelegramTrials         map[int64]string         `json:"telegram_trials,omitempty"`
	Clients                []Client                 `json:"clients"`
	BlockedIPs             []string                 `json:"blocked_ips,omitempty"`
	BlockedCountries       []string                 `json:"blocked_countries,omitempty"`
	Nodes                  []Node                   `json:"nodes,omitempty"`
	replica                bool
	leaseUntil             time.Time
}

type PanelTLS struct {
	DomainOnly      bool   `json:"domain_only"`
	RotateUID       bool   `json:"rotate_uid"`
	CertificatePath string `json:"certificate_path"`
	PrivateKeyPath  string `json:"private_key_path"`
	DirectHTTPS     bool   `json:"direct_https"`
}

type PanelSettings struct {
	Domain string `json:"domain"`
	PanelTLS
}

func newState(path, domain string) (state, error) {
	var data state
	raw, err := os.ReadFile(path)
	if err == nil {
		if err := json.Unmarshal(raw, &data); err != nil {
			return state{}, fmt.Errorf("read panel state: %w", err)
		}
		migrated := data.TemplateVersion < 2
		if migrated {
			root, list, err := parseConfig(data.Config)
			if err != nil {
				return state{}, err
			}
			exists := slices.ContainsFunc(list, func(in object) bool {
				return stringValue(in["protocol"]) == "hysteria" || stringValue(in["tag"]) == "LV_Hysteria2"
			})
			if data.TemplateVersion == 0 && !exists {
				list = append(list, readObject(json.RawMessage(hysteriaTemplate)))
			}
			// Preserve client assignments and firewall ports when upgrading the original preset.
			const original = `{"panelManaged":true,"tag":"HYSTERIA2_TLS","port":443,"protocol":"hysteria","settings":{"version":2,"clients":[]},"streamSettings":{"network":"hysteria","security":"tls","tlsSettings":{"alpn":["h3"]},"hysteriaSettings":{"version":2}}}`
			var preset map[string]any
			if err := json.Unmarshal([]byte(original), &preset); err != nil {
				return state{}, err
			}
			for i, inbound := range list {
				if !managedHysteria(inbound) || stringValue(inbound["tag"]) != "HYSTERIA2_TLS" {
					continue
				}
				var existing map[string]any
				raw, err := json.Marshal(inbound)
				if err != nil {
					return state{}, err
				}
				if err := json.Unmarshal(raw, &existing); err != nil {
					return state{}, err
				}
				if reflect.DeepEqual(existing, preset) {
					updated := readObject(json.RawMessage(hysteriaTemplate))
					updated["tag"], updated["port"] = inbound["tag"], inbound["port"]
					list[i] = updated
				}
			}
			put(root, "inbounds", list)
			data.Config, err = json.Marshal(root)
			if err != nil {
				return state{}, err
			}
			data.TemplateVersion = 2
		}
		oldDomain := data.Domain
		if data.Domain == "" && domain != "" {
			data.Domain = domain
		}
		data.Domain, err = normalizeDomain(data.Domain)
		if err != nil {
			return state{}, err
		}
		if _, err := validateConfiguration(&data.Configuration); err != nil {
			return state{}, fmt.Errorf("read panel state: %w", err)
		}
		if migrated || data.Domain != oldDomain {
			return data, save(path, data)
		}
		return data, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return state{}, err
	}
	domain, err = normalizeDomain(domain)
	if err != nil {
		return state{}, err
	}
	cfg, err := defaultConfiguration(domain)
	if err != nil {
		return state{}, err
	}
	if _, err := validateConfiguration(&cfg); err != nil {
		return state{}, err
	}
	data = state{TemplateVersion: 2, Configuration: cfg, Clients: []Client{}}
	return data, save(path, data)
}

func save(path string, data state) error {
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".panel-state-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(raw)
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	return os.Rename(file.Name(), path)
}

// saveState persists changes that do not alter the local Xray runtime.
// The caller holds m.mu.
func (m *Manager) saveState(next state) error {
	if err := save(m.path, next); err != nil {
		return err
	}
	m.state = next
	return nil
}

func cloneState(data state) state {
	data.Clients = slices.Clone(data.Clients)
	for i := range data.Clients {
		client := &data.Clients[i]
		client.Inbounds = slices.Clone(client.Inbounds)
		client.Devices = slices.Clone(client.Devices)
	}
	return data
}

func validateClient(cfg Configuration, nodes []Node, external []ExternalInbound, input *ClientInput) error {
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 128 {
		return errors.New("username must be between 1 and 128 bytes")
	}
	input.SubscriptionTitle = strings.TrimSpace(input.SubscriptionTitle)
	if !validateTitle(input.SubscriptionTitle) {
		return errors.New("subscription title must be a single line of up to 80 characters")
	}
	if input.TrafficLimit < 0 || input.IPLimit < 0 || input.HWIDLimit < 0 || input.HWIDLimit > 1000 || input.ResetDays < 0 || input.ResetDays > 3650 {
		return errors.New("invalid traffic, IP, HWID or reset limit")
	}
	if input.ExpiresAt != nil {
		value := input.ExpiresAt.UTC()
		input.ExpiresAt = &value
	}
	if len(input.Inbounds) == 0 {
		return errors.New("assign at least one managed inbound")
	}
	_, inbounds, err := parseConfig(cfg.Config)
	if err != nil {
		return err
	}
	tags := make(map[string]bool, len(inbounds))
	for _, in := range inbounds {
		if proto := stringValue(in["protocol"]); proto == "vless" || managedHysteria(in) {
			tags[stringValue(in["tag"])] = true
		}
	}
	for _, node := range nodes {
		for tag := range node.Catalog {
			tags[nodeInboundKey(node.ID, tag)] = true
		}
	}
	for _, entry := range external {
		tags[externalInboundKey(entry.ID)] = true
	}
	for _, tag := range input.Inbounds {
		if !tags[tag] {
			return fmt.Errorf("unknown managed inbound: %s", tag)
		}
		delete(tags, tag)
	}
	return nil
}

func clientIndex(clients []Client, id string) int {
	return slices.IndexFunc(clients, func(c Client) bool { return c.ID == id })
}

func (m *Manager) Configuration() Configuration {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state.Configuration
}

func (m *Manager) PanelSettings() PanelSettings {
	m.mu.Lock()
	defer m.mu.Unlock()
	return PanelSettings{Domain: m.state.Domain, PanelTLS: m.state.PanelTLS}
}

func (m *Manager) SetPanelSettings(settings PanelSettings) error {
	domain, err := normalizeDomain(settings.Domain)
	if err != nil {
		return err
	}
	if domain == "" {
		return errors.New("panel domain is required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.state
	next.Domain = domain
	if next.RotateUID != settings.RotateUID {
		next.RotationChangedAt = time.Now().UTC()
	}
	next.PanelTLS = settings.PanelTLS
	if next.RotateUID && next.RotationKey == "" {
		next.RotationKey = randomHex(32)
	}
	if m.core != nil {
		if err := m.refresh(false); err != nil {
			return err
		}
		next.Clients = m.state.Clients
	}
	if m.core != nil || next.ready() {
		return m.commit(next, true)
	}
	if err := save(m.path, next); err != nil {
		return fmt.Errorf("save panel settings: %w", err)
	}
	m.state = next
	return nil
}

func (m *Manager) SetConfiguration(cfg Configuration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg.Domain = m.state.Domain
	if _, err := validateConfiguration(&cfg); err != nil {
		return err
	}
	for _, c := range m.state.Clients {
		input := c.ClientInput
		if !m.state.replica {
			input.Inbounds = slices.DeleteFunc(slices.Clone(input.Inbounds), func(key string) bool {
				return slices.ContainsFunc(m.state.Nodes, func(node Node) bool {
					return strings.HasPrefix(key, nodeInboundKey(node.ID, ""))
				})
			})
			if len(input.Inbounds) == 0 {
				continue
			}
		}
		if err := validateClient(cfg, nil, m.state.ExternalInbounds, &input); err != nil {
			return fmt.Errorf("%s: %w", c.Name, err)
		}
	}
	if err := m.refresh(false); err != nil {
		return err
	}
	next := cloneState(m.state)
	next.Configuration = cfg
	return m.commit(next, true)
}

func (m *Manager) Clients() []ClientView {
	clients, _ := m.ClientSnapshot()
	return clients
}

func (m *Manager) ClientSnapshot() ([]ClientView, []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	clients := make([]ClientView, 0, len(m.state.Clients))
	now := time.Now()
	running := m.core != nil && m.core.running()
	for _, c := range m.state.Clients {
		view := ClientView{
			ClientInput: c.ClientInput, ID: c.ID, Traffic: c.Traffic, ResetAt: c.ResetAt,
			Status: c.status(now), DeviceCount: len(c.Devices), Subscription: "/sub/" + c.Token,
			OnlineIPs: []string{}, IPCount: len(c.ObservedIPs),
		}
		if running && view.Status == "active" {
			view.OnlineIPs = append(view.OnlineIPs, m.onlineIPs[c.ID]...)
		}
		clients = append(clients, view)
	}
	return clients, append([]string{}, m.state.BlockedIPs...)
}

func (m *Manager) SetIPBlocked(address string, blocked bool) error {
	ip := net.ParseIP(strings.TrimSpace(address))
	if ip == nil || ip.IsUnspecified() || ip.IsMulticast() {
		return errors.New("enter a valid IPv4 or IPv6 address")
	}
	address = ip.String()
	m.mu.Lock()
	defer m.mu.Unlock()
	index := slices.Index(m.state.BlockedIPs, address)
	if blocked == (index >= 0) {
		return nil
	}
	if err := m.refresh(false); err != nil {
		return err
	}
	next := m.state
	next.BlockedIPs = slices.Clone(next.BlockedIPs)
	if blocked {
		next.BlockedIPs = append(next.BlockedIPs, address)
		slices.Sort(next.BlockedIPs)
	} else {
		next.BlockedIPs = slices.Delete(next.BlockedIPs, index, index+1)
	}
	return m.commit(next, true)
}

func (m *Manager) SaveClient(id string, input ClientInput) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := validateClient(m.state.Configuration, m.state.Nodes, m.state.ExternalInbounds, &input); err != nil {
		return err
	}
	index := clientIndex(m.state.Clients, id)
	if id != "" && index < 0 {
		return ErrNotFound
	}
	for i, client := range m.state.Clients {
		if i != index && strings.EqualFold(client.Name, input.Name) {
			if id == "" && reflect.DeepEqual(client.ClientInput, input) {
				return nil
			}
			return ErrClientNameTaken
		}
	}
	if err := m.refresh(false); err != nil {
		return err
	}
	next := cloneState(m.state)
	if index < 0 {
		index = len(next.Clients)
		next.Clients = append(next.Clients, Client{ID: randomUUID(), Token: randomHex(24)})
	}
	c := &next.Clients[index]
	if input.ResetDays != c.ResetDays {
		c.ResetAt = time.Time{}
		if input.ResetDays > 0 {
			c.ResetAt = time.Now().UTC().AddDate(0, 0, input.ResetDays)
		}
	}
	if input.HWIDLimit == 0 {
		c.Devices = nil
	}
	if input.HWIDLimit < len(c.Devices) {
		c.Devices = c.Devices[:input.HWIDLimit]
	}
	if input.IPLimit != c.IPLimit {
		c.BlockedUntil = time.Time{}
	}
	c.ClientInput = input
	return m.commit(next, false)
}

func (m *Manager) ChangeClient(id, action string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	index := clientIndex(m.state.Clients, id)
	if index < 0 {
		if action == "delete" {
			return nil
		}
		return ErrNotFound
	}
	if err := m.refresh(false); err != nil {
		return err
	}
	next := cloneState(m.state)
	client := &next.Clients[index]
	switch action {
	case "delete":
		next.Clients = slices.Delete(next.Clients, index, index+1)
	case "traffic":
		client.Traffic = 0
		client.TrafficReset = randomHex(16)
		if client.ResetDays > 0 {
			client.ResetAt = time.Now().UTC().AddDate(0, 0, client.ResetDays)
		}
	case "devices":
		client.Devices = nil
	default:
		return errors.New("unknown client action")
	}
	return m.commit(next, false)
}

func (m *Manager) Subscription(token, hwid string) ([]string, error) {
	sub, err := m.CombinedSubscription(token, hwid)
	return sub.Links, err
}

type Subscription struct {
	Links    []string
	Nodes    []Node
	ClientID string
	DeviceID string
}

func (m *Manager) CombinedSubscription(token, hwid string) (Subscription, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	index := slices.IndexFunc(m.state.Clients, func(c Client) bool { return c.Token == token })
	if index < 0 {
		return Subscription{}, ErrNotFound
	}
	client := m.state.Clients[index]
	result := Subscription{ClientID: client.ID}
	for _, node := range m.state.Nodes {
		if len(node.assigned(client.Inbounds)) > 0 {
			result.Nodes = append(result.Nodes, node)
		}
	}
	allowed := func(c Client) bool {
		now := time.Now()
		return !c.expired(now) && (len(result.Nodes) > 0 || (c.active(now) &&
			(m.state.Domain != "" || len(m.state.externalLinks(c.Inbounds)) > 0)))
	}
	if !allowed(client) {
		return Subscription{}, ErrAccess
	}
	linksFor := func(id string) (Subscription, error) {
		result.DeviceID = id
		if !client.active(time.Now()) {
			result.Links = nil
			return result, nil
		}
		var err error
		result.Links = nil
		if m.state.Domain != "" {
			result.Links, err = proxyLinksAt(m.state, client, id, m.credentialTime())
		}
		result.Links = append(result.Links, m.state.externalLinks(client.Inbounds)...)
		return result, err
	}
	if client.HWIDLimit == 0 {
		return linksFor(client.ID)
	}
	hwid = strings.TrimSpace(hwid)
	if hwid == "" || len(hwid) > 512 {
		return Subscription{}, ErrHWID
	}
	sum := sha256.Sum256([]byte(hwid))
	hash := hex.EncodeToString(sum[:])
	for _, d := range client.Devices {
		if d.Hash == hash {
			return linksFor(d.ID)
		}
	}
	if len(client.Devices) >= client.HWIDLimit {
		return Subscription{}, ErrAccess
	}
	id := randomUUID()
	result, err := linksFor(id)
	if err != nil || (len(result.Links) == 0 && len(result.Nodes) == 0) {
		return result, err
	}
	if err := m.refresh(false); err != nil {
		return Subscription{}, err
	}
	next := cloneState(m.state)
	client = next.Clients[index]
	if !allowed(client) {
		return Subscription{}, ErrAccess
	}
	next.Clients[index].Devices = append(next.Clients[index].Devices, device{ID: id, Hash: hash})
	if err := m.commit(next, false); err != nil {
		return Subscription{}, err
	}
	return linksFor(id)
}

func (m *Manager) credentialTime() time.Time {
	if m.core != nil && m.core.running() {
		return m.core.credentialAt
	}
	return time.Now()
}
