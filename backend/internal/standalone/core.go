package standalone

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

const pollInterval = 5 * time.Second

type Status struct {
	Installed bool   `json:"installed"`
	Version   string `json:"version"`
	State     string `json:"state"`
	Error     string `json:"error,omitempty"`
}

type Manager struct {
	mu       sync.Mutex
	state    state
	path     string
	binary   string
	version  string
	lastErr  error
	core     *process
	counters map[string]int64
}

type process struct {
	cmd    *exec.Cmd
	dir    string
	server string
	config []byte
	done   chan struct{}
	output *processLog
}

type processLog struct {
	mu   sync.Mutex
	data []byte
}

func (l *processLog) Write(data []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.data = append(l.data, data...)
	if len(l.data) > 4096 {
		l.data = append(l.data[:0], l.data[len(l.data)-4096:]...)
	}
	return len(data), nil
}

func (l *processLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.TrimSpace(string(l.data))
}

func New(path, domain, binary string) (*Manager, error) {
	data, err := newState(path, domain)
	if err != nil {
		return nil, err
	}
	if binary == "" {
		binary = "xray"
	}
	return &Manager{state: data, path: path, binary: binary}, nil
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	status := Status{Installed: m.version != "", Version: m.version, State: "offline"}
	switch {
	case m.core != nil && m.core.running() && m.lastErr == nil:
		status.State = "online"
	case m.lastErr != nil:
		status.Error = m.lastErr.Error()
	case !m.state.Configuration.ready():
		status.State = "unconfigured"
	}
	return status
}

func (m *Manager) Run(ctx context.Context) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if err := m.refresh(false); err != nil {
			log.Printf("final Xray counters: %v", err)
		}
		m.stop()
	}()
	for {
		m.mu.Lock()
		if err := m.reconcile(); err != nil {
			if m.lastErr == nil || m.lastErr.Error() != err.Error() {
				log.Printf("Xray standalone: %v", err)
			}
			m.lastErr = err
		} else {
			m.lastErr = nil
		}
		m.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (m *Manager) reconcile() error {
	if err := m.refresh(true); err != nil {
		m.stop()
		return err
	}
	if !m.state.Configuration.ready() {
		m.stop()
		_ = m.findBinary()
		return nil
	}
	if m.core != nil {
		cfg, err := runtimeConfig(m.state, "127.0.0.1:0", time.Now())
		if err != nil {
			return err
		}
		if m.core.running() && bytes.Equal(m.core.config, cfg) {
			return nil
		}
		m.stop()
	}
	if err := m.findBinary(); err != nil {
		return err
	}
	return m.start(m.state)
}

func (m *Manager) findBinary() error {
	if m.version != "" {
		return nil
	}
	out, err := m.command(5*time.Second, "version")
	if err != nil {
		return fmt.Errorf("Xray binary %q unavailable: %w", m.binary, err)
	}
	m.version, _, _ = strings.Cut(strings.TrimSpace(string(out)), "\n")
	m.version = strings.TrimSpace(m.version)
	return nil
}

func (m *Manager) commit(next state, validate bool) error {
	if next.Domain == "" && len(next.Clients) > 0 {
		return errors.New("configure the panel domain before managing clients")
	}
	ready := next.Configuration.ready()
	if ready && (validate || m.core != nil) {
		if err := m.findBinary(); err != nil {
			return err
		}
	}
	now := time.Now()
	cfg, err := runtimeConfig(next, "127.0.0.1:0", now)
	if err != nil {
		return err
	}
	if ready && validate {
		if _, err := m.commandInput(8*time.Second, cfg, "run", "-test", "-format", "json", "-config", "stdin:"); err != nil {
			return fmt.Errorf("Xray configuration rejected: %w", err)
		}
	}
	restart := m.core == nil || !m.core.running() || !bytes.Equal(m.core.config, cfg) || !ready
	if restart {
		m.stop()
		if ready {
			if err := m.start(next); err != nil {
				m.rollback()
				return err
			}
		}
	}
	if err := save(m.path, next); err != nil {
		if restart {
			m.rollback()
		}
		return fmt.Errorf("save panel state: %w", err)
	}
	m.state = next
	m.lastErr = nil
	return nil
}

func (m *Manager) rollback() {
	m.stop()
	if m.state.Configuration.ready() {
		m.lastErr = m.start(m.state)
	}
}

func (m *Manager) command(timeout time.Duration, args ...string) ([]byte, error) {
	return m.commandInput(timeout, nil, args...)
}

func (m *Manager) commandInput(timeout time.Duration, input []byte, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.binary, args...)
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil && len(out) != 0 {
		return nil, errors.New(strings.TrimSpace(string(out)))
	}
	return out, err
}

