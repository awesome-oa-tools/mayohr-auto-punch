// Package browser finds the Chrome that mayohr-auto-punch drives, and installs
// Chrome for Testing for a user who has none, as "npx puppeteer browsers
// install chrome" did in version 1.
package browser

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// IndexURL lists the current Chrome for Testing downloads.
const IndexURL = "https://googlechromelabs.github.io/chrome-for-testing/last-known-good-versions-with-downloads.json"

// ErrNotFound means that no browser was found.
var ErrNotFound = errors.New("no Chrome found: run 'mayohr-punch install-browser', install Chrome or Chromium, or set CHROME_PATH")

// Dir is where Install puts Chrome for Testing: on Linux,
// ~/.cache/mayohr-auto-punch/chrome.
func Dir() string {
	cache, err := os.UserCacheDir()
	if err != nil {
		cache = os.TempDir()
	}
	return filepath.Join(cache, "mayohr-auto-punch", "chrome")
}

// Find returns the browser to run: explicit when it is set, then the Chrome
// for Testing that Install put in dir, then a Chrome or Chromium of the
// system.
func Find(explicit, dir string) (string, error) {
	if explicit != "" {
		p, err := exec.LookPath(explicit)
		if err != nil {
			return "", fmt.Errorf("CHROME_PATH %q: %w", explicit, err)
		}
		return p, nil
	}
	if p, _, err := Installed(dir); err == nil {
		return p, nil
	}
	for _, name := range systemLocations() {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	return "", ErrNotFound
}

func systemLocations() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
		}
	case "windows":
		return []string{
			"chrome",
			`C:\Program Files\Google\Chrome\Application\chrome.exe`,
			`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
			filepath.Join(os.Getenv("LOCALAPPDATA"), `Google\Chrome\Application\chrome.exe`),
		}
	}
	return []string{
		"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "chrome",
		// The snap runs in a confinement that can break the profile in /tmp,
		// so it comes last.
		"/snap/bin/chromium",
	}
}

// Installed returns the executable and the version of the Chrome for Testing
// in dir.
func Installed(dir string) (path, version string, err error) {
	b, err := os.ReadFile(filepath.Join(dir, "current"))
	if err != nil {
		return "", "", err
	}
	version = strings.TrimSpace(string(b))
	platform, err := Platform(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", "", err
	}
	path = filepath.Join(dir, version, executable(platform))
	if _, err := os.Stat(path); err != nil {
		return "", "", err
	}
	return path, version, nil
}

// Platform is the name that Chrome for Testing gives to an operating system
// and an architecture.
func Platform(goos, goarch string) (string, error) {
	switch goos + "/" + goarch {
	case "linux/amd64":
		return "linux64", nil
	case "linux/arm64":
		return "linux-arm64", nil
	case "darwin/arm64":
		return "mac-arm64", nil
	case "darwin/amd64":
		return "mac-x64", nil
	case "windows/amd64", "windows/arm64":
		return "win64", nil
	case "windows/386":
		return "win32", nil
	}
	return "", fmt.Errorf("Chrome for Testing has no build for %s/%s; install Chromium and set CHROME_PATH", goos, goarch)
}

// executable is the path of the browser inside the zip file of platform.
func executable(platform string) string {
	switch {
	case strings.HasPrefix(platform, "mac"):
		return filepath.Join("chrome-"+platform, "Google Chrome for Testing.app", "Contents", "MacOS", "Google Chrome for Testing")
	case strings.HasPrefix(platform, "win"):
		return filepath.Join("chrome-"+platform, "chrome.exe")
	}
	return filepath.Join("chrome-"+platform, "chrome")
}

type index struct {
	Channels map[string]struct {
		Version   string `json:"version"`
		Downloads map[string][]struct {
			Platform string `json:"platform"`
			URL      string `json:"url"`
		} `json:"downloads"`
	} `json:"channels"`
}

// Install downloads the stable Chrome for Testing into dir, unless it is
// there already, and removes the versions that it replaces. It returns the
// executable and the version.
func Install(ctx context.Context, dir string, log *slog.Logger) (string, string, error) {
	platform, err := Platform(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", "", err
	}
	client := &http.Client{Timeout: 10 * time.Minute}

	var idx index
	if err := getJSON(ctx, client, IndexURL, &idx); err != nil {
		return "", "", fmt.Errorf("read the Chrome for Testing index: %w", err)
	}
	stable, ok := idx.Channels["Stable"]
	if !ok {
		return "", "", errors.New("the Chrome for Testing index has no Stable channel")
	}
	var zipURL string
	for _, d := range stable.Downloads["chrome"] {
		if d.Platform == platform {
			zipURL = d.URL
		}
	}
	if zipURL == "" {
		return "", "", fmt.Errorf("Chrome for Testing %s has no download for %s", stable.Version, platform)
	}

	if p, v, err := Installed(dir); err == nil && v == stable.Version {
		log.Info("Chrome for Testing is up to date", "version", v, "path", p)
		return p, v, nil
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", err
	}
	log.Info("downloading Chrome for Testing", "version", stable.Version, "platform", platform)
	tmp, err := os.CreateTemp(dir, "download-*.zip")
	if err != nil {
		return "", "", err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err := download(ctx, client, zipURL, tmp); err != nil {
		return "", "", fmt.Errorf("download %s: %w", zipURL, err)
	}

	staging := filepath.Join(dir, stable.Version+".partial")
	os.RemoveAll(staging)
	if err := unzip(tmp.Name(), staging); err != nil {
		os.RemoveAll(staging)
		return "", "", fmt.Errorf("unzip: %w", err)
	}
	final := filepath.Join(dir, stable.Version)
	os.RemoveAll(final)
	if err := os.Rename(staging, final); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "current"), []byte(stable.Version+"\n"), 0o644); err != nil {
		return "", "", err
	}

	// Remove the versions that this one replaces.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() && e.Name() != stable.Version {
			os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}

	p := filepath.Join(final, executable(platform))
	if _, err := os.Stat(p); err != nil {
		return "", "", fmt.Errorf("the download has no %s", executable(platform))
	}
	log.Info("installed Chrome for Testing", "version", stable.Version, "path", p)
	return p, stable.Version, nil
}

func getJSON(ctx context.Context, client *http.Client, url string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(v)
}

func download(ctx context.Context, client *http.Client, url string, w io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	_, err = io.Copy(w, resp.Body)
	return err
}

// unzip extracts the archive into dest. It keeps the modes of the files and
// the symbolic links of a macOS app bundle, and refuses a path that leaves
// dest.
func unzip(archive, dest string) error {
	r, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer r.Close()

	root, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	for _, f := range r.File {
		target := filepath.Join(root, filepath.FromSlash(f.Name))
		if target != root && !strings.HasPrefix(target, root+string(os.PathSeparator)) {
			return fmt.Errorf("the archive has a path outside the directory: %s", f.Name)
		}
		mode := f.Mode()
		switch {
		case mode.IsDir():
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case mode&os.ModeSymlink != 0:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			link, err := readAll(f)
			if err != nil {
				return err
			}
			resolved := filepath.Join(filepath.Dir(target), string(link))
			if filepath.IsAbs(string(link)) || !strings.HasPrefix(resolved, root+string(os.PathSeparator)) {
				return fmt.Errorf("the archive has a link outside the directory: %s", f.Name)
			}
			if err := os.Symlink(string(link), target); err != nil {
				return err
			}
		default:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			if err := extractFile(f, target, mode.Perm()|0o600); err != nil {
				return err
			}
		}
	}
	return nil
}

func readAll(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func extractFile(f *zip.File, target string, perm os.FileMode) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, rc); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
