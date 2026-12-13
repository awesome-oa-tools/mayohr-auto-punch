// Package mayohr signs in to Mayohr through Microsoft single sign-on with a
// headless Chrome, and punches in or out.
//
// A punch uses the HTTP API of Mayohr with the session cookie of the login,
// and Punch clicks the button of the web page when the API fails:
//
//	c := mayohr.New(mayohr.Options{Domain: ..., Username: ..., Password: ..., TOTP: key})
//	if err := c.Start(ctx); err != nil { ... }
//	defer c.Close()
//	if err := c.Login(ctx); err != nil { ... }
//	if _, err := c.PunchByAPI(ctx, mayohr.KindAt(time.Now()), ""); err != nil {
//		err = c.Punch(ctx)
//	}
package mayohr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"

	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/pkg/totp"
)

// SessionCookieName is the cookie of a Mayohr login.
const SessionCookieName = "__ModuleSessionCookie"

// Endpoints are the addresses that a Client uses.
type Endpoints struct {
	// Login is the login page of Mayohr.
	Login string
	// PunchPage is the page with the punch button.
	PunchPage string
	// PunchAPI is the API that punches.
	PunchAPI string
	// Apollo is the origin of the session cookie.
	Apollo string
	// MicrosoftLogin is in the URL of every page of the Microsoft login.
	MicrosoftLogin string
}

// DefaultEndpoints are the endpoints of Mayohr and Microsoft.
var DefaultEndpoints = Endpoints{
	Login:          "https://asiaauth.mayohr.com/HRM/Account/Login",
	PunchPage:      "https://apollo.mayohr.com/ta?id=webpunch",
	PunchAPI:       "https://apollo.mayohr.com/backend/pt/api/checkIn/punch/web",
	Apollo:         "https://apollo.mayohr.com",
	MicrosoftLogin: "login.microsoftonline.com",
}

// Taipei is the time zone that decides between punching in and out.
var Taipei = time.FixedZone("Asia/Taipei", 8*60*60)

// Kind is punching in or punching out.
type Kind int

const (
	ClockIn  Kind = 1 // 上班
	ClockOut Kind = 2 // 下班
)

// KindAt is ClockIn before noon in Taipei and ClockOut after it, as in
// version 1.
func KindAt(t time.Time) Kind {
	if t.In(Taipei).Hour() < 12 {
		return ClockIn
	}
	return ClockOut
}

func (k Kind) String() string {
	if k == ClockIn {
		return "上班"
	}
	return "下班"
}

// Options configure a Client.
type Options struct {
	// Headless runs Chrome without a window.
	Headless bool
	// ChromePath is the browser to run. Empty means the first Chrome or
	// Chromium that chromedp finds.
	ChromePath string

	// Domain is the company domain that the Mayohr login page can ask for.
	Domain string
	// Username and Password are the Microsoft account.
	Username string
	Password string
	// TOTP makes the codes of the Microsoft multi-factor authentication.
	TOTP *totp.Key

	// ScreenshotDir keeps a screenshot of each step that fails. Empty turns
	// the screenshots off.
	ScreenshotDir string

	Logger     *slog.Logger
	HTTPClient *http.Client
	// Step is the pause between the steps of the login, 500 ms by default.
	// The pages need it between typing and clicking.
	Step time.Duration
	// Now is time.Now unless set, for the tests.
	Now func() time.Time
	// Endpoints are DefaultEndpoints unless set, for the tests.
	Endpoints *Endpoints
}

// Client drives one Chrome. It is not safe for concurrent use.
type Client struct {
	opts   Options
	log    *slog.Logger
	ep     Endpoints
	ctx    context.Context // the chromedp context of the tab
	cancel context.CancelFunc
}

// New returns a Client. Start runs the browser.
func New(opts Options) *Client {
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	if opts.Step == 0 {
		opts.Step = 500 * time.Millisecond
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{Timeout: 30 * time.Second}
	}
	if opts.Endpoints == nil {
		opts.Endpoints = &DefaultEndpoints
	}
	return &Client{opts: opts, log: opts.Logger, ep: *opts.Endpoints}
}

