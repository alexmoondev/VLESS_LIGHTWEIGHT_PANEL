package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"vlesspanel/backend/internal/config"
	"vlesspanel/backend/internal/nodeapi"
	"vlesspanel/backend/internal/standalone"
	"vlesspanel/backend/web"
)

type nodeTestTransport map[string]http.Handler

func (transport nodeTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	handler, ok := transport[req.URL.Host]
	if req.URL.Scheme != "https" || !ok {
		return nil, fmt.Errorf("unexpected node origin %s", req.URL)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder.Result(), nil
}

func TestRemoteNodesShareOneSubscription(t *testing.T) {
	const tag = "same-tag"
	catalog := map[string]standalone.Inbound{tag: {Tag: tag, Protocol: "vless", Port: 443}}
	var unavailable atomic.Bool
	makeNode := func(domain, token string, canFail bool) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+token {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if canFail && unavailable.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			switch r.URL.Path {
			case nodeapi.ConfigPath:
				writeJSON(w, http.StatusOK, nodeapi.Inventory{
					Configuration: standalone.Configuration{Domain: domain, Config: json.RawMessage(`{"inbounds":[]}`)},
					Catalog:       catalog,
				})
			case nodeapi.SyncPath:
				var snapshot standalone.NodeSnapshot
				if err := json.NewDecoder(r.Body).Decode(&snapshot); err != nil {
					t.Error(err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				reply := nodeapi.SyncResult{Catalog: catalog, Core: standalone.Status{State: "online"}}
				if snapshot.ClientID != "" {
					if len(snapshot.Clients) != 1 || len(snapshot.Clients[0].Devices) != 1 ||
						snapshot.Clients[0].Devices[0] != snapshot.DeviceID || strings.Join(snapshot.Clients[0].Inbounds, ",") != tag {
						t.Errorf("unexpected snapshot: %+v", snapshot)
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					reply.Links = []string{"vless://" + snapshot.DeviceID + "@" + domain + ":443#profile"}
				}
				writeJSON(w, http.StatusOK, reply)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		})
	}
	tokenA, tokenB := strings.Repeat("a", 64), strings.Repeat("b", 64)
	cfg := &config.Config{
		Path: filepath.Join(t.TempDir(), "config.json"), AdminUsername: "admin",
		AdminPasswordEnv: "test-password", SessionSecret: "test-secret", SessionTTLHours: 1,
	}
	panel, err := New(cfg, web.Dist)
	if err != nil {
		t.Fatal(err)
	}
	panel.remotes.client.Transport = nodeTestTransport{
		"first.example:8443":  makeNode("first.example", tokenA, false),
		"second.example:8443": makeNode("second.example", tokenB, true),
	}
	request := func(method, path string, body any, cookie *http.Cookie, hwid string) *httptest.ResponseRecorder {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if hwid != "" {
			req.Header.Set("X-HWID", hwid)
		}
		w := httptest.NewRecorder()
		panel.mux.ServeHTTP(w, req)
		return w
	}
	requireStatus := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("HTTP %d, want %d: %s", w.Code, status, w.Body)
		}
	}
	login := request("POST", "/api/auth/login", map[string]string{"username": "admin", "password": "test-password"}, nil, "")
	requireStatus(login, http.StatusOK)
	cookie := login.Result().Cookies()[0]
	requireStatus(request("POST", "/api/nodes", nil, nil, ""), http.StatusUnauthorized)
	for _, input := range []map[string]string{
		{"name": "First", "origin": "https://first.example:8443", "token": tokenA},
		{"name": "Second", "origin": "https://second.example:8443", "token": tokenB},
	} {
		response := request("POST", "/api/nodes", input, cookie, "")
		requireStatus(response, http.StatusOK)
		if strings.Contains(response.Body.String(), input["token"]) {
			t.Fatal("node token leaked to the browser")
		}
	}
	inbounds := request("GET", "/api/inbounds?summary", nil, cookie, "")
	var inventory struct{ Choices []standalone.InboundChoice }
	if err := json.Unmarshal(inbounds.Body.Bytes(), &inventory); err != nil || len(inventory.Choices) != 2 {
		t.Fatalf("unexpected inventory: %s (%v)", inbounds.Body, err)
	}
	choices := inventory.Choices
	if choices[0].Key == choices[1].Key || choices[0].Tag != choices[1].Tag {
		t.Fatalf("duplicate tags were not namespaced: %+v", choices)
	}
	requireStatus(request("POST", "/api/clients", standalone.ClientInput{
		Name: "client", HWIDLimit: 1, Inbounds: []string{choices[0].Key, choices[1].Key},
	}, cookie, ""), http.StatusOK)
	client := panel.xray.Clients()[0]
	requireStatus(request("GET", client.Subscription, nil, nil, ""), http.StatusForbidden)
	sub := request("GET", client.Subscription, nil, nil, "device")
	requireStatus(sub, http.StatusOK)
	payload, err := base64.StdEncoding.DecodeString(sub.Body.String())
	if err != nil || !strings.Contains(string(payload), "first.example") || !strings.Contains(string(payload), "second.example") {
		t.Fatalf("unexpected subscription: %s (%v)", payload, err)
	}
	requireStatus(request("GET", client.Subscription, nil, nil, "second device"), http.StatusForbidden)
	unavailable.Store(true)
	partial := request("GET", client.Subscription, nil, nil, "device")
	requireStatus(partial, http.StatusOK)
	payload, err = base64.StdEncoding.DecodeString(partial.Body.String())
	if err != nil || !strings.Contains(string(payload), "first.example") || strings.Contains(string(payload), "second.example") {
		t.Fatalf("unexpected partial subscription: %s (%v)", payload, err)
	}
	nodes := panel.xray.Nodes()
	requireStatus(request("DELETE", "/api/nodes/"+nodes[0].ID, nil, cookie, ""), http.StatusBadRequest)
	requireStatus(request("PUT", "/api/clients/"+client.ID, standalone.ClientInput{
		Name: "client", HWIDLimit: 1, Inbounds: []string{choices[1].Key},
	}, cookie, ""), http.StatusOK)
	requireStatus(request("GET", client.Subscription, nil, nil, "device"), http.StatusServiceUnavailable)
	requireStatus(request("DELETE", "/api/clients/"+client.ID, nil, cookie, ""), http.StatusOK)
	requireStatus(request("DELETE", "/api/nodes/"+nodes[0].ID, nil, cookie, ""), http.StatusOK)
	requireStatus(request("GET", client.Subscription, nil, nil, "device"), http.StatusNotFound)
}

func TestCombinedSubscriptionWithXray(t *testing.T) {
	binary := os.Getenv("EZ_X_TEST_XRAY")
	if binary == "" {
		t.Skip("set EZ_X_TEST_XRAY to the Xray executable")
	}
	const localDomain, nodeDomain = "panel.example", "node.example"
	const tag = "VLESS_XHTTP_REALITY"
	const sni = "site.example"
	token := strings.Repeat("b", 64)
	startManager := func(manager *standalone.Manager) {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			manager.Run(ctx)
		}()
		t.Cleanup(func() { cancel(); <-done })
	}
	configure := func(manager *standalone.Manager, local bool) int {
		t.Helper()
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		// The actual Xray instance binds this port when it applies the config.
		port := listener.Addr().(*net.TCPAddr).Port
		listener.Close()
		cfg := manager.Configuration()
		var root map[string]json.RawMessage
		var inbounds []map[string]any
		if err := json.Unmarshal(cfg.Config, &root); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(root["inbounds"], &inbounds); err != nil {
			t.Fatal(err)
		}
		inbounds[0]["port"], inbounds[0]["listen"] = port, "127.0.0.1"
		root["inbounds"], err = json.Marshal(inbounds[:1])
		if err != nil {
			t.Fatal(err)
		}
		cfg.Config, err = json.Marshal(root)
		if err != nil {
			t.Fatal(err)
		}
		if local {
			cfg.Profiles[tag] = standalone.Profile{SNI: sni}
		}
		if err := manager.SetConfiguration(cfg); err != nil {
			t.Fatal(err)
		}
		return port
	}
	stateDir := t.TempDir()
	panel, err := New(&config.Config{
		Path: filepath.Join(stateDir, "config.json"), PanelDomain: localDomain, XrayBinary: binary,
	}, web.Dist)
	if err != nil {
		t.Fatal(err)
	}
	localPort := configure(panel.xray, true)
	startManager(panel.xray)

	agent, err := standalone.NewNode(filepath.Join(stateDir, "node-state.json"), nodeDomain, binary)
	if err != nil {
		t.Fatal(err)
	}
	nodePort := configure(agent, false)
	if err := agent.InitializeNode(sni, "127.0.0.1:9443", "", ""); err != nil {
		t.Fatal(err)
	}
	startManager(agent)
	node := httptest.NewTLSServer(nodeapi.Handler(agent, token))
	t.Cleanup(node.Close)
	panel.remotes.client.Transport = node.Client().Transport
	add := httptest.NewRecorder()
	panel.handleAddNode(add, httptest.NewRequest(http.MethodPost, "/api/nodes", strings.NewReader(fmt.Sprintf(
		`{"name":"Remote","origin":%q,"token":%q}`, node.URL, token))))
	if add.Code != http.StatusOK {
		t.Fatalf("add node HTTP %d: %s", add.Code, add.Body)
	}
	var remoteKey string
	for _, choice := range panel.xray.InboundChoices(nil) {
		if choice.Tag == tag {
			remoteKey = choice.Key
		}
	}
	if remoteKey == "" {
		t.Fatal("Xray inbound was not discovered")
	}
	if err := panel.xray.SaveClient("", standalone.ClientInput{Name: "client", HWIDLimit: 1, Inbounds: []string{tag, remoteKey}}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, panel.xray.Clients()[0].Subscription, nil)
	req.Header.Set("X-HWID", "device")
	w := httptest.NewRecorder()
	panel.mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("subscription HTTP %d: %s", w.Code, w.Body)
	}
	raw, err := base64.StdEncoding.DecodeString(w.Body.String())
	if err != nil {
		t.Fatal(err)
	}
	hosts := make(map[string]string)
	for _, line := range strings.Split(string(raw), "\n") {
		link, err := url.Parse(line)
		if err != nil {
			t.Fatal(err)
		}
		hosts[link.Host] = link.User.Username()
	}
	localID := hosts[fmt.Sprintf("%s:%d", localDomain, localPort)]
	remoteID := hosts[fmt.Sprintf("%s:%d", nodeDomain, nodePort)]
	if len(hosts) != 2 || localID == "" || remoteID == "" || localID == remoteID || agent.Status().State != "online" {
		t.Fatalf("unexpected profiles or node status: %s, %+v", raw, agent.Status())
	}
}
