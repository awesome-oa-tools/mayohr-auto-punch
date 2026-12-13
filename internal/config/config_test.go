package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseDotEnv(t *testing.T) {
	in := `# comment
HEADLESS="true"
export MS_DOMAIN=example.com # trailing comment
MS_USERNAME = 'user@example.com'
MS_PASSWORD="p#ss \"word\"\\"
EMPTY=

TELEGRAM_CHAT_ID=-100123
`
	vars, err := parseDotEnv(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	want := [][2]string{
		{"HEADLESS", "true"},
		{"MS_DOMAIN", "example.com"},
		{"MS_USERNAME", "user@example.com"},
		{"MS_PASSWORD", `p#ss "word"\`},
		{"EMPTY", ""},
		{"TELEGRAM_CHAT_ID", "-100123"},
	}
	if len(vars) != len(want) {
		t.Fatalf("got %d vars, want %d: %q", len(vars), len(want), vars)
	}
	for i := range want {
		if vars[i] != want[i] {
			t.Errorf("var %d: got %q, want %q", i, vars[i], want[i])
		}
	}
}

func TestParseDotEnvErrorsDoNotQuoteTheLine(t *testing.T) {
	for _, in := range []string{"not a pair", `MS_PASSWORD="s3cret`} {
		_, err := parseDotEnv(strings.NewReader(in))
		if err == nil {
			t.Fatalf("%q: want an error", in)
		}
		if strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "not a pair") {
			t.Errorf("the error quotes the line: %v", err)
		}
	}
}

func TestLoadDotEnvKeepsTheEnvironment(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.env")
	second := filepath.Join(dir, "second.env")
	os.WriteFile(first, []byte("A=from-first\nB=from-first\n"), 0o600)
	os.WriteFile(second, []byte("B=from-second\nC=from-second\n"), 0o600)

	t.Setenv("A", "from-env")
	t.Setenv("B", "")
	os.Unsetenv("B")
	t.Setenv("C", "")
	os.Unsetenv("C")

	loaded, err := LoadDotEnv(first, filepath.Join(dir, "missing.env"), second)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 2 {
		t.Errorf("loaded %q, want the two files that exist", loaded)
	}
	for k, want := range map[string]string{"A": "from-env", "B": "from-first", "C": "from-second"} {
		if got := os.Getenv(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
}

func TestFromEnvDefaults(t *testing.T) {
	for _, k := range []string{"HEADLESS", "TELEGRAM_ENABLED", "TEAMS_ENABLED", "SCREENSHOT_DIR"} {
		t.Setenv(k, "")
	}
	c := FromEnv()
	if !c.Headless {
		t.Error("Headless: want true when HEADLESS is unset")
	}
	if c.TelegramEnabled || c.TeamsEnabled {
		t.Error("notifications: want them off when unset")
	}
	if !strings.HasSuffix(c.ScreenshotDir, filepath.Join(".mayohr-auto-punch", "screenshots")) {
		t.Errorf("ScreenshotDir = %q", c.ScreenshotDir)
	}

	t.Setenv("HEADLESS", "false")
	t.Setenv("TEAMS_ENABLED", "true")
	c = FromEnv()
	if c.Headless || !c.TeamsEnabled {
		t.Errorf("got Headless=%v TeamsEnabled=%v", c.Headless, c.TeamsEnabled)
	}
}