// Start runs Chrome with a new, empty profile. The browser lives until Close,
// or until ctx ends.
func (c *Client) Start(ctx context.Context) error {
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		// Chrome's sandbox needs user namespaces, which containers and
		// Ubuntu 24.04 (through AppArmor) deny to an unprivileged process.
		chromedp.NoSandbox,
		chromedp.Flag("disable-setuid-sandbox", true),
		chromedp.DisableGPU,
		chromedp.Flag("disable-software-rasterizer", true),
		chromedp.WindowSize(1920, 1080),
	)
	if c.opts.ChromePath != "" {
		opts = append(opts, chromedp.ExecPath(c.opts.ChromePath))
	}
	if !c.opts.Headless {
		opts = append(opts, chromedp.VisibleWindow)
	}

	allocCtx, cancelAlloc := chromedp.NewExecAllocator(ctx, opts...)
	debugf := func(format string, args ...any) { c.log.Debug(fmt.Sprintf(format, args...), "source", "chromedp") }
	tabCtx, cancelTab := chromedp.NewContext(allocCtx,
		chromedp.WithLogf(debugf), chromedp.WithErrorf(debugf), chromedp.WithDebugf(func(string, ...any) {}))
	if err := chromedp.Do(tabCtx); err != nil {
		cancelTab()
		cancelAlloc()
		return fmt.Errorf("start Chrome: %w", err)
	}
	c.ctx = tabCtx
	c.cancel = func() {
		cancelTab()
		cancelAlloc()
	}
	return nil
}

// Close stops the browser and removes its profile.
func (c *Client) Close() {
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
}

// Context is the chromedp context of the tab, for actions of the caller.
func (c *Client) Context() context.Context { return c.ctx }

// Login signs in to Mayohr through Microsoft, and waits for the session
// cookie that PunchByAPI needs.
func (c *Client) Login(ctx context.Context) error {
	if c.ctx == nil {
		return errors.New("the browser is not started")
	}
	if err := c.login(ctx); err != nil {
		c.Screenshot(ctx, "login-failed")
		return fmt.Errorf("登入失敗: %w", err)
	}
	return nil
}

func (c *Client) login(ctx context.Context) error {
	c.log.Info("前往 Mayohr 登入頁")
	if err := c.do(ctx, time.Minute, chromedp.Navigate(c.ep.Login)); err != nil {
		return fmt.Errorf("open the login page: %w", err)
	}
	if err := c.do(ctx, 30*time.Second, chromedp.Click(chromedp.CSS(".btn_microsoft>a"))); err != nil {
		return fmt.Errorf("click the Microsoft login button: %w", err)
	}

	// The next page asks for the company domain, or is Microsoft's already.
	c.pause(ctx, 1)
	page, err := c.waitFirst(ctx, 30*time.Second,
		check{"domain", exists("input.input-div")},
		check{"microsoft", exists("input#i0116")},
	)
	if err != nil {
		return err
	}
	if page == "domain" {
		if c.opts.Domain == "" {
			return errors.New("the login page asks for the company domain, and MS_DOMAIN is not set")
		}
		c.log.Info("輸入公司網域")
		if err := c.do(ctx, 30*time.Second,
			chromedp.SendKeys(chromedp.CSS("input.input-div"), c.opts.Domain),
			chromedp.Click(chromedp.CSS("button.submit-btn")),
		); err != nil {
			return fmt.Errorf("submit the domain: %w", err)
		}
		c.pause(ctx, 1)
		if err := c.do(ctx, 30*time.Second, chromedp.WaitReady(chromedp.CSS("input#i0116"))); err != nil {
			return fmt.Errorf("wait for the Microsoft login page: %w", err)
		}
	}

	c.log.Info("輸入 Microsoft 帳號")
	if err := c.do(ctx, 30*time.Second, chromedp.Click(chromedp.CSS("input#i0116"))); err != nil {
		return fmt.Errorf("the username field: %w", err)
	}
	c.pause(ctx, 1)
	if err := c.do(ctx, 30*time.Second,
		chromedp.SendKeys(chromedp.CSS("input#i0116"), c.opts.Username),
		chromedp.Click(chromedp.CSS("input#idSIButton9")),
	); err != nil {
		return fmt.Errorf("submit the username: %w", err)
	}

	c.pause(ctx, 4)
	c.log.Info("輸入 Microsoft 密碼")
	if err := c.do(ctx, 30*time.Second,
		chromedp.WaitReady(chromedp.CSS("input#i0118")),
		chromedp.Click(chromedp.CSS("input#i0118")),
	); err != nil {
		return fmt.Errorf("the password field: %w", err)
	}
	c.pause(ctx, 1)
	if err := c.do(ctx, 30*time.Second,
		chromedp.SendKeys(chromedp.CSS("input#i0118"), c.opts.Password),
		chromedp.Click(chromedp.CSS("input#idSIButton9")),
	); err != nil {
		return fmt.Errorf("submit the password: %w", err)
	}

	c.pause(ctx, 4)
	if err := c.verifyTOTP(ctx); err != nil {
		return err
	}

	c.pause(ctx, 4)
	c.handlePostLoginPrompts(ctx)
	c.waitForSession(ctx, 30*time.Second)
	return nil
}

