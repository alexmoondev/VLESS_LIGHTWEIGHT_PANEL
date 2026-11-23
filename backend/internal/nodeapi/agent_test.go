package nodeapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"vlesspanel/backend/internal/standalone"
)

func TestNodeAPIRequiresBearerAndAppliesConfiguration(t *testing.T) {
	manager, err := standalone.NewNode(filepath.Join(t.TempDir(), "node-state.json"), "node.example", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.InitializeNode("site.example", "site.example:443", "", ""); err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("a", 64)
	handler := Handler(manager, token)
	request := func(method, path, body, credential string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", credential)
		reply := httptest.NewRecorder()
		handler.ServeHTTP(reply, req)
		if reply.Code != status {
			t.Fatalf("HTTP %d, want %d: %s", reply.Code, status, reply.Body)
		}
		return reply
	}
	request("GET", ConfigPath, "", "", http.StatusUnauthorized)
	request("PUT", SyncPath, `{"clients":[]}`, "Bearer wrong", http.StatusUnauthorized)
	bearer := "Bearer " + token
	reply := request("GET", ConfigPath, "", bearer, http.StatusOK)
	var inventory Inventory
	if err := json.Unmarshal(reply.Body.Bytes(), &inventory); err != nil || len(inventory.Catalog) != 1 || inventory.Domain != "node.example" {
		t.Fatalf("unexpected inventory: %s (%v)", reply.Body, err)
	}
	request("PUT", ConfigPath, `{"domain":"other.example","config":{"inbounds":[]},"profiles":{}}`, bearer, http.StatusOK)
	reply = request("PUT", SyncPath, `{"clients":[],"rotate_uid":false}`, bearer, http.StatusOK)
	var result SyncResult
	if err := json.Unmarshal(reply.Body.Bytes(), &result); err != nil || len(result.Catalog) != 0 || len(result.Links) != 0 {
		t.Fatalf("unexpected sync result after config update: %s (%v)", reply.Body, err)
	}
	if manager.Configuration().Domain != "node.example" {
		t.Fatal("configuration update changed the node domain")
	}
}
