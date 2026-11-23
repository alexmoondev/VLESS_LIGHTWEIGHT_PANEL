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
	"slices"
	"strings"
	"time"
)

var (
	ErrNotFound = errors.New("client not found")
	ErrAccess   = errors.New("subscription unavailable or device limit reached")
	ErrHWID     = errors.New("X-HWID header is required for this subscription")
)

type ClientInput struct {
	Name         string     `json:"name"`
	TrafficLimit int64      `json:"traffic_limit"`
	IPLimit      int        `json:"ip_limit"`
	HWIDLimit    int        `json:"hwid_limit"`
	ExpiresAt    *time.Time `json:"expires_at"`
	ResetDays    int        `json:"reset_days"`
	Inbounds     []string   `json:"inbounds"`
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
	case c.ExpiresAt != nil && !now.Before(*c.ExpiresAt):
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

type state struct {
	TemplateVersion int    `json:"template_version"`
	RotationKey     string `json:"rotation_key,omitempty"`
	Configuration
	PanelTLS
	Clients    []Client `json:"clients"`
	BlockedIPs []string `json:"blocked_ips,omitempty"`
}

type PanelTLS struct {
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
		migrated := data.TemplateVersion == 0
		if migrated {
			root, list, err := parseConfig(data.Config)
			if err != nil {
				return state{}, err
			}
			exists := slices.ContainsFunc(list, func(in object) bool {
				return stringValue(in["protocol"]) == "hysteria" || stringValue(in["tag"]) == "HYSTERIA2_TLS"
			})
			if !exists {
				put(root, "inbounds", append(list, readObject(json.RawMessage(hysteriaTemplate))))
				data.Config, err = json.Marshal(root)
				if err != nil {
					return state{}, err
				}
			}
			data.TemplateVersion = 1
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
	data = state{TemplateVersion: 1, Configuration: cfg, Clients: []Client{}}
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

func cloneState(data state) state {
	data.Clients = slices.Clone(data.Clients)
	for i := range data.Clients {
		client := &data.Clients[i]
		client.Inbounds = slices.Clone(client.Inbounds)
		client.Devices = slices.Clone(client.Devices)
	}
	return data
}

func validateClient(cfg Configuration, input *ClientInput) error {
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 128 {
		return errors.New("username must be between 1 and 128 bytes")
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
		if err := validateClient(cfg, &input); err != nil {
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
	if err := validateClient(m.state.Configuration, &input); err != nil {
		return err
	}
	if err := m.refresh(false); err != nil {
		return err
	}
	next := cloneState(m.state)
	index := clientIndex(next.Clients, id)
	if id != "" && index < 0 {
		return ErrNotFound
	}
	for i, client := range next.Clients {
		if i != index && strings.EqualFold(client.Name, input.Name) {
			return errors.New("username already exists")
		}
	}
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
	if err := m.refresh(false); err != nil {
		return err
	}
	next := cloneState(m.state)
	index := clientIndex(next.Clients, id)
	if index < 0 {
		return ErrNotFound
	}
	client := &next.Clients[index]
	switch action {
	case "delete":
		next.Clients = slices.Delete(next.Clients, index, index+1)
	case "traffic":
		client.Traffic = 0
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
	m.mu.Lock()
	defer m.mu.Unlock()
	index := slices.IndexFunc(m.state.Clients, func(c Client) bool { return c.Token == token })
	if index < 0 {
		return nil, ErrNotFound
	}
	client := m.state.Clients[index]
	if m.state.Domain == "" || !client.active(time.Now()) {
		return nil, ErrAccess
	}
	if client.HWIDLimit == 0 {
		return proxyLinksAt(m.state, client, client.ID, m.credentialTime())
	}
	hwid = strings.TrimSpace(hwid)
	if hwid == "" || len(hwid) > 512 {
		return nil, ErrHWID
	}
	sum := sha256.Sum256([]byte(hwid))
	hash := hex.EncodeToString(sum[:])
	for _, d := range client.Devices {
		if d.Hash == hash {
			return proxyLinksAt(m.state, client, d.ID, m.credentialTime())
		}
	}
	if len(client.Devices) >= client.HWIDLimit {
		return nil, ErrAccess
	}
	id := randomUUID()
	links, err := proxyLinksAt(m.state, client, id, m.credentialTime())
	if err != nil || len(links) == 0 {
		return links, err
	}
	if err := m.refresh(false); err != nil {
		return nil, err
	}
	next := cloneState(m.state)
	if !next.Clients[index].active(time.Now()) {
		return nil, ErrAccess
	}
	next.Clients[index].Devices = append(next.Clients[index].Devices, device{ID: id, Hash: hash})
	if err := m.commit(next, false); err != nil {
		return nil, err
	}
	return proxyLinksAt(m.state, client, id, m.credentialTime())
}

func (m *Manager) credentialTime() time.Time {
	if m.core != nil && m.core.running() {
		return m.core.credentialAt
	}
	return time.Now()
}