// otcInput matches the field of the code, in the old and the new design of the
// Microsoft page.
const otcInput = "#idTxtBx_SAOTCC_OTC, input[name='otc']"

// verifyTOTP gets to the page that asks for a code from the authenticator app,
// and enters the code.
func (c *Client) verifyTOTP(ctx context.Context) error {
	if c.opts.TOTP == nil {
		return errors.New("no TOTP secret")
	}
	mfa, err := c.waitFirst(ctx, 30*time.Second,
		// A: the Authenticator push page ("Approve sign in request"), which
		// must switch to another method.
		check{"push", exists("#idDiv_SAOTCS_HavingTrouble")},
		// A2: the newer "Sign in another way" link, by id or by its text.
		check{"signInAnotherWay", exists("#signInAnotherWay")},
		check{"signInAnotherWay", linkHas("Sign in another way")},
		// B: the list of methods ("Verify your identity").
		check{"choose", bodyHas("Verify your identity")},
		// C: the code page itself, when the account defaults to codes.
		check{"otc", exists(otcInput)},
	)
	if err != nil {
		return fmt.Errorf("the multi-factor page: %w", err)
	}
	c.log.Info("MFA 頁面類型", "type", mfa)

	switch mfa {
	case "push", "signInAnotherWay":
		clicked, err := eval[*string](ctx, c, switchMethodJS)
		if err != nil {
			return fmt.Errorf("switch the verification method: %w", err)
		}
		c.log.Info("點擊切換驗證方式", "link", deref(clicked))
		c.pause(ctx, 2)
		c.Screenshot(ctx, "mfa-switch")

		if _, err := c.waitFirst(ctx, 15*time.Second,
			check{"verify", bodyHas("驗證身分識別") + " || " + bodyHas("Verify your identity")},
		); err != nil {
			return fmt.Errorf("the list of verification methods: %w", err)
		}
		c.pause(ctx, 1)
		selected, err := eval[*string](ctx, c, chooseCodeJS)
		if err != nil {
			return fmt.Errorf("choose the verification code: %w", err)
		}
		c.log.Info("選擇的驗證方式", "method", deref(selected))
	case "choose":
		if _, err := eval[chromedp.Void](ctx, c, chooseCodeOnListJS); err != nil {
			return fmt.Errorf("choose the verification code: %w", err)
		}
	}

	c.pause(ctx, 2)
	field, err := c.waitFirst(ctx, 15*time.Second,
		check{"#idTxtBx_SAOTCC_OTC", exists("#idTxtBx_SAOTCC_OTC")},
		check{"input[name='otc']", exists("input[name='otc']")},
	)
	if err != nil {
		return fmt.Errorf("the code field: %w", err)
	}

	// Make the code last: a code that expires between typing and the
	// answer of the server fails the login.
	now := c.opts.Now()
	if left := c.opts.TOTP.Remaining(now); left < 5*time.Second {
		c.log.Info("等待下一組驗證碼", "wait", left.Round(time.Second))
		if err := sleep(ctx, left+500*time.Millisecond); err != nil {
			return err
		}
		now = c.opts.Now()
	}
	code := c.opts.TOTP.Code(now)
	if err := c.do(ctx, 30*time.Second, chromedp.SendKeys(chromedp.CSS(field), code)); err != nil {
		return fmt.Errorf("type the code: %w", err)
	}

	submit := "input#idSubmit_SAOTCC_Continue"
	if ok, _ := eval[bool](ctx, c, exists(submit)); ok {
		err = c.do(ctx, 30*time.Second, chromedp.Click(chromedp.CSS(submit)))
	} else {
		err = c.do(ctx, 30*time.Second, chromedp.SendKeys(chromedp.CSS(field), "\r"))
	}
	if err != nil {
		return fmt.Errorf("submit the code: %w", err)
	}
	c.log.Info("已送出驗證碼")
	return nil
}

