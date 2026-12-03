package telegrambot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"mime/multipart"
	"net/http"
	"strconv"
	"unicode/utf8"
)

const maxPhotoBytes = 256 << 10

func validatePhoto(photo []byte) error {
	if len(photo) == 0 {
		return nil
	}
	if len(photo) > maxPhotoBytes {
		return errors.New("image is larger than 256 KiB")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(photo))
	if err != nil || (format != "jpeg" && format != "png") || cfg.Width < 1 || cfg.Height < 1 ||
		cfg.Width+cfg.Height > 10000 || max(cfg.Width, cfg.Height) > 20*min(cfg.Width, cfg.Height) ||
		int64(cfg.Width)*int64(cfg.Height) > 8_000_000 {
		return errors.New("expected a JPEG or PNG with supported dimensions")
	}
	return nil
}

func (b *Bot) sendReply(ctx context.Context, chatID int64, text string, markup any, disablePreview bool, photo []byte) error {
	if len(photo) == 0 {
		return b.sendText(ctx, chatID, text, markup, disablePreview)
	}
	// Telegram photo captions have a shorter limit than text messages.
	captionFits := utf8.RuneCountInString(text) <= 1024
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("chat_id", strconv.FormatInt(chatID, 10)); err != nil {
		return err
	}
	if captionFits {
		if err := writer.WriteField("caption", text); err != nil {
			return err
		}
		if markup != nil {
			raw, err := json.Marshal(markup)
			if err != nil {
				return err
			}
			if err := writer.WriteField("reply_markup", string(raw)); err != nil {
				return err
			}
		}
	}
	ext := ".jpg"
	if bytes.HasPrefix(photo, []byte("\x89PNG\r\n\x1a\n")) {
		ext = ".png"
	}
	part, err := writer.CreateFormFile("photo", "reply"+ext)
	if err != nil {
		return err
	}
	if _, err := part.Write(photo); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.baseURL+"sendPhoto", &body)
	if err != nil {
		return errors.New("could not create Telegram photo request")
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if err := b.telegramRequest(req, nil); err != nil {
		var status apiError
		if errors.As(err, &status) && status == 400 {
			return b.sendText(ctx, chatID, text, markup, disablePreview)
		}
		return fmt.Errorf("could not send Telegram photo: %w", err)
	}
	if !captionFits {
		return b.sendText(ctx, chatID, text, markup, disablePreview)
	}
	return nil
}
