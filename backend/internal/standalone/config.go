package standalone

import (
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"vlesspanel/backend/internal/article"
)

type object = map[string]json.RawMessage

type Inbound struct {
	Tag          string `json:"tag"`
	Port         int    `json:"port"`
	Protocol     string `json:"protocol"`
	PanelManaged bool   `json:"panelManaged,omitempty"`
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

const hysteriaTemplate = `{
  "panelManaged": true, "tag": "LV_Hysteria2", "port": 4443, "listen": "0.0.0.0",
  "protocol": "hysteria", "settings": {"version": 2, "clients": []},
  "sniffing": {"enabled": true, "destOverride": ["http", "tls", "quic"]},
  "streamSettings": {
    "network": "hysteria", "security": "tls", "tlsSettings": {"alpn": ["h3"]},
    "hysteriaSettings": {"version": 2, "udpIdleTimeout": 60,
      "masquerade": {"url": "https://www.microsoft.com", "type": "proxy", "insecure": false, "rewriteHost": true}}
  }
}`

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
    },
    ` + hysteriaTemplate + `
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

// Explicit opt-in preserves manually authored Xray Hysteria inbounds on upgrade.
func managedHysteria(in object) bool {
	return stringValue(in["protocol"]) == "hysteria" && string(in["panelManaged"]) == "true"
}

func (data state) ready() bool {
	if data.Domain == "" {
		return false
	}
	_, list, err := parseConfig(data.Config)
	if err != nil {
		return false
	}
	for _, in := range list {
		tag := stringValue(in["tag"])
		if profile, ok := data.Profiles[tag]; ok && profile.SNI == "" {
			continue
		}
		if managedHysteria(in) {
			if data.CertificatePath == "" || data.PrivateKeyPath == "" || (data.replica && !time.Now().Before(data.leaseUntil)) {
				continue
			}
			now := time.Now()
			if !slices.ContainsFunc(data.Clients, func(c Client) bool {
				return c.active(now) && (c.HWIDLimit == 0 || len(c.Devices) > 0) && slices.Contains(c.Inbounds, tag)
			}) {
				continue
			}
		}
		return true
	}
	return false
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
		if in.Protocol != "vless" && !managedHysteria(item) {
			continue
		}
		settings := readObject(item["settings"])
		if in.Protocol == "vless" && stringValue(settings["decryption"]) == "" {
			return nil, fmt.Errorf("%s: specify VLESS decryption", in.Tag)
		}
		for _, field := range []string{"clients", "users"} {
			var staticClients []json.RawMessage
			if raw, ok := settings[field]; ok && (json.Unmarshal(raw, &staticClients) != nil || len(staticClients) > 0) {
				return nil, fmt.Errorf("%s: manage clients in the Clients page", in.Tag)
			}
		}
		stream := readObject(item["streamSettings"])
		if in.Protocol == "hysteria" {
			tls := readObject(stream["tlsSettings"])
			if string(settings["version"]) != "2" || stringValue(stream["network"]) != "hysteria" || stringValue(stream["security"]) != "tls" {
				return nil, fmt.Errorf("%s: Hysteria2 requires version 2, hysteria transport and TLS", in.Tag)
			}
			if name := stringValue(tls["serverName"]); name != "" && !validHost(strings.ToLower(name)) {
				return nil, fmt.Errorf("%s: invalid TLS serverName", in.Tag)
			}
			continue
		}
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

// credential keeps accounting IDs stable while changing wire credentials at midnight UTC.
func (data state) credential(id string, now time.Time) string {
	if !data.RotateUID {
		return id
	}
	mac := hmac.New(sha256.New, []byte(data.RotationKey))
	fmt.Fprintf(mac, "%s/%d", id, now.Unix()/86400)
	b := mac.Sum(nil)
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:16])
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
	bind := func(tag, id, email string) {
		add := func(key, suffix string) {
			bindings[tag] = append(bindings[tag], entry{key, email + suffix})
		}
		add(data.credential(id, now), "")
		transition := !data.RotationChangedAt.IsZero() && now.Before(data.RotationChangedAt.Add(24*time.Hour))
		if data.RotateUID {
			add(data.credential(id, now.Add(-24*time.Hour)), "/previous")
			if transition {
				add(id, "/static")
			}
		} else if transition {
			old := data
			old.RotateUID = true
			add(old.credential(id, data.RotationChangedAt), "/rotated")
			add(old.credential(id, data.RotationChangedAt.Add(-24*time.Hour)), "/previous")
		}
	}
	for _, client := range data.Clients {
		if !client.active(now) || (data.replica && !now.Before(data.leaseUntil)) {
			continue
		}
		for _, tag := range client.Inbounds {
			if client.HWIDLimit == 0 {
				bind(tag, client.ID, client.ID)
				continue
			}
			for _, device := range client.Devices {
				bind(tag, device.ID, client.ID + "/" + device.ID)
			}
		}
	}
	active := make([]object, 0, len(list))
	var managedTags []string
	for _, item := range list {
		tag := stringValue(item["tag"])
		if profile, ok := data.Profiles[tag]; ok && profile.SNI == "" {
			continue
		}
		if managedHysteria(item) {
			delete(item, "panelManaged")
			entries := bindings[tag]
			if data.CertificatePath == "" || data.PrivateKeyPath == "" || len(entries) == 0 {
				continue
			}
			managedTags = append(managedTags, tag)
			users := make([]map[string]string, 0, len(entries))
			for _, e := range entries {
				users = append(users, map[string]string{"auth": e.ID, "email": e.Email})
			}
			settings := readObject(item["settings"])
			put(settings, "clients", users)
			put(item, "settings", settings)
			stream := readObject(item["streamSettings"])
			tls := readObject(stream["tlsSettings"])
			put(tls, "serverName", hysteriaSNI(tls, data.Domain))
			if len(tls["alpn"]) == 0 {
				put(tls, "alpn", []string{"h3"})
			}
			put(tls, "certificates", []map[string]string{{"certificateFile": data.CertificatePath, "keyFile": data.PrivateKeyPath}})
			put(stream, "tlsSettings", tls)
			hy := readObject(stream["hysteriaSettings"])
			if len(hy["version"]) == 0 {
				put(hy, "version", 2)
			}
			if _, ok := hy["masquerade"]; !ok {
				put(hy, "masquerade", map[string]any{"type": "string", "content": article.HTML, "headers": map[string]string{"Content-Type": "text/html; charset=utf-8"}, "statusCode": 200})
			}
			put(stream, "hysteriaSettings", hy)
			put(item, "streamSettings", stream)
		}
		active = append(active, item)
		if stringValue(item["protocol"]) != "vless" {
			continue
		}
		managedTags = append(managedTags, tag)
		settings := readObject(item["settings"])
		entries := bindings[stringValue(item["tag"])]
		if entries == nil {
			entries = []entry{}
		}
		put(settings, "clients", entries)
		put(item, "settings", settings)
	}
	put(root, "inbounds", active)
	sources := slices.Clone(data.BlockedIPs)
	for _, code := range data.BlockedCountries {
		sources = append(sources, "ext:ez-x-countries.dat:"+strings.ToLower(code))
	}
	if len(sources) > 0 && len(managedTags) > 0 {
		if err := applyIPBlock(root, managedTags, sources); err != nil {
			return nil, err
		}
	}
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

