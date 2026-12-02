package telegrambot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var tokenPattern = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)

type Bot struct {
	baseURL string
	client  *http.Client
	config  Config
}

func New(token string, config Config) (*Bot, error) {
	if !tokenPattern.MatchString(token) {
		return nil, errors.New("invalid Telegram bot token")
	}
	return &Bot{
		baseURL: "https://api.telegram.org/bot" + token + "/",
		client: &http.Client{
			Timeout: 45 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		config: config,
	}, nil
}

type apiError int

func (e apiError) Error() string { return fmt.Sprintf("Telegram API returned status %d", e) }

func (b *Bot) call(ctx context.Context, method string, params, result any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.baseURL+method, bytes.NewReader(body))
	if err != nil {
		return errors.New("could not create Telegram API request")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := b.client.Do(req)
	if err != nil {
		// The HTTP client's error can include the token as part of the URL.
		return errors.New("could not connect to Telegram API")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return apiError(res.StatusCode)
	}
	var response struct {
		OK        bool            `json:"ok"`
		ErrorCode int             `json:"error_code"`
		Result    json.RawMessage `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&response); err != nil {
		return errors.New("invalid Telegram API response")
	}
	if !response.OK {
		return apiError(response.ErrorCode)
	}
	if result != nil && json.Unmarshal(response.Result, result) != nil {
		return errors.New("invalid Telegram API result")
	}
	return nil
}

type menuCommand struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

type update struct {
	ID      int64 `json:"update_id"`
	Message *struct {
		Text string `json:"text"`
		Chat struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		} `json:"chat"`
	} `json:"message"`
}

func (b *Bot) Run(ctx context.Context) error {
	var bot struct {
		Username string `json:"username"`
	}
	if err := b.call(ctx, "getMe", struct{}{}, &bot); err != nil {
		return err
	}
	var webhook struct {
		URL string `json:"url"`
	}
	if err := b.call(ctx, "getWebhookInfo", struct{}{}, &webhook); err != nil {
		return err
	}
	if webhook.URL != "" {
		return errors.New("this Telegram bot already has an active webhook")
	}
	menu := []menuCommand{{"start", "Start"}, {"help", "Available commands"}}
	for _, command := range b.config.Commands {
		menu = append(menu, menuCommand{command.Name, command.Description})
	}
	if err := b.call(ctx, "setMyCommands", map[string]any{"commands": menu}, nil); err != nil {
		return err
	}
	log.Printf("Telegram bot @%s started", bot.Username)

	var offset int64
	for ctx.Err() == nil {
		var updates []update
		err := b.call(ctx, "getUpdates", map[string]any{
			"offset": offset, "timeout": 30, "limit": 20, "allowed_updates": []string{"message"},
		}, &updates)
		if ctx.Err() != nil {
			break
		}
		switch err {
		case apiError(401), apiError(404):
			return err
		case apiError(409):
			return errors.New("another process or webhook is receiving updates for this Telegram bot")
		case nil:
			for _, event := range updates {
				if ctx.Err() != nil {
					return nil
				}
				if event.ID < offset {
					continue
				}
				if err := b.reply(ctx, event, bot.Username); err != nil {
					log.Printf("Telegram message could not be sent: %v", err)
				}
				offset = event.ID + 1
			}
		default:
			log.Printf("Telegram polling failed: %v", err)
			timer := time.NewTimer(10 * time.Second)
			select {
			case <-ctx.Done():
			case <-timer.C:
			}
			timer.Stop()
		}
	}
	return nil
}

func (b *Bot) reply(ctx context.Context, event update, username string) error {
	message := event.Message
	if message == nil || message.Chat.Type != "private" {
		return nil
	}
	text := b.config.Reply(message.Text, username)
	if strings.TrimSpace(text) == "" {
		return nil
	}
	return b.call(ctx, "sendMessage", map[string]any{"chat_id": message.Chat.ID, "text": text}, nil)
}