// handlePostLoginPrompts gets past the pages that Microsoft can show after the
// code and before it returns to Mayohr. Two are known, and either can come,
// in either order:
//  1. "Let's keep your account secure", which asks to register another method:
//     Not now.
//  2. "Stay signed in?": No.
func (c *Client) handlePostLoginPrompts(ctx context.Context) {
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		// Off the Microsoft login site, the prompts are done.
		if u, err := c.location(ctx); err == nil && !strings.Contains(u, c.ep.MicrosoftLogin) {
			return
		}

		handled, err := eval[*string](ctx, c, postLoginPromptsJS)
		if err != nil || handled == nil {
			// The page can be navigating, and then evaluation fails: try again.
			c.pause(ctx, 1)
			continue
		}
		c.log.Info("處理登入攔截頁", "prompt", *handled)
		c.waitNavigation(ctx, 30*time.Second)
	}
	if ctx.Err() != nil {
		return
	}
	c.log.Warn("等待離開微軟登入頁逾時")
	c.Screenshot(ctx, "login-prompt-stuck")
}

// waitNavigation waits until the document that set the marker of
// postLoginPromptsJS is gone.
func (c *Client) waitNavigation(ctx context.Context, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		marked, err := eval[bool](ctx, c, "window.__mayohrPrompt === true")
		if err == nil && !marked {
			return
		}
		sleep(ctx, 250*time.Millisecond)
	}
}

// waitForSession waits until single sign-on returns to Mayohr and sets the
// session cookie that PunchByAPI needs.
func (c *Client) waitForSession(ctx context.Context, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		if cookie, err := c.SessionCookie(ctx); err == nil && cookie != "" {
			c.log.Info("已取得 Mayohr session")
			return
		}
		c.pause(ctx, 1)
	}
	c.log.Warn("等待 Mayohr session cookie 逾時，改由後續流程處理")
}

// SessionCookie returns the session cookie of Mayohr (a JWT that lasts seven
// days), or "" when the browser has none.
func (c *Client) SessionCookie(ctx context.Context) (string, error) {
	if c.ctx == nil {
		return "", errors.New("the browser is not started")
	}
	bctx, cancel := c.bind(ctx, 10*time.Second)
	defer cancel()
	res, err := chromedp.Call(bctx, network.GetCookies, network.GetCookiesParams{URLs: []string{c.ep.Apollo}})
	if err != nil {
		return "", err
	}
	for _, ck := range res.Cookies {
		if ck.Name == SessionCookieName {
			return ck.Value, nil
		}
	}
	return "", nil
}

// Punch clicks the punch button of the web page. It is the fallback of
// PunchByAPI.
func (c *Client) Punch(ctx context.Context) error {
	if c.ctx == nil {
		return errors.New("the browser is not started")
	}
	if err := c.punch(ctx); err != nil {
		c.Screenshot(ctx, "punch-failed")
		return fmt.Errorf("瀏覽器打卡失敗: %w", err)
	}
	return nil
}

