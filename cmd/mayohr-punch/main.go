// Command mayohr-punch punches in or out on Mayohr: before noon (Taipei time)
// it punches in, after noon it punches out. It skips Taiwan's holidays.
//
// Settings come from the environment, ~/.mayohr-auto-punch/.env and ./.env.
// The secrets (MS_PASSWORD, MS_TOPT_SECRET, TELEGRAM_BOT_TOKEN and
// TEAMS_WEBHOOK_URL) come from the environment too, or else from the vault
// through rbw.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/internal/app"
	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/internal/browser"
	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/internal/config"
	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/internal/holiday"
	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/internal/secret"
	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/pkg/notify"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = ""

func getVersion() string {
	if version != "" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return "dev"
}

const usage = `Usage: mayohr-punch [command] [flags]

Commands:
  run              punch in before noon and out after it (the default)
  install-browser  download Chrome for Testing for this user
  test-notify      send a test message to the notifiers that are on
  version          print the version

Run "mayohr-punch <command> -h" for the flags of a command.

Settings come from the environment, ~/.mayohr-auto-punch/.env and ./.env.
A secret that none of them sets is read from the vault with rbw:

  MS_PASSWORD         vault item MAYOHR_MS_PASSWORD
  MS_TOPT_SECRET      vault item MAYOHR_MS_TOTP_SECRET
  TELEGRAM_BOT_TOKEN  vault item MAYOHR_TELEGRAM_BOT_TOKEN
  TEAMS_WEBHOOK_URL   vault item MAYOHR_TEAMS_WEBHOOK_URL

<VAR>_RBW_ITEM names another item, such as MS_PASSWORD_RBW_ITEM=my-item.
MS_USERNAME, when unset, is the username of the item of MS_PASSWORD.
`

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	cmd := "run"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch cmd {
	case "run":
		return runPunch(ctx, args)
	case "install-browser":
		return runInstallBrowser(ctx, args)
	case "test-notify":
		return runTestNotify(ctx, args)
	case "version":
		fmt.Println(getVersion())
		return 0
	case "help", "-h", "--help":
		fmt.Print(usage)
		return 0
	}
	fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", cmd, usage)
	return 2
}

func newLogger(debug bool) *slog.Logger {
	level := slog.LevelInfo
	if debug {
		level = slog.LevelDebug
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
}

// loadSettings reads the .env files and warns about a file that holds a secret
// and that other users can read.
func loadSettings(log *slog.Logger) config.Config {
	files, err := config.LoadDotEnv(config.DotEnvFiles()...)
	if err != nil {
		log.Warn("讀取 .env 失敗", "err", err)
	}
	for _, f := range files {
		log.Debug("已讀取設定檔", "file", f)
		warnIfReadable(log, f)
	}
	return config.FromEnv()
}

func warnIfReadable(log *slog.Logger, file string) {
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm()&0o077 == 0 {
		return
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return
	}
	for _, s := range config.Secrets {
		if strings.Contains(string(b), s.Env+"=") {
			log.Warn("設定檔含有機密，但其他使用者讀得到：請 chmod 600", "file", file, "secret", s.Env)
			return
		}
	}
}

func runPunch(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	dryRun := fs.Bool("dry-run", false, "log in, and stop before the punch; send no notification")
	ignoreHoliday := fs.Bool("ignore-holiday", false, "punch on a holiday too")
	attempts := fs.Int("attempts", 3, "how many times to try the login and the punch")
	retryDelay := fs.Duration("retry-delay", 30*time.Second, "the pause between attempts")
	timeout := fs.Duration("timeout", 3*time.Minute, "the limit of one attempt")
	debugLog := fs.Bool("debug", false, "log the details of the browser")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	log := newLogger(*debugLog)
	cfg := loadSettings(log)
	chrome, err := browser.Find(cfg.ChromePath, browser.Dir())
	if err != nil {
		log.Error("找不到瀏覽器", "err", err)
		return 1
	}
	log.Debug("瀏覽器", "path", chrome)

	a := &app.App{
		Config:     cfg,
		Secrets:    &secret.Resolver{},
		Holidays:   &holiday.Checker{},
		Log:        log,
		Version:    getVersion(),
		ChromePath: chrome,
	}
	err = a.Run(ctx, app.Options{
		DryRun:         *dryRun,
		IgnoreHoliday:  *ignoreHoliday,
		Attempts:       *attempts,
		RetryDelay:     *retryDelay,
		AttemptTimeout: *timeout,
	})
	if err != nil {
		return 1
	}
	return 0
}

func runInstallBrowser(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("install-browser", flag.ContinueOnError)
	dir := fs.String("dir", browser.Dir(), "where to install")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	log := newLogger(false)
	path, _, err := browser.Install(ctx, *dir, log)
	if err != nil {
		log.Error("安裝 Chrome 失敗", "err", err)
		return 1
	}
	fmt.Println(path)
	return 0
}

func runTestNotify(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("test-notify", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	log := newLogger(false)
	cfg := loadSettings(log)
	a := &app.App{Config: cfg, Secrets: &secret.Resolver{}, Log: log, Version: getVersion()}

	n := a.Notifier(ctx)
	if len(n) == 0 {
		log.Error("沒有可用的通知管道：設定 TELEGRAM_ENABLED 或 TEAMS_ENABLED 為 true，並提供它的機密")
		return 1
	}
	err := n.Notify(ctx, notify.Message{
		Level:   notify.Info,
		Title:   "mayohr-auto-punch 測試通知",
		Context: fmt.Sprintf("mayohr-auto-punch %s · %s", getVersion(), hostname()),
		Detail:  "收到這則訊息，代表通知設定正確。",
	})
	if err != nil {
		log.Error("通知發送失敗", "err", err)
		return 1
	}
	log.Info("已送出測試通知", "notifiers", n.Name())
	return 0
}

func hostname() string {
	h, err := os.Hostname()
	if err != nil {
		return "unknown"
	}
	return h
}
