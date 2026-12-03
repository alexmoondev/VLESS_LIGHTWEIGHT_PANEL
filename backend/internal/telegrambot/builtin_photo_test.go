package telegrambot

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCustomShopButtonAndPhotoReply(t *testing.T) {
	var imageBytes bytes.Buffer
	if err := png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 10, 10))); err != nil {
		t.Fatal(err)
	}
	sent := false
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sendPhoto" {
			t.Errorf("wrong method %s", r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
			return
		}
		defer r.MultipartForm.RemoveAll()
		photo, _, err := r.FormFile("photo")
		if err != nil {
			t.Error(err)
			return
		}
		defer photo.Close()
		got, err := io.ReadAll(photo)
		if err != nil || !bytes.Equal(got, imageBytes.Bytes()) {
			t.Error("image not delivered")
		}
		if r.FormValue("chat_id") != "42" || !strings.HasPrefix(r.FormValue("caption"), "Открыт каталог\n") || !strings.Contains(r.FormValue("caption"), "Pro VPN") {
			t.Errorf("incorrect caption: %s", r.FormValue("caption"))
		}
		sent = true
		fmt.Fprintln(w, `{"ok":true,"result":true}`)
	}))
	defer api.Close()
	bot := Bot{baseURL: api.URL + "/", client: api.Client(), config: Config{
		Welcome: "Welcome", Shop: &Shop{TrialInbound: "test", TrialHours: 24, Plans: []Plan{{ID: "pro", Name: "Pro VPN", Days: 30, Stars: 100}}},
		Builtins: map[string]BuiltinCommand{"shop": {Label: "Купить VPN", Description: "Открыть каталог", Reply: "Открыт каталог", Photo: imageBytes.Bytes()}},
	}}
	if err := bot.config.Normalize(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(bot.config.Reply("/help", "test_bot"), "/shop — Открыть каталог") {
		t.Fatal("the menu ignored the new description")
	}
	if _, markup := bot.shopReply(t.Context(), 42, "/start", "test_bot"); markup == nil || !strings.Contains(fmt.Sprint(markup), "Купить VPN") {
		t.Fatal("the keyboard ignored the custom label")
	}
	var event update
	if err := json.Unmarshal([]byte(`{"message":{"text":"Купить VPN","from":{"id":42},"chat":{"id":42,"type":"private"}}}`), &event); err != nil {
		t.Fatal(err)
	}
	if err := bot.reply(t.Context(), event, "test_bot"); err != nil {
		t.Fatal(err)
	}
	if !sent {
		t.Fatal("photo was not sent")
	}
}
