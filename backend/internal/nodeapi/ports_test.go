package nodeapi

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestNodePortIsStagedThenPersisted(t *testing.T) {
	reserve := func() (string, int) {
		t.Helper()
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		address := l.Addr().String()
		port := l.Addr().(*net.TCPAddr).Port
		_ = l.Close()
		return address, port
	}
	old, _ := reserve()
	path := filepath.Join(t.TempDir(), "api-port")
	ports, err := OpenPorts(old, path, func(net.Listener) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ports.active.Close() })
	_, port := reserve()
	if err := ports.Stage(port); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("staging must leave the persisted port alone: %v", err)
	}
	previous := ports.active
	if err := ports.Confirm(port); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != strconv.Itoa(port)+"\n" {
		t.Fatalf("confirmed port was not persisted: %q, %v", raw, err)
	}
	if _, err := previous.Accept(); err == nil {
		t.Fatal("the previous listener is still active")
	}
	_ = ports.active.Close()
	restarted, err := OpenPorts(old, path, func(net.Listener) {})
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.active.Close()
	if restarted.port != port {
		t.Fatalf("restarted on %d instead of %d", restarted.port, port)
	}
}
