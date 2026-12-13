package app

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/internal/config"
	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/internal/holiday"
	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/internal/secret"
	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/pkg/mayohr"
)

// teams records the headlines that reach a fake Teams webhook.
type teams struct {
	mu    sync.Mutex
	heads []string
}

func (tm *teams) server(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p struct {
			Attachments []struct {
				Content struct {
					Body []struct {
						Text string `json:"text"`
					} `json:"body"`
				} `json:"content"`
			} `json:"attachments"`
		}
		json.NewDecoder(r.Body).Decode(&p)
		tm.mu.Lock()
		tm.heads = append(tm.heads, p.Attachments[0].Content.Body[0].Text)
		tm.mu.Unlock()
	}))
	t.Cleanup(srv.Close)
	return srv
}

func calendar(t *testing.T, days string) *holiday.Checker {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, days)
	}))
	t.Cleanup(srv.Close)
	return &holiday.Checker{BaseURL: srv.URL}
}

func newApp(t *testing.T, env map[string]string, cal *holiday.Checker, at time.Time) *App {
	return &App{
		Config: config.Config{MSUsername: env["MS_USERNAME"], TeamsEnabled: true, ScreenshotDir: t.TempDir()},
		Secrets: &secret.Resolver{
			LookupEnv: func(k string) (string, bool) { v, ok := env[k]; return v, ok },
			RBW:       "/nonexistent/rbw",
		},
		Holidays: cal,
		Log:      slog.New(slog.DiscardHandler),
		Version:  "test",
		Now:      func() time.Time { return at },
	}
}

func TestHolidaySkipsAndNotifies(t *testing.T) {
	tm := &teams{}
	srv := tm.server(t)
	cal := calendar(t, `[{"date":"20261225","week":"五","isHoliday":true,"description":"行憲紀念日"}]`)
	a := newApp(t, map[string]string{"TEAMS_WEBHOOK_URL": srv.URL}, cal, time.Date(2026, 12, 25, 9, 0, 0, 0, mayohr.Taipei))

	if err := a.Run(context.Background(), Options{Attempts: 3}); err != nil {
		t.Fatal(err)
	}
	if len(tm.heads) != 1 || !strings.Contains(tm.heads[0], "今天是假日（行憲紀念日）") {
		t.Errorf("notifications %q", tm.heads)
	}
}

func TestMissingSecretFailsAndNotifies(t *testing.T) {
	tm := &teams{}
	srv := tm.server(t)
	cal := calendar(t, `[{"date":"20261224","week":"四","isHoliday":false,"description":""}]`)
	env := map[string]string{"TEAMS_WEBHOOK_URL": srv.URL, "MS_USERNAME": "user@example.com"}
	a := newApp(t, env, cal, time.Date(2026, 12, 24, 18, 5, 0, 0, mayohr.Taipei))

	err := a.Run(context.Background(), Options{Attempts: 3})
	if err == nil || !strings.Contains(err.Error(), "MS_PASSWORD is not set") {
		t.Fatalf("got %v", err)
	}
	if len(tm.heads) != 1 || !strings.Contains(tm.heads[0], "下班打卡失敗") {
		t.Errorf("notifications %q", tm.heads)
	}
}

func TestDryRunSendsNothing(t *testing.T) {
	tm := &teams{}
	srv := tm.server(t)
	cal := calendar(t, `[{"date":"20261225","week":"五","isHoliday":true,"description":"行憲紀念日"}]`)
	a := newApp(t, map[string]string{"TEAMS_WEBHOOK_URL": srv.URL}, cal, time.Date(2026, 12, 25, 9, 0, 0, 0, mayohr.Taipei))

	// A dry run goes on past the holiday, and stops at the missing username.
	err := a.Run(context.Background(), Options{DryRun: true})
	if err == nil || !strings.Contains(err.Error(), "MS_USERNAME") {
		t.Fatalf("got %v", err)
	}
	if len(tm.heads) != 0 {
		t.Errorf("a dry run notified: %q", tm.heads)
	}
}

func TestNotifierSkipsWhatIsMissing(t *testing.T) {
	a := &App{
		Config:  config.Config{TelegramEnabled: true, TeamsEnabled: true},
		Secrets: &secret.Resolver{LookupEnv: func(k string) (string, bool) { return map[string]string{"TELEGRAM_BOT_TOKEN": "x"}[k], true }, RBW: "/nonexistent/rbw"},
		Log:     slog.New(slog.DiscardHandler),
	}
	// Telegram has a token and no chat id; Teams has no webhook.
	if n := a.Notifier(context.Background()); len(n) != 0 {
		t.Errorf("got %s", n.Name())
	}
}
