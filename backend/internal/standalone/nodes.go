package standalone

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"reflect"
	"slices"
	"strings"
	"time"
)

const nodeInboundPrefix = "node:"
const nodeLease = 2 * time.Minute

type Node struct {
	ID      string             `json:"id"`
	Name    string             `json:"name"`
	Origin  string             `json:"origin"`
	Token   string             `json:"token"`
	Catalog map[string]Inbound `json:"catalog"`
}

type InboundChoice struct {
	Inbound
	Key      string `json:"key"`
	NodeName string `json:"node_name,omitempty"`
}

type NodeSnapshot struct {
	Clients   []NodeClient `json:"clients"`
	RotateUID bool         `json:"rotate_uid"`
	ClientID  string       `json:"client_id,omitempty"`
	DeviceID  string       `json:"device_id,omitempty"`
}

type NodeClient struct {
	ClientInput
	ID           string   `json:"id"`
	Devices      []string `json:"devices,omitempty"`
	TrafficReset string   `json:"traffic_reset,omitempty"`
}

func nodeInboundKey(id, tag string) string { return nodeInboundPrefix + id + ":" + tag }

func (n Node) assigned(keys []string) []string {
	prefix := nodeInboundKey(n.ID, "")
	var tags []string
	for _, key := range keys {
		if tag, ok := strings.CutPrefix(key, prefix); ok {
			tags = append(tags, tag)
		}
	}
	return tags
}

func (m *Manager) Nodes() []Node {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.state.Nodes)
}

func (m *Manager) SetNodeOrigin(id, origin string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	index := slices.IndexFunc(m.state.Nodes, func(node Node) bool { return node.ID == id })
	if index < 0 {
		return ErrNotFound
	}
	for _, node := range m.state.Nodes {
		if node.ID != id && node.Origin == origin {
			return errors.New("a node with this address already exists")
		}
	}
	next := m.state
	next.Nodes = slices.Clone(next.Nodes)
	next.Nodes[index].Origin = origin
	return m.saveState(next)
}

func (m *Manager) AddNode(node Node) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.state.Nodes) >= 32 {
		return errors.New("a maximum of 32 remote nodes is supported")
	}
	for _, existing := range m.state.Nodes {
		if existing.Origin == node.Origin || existing.Token == node.Token {
			return errors.New("a node with this address or token already exists")
		}
	}
	node.ID = randomUUID()
	next := m.state
	next.Nodes = append(slices.Clone(next.Nodes), node)
	return m.saveState(next)
}

func (m *Manager) UpdateNodeCatalog(id string, catalog map[string]Inbound) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	index := slices.IndexFunc(m.state.Nodes, func(n Node) bool { return n.ID == id })
	if index < 0 {
		return ErrNotFound
	}
	if maps.Equal(m.state.Nodes[index].Catalog, catalog) {
		return nil
	}
	next := m.state
	next.Nodes = slices.Clone(next.Nodes)
	next.Nodes[index].Catalog = catalog
	return m.saveState(next)
}

func (m *Manager) RemoveNode(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	index := slices.IndexFunc(m.state.Nodes, func(n Node) bool { return n.ID == id })
	if index < 0 {
		return ErrNotFound
	}
	for _, client := range m.state.Clients {
		if len(m.state.Nodes[index].assigned(client.Inbounds)) != 0 {
			return fmt.Errorf("remove this node's inbounds from client %q first", client.Name)
		}
	}
	next := m.state
	next.Nodes = slices.Delete(slices.Clone(next.Nodes), index, index+1)
	return m.saveState(next)
}

func (m *Manager) InboundChoices(inbounds []Inbound) []InboundChoice {
	m.mu.Lock()
	defer m.mu.Unlock()
	choices := make([]InboundChoice, 0, len(inbounds))
	if m.state.Domain != "" {
		for _, inbound := range inbounds {
			choices = append(choices, InboundChoice{Inbound: inbound, Key: inbound.Tag})
		}
	}
	for _, node := range m.state.Nodes {
		for _, tag := range slices.Sorted(maps.Keys(node.Catalog)) {
			choices = append(choices, InboundChoice{Inbound: node.Catalog[tag], Key: nodeInboundKey(node.ID, tag), NodeName: node.Name})
		}
	}
	for _, entry := range m.state.ExternalInbounds {
		choices = append(choices, InboundChoice{
			Inbound: Inbound{Tag: entry.Name, Protocol: "external"}, Key: externalInboundKey(entry.ID),
		})
	}
	return choices
}

func (m *Manager) NodeSnapshot(id, clientID, deviceID string) (Node, NodeSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	index := slices.IndexFunc(m.state.Nodes, func(node Node) bool { return node.ID == id })
	if index < 0 {
		return Node{}, NodeSnapshot{}, ErrNotFound
	}
	node := m.state.Nodes[index]
	identity := state{PanelTLS: PanelTLS{RotateUID: true}, RotationKey: node.Token}
	nodeID := func(id string) string { return identity.credential(id, time.Unix(0, 0)) }
	snapshot := NodeSnapshot{RotateUID: m.state.RotateUID}
	for _, client := range m.state.Clients {
		tags := node.assigned(client.Inbounds)
		tags = slices.DeleteFunc(tags, func(tag string) bool { _, ok := node.Catalog[tag]; return !ok })
		if len(tags) == 0 {
			continue
		}
		replica := NodeClient{ClientInput: client.ClientInput, ID: nodeID(client.ID), TrafficReset: client.TrafficReset}
		replica.Inbounds = tags
		replica.SubscriptionTitle = ""
		for _, device := range client.Devices {
			replica.Devices = append(replica.Devices, nodeID(device.ID))
		}
		snapshot.Clients = append(snapshot.Clients, replica)
		if !client.expired(time.Now()) && clientID == client.ID && ((client.HWIDLimit == 0 && deviceID == client.ID) ||
			slices.ContainsFunc(client.Devices, func(d device) bool { return d.ID == deviceID })) {
			snapshot.ClientID, snapshot.DeviceID = replica.ID, nodeID(deviceID)
		}
	}
	return node, snapshot, nil
}

