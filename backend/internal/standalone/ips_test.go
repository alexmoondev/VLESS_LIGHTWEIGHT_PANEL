package standalone

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
)

func TestRecordIPs(t *testing.T) {
	history := make([]string, maxObservedIPs)
	for i := range history {
		history[i] = fmt.Sprintf("192.0.%d.%d", i/256, i%256)
	}
	next := recordIPs(history, map[string]bool{"198.51.100.2": true, history[1]: true, "198.51.100.1": true})
	if len(next) != maxObservedIPs || next[0] != history[2] ||
		!slices.Equal(next[len(next)-2:], []string{"198.51.100.1", "198.51.100.2"}) ||
		history[0] != "192.0.0.0" {
		t.Fatal("recording did not preserve the preceding state or retain only the newest addresses")
	}
	if recordIPs(next, map[string]bool{"198.51.100.1": true}) != nil {
		t.Fatal("a repeated address should not trigger a state write")
	}
}

func TestDashboardBlockOnlyConfirmedIPs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	m, err := New(path, "panel.example.com", "")
	must(t, err)
	history := []string{"10.71.214.43", "10.71.221.240", "10.71.227.115", "10.71.234.90", "192.0.2.1"}
	m.state.Clients = []Client{{ID: "alice", ObservedIPs: history}}
	blocked := m.IPDashboard("alice")
	if len(blocked.Groups) != 1 || blocked.Groups[0].Prefix != "10.71.0.0/16" {
		t.Fatalf("unexpected suggested groups: %+v", blocked.Groups)
	}
	if err := m.BlockClientIPs("alice", blocked.Groups[0].Prefix, []string{history[0], history[1], "10.71.255.9"}); err == nil {
		t.Fatal("address that was never seen was accepted")
	}
	preview := blocked.Groups[0].Addresses[:3]
	must(t, m.BlockClientIPs("alice", blocked.Groups[0].Prefix, preview))
	must(t, m.BlockClientIPs("alice", blocked.Groups[0].Prefix, preview))
	reopened, err := New(path, "panel.example.com", "")
	must(t, err)
	after := reopened.IPDashboard("alice")
	if after.Clients[0].IPCount != len(history) || len(after.Rows) != 2 ||
		after.Rows[0].Address != "192.0.2.1" || after.Rows[1].Address != history[0] {
		t.Fatalf("blocking affected addresses or counters outside the preview: %+v", after)
	}
}