func (c *Client) punch(ctx context.Context) error {
	c.pause(ctx, 4)
	if err := c.do(ctx, time.Minute, chromedp.Navigate(c.ep.PunchPage)); err != nil {
		return fmt.Errorf("open the punch page: %w", err)
	}
	c.pause(ctx, 2)
	if err := c.do(ctx, 30*time.Second, chromedp.Click(chromedp.CSS("button.checkIn-window-button-work"))); err != nil {
		return fmt.Errorf("click the punch button: %w", err)
	}

	// "已存在下班打卡紀錄，是否覆蓋該筆打卡紀錄？"
	const confirm = "div.v3-confirm-buttons>button.button.filled.buttonText"
	c.pause(ctx, 2)
	if ok, _ := eval[bool](ctx, c, exists(confirm)); ok {
		c.pause(ctx, 2)
		if err := c.do(ctx, 30*time.Second, chromedp.Click(chromedp.CSS(confirm))); err != nil {
			return fmt.Errorf("confirm the overwrite: %w", err)
		}
	}
	return nil
}

// PunchByAPI punches through the HTTP API of Mayohr, with no browser. With an
// empty sessionCookie, it takes the cookie of the browser's login. It returns
// the body of the answer.
func (c *Client) PunchByAPI(ctx context.Context, kind Kind, sessionCookie string) (string, error) {
	if sessionCookie == "" && c.ctx != nil {
		sessionCookie, _ = c.SessionCookie(ctx)
	}
	if sessionCookie == "" {
		return "", errors.New("no session cookie: log in first")
	}

	body := `{"AttendanceType":1,"IsOverride":false}`
	if kind == ClockOut {
		body = `{"AttendanceType":2,"IsOverride":true}`
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.ep.PunchAPI, strings.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("ActionCode", "Default")
	req.Header.Set("FunctionCode", "PunchCard")
	req.Header.Set("Cookie", SessionCookieName+"="+sessionCookie)
	req.Header.Set("Origin", c.ep.Apollo)
	req.Header.Set("Referer", c.ep.PunchPage)

	resp, err := c.opts.HTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("打卡 API 呼叫失敗: %w", err)
	}
	defer resp.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode/100 != 2 {
		return string(answer), fmt.Errorf("打卡 API 回傳 HTTP %d: %s", resp.StatusCode, truncate(string(answer), 300))
	}
	return string(answer), nil
}

// Screenshot saves a full-page PNG of the tab as <time>_<step>.png in the
// screenshot directory, and returns its path. It logs a failure and returns "",
// because a screenshot only helps to find the cause of another error.
func (c *Client) Screenshot(ctx context.Context, step string) string {
	if c.opts.ScreenshotDir == "" || c.ctx == nil || ctx.Err() != nil {
		return ""
	}
	bctx, cancel := c.bind(ctx, 20*time.Second)
	defer cancel()
	png, err := chromedp.Run(bctx, chromedp.FullScreenshot(100))
	if err == nil {
		err = os.MkdirAll(c.opts.ScreenshotDir, 0o700)
	}
	file := filepath.Join(c.opts.ScreenshotDir, strings.Replace(c.opts.Now().UTC().Format("2006-01-02T15-04-05.000Z"), ".", "-", 1)+"_"+step+".png")
	if err == nil {
		err = os.WriteFile(file, png, 0o600)
	}
	if err != nil {
		c.log.Warn("截圖失敗", "step", step, "err", err)
		return ""
	}
	c.log.Info("截圖已儲存", "file", file)
	return file
}

// PruneScreenshots removes the screenshots that are older than maxAge.
func PruneScreenshots(dir string, maxAge time.Duration, now time.Time) (int, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".png") {
			continue
		}
		info, err := e.Info()
		if err != nil || now.Sub(info.ModTime()) <= maxAge {
			continue
		}
		if os.Remove(filepath.Join(dir, e.Name())) == nil {
			n++
		}
	}
	return n, nil
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func deref(s *string) string {
	if s == nil {
		return "(none)"
	}
	return *s
}
