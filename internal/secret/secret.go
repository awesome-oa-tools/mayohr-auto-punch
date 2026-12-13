// Package secret reads secrets from the environment, or else from a
// Bitwarden or Vaultwarden vault through the rbw command.
//
// A value that the environment gives wins, so a .env file, docker run -e or CI
// can still pass a secret. The values never reach the arguments of a process,
// a log line or an error message.
package secret

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// ErrLocked means that rbw is installed but its vault is locked.
var ErrLocked = errors.New("rbw is locked: run 'rbw unlock' on this machine")

// Resolver finds the value of a secret.
type Resolver struct {
	// LookupEnv reads the environment. Nil means os.LookupEnv.
	LookupEnv func(string) (string, bool)
	// RBW is the rbw program. Empty means "rbw" on the PATH.
	RBW string
	// Timeout limits each rbw command. Zero means 30 seconds.
	Timeout time.Duration

	once      sync.Once
	unlockErr error
}

// Get returns the value of the variable env. When the environment does not
// set it, Get reads the vault item that <env>_RBW_ITEM names, or else item.
func (r *Resolver) Get(ctx context.Context, env, item string) (string, error) {
	lookup := r.LookupEnv
	if lookup == nil {
		lookup = os.LookupEnv
	}
	if v, _ := lookup(env); v != "" {
		return v, nil
	}
	if v, _ := lookup(env + "_RBW_ITEM"); v != "" {
		item = v
	}

	rbw := r.RBW
	if rbw == "" {
		rbw = "rbw"
	}
	if _, err := exec.LookPath(rbw); err != nil {
		return "", fmt.Errorf("%s is not set, and rbw is not installed to read the vault item %q", env, item)
	}

	r.once.Do(func() { r.unlockErr = r.checkUnlocked(ctx, rbw) })
	if r.unlockErr != nil {
		return "", fmt.Errorf("%s is not set, and rbw cannot read the vault item %q: %w", env, item, r.unlockErr)
	}

	out, err := r.run(ctx, rbw, "get", item)
	if err != nil {
		return "", fmt.Errorf("%s is not set, and rbw cannot read the vault item %q: %w", env, item, err)
	}
	v := strings.TrimRight(string(out), "\r\n")
	if v == "" {
		return "", fmt.Errorf("%s is not set, and the vault item %q is empty", env, item)
	}
	return v, nil
}

// checkUnlocked asks rbw first, because "rbw get" on a locked vault starts
// pinentry, which waits for a person that a timer or a cron job does not have.
func (r *Resolver) checkUnlocked(ctx context.Context, rbw string) error {
	if _, err := r.run(ctx, rbw, "unlocked"); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return ErrLocked
		}
		return err
	}
	return nil
}

// run returns the standard output of rbw. Its error has rbw's standard error,
// which names the item but never holds its value.
func (r *Resolver) run(ctx context.Context, rbw string, args ...string) ([]byte, error) {
	timeout := r.Timeout
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, rbw, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("%w: %s", err, firstLine(msg))
		}
		return nil, err
	}
	return stdout.Bytes(), nil
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}
