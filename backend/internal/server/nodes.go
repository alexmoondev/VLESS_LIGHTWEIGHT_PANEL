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
	"strconv"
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

func (s *Server) handleNodePort(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Port int `json:"port"`
	}
	if err := readJSON(w, r, &input, 256); err != nil || input.Port < 1 || input.Port > 65535 {
		httpError(w, http.StatusBadRequest, "invalid TCP port")
		return
	}
	id := r.PathValue("id")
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
	origin, err := url.Parse(node.Origin)
	if err != nil {
		nodeError(w, err)
		return
	}
	origin.Host = net.JoinHostPort(origin.Hostname(), strconv.Itoa(input.Port))
	if input.Port == 443 {
		origin.Host = strings.TrimSuffix(origin.Host, ":443")
	}
	next := node
	next.Origin = origin.String()
	if next.Origin == node.Origin {
		s.handleNodes(w, r)
		return
	}
	var response struct{ Port int }
	if err := s.remotes.request(r.Context(), node, http.MethodPut, nodeapi.PortPath, input, &response); err != nil {
		httpError(w, http.StatusBadGateway, err.Error())
		return
	}
	var inventory nodeapi.Inventory
	if err := s.remotes.request(r.Context(), next, http.MethodGet, nodeapi.ConfigPath, nil, &inventory); err != nil || inventory.Domain == "" {
		httpError(w, http.StatusBadGateway, "new node port is unreachable; the old port remains active")
		return
	}
	if err := s.xray.SetNodeOrigin(id, next.Origin); err != nil {
		nodeError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 12*time.Second)
	defer cancel()
	if err := s.remotes.request(ctx, next, http.MethodPost, nodeapi.PortPath, input, &response); err != nil {
		retry, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if err = s.remotes.request(retry, next, http.MethodPost, nodeapi.PortPath, input, &response); err != nil {
			if err := s.xray.SetNodeOrigin(id, node.Origin); err != nil {
				httpError(w, http.StatusInternalServerError, "could not restore the previous node address")
				return
			}
			httpError(w, http.StatusBadGateway, "could not confirm the new node port")
			return
		}
	}
	s.remotes.notify()
	s.handleNodes(w, r)
}

func (s *Server) handleNodeXHTTPPort(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Tag  string `json:"tag"`
		Port int    `json:"port"`
	}
	if err := readJSON(w, r, &input, 4096); err != nil || input.Tag == "" || input.Port < 1 || input.Port > 65535 {
		httpError(w, http.StatusBadRequest, "invalid XHTTP inbound or port")
		return
	}
	id := r.PathValue("id")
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
	if err := s.remotes.request(r.Context(), node, http.MethodGet, nodeapi.ConfigPath, nil, &inventory); err != nil {
		httpError(w, http.StatusBadGateway, err.Error())
		return
	}
	config := inventory.Configuration
	if config.Config, err = withXHTTPPort(config.Config, input.Tag, input.Port); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.remotes.request(r.Context(), node, http.MethodPut, nodeapi.ConfigPath, config, &inventory); err != nil {
		httpError(w, http.StatusBadGateway, err.Error())
		return
	}
	if err := s.xray.UpdateNodeCatalog(id, inventory.Catalog); err != nil {
		nodeError(w, err)
		return
	}
	s.remotes.notify()
	s.handleNodes(w, r)
}

func withXHTTPPort(raw json.RawMessage, tag string, port int) (json.RawMessage, error) {
	var config map[string]json.RawMessage
	if err := json.Unmarshal(raw, &config); err != nil {
		return nil, err
	}
	var inbounds []map[string]json.RawMessage
	if err := json.Unmarshal(config["inbounds"], &inbounds); err != nil {
		return nil, err
	}
	for _, inbound := range inbounds {
		var current struct {
			Tag            string
			Protocol       string
			StreamSettings struct{ Network string }
		}
		entry, _ := json.Marshal(inbound)
		if err := json.Unmarshal(entry, &current); err != nil {
			return nil, err
		}
		if current.Tag == tag && current.Protocol == "vless" && current.StreamSettings.Network == "xhttp" {
			inbound["port"] = json.RawMessage(strconv.Itoa(port))
			config["inbounds"], _ = json.Marshal(inbounds)
			return json.Marshal(config)
		}
	}
	return nil, errors.New("XHTTP inbound not found")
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
