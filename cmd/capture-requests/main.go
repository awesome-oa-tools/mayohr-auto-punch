// Command capture-requests records the HTTP requests and responses of a login,
// and with -punch of a punch through the web page, into a JSON file. It is a
// tool to study the pages of Mayohr and Microsoft when they change, as
// src/bin/capture-requests.ts was in version 1.
//
// The file holds cookies and tokens of the session: keep it to yourself. The
// password in a request body is masked.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/chromedp"

	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/internal/browser"
	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/internal/config"
	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/internal/secret"
	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/pkg/mayohr"
	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/pkg/totp"
)

type captured struct {
	Index           int               `json:"index"`
	Timestamp       string            `json:"timestamp"`
	Phase           string            `json:"phase"`
	Method          string            `json:"method"`
	URL             string            `json:"url"`
	RequestHeaders  map[string]string `json:"requestHeaders"`
	RequestBody     string            `json:"requestBody,omitempty"`
	Status          int64             `json:"status,omitempty"`
	ResponseHeaders map[string]string `json:"responseHeaders,omitempty"`
	ResponseBody    string            `json:"responseBody,omitempty"`
	MimeType        string            `json:"mimeType,omitempty"`
}

type recorder struct {
	mu    sync.Mutex
	phase string
	all   []captured
}

func (r *recorder) setPhase(p string) {
	r.mu.Lock()
	r.phase = p
	r.mu.Unlock()
}

func main() {
	os.Exit(run())
}

func run() int {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if _, err := config.LoadDotEnv(config.DotEnvFiles()...); err != nil {
		log.Warn("讀取 .env 失敗", "err", err)
	}
	cfg := config.FromEnv()

	out := flag.String("out", "captured-requests.json", "the file to write")
	punch := flag.Bool("punch", false, "also punch through the web page, which records a real punch")
	headless := flag.Bool("headless", cfg.Headless, "run Chrome without a window (HEADLESS)")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	secrets := &secret.Resolver{}
	password, err := secrets.Get(ctx, config.MSPassword.Env, config.MSPassword.Item)
	if err != nil {
		log.Error("讀取密碼失敗", "err", err)
		return 1
	}
	rawKey, err := secrets.Get(ctx, config.MSTOTPSecret.Env, config.MSTOTPSecret.Item)
	if err != nil {
		log.Error("讀取 TOTP secret 失敗", "err", err)
		return 1
	}
	key, err := totp.Parse(rawKey)
	if err != nil {
		log.Error("TOTP secret 無效", "err", err)
		return 1
	}
	chrome, err := browser.Find(cfg.ChromePath, browser.Dir())
	if err != nil {
		log.Error("找不到瀏覽器", "err", err)
		return 1
	}

	c := mayohr.New(mayohr.Options{
		Headless:      *headless,
		ChromePath:    chrome,
		Domain:        cfg.MSDomain,
		Username:      cfg.MSUsername,
		Password:      password,
		TOTP:          key,
		ScreenshotDir: cfg.ScreenshotDir,
		Logger:        log,
	})
	if err := c.Start(ctx); err != nil {
		log.Error("初始化失敗", "err", err)
		return 1
	}
	defer c.Close()

	rec := &recorder{phase: "init"}
	tab := c.Context()
	// Subscribe before Fetch.enable, so that no paused request is missed.
	events := chromedp.Events(tab, fetch.RequestPaused)
	if _, err := chromedp.Call(tab, fetch.Enable, fetch.EnableParams{
		Patterns: []*fetch.RequestPattern{{URLPattern: "*", RequestStage: fetch.RequestStageResponse}},
	}); err != nil {
		log.Error("Fetch.enable 失敗", "err", err)
		return 1
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ev, err := range events {
			if err != nil {
				return
			}
			rec.handle(tab, ev)
		}
	}()

	log.Info("=== 開始側錄 ===")
	rec.setPhase("login")
	runErr := c.Login(ctx)
	if runErr == nil && *punch {
		log.Info("登入成功")
		rec.setPhase("punch")
		runErr = c.Punch(ctx)
	}
	if runErr == nil {
		log.Info("等待 5 秒收集剩餘 request")
		time.Sleep(5 * time.Second)
	}
	chromedp.Call(tab, fetch.Disable, cdp.Empty{})

	rec.mu.Lock()
	all := slices.Clone(rec.all)
	rec.mu.Unlock()

	file := *out
	if runErr != nil {
		log.Error("側錄過程發生錯誤", "err", runErr)
		file = strings.TrimSuffix(file, ".json") + "-partial.json"
	}
	kept := sanitize(important(all))
	b, _ := json.MarshalIndent(kept, "", "  ")
	if err := os.WriteFile(file, b, 0o600); err != nil {
		log.Error("寫入失敗", "err", err)
		return 1
	}
	log.Info("側錄完成（已過濾靜態資源）", "requests", len(kept), "file", file)
	summarize(kept)
	if runErr != nil {
		return 1
	}
	return 0
}

