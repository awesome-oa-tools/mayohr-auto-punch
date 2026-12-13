package mayohr

import (
	"context"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/pkg/totp"
)

func TestKindAt(t *testing.T) {
	tests := []struct {
		at   time.Time
		want Kind
	}{
		{time.Date(2026, 12, 14, 9, 0, 0, 0, Taipei), ClockIn},
		{time.Date(2026, 12, 14, 11, 59, 59, 0, Taipei), ClockIn},
		{time.Date(2026, 12, 14, 12, 0, 0, 0, Taipei), ClockOut},
		{time.Date(2026, 12, 14, 18, 5, 0, 0, Taipei), ClockOut},
		// 01:00 UTC is 09:00 in Taipei; 10:05 UTC is 18:05.
		{time.Date(2026, 12, 14, 1, 0, 0, 0, time.UTC), ClockIn},
		{time.Date(2026, 12, 14, 10, 5, 0, 0, time.UTC), ClockOut},
	}
	for _, tt := range tests {
		if got := KindAt(tt.at); got != tt.want {
			t.Errorf("%v: got %v, want %v", tt.at, got, tt.want)
		}
	}
}

func TestPruneScreenshots(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	for name, age := range map[string]time.Duration{"old.png": 31 * 24 * time.Hour, "new.png": time.Hour, "old.txt": 40 * 24 * time.Hour} {
		p := dir + "/" + name
		os.WriteFile(p, nil, 0o600)
		os.Chtimes(p, now.Add(-age), now.Add(-age))
	}
	n, err := PruneScreenshots(dir, 30*24*time.Hour, now)
	if err != nil || n != 1 {
		t.Fatalf("removed %d, %v", n, err)
	}
	for name, want := range map[string]bool{"old.png": false, "new.png": true, "old.txt": true} {
		if _, err := os.Stat(dir + "/" + name); (err == nil) != want {
			t.Errorf("%s: exists=%v, want %v", name, err == nil, want)
		}
	}
}

// fakeSite imitates the pages of Mayohr and of the Microsoft login, with the
// selectors and texts that the real pages have.
type fakeSite struct {
	t   *testing.T
	key *totp.Key
	// mfa is the page that follows the password.
	mfa string

	mu      sync.Mutex
	domain  string
	user    string
	pass    string
	code    bool // a valid code arrived
	kmsi    bool // "Stay signed in?" was answered
	api     []string
	browser int
}

const testSecret = "12345678901234567890"

