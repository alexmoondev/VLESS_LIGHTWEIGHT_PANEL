package telegrambot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	errTrialUsed      = errors.New("trial already used")
	errPaymentPending = errors.New("payment recorded, subscription pending")
)

type panelStatus int

func (e panelStatus) Error() string { return fmt.Sprintf("panel API returned HTTP %d", e) }

type PanelClient struct {
	origin string
	host   string
	key    string
	client *http.Client
}

func NewPanelClient(origin, key string) (*PanelClient, error) {
	u, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("invalid panel API origin")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback()) {
		return nil, errors.New("panel API requires HTTPS or an HTTP loopback address")
	}
	if key = strings.TrimSpace(key); key == "" {
		return nil, errors.New("panel API key is required")
	}
	return &PanelClient{
		origin: u.Scheme + "://" + u.Host,
		key:    key,
		client: &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}, nil
}

type subscriptionResult struct {
	Subscription string    `json:"subscription"`
	ExpiresAt    time.Time `json:"expires_at"`
}

func (p *PanelClient) grantTrial(ctx context.Context, userID int64) (subscriptionResult, error) {
	var trial subscriptionResult
	err := p.post(ctx, "trial", map[string]int64{"telegram_user_id": userID}, &trial)
	if err != nil {
		return subscriptionResult{}, err
	}
	if _, err := parseHTTPS(trial.Subscription); err != nil || trial.ExpiresAt.IsZero() {
		return subscriptionResult{}, errors.New("invalid trial API response")
	}
	return trial, nil
}

func (p *PanelClient) SetLoopbackHost(host string) {
	if strings.HasPrefix(p.origin, "http://") {
		p.host = host
	}
}

func (p *PanelClient) post(ctx context.Context, action string, params, result any) error {
	path := "/api/addons/telegram-bot/stars/" + action
	if strings.HasPrefix(action, "gateways/") || action == "ready" {
		path = "/api/addons/telegram-bot/" + action
	}
	if action == "trial" {
		path = "/api/addons/telegram-bot/trial"
	}
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.origin+path, bytes.NewReader(body))
	if err != nil {
		return errors.New("could not create panel request")
	}
	req.Host = p.host
	req.Header.Set("Authorization", "Bearer "+p.key)
	req.Header.Set("Content-Type", "application/json")
	res, err := p.client.Do(req)
	if err != nil {
		return errors.New("could not connect to panel API")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusGone:
		return errTrialUsed
	case http.StatusAccepted:
		return errPaymentPending
	case http.StatusNoContent:
		return nil
	case http.StatusOK:
		if result == nil {
			return nil
		}
		return json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(result)
	default:
		return panelStatus(res.StatusCode)
	}
}
