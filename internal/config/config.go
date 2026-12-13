// Package config reads the settings of mayohr-auto-punch from the environment.
// The names of the variables are the same as in version 1.
package config

import (
	"os"
	"path/filepath"
	"strings"
)

// Dir is the directory of the user's settings, ~/.mayohr-auto-punch.
func Dir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ".mayohr-auto-punch"
	}
	return filepath.Join(home, ".mayohr-auto-punch")
}

// DotEnvFiles are the files that LoadDotEnv reads, in order of precedence:
// ~/.mayohr-auto-punch/.env, then .env in the working directory.
func DotEnvFiles() []string {
	return []string{filepath.Join(Dir(), ".env"), ".env"}
}

// Secret names a variable that holds a secret, and the vault item that rbw
// reads it from when the environment does not set it.
type Secret struct {
	Env  string
	Item string
}

// The secrets, with the names of their default vault items. <Env>_RBW_ITEM
// names another item.
var (
	MSPassword       = Secret{"MS_PASSWORD", "MAYOHR_MS_PASSWORD"}
	MSTOTPSecret     = Secret{"MS_TOPT_SECRET", "MAYOHR_MS_TOTP_SECRET"}
	TelegramBotToken = Secret{"TELEGRAM_BOT_TOKEN", "MAYOHR_TELEGRAM_BOT_TOKEN"}
	TeamsWebhookURL  = Secret{"TEAMS_WEBHOOK_URL", "MAYOHR_TEAMS_WEBHOOK_URL"}
)

// Secrets lists every secret.
var Secrets = []Secret{MSPassword, MSTOTPSecret, TelegramBotToken, TeamsWebhookURL}

// Config holds the settings that are not secrets.
type Config struct {
	// Headless runs Chrome without a window. HEADLESS, true unless "false".
	Headless bool
	// MSDomain is the company domain that the Mayohr login page asks for.
	MSDomain string
	// MSUsername is the Microsoft account, such as user@example.com.
	MSUsername string

	TelegramEnabled bool
	TelegramChatID  string
	TeamsEnabled    bool

	// ScreenshotDir keeps the screenshots of failed steps. SCREENSHOT_DIR,
	// by default ~/.mayohr-auto-punch/screenshots.
	ScreenshotDir string
	// ChromePath is the browser to run. CHROME_PATH; when it is empty,
	// the browser that install-browser downloaded, or one on the PATH.
	ChromePath string
}

// FromEnv reads the settings from the environment.
func FromEnv() Config {
	c := Config{
		Headless:        !isFalse(os.Getenv("HEADLESS")),
		MSDomain:        strings.TrimSpace(os.Getenv("MS_DOMAIN")),
		MSUsername:      strings.TrimSpace(os.Getenv("MS_USERNAME")),
		TelegramEnabled: isTrue(os.Getenv("TELEGRAM_ENABLED")),
		TelegramChatID:  strings.TrimSpace(os.Getenv("TELEGRAM_CHAT_ID")),
		TeamsEnabled:    isTrue(os.Getenv("TEAMS_ENABLED")),
		ScreenshotDir:   os.Getenv("SCREENSHOT_DIR"),
		ChromePath:      os.Getenv("CHROME_PATH"),
	}
	if c.ScreenshotDir == "" {
		c.ScreenshotDir = filepath.Join(Dir(), "screenshots")
	}
	return c
}

func isTrue(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "1", "yes", "on":
		return true
	}
	return false
}

func isFalse(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "false", "0", "no", "off":
		return true
	}
	return false
}