func (f *fakeSite) handler() http.Handler {
	page := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprintf(w, "<!doctype html><html><body>%s</body></html>", body)
		}
	}
	mux := http.NewServeMux()
	mux.Handle("GET /login", page(`<div class="btn_microsoft"><a href="/domain">Microsoft</a></div>`))
	mux.Handle("GET /domain", page(`<input class="input-div">
		<button class="submit-btn" onclick="location='/ms/user?d='+encodeURIComponent(document.querySelector('.input-div').value)">Next</button>`))
	mux.Handle("GET /ms/user", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.domain = r.URL.Query().Get("d")
		f.mu.Unlock()
		page(`<form method="post" action="/ms/user"><input id="i0116" name="login" type="email">
			<input id="idSIButton9" type="submit" value="Next"></form>`)(w, r)
	}))
	mux.HandleFunc("POST /ms/user", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.user = r.FormValue("login")
		f.mu.Unlock()
		http.Redirect(w, r, "/ms/password", http.StatusFound)
	})
	mux.Handle("GET /ms/password", page(`<form method="post" action="/ms/password"><input id="i0118" name="passwd" type="password">
		<input id="idSIButton9" type="submit" value="Sign in"></form>`))
	mux.HandleFunc("POST /ms/password", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.pass = r.FormValue("passwd")
		f.mu.Unlock()
		http.Redirect(w, r, f.mfa, http.StatusFound)
	})
	mux.Handle("GET /ms/push", page(`<div>Approve sign in request</div><a href="/ms/verify">Sign in another way</a>`))
	mux.Handle("GET /ms/push-legacy", page(`<div>Approve sign in request</div>
		<div id="idDiv_SAOTCS_HavingTrouble" onclick="location='/ms/verify'">Having trouble?</div>`))
	mux.Handle("GET /ms/verify", page(`<div>Verify your identity</div>
		<div data-value="PhoneAppNotification">Approve a request on my Microsoft Authenticator app</div>
		<div data-value="PhoneAppOTP" onclick="location='/ms/otc'">Use a verification code</div>`))
	mux.Handle("GET /ms/otc", page(`<form method="post" action="/ms/otc"><input id="idTxtBx_SAOTCC_OTC" name="otc">
		<input id="idSubmit_SAOTCC_Continue" type="submit" value="Verify"></form>`))
	mux.HandleFunc("POST /ms/otc", func(w http.ResponseWriter, r *http.Request) {
		now := time.Now()
		got := r.FormValue("otc")
		if got != f.key.Code(now) && got != f.key.Code(now.Add(-30*time.Second)) {
			http.Redirect(w, r, "/ms/otc?error=1", http.StatusFound)
			return
		}
		f.mu.Lock()
		f.code = true
		f.mu.Unlock()
		http.Redirect(w, r, "/ms/proofup", http.StatusFound)
	})
	mux.Handle("GET /ms/proofup", page(`<div>Let's keep your account secure</div>
		<a id="skipMfaRegistrationLink" href="/ms/kmsi">Skip setup</a>`))
	mux.Handle("GET /ms/kmsi", page(`<div>Stay signed in?</div><form method="post" action="/ms/kmsi">
		<input id="idBtn_Back" type="submit" value="No"></form>`))
	mux.HandleFunc("POST /ms/kmsi", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.kmsi = true
		f.mu.Unlock()
		http.SetCookie(w, &http.Cookie{Name: SessionCookieName, Value: "jwt-test", Path: "/"})
		http.Redirect(w, r, "/apollo/home", http.StatusFound)
	})
	mux.Handle("GET /apollo/home", page(`<div>Mayohr</div>`))
	mux.Handle("GET /punch-page", page(`<button class="checkIn-window-button-work" onclick="
			var d = document.createElement('div');
			d.className = 'v3-confirm-buttons';
			d.innerHTML = '<button class=&quot;button filled buttonText&quot; onclick=&quot;fetch(\'/browser-punch\', {method: \'POST\'})&quot;>確定</button>';
			document.body.appendChild(d);">上班</button>`))
	mux.HandleFunc("POST /browser-punch", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.browser++
		f.mu.Unlock()
	})
	mux.HandleFunc("POST /api/punch", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		ck, err := r.Cookie(SessionCookieName)
		if err != nil || ck.Value != "jwt-test" || r.Header.Get("FunctionCode") != "PunchCard" {
			http.Error(w, `{"Error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		f.mu.Lock()
		f.api = append(f.api, string(body))
		f.mu.Unlock()
		json.NewEncoder(w).Encode(map[string]any{"Data": map[string]any{"isSuccess": true}})
	})
	return mux
}

func findChrome(t *testing.T) string {
	if p := os.Getenv("CHROME_PATH"); p != "" {
		return p
	}
	for _, name := range []string{"google-chrome", "chromium", "chromium-browser", "chrome"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	if home, err := os.UserCacheDir(); err == nil {
		if v, err := os.ReadFile(home + "/mayohr-auto-punch/chrome/current"); err == nil {
			p := home + "/mayohr-auto-punch/chrome/" + strings.TrimSpace(string(v)) + "/chrome-linux64/chrome"
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	t.Skip("no Chrome: set CHROME_PATH, or run 'mayohr-punch install-browser'")
	return ""
}

func TestLoginAndPunchAgainstAFakeSite(t *testing.T) {
	if testing.Short() {
		t.Skip("starts Chrome")
	}
	chrome := findChrome(t)
	key, err := totp.Parse("otpauth://totp/test?secret=" + base32.StdEncoding.EncodeToString([]byte(testSecret)))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("sign in another way", func(t *testing.T) { testFlow(t, chrome, key, "/ms/push", true) })
	t.Run("legacy push page", func(t *testing.T) { testFlow(t, chrome, key, "/ms/push-legacy", true) })
	t.Run("list of methods", func(t *testing.T) { testFlow(t, chrome, key, "/ms/verify", false) })
	t.Run("code page at once", func(t *testing.T) { testFlow(t, chrome, key, "/ms/otc", false) })
}

func testFlow(t *testing.T, chrome string, key *totp.Key, mfa string, switchShot bool) {
	site := &fakeSite{t: t, key: key, mfa: mfa}
	srv := httptest.NewServer(site.handler())
	defer srv.Close()

	shots := t.TempDir()
	c := New(Options{
		Headless:      true,
		ChromePath:    chrome,
		Domain:        "example.com",
		Username:      "user@example.com",
		Password:      `p@ss "word"`,
		TOTP:          key,
		ScreenshotDir: shots,
		Step:          50 * time.Millisecond,
		Logger:        slog.New(slog.NewTextHandler(testWriter{t}, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Endpoints: &Endpoints{
			Login:          srv.URL + "/login",
			PunchPage:      srv.URL + "/punch-page",
			PunchAPI:       srv.URL + "/api/punch",
			Apollo:         srv.URL,
			MicrosoftLogin: "/ms/",
		},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	if err := c.Login(ctx); err != nil {
		t.Fatal(err)
	}
	site.mu.Lock()
	if site.domain != "example.com" || site.user != "user@example.com" || site.pass != `p@ss "word"` || !site.code || !site.kmsi {
		t.Errorf("the site saw domain=%q user=%q pass=%q code=%v kmsi=%v", site.domain, site.user, site.pass, site.code, site.kmsi)
	}
	site.mu.Unlock()

	cookie, err := c.SessionCookie(ctx)
	if err != nil || cookie != "jwt-test" {
		t.Fatalf("SessionCookie: %q, %v", cookie, err)
	}

	answer, err := c.PunchByAPI(ctx, ClockOut, "")
	if err != nil || !strings.Contains(answer, "isSuccess") {
		t.Fatalf("PunchByAPI: %q, %v", answer, err)
	}
	if _, err := c.PunchByAPI(ctx, ClockIn, "wrong-cookie"); err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("PunchByAPI with a bad cookie: %v", err)
	}

	if err := c.Punch(ctx); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		site.mu.Lock()
		n := site.browser
		site.mu.Unlock()
		if n == 1 || time.Now().After(deadline) {
			if n != 1 {
				t.Errorf("the browser punched %d times, want 1", n)
			}
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	site.mu.Lock()
	if len(site.api) != 1 || site.api[0] != `{"AttendanceType":2,"IsOverride":true}` {
		t.Errorf("API bodies %q", site.api)
	}
	site.mu.Unlock()

	// The switch from the push page takes a screenshot, as version 1 did.
	entries, _ := os.ReadDir(shots)
	if switchShot {
		if len(entries) != 1 || !strings.HasSuffix(entries[0].Name(), "_mfa-switch.png") {
			t.Errorf("screenshots %v", entries)
		}
	} else if len(entries) != 0 {
		t.Errorf("screenshots %v", entries)
	}
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}
