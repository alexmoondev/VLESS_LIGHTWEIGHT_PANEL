package server

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"vlesspanel/backend/internal/nodeapi"
	"vlesspanel/backend/internal/standalone"
)

type remoteNodes struct {
	client *http.Client
	locks  sync.Map
	health sync.Map
	wake   chan struct{}
}

func newRemoteNodes() *remoteNodes {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &remoteNodes{
		client: &http.Client{
			Transport: transport,
			Timeout:   20 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		wake: make(chan struct{}, 1),
	}
}

func (n *remoteNodes) lock(ctx context.Context, id string) (func(), error) {
	value, _ := n.locks.LoadOrStore(id, make(chan struct{}, 1))
	gate := value.(chan struct{})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case gate <- struct{}{}:
		return func() { <-gate }, nil
	}
}

func (n *remoteNodes) notify() {
	select {
	case n.wake <- struct{}{}:
	default:
	}
}

func (n *remoteNodes) request(ctx context.Context, node standalone.Node, method, path string, input, output any) error {
	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}
	if len(raw) > nodeapi.MaxSync {
		return errors.New("node request is too large")
	}
	req, err := http.NewRequestWithContext(ctx, method, node.Origin+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+node.Token)
	req.Header.Set("Content-Type", "application/json")
	response, err := n.client.Do(req)
	if err != nil {
		return fmt.Errorf("node connection failed: %w", err)
	}
	defer response.Body.Close()
	body := io.LimitReader(response.Body, 2*nodeapi.MaxConfig)
	if response.StatusCode != http.StatusOK {
		var problem struct{ Error string }
		if json.NewDecoder(body).Decode(&problem) == nil && problem.Error != "" {
			return fmt.Errorf("node HTTP %d: %s", response.StatusCode, problem.Error)
		}
		return fmt.Errorf("node HTTP %d", response.StatusCode)
	}
	if err := json.NewDecoder(body).Decode(output); err != nil {
		return fmt.Errorf("invalid node response: %w", err)
	}
	return nil
}

func (s *Server) handleAddNode(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name   string `json:"name"`
		Origin string `json:"origin"`
		Token  string `json:"token"`
	}
	if err := readJSON(w, r, &input, 4096); err != nil {
		httpError(w, http.StatusBadRequest, "invalid node JSON")
		return
	}
	name := strings.TrimSpace(input.Name)
	origin, err := url.Parse(strings.TrimSpace(input.Origin))
	if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil ||
		origin.RawQuery != "" || origin.ForceQuery || origin.Fragment != "" || (origin.Path != "" && origin.Path != "/") {
		httpError(w, http.StatusBadRequest, "enter an HTTPS origin without a path")
		return
	}
	host := strings.ToLower(origin.Hostname())
	if port := origin.Port(); port != "" && port != "443" {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	token := strings.TrimSpace(input.Token)
	if decoded, err := hex.DecodeString(token); err != nil || len(decoded) != 32 || name == "" || len(name) > 128 {
		httpError(w, http.StatusBadRequest, "a name and a 64-character hexadecimal token are required")
		return
	}
	node := standalone.Node{Name: name, Origin: "https://" + host, Token: token}
	var inventory nodeapi.Inventory
	if err := s.remotes.request(r.Context(), node, http.MethodGet, nodeapi.ConfigPath, nil, &inventory); err != nil {
		httpError(w, http.StatusBadGateway, err.Error())
		return
	}
	if inventory.Domain == "" || len(inventory.Config) == 0 || inventory.Catalog == nil {
		httpError(w, http.StatusBadGateway, "the server did not return a node inventory")
		return
	}
	node.Catalog = inventory.Catalog
	if err := s.xray.AddNode(node); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.remotes.notify()
	s.handleNodes(w, r)
}

func (s *Server) handleRemoveNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	unlock, err := s.remotes.lock(r.Context(), id)
	if err != nil {
		return
	}
	defer unlock()
	if err := s.xray.RemoveNode(id); err != nil {
		nodeError(w, err)
		return
	}
	s.remotes.health.Delete(id)
	s.handleNodes(w, r)
}

func nodeError(w http.ResponseWriter, err error) {
	if errors.Is(err, standalone.ErrNotFound) {
		httpError(w, http.StatusNotFound, "node not found")
	} else {
		httpError(w, http.StatusBadRequest, err.Error())
	}
}

func (s *Server) handleNodeConfiguration(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var input *standalone.Configuration
	if r.Method == http.MethodPut {
		input = new(standalone.Configuration)
		if err := readJSON(w, r, input, nodeapi.MaxConfig); err != nil {
			httpError(w, http.StatusBadRequest, "invalid configuration JSON")
			return
		}
	}
	unlock, err := s.remotes.lock(r.Context(), id)
	if err != nil {
		return
	}
	defer unlock()
	node, _, err := s.xray.NodeSnapshot(id, "", "")
	if err != nil {
		nodeError(w, err)
		return
	}
	var inventory nodeapi.Inventory
	if err := s.remotes.request(r.Context(), node, r.Method, nodeapi.ConfigPath, input, &inventory); err != nil {
		httpError(w, http.StatusBadGateway, err.Error())
		return
	}
	if err := s.xray.UpdateNodeCatalog(id, inventory.Catalog); err != nil {
		nodeError(w, err)
		return
	}
	s.remotes.health.Store(id, inventory.Core)
	writeJSON(w, http.StatusOK, inventory)
}

func (s *Server) syncNode(ctx context.Context, id, clientID, deviceID string) ([]string, error) {
	unlock, err := s.remotes.lock(ctx, id)
	if err != nil {
		return nil, err
	}
	defer unlock()
	node, snapshot, err := s.xray.NodeSnapshot(id, clientID, deviceID)
	if err != nil {
		return nil, err
	}
	var result nodeapi.SyncResult
	if err := s.remotes.request(ctx, node, http.MethodPut, nodeapi.SyncPath, snapshot, &result); err != nil {
		if ctx.Err() == nil {
			s.remotes.health.Store(id, standalone.Status{State: "offline", Error: err.Error()})
		}
		return nil, err
	}
	s.remotes.health.Store(id, result.Core)
	if err := s.xray.UpdateNodeCatalog(id, result.Catalog); err != nil {
		return nil, err
	}
	var links []string
	for _, raw := range result.Links {
		link, err := url.Parse(raw)
		if err == nil && (link.Scheme == "vless" || link.Scheme == "hysteria2") && link.Host != "" && link.User != nil {
			link.Fragment += " · " + node.Name
			link.RawFragment = ""
			links = append(links, link.String())
		}
	}
	return links, nil
}

func (s *Server) syncNodes(ctx context.Context, nodes []standalone.Node, clientID, deviceID string) (links []string, failed bool) {
	type result struct {
		links []string
		err   error
	}
	results := make([]result, len(nodes))
	var wait sync.WaitGroup
	for i, node := range nodes {
		wait.Go(func() {
			results[i].links, results[i].err = s.syncNode(ctx, node.ID, clientID, deviceID)
		})
	}
	wait.Wait()
	for _, result := range results {
		links = append(links, result.links...)
		failed = failed || result.err != nil
	}
	return links, failed
}

func (s *Server) runRemoteNodes(ctx context.Context) {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		s.syncNodes(ctx, s.xray.Nodes(), "", "")
		select {
		case <-ctx.Done():
			return
		case <-s.remotes.wake:
		case <-ticker.C:
		}
	}
}
