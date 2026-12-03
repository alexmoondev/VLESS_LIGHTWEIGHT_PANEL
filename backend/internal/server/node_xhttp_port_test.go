package server

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestWithXHTTPPortChangesOnlySelectedInbound(t *testing.T) {
	raw := json.RawMessage(`{
		"inbounds": [
			{"tag":"one","protocol":"vless","port":3001,"streamSettings":{"network":"xhttp","xhttpSettings":{"path":"/one"}}},
			{"tag":"two","protocol":"vless","port":3002,"streamSettings":{"network":"xhttp"}},
			{"tag":"hy","protocol":"hysteria","port":3003}
		],
		"routing":{"rules":[]}
	}`)
	got, err := withXHTTPPort(raw, "one", 4001)
	if err != nil {
		t.Fatal(err)
	}
	var before, after map[string]any
	if err := json.Unmarshal(raw, &before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(got, &after); err != nil {
		t.Fatal(err)
	}
	before["inbounds"].([]any)[0].(map[string]any)["port"] = float64(4001)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("unexpected configuration changes: %s", got)
	}
	if _, err := withXHTTPPort(raw, "hy", 4002); err == nil {
		t.Fatal("the XHTTP editor accepted a Hysteria inbound")
	}
}
