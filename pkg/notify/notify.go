// Package notify sends the result of a punch to Telegram or to a Microsoft
// Teams channel.
package notify

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Level is how a message looks: its icon and, in Teams, its color.
type Level int

const (
	Info Level = iota
	Success
	Warning
	Error
)

func (l Level) icon() string {
	switch l {
	case Success:
		return "✅"
	case Warning:
		return "⚠️"
	case Error:
		return "❌"
	}
	return "ℹ️"
}

// Message is one notification.
type Message struct {
	Level Level
	// Title is the headline, such as "上班打卡成功".
	Title string
	// Context is a short line under the title, such as the version and the
	// host that sent it.
	Context string
	// Detail is more text, such as an error. It can be empty.
	Detail string
}

// Notifier sends messages to one place.
type Notifier interface {
	Name() string
	Notify(ctx context.Context, m Message) error
}

// Multi sends each message to every notifier, and joins their errors.
type Multi []Notifier

// Name lists the names of the notifiers.
func (m Multi) Name() string {
	names := make([]string, len(m))
	for i, n := range m {
		names[i] = n.Name()
	}
	return strings.Join(names, ", ")
}

// Notify sends to every notifier, even when one of them fails.
func (m Multi) Notify(ctx context.Context, msg Message) error {
	var errs []error
	for _, n := range m {
		if err := n.Notify(ctx, msg); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", n.Name(), err))
		}
	}
	return errors.Join(errs...)
}

func defaultClient(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// post sends body as JSON. Its errors never hold the URL, because the URL of
// both services holds the secret: the bot token, or the signature of the
// webhook.
func post(ctx context.Context, client *http.Client, endpoint string, body io.Reader) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return errors.New("the URL is not valid")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := defaultClient(client).Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			return fmt.Errorf("%s request: %w", ue.Op, ue.Err)
		}
		return errors.New("the request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	io.Copy(io.Discard, resp.Body)
	return nil
}