// NewNode starts with no valid lease, including after a service restart.
func NewNode(path, domain, binary string) (*Manager, error) {
	manager, err := New(path, domain, binary)
	if err == nil {
		manager.state.replica = true
	}
	return manager, err
}

func (m *Manager) InitializeNode(sni, target, cert, key string) error {
	return m.InitializeNodeWithPorts(sni, target, cert, key, NodePorts{})
}

type NodePorts struct {
	VLESS    int
	Hysteria int
}

func (m *Manager) InitializeNodeWithPorts(sni, target, cert, key string, ports NodePorts) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state.RotationKey != "" {
		return nil
	}
	if _, _, err := net.SplitHostPort(target); err != nil || !validHost(sni) {
		return errors.New("initial REALITY server name and HOST:PORT target are required")
	}
	next := m.state
	next.RotationKey = randomHex(32)
	next.CertificatePath, next.PrivateKeyPath = cert, key
	root, list, err := parseConfig(next.Config)
	if err != nil {
		return err
	}
	if len(list) == 0 || stringValue(list[0]["tag"]) != "VLESS_XHTTP_REALITY" {
		return errors.New("remote node requires its own state file")
	}
	stream := readObject(list[0]["streamSettings"])
	reality := readObject(stream["realitySettings"])
	put(reality, "target", target)
	put(reality, "serverNames", []string{sni})
	put(stream, "realitySettings", reality)
	put(list[0], "streamSettings", stream)
	if ports.VLESS != 0 {
		put(list[0], "port", ports.VLESS)
	}
	for _, inbound := range list {
		if ports.Hysteria != 0 && managedHysteria(inbound) && stringValue(inbound["tag"]) == "LV_Hysteria2" {
			put(inbound, "port", ports.Hysteria)
		}
	}
	put(root, "inbounds", list)
	next.Config, err = json.Marshal(root)
	if err != nil {
		return err
	}
	if _, err := validateConfiguration(&next.Configuration); err != nil {
		return err
	}
	return m.saveState(next)
}

func (m *Manager) NodeCatalog() map[string]Inbound {
	m.mu.Lock()
	defer m.mu.Unlock()
	catalog := make(map[string]Inbound)
	_, items, err := parseConfig(m.state.Config)
	if err != nil {
		return catalog
	}
	for _, item := range items {
		var inbound Inbound
		raw, _ := json.Marshal(item)
		if err := json.Unmarshal(raw, &inbound); err != nil {
			continue
		}
		if inbound.Protocol != "vless" && !managedHysteria(item) {
			continue
		}
		client := Client{ClientInput: ClientInput{Inbounds: []string{inbound.Tag}}}
		if links, err := proxyLinksAt(m.state, client, "", time.Now()); err == nil && len(links) != 0 {
			catalog[inbound.Tag] = inbound
		}
	}
	return catalog
}

func (m *Manager) ApplyNodeSnapshot(ctx context.Context, snapshot NodeSnapshot) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !m.state.replica {
		return nil, errors.New("client sync is available only on a remote node")
	}
	if err := m.refresh(false); err != nil {
		return nil, err
	}
	next := m.state
	if next.RotateUID != snapshot.RotateUID {
		next.RotationChangedAt = time.Now().UTC()
	}
	next.RotateUID = snapshot.RotateUID
	clients := make([]Client, 0, len(snapshot.Clients))
	existing := make(map[string]Client, len(next.Clients))
	for _, client := range next.Clients {
		existing[client.ID] = client
	}
	now := time.Now()
	for _, input := range snapshot.Clients {
		if err := validateClient(next.Configuration, nil, nil, &input.ClientInput); err != nil {
			return nil, err
		}
		client := existing[input.ID]
		if client.TrafficReset != input.TrafficReset {
			client.Traffic = 0
			client.ResetAt = time.Time{}
		}
		if client.ResetDays != input.ResetDays {
			client.ResetAt = time.Time{}
		}
		if input.ResetDays > 0 && client.ResetAt.IsZero() {
			client.ResetAt = now.AddDate(0, 0, input.ResetDays)
		}
		if client.IPLimit != input.IPLimit {
			client.BlockedUntil = time.Time{}
		}
		client.ClientInput, client.ID, client.TrafficReset = input.ClientInput, input.ID, input.TrafficReset
		client.Devices = nil
		for _, id := range input.Devices {
			client.Devices = append(client.Devices, device{ID: id})
		}
		clients = append(clients, client)
	}
	next.Clients = clients
	next.leaseUntil = now.Add(nodeLease)
	if now.Before(m.state.leaseUntil) && next.RotateUID == m.state.RotateUID && reflect.DeepEqual(next.Clients, m.state.Clients) {
		m.state.leaseUntil = next.leaseUntil
	} else if err := m.commit(next, false); err != nil {
		return nil, err
	}
	if snapshot.ClientID == "" || snapshot.DeviceID == "" {
		return nil, nil
	}
	index := clientIndex(m.state.Clients, snapshot.ClientID)
	if index < 0 || !m.state.Clients[index].active(time.Now()) {
		return nil, nil
	}
	if m.core == nil || !m.core.running() || !time.Now().Before(m.state.leaseUntil) {
		return nil, errors.New("node Xray is offline")
	}
	return proxyLinksAt(m.state, m.state.Clients[index], snapshot.DeviceID, m.credentialTime())
}
