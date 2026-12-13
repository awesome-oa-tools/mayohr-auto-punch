package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// Telegram sends messages through a Telegram bot.
type Telegram struct {
	BotToken string
	ChatID   string
	Client   *http.Client
	// BaseURL is https://api.telegram.org unless set, for the tests.
	BaseURL string
}

// Name is "telegram".
func (t *Telegram) Name() string { return "telegram" }

// Notify sends m as plain text.
func (t *Telegram) Notify(ctx context.Context, m Message) error {
	base := t.BaseURL
	if base == "" {
		base = "https://api.telegram.org"
	}
	body, err := json.Marshal(map[string]string{
		"chat_id": t.ChatID,
		"text":    TelegramText(m),
	})
	if err != nil {
		return err
	}
	return post(ctx, t.Client, base+"/bot"+t.BotToken+"/sendMessage", bytes.NewReader(body))
}

// TelegramText is the text of m in a Telegram message.
func TelegramText(m Message) string {
	var b strings.Builder
	b.WriteString(m.Level.icon() + " " + m.Title)
	if m.Detail != "" {
		b.WriteString("\n" + m.Detail)
	}
	if m.Context != "" {
		b.WriteString("\n— " + m.Context)
	}
	return b.String()
}