func applyIPBlock(root object, inboundTags, addresses []string) error {
	routing := readObject(root["routing"])
	if stringValue(routing["script"]) != "" {
		return errors.New("IP blocking requires Xray routing rules instead of a routing script")
	}
	var outbounds []object
	if raw := root["outbounds"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &outbounds); err != nil {
			return err
		}
	}
	if len(outbounds) == 0 {
		outbounds = append(outbounds, object{"protocol": json.RawMessage(`"freedom"`)})
	}
	tag := "ez-x-ip-block"
	for slices.ContainsFunc(outbounds, func(out object) bool { return stringValue(out["tag"]) == tag }) {
		tag += "-"
	}
	block := object{}
	put(block, "tag", tag)
	put(block, "protocol", "blackhole")
	put(root, "outbounds", append(outbounds, block))
	var rules []json.RawMessage
	if raw := routing["rules"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &rules); err != nil {
			return err
		}
	}
	rule, err := json.Marshal(map[string]any{
		"type": "field", "sourceIP": addresses, "inboundTag": inboundTags, "outboundTag": tag,
	})
	if err != nil {
		return err
	}
	put(routing, "rules", append([]json.RawMessage{rule}, rules...))
	put(root, "routing", routing)
	return nil
}

func hysteriaSNI(tls object, domain string) string {
	if name := stringValue(tls["serverName"]); name != "" {
		return name
	}
	return domain
}

func proxyLinksAt(cfg state, client Client, id string, now time.Time) ([]string, error) {
	id = cfg.credential(id, now)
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
		if managedHysteria(inbound) {
			if cfg.CertificatePath != "" && cfg.PrivateKeyPath != "" {
				var port int
				_ = json.Unmarshal(inbound["port"], &port)
				sni := hysteriaSNI(readObject(stream["tlsSettings"]), cfg.Domain)
				link := url.URL{Scheme: "hysteria2", User: url.User(id), Host: net.JoinHostPort(cfg.Domain, strconv.Itoa(port)), RawQuery: url.Values{"sni": {sni}}.Encode(), Fragment: client.Name + " · " + tag}
				links = append(links, link.String())
			}
			continue
		}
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
