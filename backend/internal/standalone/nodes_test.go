package standalone

import (
	"bytes"
	"path/filepath"
	"testing"
	"time"
)

func TestNodeLeaseRemovesManagedCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node-state.json")
	manager, err := NewNode(path, "node.example", "")
	must(t, err)
	must(t, manager.InitializeNode("site.example", "site.example:443", "", ""))
	const tag = "VLESS_XHTTP_REALITY"
	if _, ok := manager.NodeCatalog()[tag]; !ok {
		t.Fatal("configured REALITY inbound is missing from the catalog")
	}
	id := randomUUID()
	node := manager.state
	now := time.Now()
	node.Clients = []Client{{ID: id, ClientInput: ClientInput{Name: "client", Inbounds: []string{tag}}}}
	node.leaseUntil = now.Add(nodeLease)
	active, err := runtimeConfig(node, "127.0.0.1:0", now)
	must(t, err)
	if !bytes.Contains(active, []byte(id)) {
		t.Fatal("valid lease did not publish credentials")
	}
	expired, err := runtimeConfig(node, "127.0.0.1:0", node.leaseUntil)
	must(t, err)
	if bytes.Contains(expired, []byte(id)) {
		t.Fatal("credentials survived lease expiry")
	}
	must(t, save(path, node))
	restarted, err := NewNode(path, "node.example", "")
	must(t, err)
	config, err := runtimeConfig(restarted.state, "127.0.0.1:0", now)
	must(t, err)
	if bytes.Contains(config, []byte(id)) {
		t.Fatal("credentials survived a restart without a fresh lease")
	}
}