func (m *Manager) start(data state) error {
	dir, err := os.MkdirTemp("", "ez-x-")
	if err != nil {
		return err
	}
	p := &process{dir: dir, done: make(chan struct{}), output: &processLog{}}
	started := false
	defer func() {
		if !started {
			p.stop()
		}
	}()
	listen := filepath.Join(dir, "stats.sock")
	p.server = "unix:" + listen
	if runtime.GOOS == "windows" {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return err
		}
		listen = l.Addr().String()
		l.Close()
		p.server = listen
	}
	now := time.Now()
	p.config, err = runtimeConfig(data, "127.0.0.1:0", now)
	if err != nil {
		return err
	}
	cfg, err := runtimeConfig(data, listen, now)
	if err != nil {
		return err
	}
	cmd := exec.Command(m.binary, "run", "-format", "json", "-config", "stdin:")
	cmd.Stdin = bytes.NewReader(cfg)
	cmd.Stdout, cmd.Stderr = p.output, p.output
	if err := cmd.Start(); err != nil {
		return err
	}
	p.cmd = cmd
	go func() {
		_ = cmd.Wait()
		close(p.done)
	}()
	_, err = m.command(3*time.Second, "api", "statssys", "-s", p.server, "-t", "2")
	if err != nil || !p.running() {
		return fmt.Errorf("Xray did not start: %v\n%s", err, p.output.String())
	}
	started = true
	m.core = p
	m.counters = nil
	return nil
}

func (p *process) running() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

func (p *process) stop() {
	if p.cmd != nil && p.running() {
		if p.cmd.Process.Signal(syscall.SIGTERM) != nil {
			_ = p.cmd.Process.Kill()
		}
		select {
		case <-p.done:
		case <-time.After(2 * time.Second):
			_ = p.cmd.Process.Kill()
			<-p.done
		}
	}
	_ = os.Remove(filepath.Join(p.dir, "stats.sock"))
	_ = os.Remove(filepath.Join(p.dir, "stats.sock.lock"))
	_ = os.Remove(p.dir)
}

func (m *Manager) stop() {
	if m.core != nil {
		m.core.stop()
		m.core = nil
		m.counters = nil
	}
}

func (m *Manager) refresh(checkIPs bool) error {
	now := time.Now().UTC()
	next := cloneState(m.state)
	traffic := make(map[string]int64)
	counters := m.counters
	ips := make(map[string]map[string]bool)
	if m.core != nil && m.core.running() && len(next.Clients) > 0 {
		raw, err := m.command(3*time.Second, "api", "statsquery", "-s", m.core.server, "-pattern", "user>>>", "-t", "2")
		if err != nil {
			return fmt.Errorf("read Xray traffic: %w", err)
		}
		var response struct {
			Stat []struct {
				Name  string
				Value int64
			}
		}
		if err := json.Unmarshal(raw, &response); err != nil {
			return err
		}
		counters = make(map[string]int64, len(response.Stat))
		for _, reading := range response.Stat {
			parts := strings.Split(reading.Name, ">>>")
			if len(parts) != 4 || parts[0] != "user" || parts[2] != "traffic" || reading.Value < 0 {
				continue
			}
			previous := m.counters[reading.Name]
			if previous > reading.Value {
				previous = 0
			}
			id, _, _ := strings.Cut(parts[1], "/")
			traffic[id] += reading.Value - previous
			counters[reading.Name] = reading.Value
		}
		if checkIPs {
			for _, client := range next.Clients {
				if client.IPLimit > 0 && client.active(now) {
					ips[client.ID] = make(map[string]bool)
				}
			}
		}
		if len(ips) > 0 {
			raw, err := m.command(3*time.Second, "api", "statsonlineiplist", "-s", m.core.server, "-all", "-t", "2")
			if err != nil {
				return fmt.Errorf("read Xray online IPs: %w", err)
			}
			var response struct {
				Users []struct {
					Email string
					IPs   []struct{ IP string }
				}
			}
			if err := json.Unmarshal(raw, &response); err != nil {
				return err
			}
			for _, user := range response.Users {
				id, _, _ := strings.Cut(user.Email, "/")
				if addresses := ips[id]; addresses != nil {
					for _, entry := range user.IPs {
						if ip := net.ParseIP(strings.Trim(entry.IP, "[]")); ip != nil {
							addresses[ip.String()] = true
						}
					}
				}
			}
		}
	}
	changed := false
	for i := range next.Clients {
		c := &next.Clients[i]
		if delta := traffic[c.ID]; delta > 0 {
			c.Traffic += delta
			changed = true
		}
		if c.ResetDays > 0 && !now.Before(c.ResetAt) {
			c.Traffic = 0
			c.ResetAt = now.AddDate(0, 0, c.ResetDays)
			changed = true
		}
		if c.IPLimit > 0 && len(ips[c.ID]) > c.IPLimit {
			c.BlockedUntil = now.Add(time.Minute)
			changed = true
		}
	}
	if changed {
		if err := save(m.path, next); err != nil {
			return err
		}
		m.state = next
	}
	m.counters = counters
	return nil
}
