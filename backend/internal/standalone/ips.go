package standalone

import (
	"errors"
	"net/netip"
	"slices"
	"time"
)

const maxObservedIPs = 512
const minSubnetGroup = 3

type IPClient struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	IPCount   int    `json:"ip_count"`
	OnlineIPs int    `json:"online_count"`
}

type IPRow struct {
	Address string `json:"address"`
	Online  bool   `json:"online"`
}

type IPGroup struct {
	Prefix    string   `json:"prefix"`
	Addresses []string `json:"addresses"`
}

type IPDashboard struct {
	Clients  []IPClient `json:"clients"`
	ClientID string     `json:"client_id"`
	Rows     []IPRow    `json:"rows"`
	Groups   []IPGroup  `json:"groups"`
}

// recordIPs appends addresses in a stable order and signals whether persistence is needed.
// The input slice also belongs to the preceding state, so it must remain immutable.
func recordIPs(history []string, online map[string]bool) []string {
	if len(online) == 0 {
		return nil
	}
	known := make(map[string]bool, len(history))
	for _, address := range history {
		known[address] = true
	}
	var added []string
	for address := range online {
		if !known[address] {
			added = append(added, address)
		}
	}
	if len(added) == 0 {
		return nil
	}
	slices.Sort(added)
	next := slices.Concat(history, added)
	if len(next) > maxObservedIPs {
		next = slices.Clone(next[len(next)-maxObservedIPs:])
	}
	if slices.Equal(history, next) {
		return nil
	}
	return next
}

func (m *Manager) IPDashboard(selected string) IPDashboard {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := IPDashboard{Clients: []IPClient{}, Rows: []IPRow{}, Groups: []IPGroup{}}
	index := clientIndex(m.state.Clients, selected)
	if index < 0 && len(m.state.Clients) > 0 {
		index = 0
	}
	now := time.Now()
	running := m.core != nil && m.core.running()
	for i, client := range m.state.Clients {
		var online []string
		if running && client.active(now) {
			online = m.onlineIPs[client.ID]
		}
		result.Clients = append(result.Clients, IPClient{
			ID: client.ID, Name: client.Name, IPCount: len(client.ObservedIPs), OnlineIPs: len(online),
		})
		if i != index {
			continue
		}
		result.ClientID = client.ID
		result.Rows = visibleIPs(client.ObservedIPs, online, m.state.BlockedIPs)
		result.Groups = similarSubnets(result.Rows)
	}
	return result
}

func visibleIPs(history, online, blocked []string) []IPRow {
	hidden := make(map[string]bool, len(blocked)+len(online))
	for _, address := range blocked {
		hidden[address] = true
	}
	rows := make([]IPRow, 0, len(history))
	for _, address := range online {
		if !hidden[address] {
			rows = append(rows, IPRow{Address: address, Online: true})
			hidden[address] = true
		}
	}
	for i := len(history) - 1; i >= 0; i-- {
		if !hidden[history[i]] {
			rows = append(rows, IPRow{Address: history[i]})
		}
	}
	return rows
}

func similarSubnets(rows []IPRow) []IPGroup {
	groups := make(map[netip.Prefix][]string)
	for _, row := range rows {
		ip, err := netip.ParseAddr(row.Address)
		if err != nil {
			continue
		}
		if ip.Is4() {
			narrow := netip.PrefixFrom(ip, 24).Masked()
			broad := netip.PrefixFrom(ip, 16).Masked()
			groups[narrow] = append(groups[narrow], row.Address)
			groups[broad] = append(groups[broad], row.Address)
		} else {
			prefix := netip.PrefixFrom(ip, 64).Masked()
			groups[prefix] = append(groups[prefix], row.Address)
		}
	}
	result := make([]IPGroup, 0)
	for prefix, addresses := range groups {
		if len(addresses) < minSubnetGroup {
			continue
		}
		// A /16 with a single occupied /24 is already represented by the narrower group.
		if prefix.Bits() == 16 {
			first := netip.PrefixFrom(netip.MustParseAddr(addresses[0]), 24).Masked()
			if len(groups[first]) == len(addresses) {
				continue
			}
		}
		result = append(result, IPGroup{Prefix: prefix.String(), Addresses: addresses})
	}
	slices.SortFunc(result, func(a, b IPGroup) int {
		if count := len(b.Addresses) - len(a.Addresses); count != 0 {
			return count
		}
		if a.Prefix < b.Prefix {
			return -1
		}
		if a.Prefix > b.Prefix {
			return 1
		}
		return 0
	})
	return result
}

func (m *Manager) BlockClientIPs(id, subnet string, addresses []string) error {
	prefix, err := netip.ParsePrefix(subnet)
	if err != nil || prefix != prefix.Masked() ||
		(prefix.Addr().Is4() && prefix.Bits() != 16 && prefix.Bits() != 24) ||
		(prefix.Addr().Is6() && prefix.Bits() != 64) {
		return errors.New("invalid IP group prefix")
	}
	if len(addresses) < minSubnetGroup || len(addresses) > maxObservedIPs {
		return errors.New("invalid number of IP addresses in the group")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	index := clientIndex(m.state.Clients, id)
	if index < 0 {
		return ErrNotFound
	}
	observed := m.state.Clients[index].ObservedIPs
	online := m.onlineIPs[id]
	selected := make(map[string]bool, len(addresses))
	for _, address := range addresses {
		ip, err := netip.ParseAddr(address)
		if err != nil || ip.Unmap().String() != address || ip.IsUnspecified() || ip.IsMulticast() ||
			!prefix.Contains(ip) || selected[address] ||
			(!slices.Contains(observed, address) && !slices.Contains(online, address)) {
			return errors.New("IP group changed, refresh the dashboard before blocking it")
		}
		selected[address] = true
	}
	if err := m.refresh(false); err != nil {
		return err
	}
	next := m.state
	next.BlockedIPs = slices.Clone(next.BlockedIPs)
	for _, address := range addresses {
		if !slices.Contains(next.BlockedIPs, address) {
			next.BlockedIPs = append(next.BlockedIPs, address)
		}
	}
	if len(next.BlockedIPs) == len(m.state.BlockedIPs) {
		return nil
	}
	slices.Sort(next.BlockedIPs)
	return m.commit(next, true)
}
