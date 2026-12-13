package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
)

// Teams posts messages to a Microsoft Teams channel or chat through a
// Workflows webhook: the URL that the "Send webhook alerts to a channel"
// workflow (or "When a Teams webhook request is received") gives. The old
// Office 365 connectors are retired, so the message is an Adaptive Card.
type Teams struct {
	WebhookURL string
	Client     *http.Client
}

// Name is "teams".
func (t *Teams) Name() string { return "teams" }

// Notify posts m as an Adaptive Card.
func (t *Teams) Notify(ctx context.Context, m Message) error {
	body, err := json.Marshal(TeamsPayload(m))
	if err != nil {
		return err
	}
	return post(ctx, t.Client, t.WebhookURL, bytes.NewReader(body))
}

// TeamsPayload is the body that a Workflows webhook takes: a message with one
// Adaptive Card attachment.
func TeamsPayload(m Message) map[string]any {
	headline := map[string]any{
		"type":   "TextBlock",
		"text":   m.Level.icon() + " " + m.Title,
		"weight": "Bolder",
		"size":   "Medium",
		"wrap":   true,
	}
	switch m.Level {
	case Success:
		headline["color"] = "Good"
	case Warning:
		headline["color"] = "Warning"
	case Error:
		headline["color"] = "Attention"
	}
	body := []any{headline}
	if m.Context != "" {
		body = append(body, map[string]any{
			"type": "TextBlock", "text": m.Context, "wrap": true, "isSubtle": true, "spacing": "None",
		})
	}
	if m.Detail != "" {
		body = append(body, map[string]any{
			"type": "TextBlock", "text": m.Detail, "wrap": true, "fontType": "Monospace",
		})
	}
	return map[string]any{
		"type": "message",
		"attachments": []any{map[string]any{
			"contentType": "application/vnd.microsoft.card.adaptive",
			"contentUrl":  nil,
			"content": map[string]any{
				"$schema": "http://adaptivecards.io/schemas/adaptive-card.json",
				"type":    "AdaptiveCard",
				"version": "1.4",
				"body":    body,
			},
		}},
	}
}
