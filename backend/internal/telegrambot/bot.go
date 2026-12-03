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
	"unicode/utf8"

	"github.com/google/cel-go/cel"
)

var tokenPattern = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)

type Bot struct {
	baseURL string
	client  *http.Client
	config  Config
	panel   *PanelClient
	scripts map[string]cel.Program
}

func New(token string, config Config, panel *PanelClient) (*Bot, error) {
	if !tokenPattern.MatchString(token) {
		return nil, errors.New("invalid Telegram bot token")
	}
	scripts := make(map[string]cel.Program)
	for _, command := range config.Commands {
		if command.Script == "" {
			continue
		}
		program, err := compileScript(command.Script)
		if err != nil {
			return nil, fmt.Errorf("code for /%s: %w", command.Name, err)
		}
		scripts[command.Name] = program
	}
	return &Bot{
		baseURL: "https://api.telegram.org/bot" + token + "/",
		client: &http.Client{
			Timeout: 45 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		config:  config,
		panel:   panel,
		scripts: scripts,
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
	return b.telegramRequest(req, result)
}

func (b *Bot) telegramRequest(req *http.Request, result any) error {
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
	ID       int64          `json:"update_id"`
	Checkout *checkoutQuery `json:"pre_checkout_query"`
	Callback *callbackQuery `json:"callback_query"`
	Message  *struct {
		Text    string        `json:"text"`
		From    *telegramUser `json:"from"`
		Payment *StarsPayment `json:"successful_payment"`
		Chat    struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		} `json:"chat"`
	} `json:"message"`
}

func CheckToken(ctx context.Context, token string) (string, error) {
	bot, err := New(token, Config{}, nil)
	if err != nil {
		return "", err
	}
	return bot.checkToken(ctx)
}

func (b *Bot) checkToken(ctx context.Context) (string, error) {
	var bot struct {
		Username string `json:"username"`
	}
	if err := b.call(ctx, "getMe", struct{}{}, &bot); err != nil {
		return "", err
	}
	if bot.Username == "" {
		return "", errors.New("Telegram did not return a bot username")
	}
	var webhook struct {
		URL string `json:"url"`
	}
	if err := b.call(ctx, "getWebhookInfo", struct{}{}, &webhook); err != nil {
		return "", err
	}
	if webhook.URL != "" {
		return "", errors.New("this Telegram bot already has an active webhook")
	}
	return bot.Username, nil
}

func (b *Bot) Run(ctx context.Context) error { return b.RunConfigured(ctx, "") }

func (b *Bot) RunConfigured(ctx context.Context, setupRevision string) error {
	username, err := b.checkToken(ctx)
	if err != nil {
		return err
	}
	menu := b.config.menu()
	if err := b.call(ctx, "setMyCommands", map[string]any{"commands": menu}, nil); err != nil {
		return err
	}
	log.Printf("Telegram bot @%s started", username)

	var offset int64
	firstPoll := true
	for ctx.Err() == nil {
		timeout := 30
		if setupRevision != "" && firstPoll {
			timeout = 0
		}
		firstPoll = false
		var updates []update
		err := b.call(ctx, "getUpdates", map[string]any{
			"offset": offset, "timeout": timeout, "limit": 20, "allowed_updates": []string{"message", "pre_checkout_query", "callback_query"},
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
			if setupRevision != "" && b.panel != nil {
				check, stop := context.WithTimeout(ctx, 3*time.Second)
				err := b.panel.post(check, "ready", map[string]string{"username": username, "revision": setupRevision}, nil)
				stop()
				if err == nil {
					setupRevision = ""
				}
			}
			// Telegram expects an answer for each checkout within ten seconds.
			for _, event := range updates {
				if event.ID >= offset && event.Checkout != nil {
					if err := b.preCheckout(ctx, event.Checkout); err != nil {
						log.Printf("Telegram checkout answer failed: %v", err)
					}
				}
			}
			for _, event := range updates {
				if ctx.Err() != nil {
					return nil
				}
				if event.ID < offset {
					continue
				}
				if event.Checkout != nil {
					offset = event.ID + 1
					continue
				}
				if err := b.reply(ctx, event, username); err != nil {
					log.Printf("Telegram update failed: %v", err)
					if errors.Is(err, errRetryPayment) {
						select {
						case <-ctx.Done():
						case <-time.After(5 * time.Second):
						}
						break
					}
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
	if event.Callback != nil {
		return b.buyPlan(ctx, event.Callback, username)
	}
	message := event.Message
	if message == nil || message.Chat.Type != "private" {
		return nil
	}
	if message.Payment != nil {
		if message.From == nil || message.From.IsBot || message.From.ID <= 0 || message.Chat.ID != message.From.ID {
			return nil
		}
		return b.finishPayment(ctx, message.From.ID, *message.Payment)
	}
	name := commandFrom(message.Text, username)
	if name == "" {
		name = b.config.buttonCommand(strings.TrimSpace(message.Text))
	}
	validUser := message.From != nil && !message.From.IsBot && message.From.ID > 0 && message.From.ID == message.Chat.ID
	var text string
	var markup any
	if b.config.Shop != nil && validUser {
		text, markup = b.shopReply(ctx, message.From.ID, strings.TrimSpace(message.Text), username)
	}
	if text == "" {
		if program := b.scripts[name]; program != nil && validUser {
			reply, err := evalScript(ctx, program, message.Text, username, message.From.ID)
			if err == nil {
				text = reply
			} else {
				log.Printf("Telegram command /%s could not evaluate its script", name)
				text = b.config.Reply(message.Text, username)
				if text == "" {
					text = "Сейчас команда недоступна."
				}
			}
		} else if name == "subscription" && (b.panel != nil || b.config.Shop != nil) && validUser &&
			b.config.Reply(message.Text, username) == "" {
			text = b.starsSubscriptions(ctx, message.From.ID)
		}
	}
	if text == "" {
		text = b.config.Reply(message.Text, username)
	}
	if strings.TrimSpace(text) == "" {
		return nil
	}
	if _, custom := b.config.custom(name); !custom && name != "start" && name != "help" && b.config.Shop != nil {
		if intro := b.config.builtin(name).Reply; intro != "" {
			text = intro + "\n\n" + text
		}
	}
	return b.sendReply(ctx, message.Chat.ID, text, markup, name == "subscription" || name == "trial", b.config.photo(name))
}

func (b *Bot) sendText(ctx context.Context, chatID int64, text string, markup any, disablePreview bool) error {
	for utf8.RuneCountInString(text) > 4000 {
		runes := []rune(text)
		if err := b.sendText(ctx, chatID, string(runes[:4000]), nil, disablePreview); err != nil {
			return err
		}
		text = string(runes[4000:])
	}
	params := map[string]any{"chat_id": chatID, "text": text}
	if disablePreview {
		params["link_preview_options"] = map[string]bool{"is_disabled": true}
	}
	if markup != nil {
		params["reply_markup"] = markup
	}
	return b.call(ctx, "sendMessage", params, nil)
}
