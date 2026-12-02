package telegrambot

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPollingSendsConfiguredPrivateReply(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	type reply struct {
		ChatID int64  `json:"chat_id"`
		Text   string `json:"text"`
	}
	var sent []reply
	menuSaved := false
	pollFinished := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/getMe":
			fmt.Fprintln(w, `{"ok":true,"result":{"username":"TestBuilderBot"}}`)
		case "/getWebhookInfo":
			fmt.Fprintln(w, `{"ok":true,"result":{"url":""}}`)
		case "/setMyCommands":
			var body struct{ Commands []menuCommand }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Commands) != 3 || body.Commands[2].Command != "support" {
				t.Errorf("unexpected Telegram menu: %+v, %v", body, err)
			}
			menuSaved = true
			fmt.Fprintln(w, `{"ok":true,"result":true}`)
		case "/sendMessage":
			var body reply
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			sent = append(sent, body)
			fmt.Fprintln(w, `{"ok":true,"result":{}}`)
		case "/getUpdates":
			var body struct{ Offset int64 }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body.Offset == 0 {
				fmt.Fprintln(w, `{"ok":true,"result":[
					{"update_id":4,"message":{"text":"/support@TestBuilderBot","chat":{"id":21,"type":"private"}}},
					{"update_id":5,"message":{"text":"/support","chat":{"id":22,"type":"group"}}},
					{"update_id":6,"message":{"text":"/support@OtherBot","chat":{"id":23,"type":"private"}}}
				]}`)
				return
			}
			if body.Offset != 7 {
				t.Errorf("poll offset = %d, want 7", body.Offset)
			}
			pollFinished = true
			cancel()
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	config := Config{Welcome: "Welcome", Commands: []Command{{"support", "Support", "Contact support"}}}
	if err := config.Normalize(); err != nil {
		t.Fatal(err)
	}
	bot := Bot{baseURL: server.URL + "/", client: server.Client(), config: config}
	if err := bot.Run(ctx); err != nil {
		t.Fatal(err)
	}
	server.Close()
	if !menuSaved || !pollFinished || len(sent) != 1 || sent[0] != (reply{21, "Contact support"}) {
		t.Fatalf("unexpected run results: menu=%t offset=%t sent=%+v", menuSaved, pollFinished, sent)
	}
	if got := config.Reply("/help", "TestBuilderBot"); !strings.Contains(got, "/support — Support") {
		t.Fatalf("help omitted custom command: %s", got)
	}
}
