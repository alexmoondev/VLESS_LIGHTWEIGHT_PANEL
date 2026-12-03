package nodeapi

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const PortPath = "/v1/port"

type Ports struct {
	mu       sync.Mutex
	host     string
	path     string
	start    func(net.Listener)
	active   net.Listener
	port     int
	staged   net.Listener
	nextPort int
}

func OpenPorts(address, path string, start func(net.Listener)) (*Ports, error) {
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	if raw, err := os.ReadFile(path); err == nil {
		portText = strings.TrimSpace(string(raw))
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return nil, errors.New("invalid node API port")
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(host, portText))
	if err != nil {
		return nil, err
	}
	p := &Ports{host: host, path: path, port: port, active: listener, start: start}
	return p, nil
}

func (p *Ports) Serve() { p.start(p.active) }

func (p *Ports) Stage(port int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if port == p.port || (p.staged != nil && p.nextPort == port) {
		return nil
	}
	if p.staged != nil {
		return errors.New("another node port change is pending")
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(p.host, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	p.staged, p.nextPort = listener, port
	p.start(listener)
	time.AfterFunc(90*time.Second, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.staged == listener {
			_ = listener.Close()
			p.staged = nil
		}
	})
	return nil
}

func (p *Ports) Confirm(port int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if port == p.port {
		return nil
	}
	if p.staged == nil || p.nextPort != port {
		return errors.New("node port change is not pending")
	}
	file, err := os.CreateTemp(filepath.Dir(p.path), ".api-port-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.WriteString(strconv.Itoa(port) + "\n")
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), p.path); err != nil {
		return err
	}
	_ = p.active.Close()
	p.active, p.port, p.staged = p.staged, port, nil
	return nil
}