// handle records one paused response and lets it go on.
func (r *recorder) handle(tab context.Context, ev fetch.EventRequestPaused) {
	r.mu.Lock()
	entry := captured{
		Index:          len(r.all),
		Timestamp:      time.Now().UTC().Format(time.RFC3339Nano),
		Phase:          r.phase,
		Method:         ev.Request.Method,
		URL:            ev.Request.URL,
		RequestHeaders: headerMap(ev.Request.Headers),
		Status:         ev.ResponseStatusCode,
	}
	r.mu.Unlock()

	var body []byte
	for _, e := range ev.Request.PostDataEntries {
		body = append(body, e.Bytes...)
	}
	entry.RequestBody = string(body)

	contentType := ""
	if len(ev.ResponseHeaders) > 0 {
		entry.ResponseHeaders = map[string]string{}
		for _, h := range ev.ResponseHeaders {
			entry.ResponseHeaders[h.Name] = h.Value
			if strings.EqualFold(h.Name, "content-type") {
				contentType = strings.ToLower(h.Value)
			}
		}
	}
	textual := false
	for _, t := range []string{"json", "html", "text/plain", "form", "xml"} {
		textual = textual || strings.Contains(contentType, t)
	}
	if textual && ev.ResponseStatusCode != 0 {
		if res, err := chromedp.Call(tab, fetch.GetResponseBody, fetch.GetResponseBodyParams{RequestID: ev.RequestID}); err == nil {
			entry.ResponseBody = string(res.Body)
			entry.MimeType = contentType
			if strings.Contains(contentType, "html") && len(entry.ResponseBody) > 5000 {
				entry.ResponseBody = entry.ResponseBody[:5000] + "\n... [TRUNCATED]"
			}
		}
	}

	r.mu.Lock()
	r.all = append(r.all, entry)
	r.mu.Unlock()

	if _, err := chromedp.Call(tab, fetch.ContinueResponse, fetch.ContinueResponseParams{RequestID: ev.RequestID}); err != nil {
		chromedp.Call(tab, fetch.ContinueRequest, fetch.ContinueRequestParams{RequestID: ev.RequestID})
	}
}

func headerMap(h map[string]any) map[string]string {
	m := make(map[string]string, len(h))
	for k, v := range h {
		m[k] = fmt.Sprint(v)
	}
	return m
}

// important leaves out static files and analytics.
func important(all []captured) []captured {
	statics := []string{".png", ".jpg", ".gif", ".svg", ".ico", ".woff", ".woff2", ".ttf", ".css", ".js"}
	noise := []string{"fonts.googleapis", "googletagmanager", "google-analytics", "applicationinsights",
		"/favicon", "browser-signal", "telemetry", "ppsecure"}
	var kept []captured
	for _, r := range all {
		u := strings.ToLower(r.URL)
		path, _, _ := strings.Cut(u, "?")
		if slices.ContainsFunc(statics, func(ext string) bool { return strings.HasSuffix(path, ext) }) {
			continue
		}
		if slices.ContainsFunc(noise, func(n string) bool { return strings.Contains(u, n) }) {
			continue
		}
		kept = append(kept, r)
	}
	return kept
}

var (
	formPassword = regexp.MustCompile(`passwd=[^&]*`)
	jsonPassword = regexp.MustCompile(`"passwd":"[^"]*"`)
)

// sanitize masks the password in the request bodies.
func sanitize(all []captured) []captured {
	for i := range all {
		all[i].RequestBody = formPassword.ReplaceAllString(all[i].RequestBody, "passwd=***REDACTED***")
		all[i].RequestBody = jsonPassword.ReplaceAllString(all[i].RequestBody, `"passwd":"***REDACTED***"`)
	}
	return all
}

func summarize(all []captured) {
	var phases []string
	for _, r := range all {
		if !slices.Contains(phases, r.Phase) {
			phases = append(phases, r.Phase)
		}
	}
	for _, p := range phases {
		fmt.Printf("[%s]\n", p)
		for _, r := range all {
			if r.Phase != p {
				continue
			}
			status := "---"
			if r.Status != 0 {
				status = fmt.Sprint(r.Status)
			}
			u := r.URL
			if len(u) > 120 {
				u = u[:120]
			}
			extra := ""
			if r.RequestBody != "" {
				extra = fmt.Sprintf(" (body: %d bytes)", len(r.RequestBody))
			}
			fmt.Printf("  %-6s %s %s%s\n", r.Method, status, u, extra)
		}
	}
}
