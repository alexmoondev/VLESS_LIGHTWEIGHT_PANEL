package standalone

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStandaloneXray(t *testing.T) {
	binary := os.Getenv("EZ_X_TEST_XRAY")
	if binary == "" {
		t.Skip("set EZ_X_TEST_XRAY to the Xray executable")
	}
	target := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "panel TLS")
	}))
	target.EnableHTTP2 = true
	target.Config.ErrorLog = log.New(io.Discard, "", 0)
	target.StartTLS()
	defer target.Close()
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, strings.Repeat("proxied", 1024))
	}))
	defer destination.Close()

	path := filepath.Join(t.TempDir(), "panel-state.json")
	m, err := New(path, "panel.example.com", binary)
	must(t, err)
	t.Cleanup(m.stop)
	cfg := m.Configuration()
	root, inbounds, err := parseConfig(cfg.Config)
	must(t, err)
	inbound := inbounds[0]
	tag := stringValue(inbound["tag"])
	if cfg.Profiles[tag].SNI != "" {
		t.Fatalf("panel domain populated SNI: %+v", cfg.Profiles[tag])
	}
	cfg.Profiles[tag] = Profile{SNI: "sni.example.com", Fingerprint: "chrome"}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	must(t, err)
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	put(inbound, "listen", "127.0.0.1")
	put(inbound, "port", port)
	stream := readObject(inbound["streamSettings"])
	reality := readObject(stream["realitySettings"])
	put(reality, "target", target.Listener.Addr().String())
	put(stream, "realitySettings", reality)
	put(inbound, "streamSettings", stream)
	put(root, "inbounds", inbounds)
	// Xray blocks private destinations by default. Permit only the test HTTP server.
	destinationPort := destination.Listener.Addr().(*net.TCPAddr).Port
	var outbounds []object
	must(t, json.Unmarshal(root["outbounds"], &outbounds))
	put(outbounds[0], "settings", map[string]any{"finalRules": []map[string]any{
		{"action": "allow", "network": "tcp", "ip": []string{"127.0.0.1"}, "port": fmt.Sprint(destinationPort)},
	}})
	put(root, "outbounds", outbounds)
	cfg.Config, err = json.Marshal(root)
	must(t, err)
	must(t, m.SetConfiguration(cfg))
	if status := m.Status(); status.State != "online" {
		t.Fatalf("Xray not online: %+v", status)
	}
	core := m.core
	must(t, m.SetPanelSettings(PanelSettings{Domain: "new-panel.example.com"}))
	must(t, m.reconcile())
	if m.core != core || m.Configuration().Profiles[tag].SNI != "sni.example.com" {
		t.Fatal("changing the panel domain affected the inbound")
	}
	webTransport := target.Client().Transport.(*http.Transport).Clone()
	webTransport.DialContext = (&net.Dialer{}).DialContext
	webClient := &http.Client{Transport: webTransport, Timeout: 5 * time.Second}
	defer webTransport.CloseIdleConnections()
	web, err := webClient.Get(fmt.Sprintf("https://127.0.0.1:%d/", port))
	must(t, err)
	body, err := io.ReadAll(web.Body)
	web.Body.Close()
	must(t, err)
	if string(body) != "panel TLS" {
		t.Fatalf("REALITY fallback response: %q", body)
	}

	input := ClientInput{Name: "alice", HWIDLimit: 1, IPLimit: 1, TrafficLimit: 1024, ResetDays: 1, Inbounds: []string{tag}}
	must(t, m.SaveClient("", input))
	id := m.Clients()[0].ID
	token := strings.TrimPrefix(m.Clients()[0].Subscription, "/sub/")
	if _, err := m.Subscription(token, ""); !errors.Is(err, ErrHWID) {
		t.Fatalf("missing HWID: %v", err)
	}
	links, err := m.Subscription(token, "device-1")
	must(t, err)
	if len(links) != 1 {
		t.Fatalf("unexpected link count: %d", len(links))
	}
	if _, err := m.Subscription(token, "device-2"); !errors.Is(err, ErrAccess) {
		t.Fatalf("device limit: %v", err)
	}
	link, err := url.Parse(links[0])
	must(t, err)
	if link.Hostname() != "new-panel.example.com" || link.Query().Get("sni") != "sni.example.com" || link.Query().Get("fp") != "chrome" {
		t.Fatalf("unexpected subscription parameters: %s", link.RawQuery)
	}
	proxy := testProxy(t, binary, port, link)
	var trafficResponse *http.Response
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); {
		trafficResponse, err = proxy.Get(destination.URL)
		if err == nil && trafficResponse.StatusCode == http.StatusOK {
			break
		}
		if trafficResponse != nil {
			trafficResponse.Body.Close()
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil || trafficResponse.StatusCode != http.StatusOK {
		t.Fatalf("proxy response %v: %v\nXray server log:\n%s", trafficResponse, err, m.core.output.String())
	}
	body, err = io.ReadAll(trafficResponse.Body)
	trafficResponse.Body.Close()
	must(t, err)
	if len(body) != 7*1024 {
		t.Fatalf("unexpected proxied data size: %d", len(body))
	}
	must(t, m.reconcile())
	client := m.Clients()[0]
	if client.Status != "traffic_limit" || client.Traffic < input.TrafficLimit {
		t.Fatalf("traffic quota did not apply: %+v", client)
	}
	if _, err := m.Subscription(token, "device-1"); !errors.Is(err, ErrAccess) {
		t.Fatalf("traffic limit: %v", err)
	}
	must(t, m.ChangeClient(id, "traffic"))
	if client = m.Clients()[0]; client.Status != "active" || client.Traffic != 0 {
		t.Fatalf("client not reset: %+v", client)
	}
	must(t, m.ChangeClient(id, "devices"))
	updated, err := m.Subscription(token, "device-2")
	must(t, err)
	if len(updated) != 1 || updated[0] == links[0] {
		t.Fatal("device reset failed to rotate proxy credentials")
	}

	occupied, err := net.Listen("tcp4", "127.0.0.1:0")
	must(t, err)
	defer occupied.Close()
	put(inbound, "port", occupied.Addr().(*net.TCPAddr).Port)
	put(root, "inbounds", inbounds)
	cfg.Config, err = json.Marshal(root)
	must(t, err)
	if err := m.SetConfiguration(cfg); err == nil {
		t.Fatal("saved an inbound on an occupied port")
	}
	if m.Status().State != "online" {
		t.Fatalf("Xray rollback failed: %+v", m.Status())
	}
	m.stop()
	m, err = New(path, "", binary)
	must(t, err)
	t.Cleanup(m.stop)
	must(t, m.reconcile())
	if client = m.Clients()[0]; client.ID != id || client.DeviceCount != 1 {
		t.Fatalf("unexpected persisted client: %+v", client)
	}
	expired := time.Now().Add(-time.Minute)
	input.ExpiresAt = &expired
	must(t, m.SaveClient(id, input))
	if m.Clients()[0].Status != "expired" {
		t.Fatal("client expired status was not applied")
	}
	must(t, m.ChangeClient(id, "delete"))
	if len(m.Clients()) != 0 {
		t.Fatal("client deletion was not applied")
	}
}

func testProxy(t *testing.T, binary string, serverPort int, link *url.URL) *http.Client {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	must(t, err)
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	query := link.Query()
	raw := fmt.Sprintf(`{
	  "log":{"loglevel":"warning","access":"none"},
	  "inbounds":[{"listen":"127.0.0.1","port":%d,"protocol":"http"}],
	  "outbounds":[{"protocol":"vless","settings":{"address":"127.0.0.1","port":%d,"id":%q,"encryption":"none"},
	    "streamSettings":{"network":"xhttp","security":"reality","xhttpSettings":{"path":%q,"mode":%q},
	    "realitySettings":{"serverName":%q,"fingerprint":%q,"password":%q,"shortId":%q}}}]
	}`, port, serverPort, link.User.Username(), query.Get("path"), query.Get("mode"),
		query.Get("sni"), query.Get("fp"), query.Get("pbk"), query.Get("sid"))
	cmd := exec.Command(binary, "run", "-format", "json", "-config", "stdin:")
	cmd.Stdin = strings.NewReader(raw)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	must(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	transport := &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port)})}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport, Timeout: 2 * time.Second}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
