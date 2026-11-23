package standalone

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type object = map[string]json.RawMessage

type Inbound struct {
	Tag      string `json:"tag"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
}

type Profile struct {
	SNI         string `json:"sni"`
	Fingerprint string `json:"fingerprint"`
}

type Configuration struct {
	Domain   string             `json:"domain"`
	Config   json.RawMessage    `json:"config"`
	Profiles map[string]Profile `json:"profiles"`
}

const defaultConfig = `{
  "log": { "loglevel": "warning" },
  "inbounds": [
    {
      "tag": "VLESS_XHTTP_REALITY",
      "port": 443,
      "protocol": "vless",
      "settings": { "clients": [], "decryption": "none" },
      "sniffing": { "enabled": true, "destOverride": ["http", "tls", "quic"] },
      "streamSettings": {
        "network": "xhttp",
        "security": "reality",
        "xhttpSettings": { "path": "/xh-7f3a9c", "mode": "auto" },
        "realitySettings": {
          "show": false,
          "xver": 0,
          "target": "127.0.0.1:9443",
          "serverNames": [],
          "privateKey": "",
          "shortIds": []
        }
      }
    }
  ],
  "outbounds": [
    { "tag": "DIRECT", "protocol": "freedom" },
    { "tag": "BLOCK", "protocol": "blackhole" }
  ],
  "routing": {
    "rules": [
      { "type": "field", "protocol": ["bittorrent"], "outboundTag": "BLOCK" }
    ]
  }
}`

func put(dst object, key string, value any) {
	dst[key], _ = json.Marshal(value)
}

func readObject(raw json.RawMessage) object {
	var value object
	if json.Unmarshal(raw, &value) != nil || value == nil {
		return make(object)
	}
	return value
}

func stringValue(raw json.RawMessage) string {
	var value string
	_ = json.Unmarshal(raw, &value)
	return value
}

func GenerateReality() (privateKey, shortID string, err error) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.RawURLEncoding.EncodeToString(key.Bytes()), randomHex(8), nil
}

func randomHex(size int) string {
	data := make([]byte, size)
	rand.Read(data)
	return hex.EncodeToString(data)
}

func randomUUID() string {
	var data [16]byte
	rand.Read(data[:])
	data[6] = data[6]&0x0f | 0x40
	data[8] = data[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", data[:4], data[4:6], data[6:8], data[8:10], data[10:])
}

func defaultConfiguration(domain string) (Configuration, error) {
	key, sid, err := GenerateReality()
	if err != nil {
		return Configuration{}, err
	}
	cfg := Configuration{Domain: domain, Config: json.RawMessage(defaultConfig)}
	root, list, err := parseConfig(cfg.Config)
	if err != nil {
		return Configuration{}, err
	}
	stream := readObject(list[0]["streamSettings"])
	reality := readObject(stream["realitySettings"])
	put(reality, "privateKey", key)
	put(reality, "shortIds", []string{sid})
	put(stream, "realitySettings", reality)
	put(list[0], "streamSettings", stream)
	put(root, "inbounds", list)
	cfg.Config, err = json.Marshal(root)
	return cfg, err
}

func parseConfig(raw json.RawMessage) (object, []object, error) {
	var root object
	if err := json.Unmarshal(raw, &root); err != nil || root == nil {
		return nil, nil, errors.New("Xray configuration must be a JSON object")
	}
	var list []object
	if raw, ok := root["inbounds"]; !ok || json.Unmarshal(raw, &list) != nil || list == nil {
		return nil, nil, errors.New("inbounds must be an array")
	}
	return root, list, nil
}

func normalizeDomain(domain string) (string, error) {
	domain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
	if domain != "" && !validHost(domain) {
		return "", errors.New("panel domain must be a DNS name without a scheme or port")
	}
	return domain, nil
}

func (cfg Configuration) ready() bool {
	if cfg.Domain == "" {
		return false
	}
	for _, profile := range cfg.Profiles {
		if profile.SNI == "" {
			return false
		}
	}
	return true
}

func validateConfiguration(cfg *Configuration) ([]Inbound, error) {
	root, list, err := parseConfig(cfg.Config)
	if err != nil {
		return nil, err
	}
	for _, field := range []string{"api", "metrics", "stats"} {
		if _, ok := root[field]; ok {
			return nil, fmt.Errorf("%s is managed by the panel", field)
		}
	}
	inbounds := make([]Inbound, 0, len(list))
	tags := make(map[string]bool, len(list))
	profiles := make(map[string]Profile, len(list))
	for _, item := range list {
		var in Inbound
		putCopy, _ := json.Marshal(item)
		if err := json.Unmarshal(putCopy, &in); err != nil || in.Tag == "" || tags[in.Tag] || in.Tag == "ez-x-stats" || in.Port < 1 || in.Port > 65535 {
			return nil, errors.New("each inbound needs a unique tag and a port from 1 to 65535")
		}
		tags[in.Tag] = true
		inbounds = append(inbounds, in)
		if in.Protocol != "vless" {
			continue
		}
		settings := readObject(item["settings"])
		if stringValue(settings["decryption"]) == "" {
			return nil, fmt.Errorf("%s: specify VLESS decryption", in.Tag)
		}
		for _, field := range []string{"clients", "users"} {
			var staticClients []json.RawMessage
			if raw, ok := settings[field]; ok && (json.Unmarshal(raw, &staticClients) != nil || len(staticClients) > 0) {
				return nil, fmt.Errorf("%s: manage VLESS clients in the Clients page", in.Tag)
			}
		}
		stream := readObject(item["streamSettings"])
		if stringValue(stream["security"]) != "reality" {
			continue
		}
		reality := readObject(stream["realitySettings"])
		var names []string
		if raw, ok := reality["serverNames"]; ok && json.Unmarshal(raw, &names) != nil {
			return nil, fmt.Errorf("%s: serverNames must be an array", in.Tag)
		}
		profile := cfg.Profiles[in.Tag]
		profile.SNI = strings.TrimSpace(profile.SNI)
		if len(names) == 0 && profile.SNI != "" {
			names = []string{profile.SNI}
		}
		if profile.SNI == "" && len(names) > 0 {
			profile.SNI = names[0]
		}
		if profile.SNI != "" && !validHost(strings.ToLower(profile.SNI)) {
			return nil, fmt.Errorf("%s: SNI must be a DNS name without a scheme or port", in.Tag)
		}
		if profile.SNI != "" {
			allowed := false
			for _, name := range names {
				allowed = allowed || name == profile.SNI
			}
			if !allowed {
				return nil, fmt.Errorf("%s: SNI must match one of the REALITY serverNames", in.Tag)
			}
		}
		if profile.Fingerprint == "" {
			profile.Fingerprint = "chrome"
		}
		switch profile.Fingerprint {
		case "chrome", "firefox", "safari", "ios", "android", "edge", "360", "qq", "random", "randomized":
		default:
			return nil, fmt.Errorf("%s: unknown fingerprint %q", in.Tag, profile.Fingerprint)
		}
		profiles[in.Tag] = profile
		if _, err := publicKey(stringValue(reality["privateKey"])); err != nil {
			return nil, fmt.Errorf("%s: invalid REALITY private key", in.Tag)
		}
		put(reality, "serverNames", names)
		put(stream, "realitySettings", reality)
		put(item, "streamSettings", stream)
	}
	put(root, "inbounds", list)
	cfg.Profiles = profiles
	cfg.Config, err = json.Marshal(root)
	return inbounds, err
}

func validHost(host string) bool {
	if len(host) > 253 || !strings.Contains(host, ".") || net.ParseIP(host) != nil {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, char := range label {
			if !(char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '-') {
				return false
			}
		}
	}
	return true
}

func publicKey(privateKey string) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(privateKey)
	if err != nil {
		return "", err
	}
	key, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()), nil
}

func runtimeConfig(data state, apiAddr string, now time.Time) ([]byte, error) {
	root, list, err := parseConfig(data.Config)
	if err != nil {
		return nil, err
	}
	type entry struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	}
	bindings := make(map[string][]entry)
	for _, client := range data.Clients {
		if !client.active(now) {
			continue
		}
		for _, tag := range client.Inbounds {
			if client.HWIDLimit == 0 {
				bindings[tag] = append(bindings[tag], entry{client.ID, client.ID})
				continue
			}
			for _, device := range client.Devices {
				bindings[tag] = append(bindings[tag], entry{device.ID, client.ID + "/" + device.ID})
			}
		}
	}
	for _, item := range list {
		if stringValue(item["protocol"]) != "vless" {
			continue
		}
		settings := readObject(item["settings"])
		entries := bindings[stringValue(item["tag"])]
		if entries == nil {
			entries = []entry{}
		}
		put(settings, "clients", entries)
		put(item, "settings", settings)
	}
	put(root, "inbounds", list)
	put(root, "api", map[string]any{"tag": "ez-x-stats", "listen": apiAddr, "services": []string{"StatsService"}})
	put(root, "stats", object{})
	policy := readObject(root["policy"])
	levels := readObject(policy["levels"])
	level := readObject(levels["0"])
	for _, name := range []string{"statsUserUplink", "statsUserDownlink", "statsUserOnline"} {
		put(level, name, true)
	}
	put(levels, "0", level)
	put(policy, "levels", levels)
	put(root, "policy", policy)
	return json.Marshal(root)
}

func proxyLinks(cfg Configuration, client Client, id string) ([]string, error) {
	_, list, err := parseConfig(cfg.Config)
	if err != nil {
		return nil, err
	}
	links := []string{}
	for _, inbound := range list {
		tag := stringValue(inbound["tag"])
		bound := false
		for _, assigned := range client.Inbounds {
			bound = bound || assigned == tag
		}
		if !bound {
			continue
		}
		stream := readObject(inbound["streamSettings"])
		if stringValue(stream["security"]) != "reality" || stringValue(stream["network"]) != "xhttp" {
			continue
		}
		reality := readObject(stream["realitySettings"])
		xhttp := readObject(stream["xhttpSettings"])
		key, err := publicKey(stringValue(reality["privateKey"]))
		if err != nil {
			return nil, err
		}
		var sids []string
		_ = json.Unmarshal(reality["shortIds"], &sids)
		profile := cfg.Profiles[tag]
		if profile.SNI == "" || len(sids) == 0 {
			continue
		}
		var port int
		_ = json.Unmarshal(inbound["port"], &port)
		params := url.Values{
			"type": {"xhttp"}, "security": {"reality"}, "encryption": {"none"},
			"path": {stringValue(xhttp["path"])}, "sni": {profile.SNI}, "fp": {profile.Fingerprint},
			"pbk": {key}, "sid": {sids[0]},
		}
		for _, key := range []string{"host", "mode"} {
			if value := stringValue(xhttp[key]); value != "" {
				params.Set(key, value)
			}
		}
		settings := readObject(inbound["settings"])
		if stringValue(settings["decryption"]) != "none" {
			continue
		}
		if flow := stringValue(settings["flow"]); flow != "" {
			params.Set("flow", flow)
		}
		link := url.URL{
			Scheme: "vless", User: url.User(id), Host: net.JoinHostPort(cfg.Domain, strconv.Itoa(port)),
			RawQuery: params.Encode(), Fragment: client.Name + " · " + tag,
		}
		links = append(links, link.String())
	}
	return links, nil
}
