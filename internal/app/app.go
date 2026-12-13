// Package app runs one punch: it skips holidays, reads the secrets, logs in,
// punches through the API or else the web page, retries, and reports the
// result to the notifiers.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/internal/config"
	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/internal/holiday"
	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/internal/secret"
	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/pkg/mayohr"
	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/pkg/notify"
	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/pkg/totp"
)

// ScreenshotRetention is how long screenshots are kept.
const ScreenshotRetention = 30 * 24 * time.Hour

// App holds what a run needs.
type App struct {
	Config   config.Config
	Secrets  *secret.Resolver
	Holidays *holiday.Checker
	Log      *slog.Logger
	Version  string
	// ChromePath is the browser, which the caller finds.
	ChromePath string
	Now        func() time.Time
}

// Options change one run.
type Options struct {
	// DryRun logs in and stops before the punch. It sends no notification.
	DryRun bool
	// IgnoreHoliday punches on a holiday too.
	IgnoreHoliday bool
	// Attempts is how many times to try the login and the punch.
	Attempts int
	// RetryDelay is the pause between attempts.
	RetryDelay time.Duration
	// AttemptTimeout limits one attempt.
	AttemptTimeout time.Duration
}

func (a *App) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// footer is the line under the title of a notification.
func (a *App) footer() string {
	host, _ := os.Hostname()
	return fmt.Sprintf("mayohr-auto-punch %s · %s · %s", a.Version, host, a.now().In(mayohr.Taipei).Format("2006-01-02 15:04"))
}

// Notifier builds the notifiers that the settings turn on. A notifier whose
// settings or secret are missing is left out with a warning, so that the
// others still get the result.
func (a *App) Notifier(ctx context.Context) notify.Multi {
	var n notify.Multi
	if a.Config.TelegramEnabled {
		token, err := a.Secrets.Get(ctx, config.TelegramBotToken.Env, config.TelegramBotToken.Item)
		switch {
		case err != nil:
			a.Log.Warn("Telegram 通知停用：讀不到 bot token", "err", err)
		case a.Config.TelegramChatID == "":
			a.Log.Warn("Telegram 通知停用：TELEGRAM_CHAT_ID 沒有設定")
		default:
			n = append(n, &notify.Telegram{BotToken: token, ChatID: a.Config.TelegramChatID})
		}
	}
	if a.Config.TeamsEnabled {
		url, err := a.Secrets.Get(ctx, config.TeamsWebhookURL.Env, config.TeamsWebhookURL.Item)
		if err != nil {
			a.Log.Warn("Teams 通知停用：讀不到 webhook URL", "err", err)
		} else {
			n = append(n, &notify.Teams{WebhookURL: url})
		}
	}
	return n
}

func (a *App) send(ctx context.Context, n notify.Multi, m notify.Message) {
	if len(n) == 0 {
		return
	}
	m.Context = a.footer()
	// A notification gets its own time, so a run that ran out of time can
	// still report it.
	nctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	if err := n.Notify(nctx, m); err != nil {
		a.Log.Warn("通知發送失敗", "err", err)
	}
}

