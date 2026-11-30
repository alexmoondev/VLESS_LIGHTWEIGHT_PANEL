package server

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"vlesspanel/backend/internal/standalone"
)

func (s *Server) handleBranding(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"name": s.xray.PanelName()})
}

func (s *Server) handleSetBranding(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &input, 4096); err != nil {
		httpError(w, http.StatusBadRequest, "invalid panel name")
		return
	}
	if err := s.xray.SetPanelName(input.Name); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.handleBranding(w, r)
}

func (s *Server) handleSubscriptionSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPut {
		var input standalone.SubscriptionAppearance
		if err := readJSON(w, r, &input, 16<<10); err != nil {
			httpError(w, http.StatusBadRequest, "invalid subscription appearance")
			return
		}
		if err := s.xray.SetSubscriptionAppearance(input); err != nil {
			httpError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, s.xray.SubscriptionAppearance())
}

func (s *Server) handleSelfSNISettings(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPut {
		var input struct {
			HTML string `json:"html"`
		}
		if err := readJSON(w, r, &input, 6*standalone.MaxSelfSNIHTML+1024); err != nil {
			httpError(w, http.StatusBadRequest, "invalid HTML payload")
			return
		}
		if err := s.xray.SetSelfSNIHTML(input.HTML); err != nil {
			httpError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	body, custom := s.xray.SelfSNIHTML()
	writeJSON(w, http.StatusOK, map[string]any{"html": body, "custom": custom})
}

func (s *Server) handleSelfSNI(w http.ResponseWriter, _ *http.Request) {
	body, _ := s.xray.SelfSNIHTML()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src data: https:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	_, _ = io.WriteString(w, body)
}

func (s *Server) handleExternalInbounds(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPut {
		var input struct {
			Entries []standalone.ExternalInbound `json:"entries"`
		}
		if err := readJSON(w, r, &input, 6*standalone.MaxExternalSubscriptionSize+(64<<10)); err != nil || input.Entries == nil {
			httpError(w, http.StatusBadRequest, "invalid external inbound list")
			return
		}
		if err := s.xray.SetExternalInbounds(input.Entries); err != nil {
			httpError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": s.xray.ExternalInbounds()})
}

func (s *Server) handleImportExternal(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Source string `json:"source"`
	}
	if err := readJSON(w, r, &input, 6*standalone.MaxExternalSubscriptionSize+1024); err != nil {
		httpError(w, http.StatusBadRequest, "invalid subscription source")
		return
	}
	source := strings.TrimSpace(input.Source)
	if u, err := url.Parse(source); err == nil && (u.Scheme == "https" || u.Scheme == "http") {
		source, err = fetchExternalSubscription(r.Context(), u)
		if err != nil {
			httpError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	links, err := standalone.ParseExternalSubscription(source)
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"links": links})
}

func externalSubscriptionURL(u *url.URL) bool {
	return u.Scheme == "https" && u.Hostname() != "" && u.User == nil && (u.Port() == "" || u.Port() == "443")
}

func fetchExternalSubscription(ctx context.Context, source *url.URL) (string, error) {
	if !externalSubscriptionURL(source) {
		return "", errors.New("use a public HTTPS subscription URL on port 443")
	}
	transport := &http.Transport{DialContext: dialPublicSubscription, MaxResponseHeaderBytes: 32 << 10}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 4 || !externalSubscriptionURL(req.URL) {
				return http.ErrUseLastResponse
			}
			// Redirects can contain private subscription paths.
			req.Header.Del("Referer")
			return nil
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source.String(), nil)
	if err != nil {
		return "", errors.New("invalid subscription URL")
	}
	req.Header.Set("Accept", "text/plain, application/octet-stream, */*;q=0.1")
	resp, err := client.Do(req)
	if err != nil {
		return "", errors.New("could not download a public HTTPS subscription")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errors.New("subscription provider did not return HTTP 200")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, standalone.MaxExternalSubscriptionSize+1))
	if err != nil || len(body) > standalone.MaxExternalSubscriptionSize {
		return "", errors.New("could not read the subscription within the 1 MiB limit")
	}
	return string(body), nil
}

var publicIPv6 = netip.MustParsePrefix("2000::/3")

var reservedSubscriptionNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("3fff::/20"),
}

func publicSubscriptionIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.Zone() != "" || !ip.IsGlobalUnicast() || ip.IsPrivate() || (ip.Is6() && !publicIPv6.Contains(ip)) {
		return false
	}
	for _, block := range reservedSubscriptionNetworks {
		if block.Contains(ip) {
			return false
		}
	}
	return true
}

func dialPublicSubscription(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	dialer := net.Dialer{Timeout: 3 * time.Second}
	for _, ip := range addresses {
		if publicSubscriptionIP(ip) {
			// Dial the validated IP directly, without a second DNS lookup.
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
			if err == nil {
				return conn, nil
			}
		}
	}
	return nil, errors.New("subscription host has no reachable public address")
}
