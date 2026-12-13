package secret

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeRBW writes a shell script that stands in for rbw. It answers "unlocked"
// with the exit status unlocked, and "get <item>" from items.
func fakeRBW(t *testing.T, unlocked bool, items map[string]string) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString(`echo "$@" >> "$0.calls"` + "\n")
	if unlocked {
		b.WriteString(`[ "$1" = unlocked ] && exit 0` + "\n")
	} else {
		b.WriteString(`[ "$1" = unlocked ] && exit 1` + "\n")
	}
	b.WriteString(`if [ "$1" = get ]; then case "$2" in` + "\n")
	for k, v := range items {
		b.WriteString("  " + k + ") printf '%s\\n' '" + v + "'; exit 0;;\n")
	}
	b.WriteString(`  *) echo "couldn't find entry for '$2'" >&2; exit 1;;` + "\n")
	b.WriteString("esac; fi\nexit 2\n")

	path := filepath.Join(t.TempDir(), "rbw")
	if err := os.WriteFile(path, []byte(b.String()), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func env(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestEnvironmentWins(t *testing.T) {
	r := &Resolver{LookupEnv: env(map[string]string{"MS_PASSWORD": "from-env"}), RBW: "/nonexistent/rbw"}
	got, err := r.Get(context.Background(), "MS_PASSWORD", "ITEM")
	if err != nil || got != "from-env" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestReadsTheVault(t *testing.T) {
	rbw := fakeRBW(t, true, map[string]string{"MAYOHR_MS_PASSWORD": "from-vault", "OTHER": "other-item"})
	r := &Resolver{LookupEnv: env(nil), RBW: rbw}

	got, err := r.Get(context.Background(), "MS_PASSWORD", "MAYOHR_MS_PASSWORD")
	if err != nil || got != "from-vault" {
		t.Fatalf("got %q, %v", got, err)
	}

	r = &Resolver{LookupEnv: env(map[string]string{"MS_PASSWORD_RBW_ITEM": "OTHER"}), RBW: rbw}
	got, err = r.Get(context.Background(), "MS_PASSWORD", "MAYOHR_MS_PASSWORD")
	if err != nil || got != "other-item" {
		t.Fatalf("with an override: got %q, %v", got, err)
	}
}

func TestLockedVault(t *testing.T) {
	rbw := fakeRBW(t, false, map[string]string{"ITEM": "value"})
	r := &Resolver{LookupEnv: env(nil), RBW: rbw}
	_, err := r.Get(context.Background(), "MS_PASSWORD", "ITEM")
	if !errors.Is(err, ErrLocked) {
		t.Fatalf("got %v, want ErrLocked", err)
	}
	calls, _ := os.ReadFile(rbw + ".calls")
	if strings.Contains(string(calls), "get") {
		t.Errorf("ran rbw get on a locked vault, which would start pinentry: %q", calls)
	}
}

func TestMissingItem(t *testing.T) {
	rbw := fakeRBW(t, true, nil)
	r := &Resolver{LookupEnv: env(nil), RBW: rbw}
	_, err := r.Get(context.Background(), "MS_PASSWORD", "NOPE")
	if err == nil || !strings.Contains(err.Error(), `"NOPE"`) || !strings.Contains(err.Error(), "couldn't find entry") {
		t.Fatalf("got %v", err)
	}
}

func TestNoRBW(t *testing.T) {
	r := &Resolver{LookupEnv: env(nil), RBW: "/nonexistent/rbw"}
	_, err := r.Get(context.Background(), "MS_PASSWORD", "ITEM")
	if err == nil || !strings.Contains(err.Error(), "MS_PASSWORD is not set") {
		t.Fatalf("got %v", err)
	}
}