// Run punches once, or tells why it did not.
func (a *App) Run(ctx context.Context, opts Options) error {
	a.Log.Info("mayohr-auto-punch", "version", a.Version)
	if opts.Attempts < 1 {
		opts.Attempts = 1
	}

	var n notify.Multi
	if !opts.DryRun {
		n = a.Notifier(ctx)
		if len(n) > 0 {
			a.Log.Info("通知管道", "notifiers", n.Name())
		}
	}

	now := a.now()
	kind := mayohr.KindAt(now)

	day := a.Holidays.Check(ctx, now)
	if day.Fallback != nil {
		a.Log.Warn("取得假日失敗，僅以星期六、日判斷", "err", day.Fallback)
	}
	if day.Holiday {
		title := "今天是假日，不需要打卡"
		if day.Description != "" {
			title = fmt.Sprintf("今天是假日（%s），不需要打卡", day.Description)
		}
		switch {
		case opts.IgnoreHoliday:
			a.Log.Info(title + "：-ignore-holiday，照樣打卡")
		case opts.DryRun:
			a.Log.Info(title + "：-dry-run，照樣測試登入")
		default:
			a.Log.Info(title)
			a.send(ctx, n, notify.Message{Level: notify.Info, Title: title})
			return nil
		}
	}

	creds, err := a.Credentials(ctx)
	if err != nil {
		a.Log.Error("設定不完整", "err", err)
		a.send(ctx, n, notify.Message{Level: notify.Error, Title: kind.String() + "打卡失敗：設定不完整", Detail: err.Error()})
		return err
	}

	if removed, err := mayohr.PruneScreenshots(a.Config.ScreenshotDir, ScreenshotRetention, now); err != nil {
		a.Log.Warn("清理舊截圖失敗", "err", err)
	} else if removed > 0 {
		a.Log.Info("已清理舊截圖", "count", removed)
	}

	var lastErr error
	for attempt := 1; attempt <= opts.Attempts; attempt++ {
		if attempt > 1 {
			a.Log.Info("稍後重試", "attempt", attempt, "of", opts.Attempts, "delay", opts.RetryDelay)
			if err := sleep(ctx, opts.RetryDelay); err != nil {
				lastErr = err
				break
			}
		}
		how, err := a.attempt(ctx, creds, kind, opts)
		if err == nil {
			if opts.DryRun {
				a.Log.Info("dry-run：登入成功，沒有打卡")
				return nil
			}
			title := kind.String() + "打卡成功"
			a.Log.Info(title, "via", how)
			a.send(ctx, n, notify.Message{Level: notify.Success, Title: title})
			return nil
		}
		lastErr = err
		a.Log.Error("打卡失敗", "attempt", attempt, "of", opts.Attempts, "err", err)
	}

	title := kind.String() + "打卡失敗"
	if opts.Attempts > 1 {
		title = fmt.Sprintf("%s（試了 %d 次）", title, opts.Attempts)
	}
	a.send(ctx, n, notify.Message{Level: notify.Error, Title: title, Detail: lastErr.Error()})
	return lastErr
}

// Credentials are what the login needs.
type Credentials struct {
	Username string
	Password string
	TOTP     *totp.Key
}

// Credentials reads the account. MS_USERNAME, when it is not set, is the
// username of the vault item that MS_PASSWORD comes from: a login item of
// Bitwarden holds both.
func (a *App) Credentials(ctx context.Context) (Credentials, error) {
	username := a.Config.MSUsername
	if username == "" {
		item := a.Secrets.Item(config.MSPassword.Env, config.MSPassword.Item)
		var err error
		username, err = a.Secrets.GetField(ctx, "MS_USERNAME", item, "username")
		if err != nil {
			return Credentials{}, err
		}
	}
	password, err := a.Secrets.Get(ctx, config.MSPassword.Env, config.MSPassword.Item)
	if err != nil {
		return Credentials{}, err
	}
	secret, err := a.Secrets.Get(ctx, config.MSTOTPSecret.Env, config.MSTOTPSecret.Item)
	if err != nil {
		return Credentials{}, err
	}
	key, err := totp.Parse(secret)
	if err != nil {
		return Credentials{}, fmt.Errorf("%s: %w", config.MSTOTPSecret.Env, err)
	}
	return Credentials{Username: username, Password: password, TOTP: key}, nil
}

// attempt logs in and punches once. It returns how it punched.
func (a *App) attempt(ctx context.Context, creds Credentials, kind mayohr.Kind, opts Options) (string, error) {
	if opts.AttemptTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.AttemptTimeout)
		defer cancel()
	}

	c := mayohr.New(mayohr.Options{
		Headless:      a.Config.Headless,
		ChromePath:    a.ChromePath,
		Domain:        a.Config.MSDomain,
		Username:      creds.Username,
		Password:      creds.Password,
		TOTP:          creds.TOTP,
		ScreenshotDir: a.Config.ScreenshotDir,
		Logger:        a.Log,
	})
	if err := c.Start(ctx); err != nil {
		return "", fmt.Errorf("初始化失敗: %w", err)
	}
	defer c.Close()
	a.Log.Info("初始化成功")

	if err := c.Login(ctx); err != nil {
		return "", err
	}
	a.Log.Info("登入成功")

	if opts.DryRun {
		cookie, err := c.SessionCookie(ctx)
		if err != nil || cookie == "" {
			return "", errors.Join(errors.New("登入後沒有 Mayohr session cookie"), err)
		}
		return "dry-run", nil
	}

	// The API first, and the web page when it fails.
	answer, err := c.PunchByAPI(ctx, kind, "")
	if err == nil {
		a.Log.Info("打卡 API 回傳", "body", truncate(answer, 500))
		return "api", nil
	}
	a.Log.Warn("API 打卡失敗，改用瀏覽器打卡", "err", err)
	if err := c.Punch(ctx); err != nil {
		return "", err
	}
	return "browser", nil
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
