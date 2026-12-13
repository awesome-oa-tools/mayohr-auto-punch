package mayohr

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
)

// bind returns a context of the tab that ends after timeout, or when ctx ends.
// The browser lives on: the context of Start owns it.
func (c *Client) bind(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	bctx, cancel := context.WithTimeout(c.ctx, timeout)
	stop := context.AfterFunc(ctx, cancel)
	return bctx, func() {
		stop()
		cancel()
	}
}

// do runs the steps in the tab, and gives up after timeout.
func (c *Client) do(ctx context.Context, timeout time.Duration, steps ...chromedp.Action[chromedp.Void]) error {
	bctx, cancel := c.bind(ctx, timeout)
	defer cancel()
	return chromedp.Do(bctx, steps...)
}

// eval runs a JavaScript expression in the page and decodes its value.
func eval[T any](ctx context.Context, c *Client, js string) (T, error) {
	bctx, cancel := c.bind(ctx, 10*time.Second)
	defer cancel()
	return chromedp.Run(bctx, chromedp.Evaluate[T](js))
}

func (c *Client) location(ctx context.Context) (string, error) {
	bctx, cancel := c.bind(ctx, 5*time.Second)
	defer cancel()
	return chromedp.Run(bctx, chromedp.Location())
}

// pause waits n steps, as the delays of version 1 did.
func (c *Client) pause(ctx context.Context, n int) {
	sleep(ctx, time.Duration(n)*c.opts.Step)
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

// check is one page that waitFirst waits for: a name and a JavaScript
// condition.
type check struct {
	name string
	js   string
}

// waitFirst waits until one of the conditions holds, and returns its name.
// When several hold, the first one in the list wins. It is the
// Promise.race of version 1, and it survives the navigations of the login,
// which make an evaluation fail for a moment.
func (c *Client) waitFirst(ctx context.Context, timeout time.Duration, checks ...check) (string, error) {
	var b strings.Builder
	b.WriteString("(() => {\n")
	for i, ch := range checks {
		fmt.Fprintf(&b, "  try { if (%s) return %d; } catch (e) {}\n", ch.js, i)
	}
	b.WriteString("  return -1;\n})()")
	expr := b.String()

	deadline := time.Now().Add(timeout)
	for {
		i, err := eval[int](ctx, c, expr)
		if err == nil && i >= 0 && i < len(checks) {
			return checks[i].name, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if time.Now().After(deadline) {
			names := make([]string, len(checks))
			for i, ch := range checks {
				names[i] = ch.name
			}
			return "", fmt.Errorf("none of [%s] appeared in %v", strings.Join(names, ", "), timeout)
		}
		sleep(ctx, 250*time.Millisecond)
	}
}

// jsString quotes s as a JavaScript string literal.
func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func exists(selector string) string {
	return "document.querySelector(" + jsString(selector) + ") !== null"
}

func bodyHas(text string) string {
	return "((document.body && document.body.innerText) || '').includes(" + jsString(text) + ")"
}

func linkHas(text string) string {
	return "Array.from(document.querySelectorAll('a')).some((a) => (a.textContent || '').includes(" + jsString(text) + "))"
}

// switchMethodJS leaves the Authenticator push page: it clicks "I can't use my
// app right now" or "Sign in another way", and returns the text it clicked.
const switchMethodJS = `(() => {
  const links = Array.from(document.querySelectorAll("a"));
  const cantUseApp = links.find((a) =>
    (a.textContent || "").includes("我目前無法使用我的 Outlook 行動裝置應用程式") ||
    (a.textContent || "").includes("I can't use my Microsoft Authenticator app") ||
    (a.textContent || "").includes("I can't use my Outlook mobile app right now") ||
    (a.textContent || "").includes("Sign in another way")
  );
  if (cantUseApp) { cantUseApp.click(); return (cantUseApp.textContent || "").trim(); }
  // The old design has a button.
  const btn = document.querySelector("#idDiv_SAOTCS_HavingTrouble");
  if (btn) { btn.click(); return "button"; }
  return null;
})()`

// chooseCodeJS picks "Use a verification code" in the list of methods, and
// returns the text it clicked.
const chooseCodeJS = `(() => {
  const all = Array.from(document.querySelectorAll("div[data-value], a, button"));
  const otp = all.find((el) =>
    (el.textContent || "").includes("使用驗證碼") ||
    (el.textContent || "").includes("verification code") ||
    (el.textContent || "").includes("Use a code")
  );
  if (otp) { otp.click(); return (otp.textContent || "").trim(); }
  // The old design: the list of proofs.
  const proof = document.querySelector("#idDiv_SAOTCS_Proofs>div:nth-child(2)>div");
  if (proof) { proof.click(); return "legacy-proof"; }
  return null;
})()`

// chooseCodeOnListJS picks the code on the "Verify your identity" page.
const chooseCodeOnListJS = `(() => {
  const divs = Array.from(document.querySelectorAll("div[data-value]"));
  const otp = divs.find((d) => (d.textContent || "").includes("verification code"));
  if (otp) otp.click();
})()`

// postLoginPromptsJS answers one prompt of Microsoft after the code, and
// returns its name, or null when the page is none of them. It marks the
// document before it clicks, so that waitNavigation can see the next one.
const postLoginPromptsJS = `(() => {
  const text = (document.body && document.body.innerText) || "";
  const labelOf = (el) => (el.value || el.textContent || "").trim();
  const candidates = () => Array.from(document.querySelectorAll("a, button, input[type=button], input[type=submit]"));
  const click = (el) => { window.__mayohrPrompt = true; el.click(); return true; };
  const clickIncluding = (keywords) => {
    const el = candidates().find((el) => keywords.some((k) => labelOf(el).includes(k)));
    return el ? click(el) : false;
  };
  const clickExactly = (labels) => {
    const el = candidates().find((el) => labels.includes(labelOf(el)));
    return el ? click(el) : false;
  };

  // 1. "Let's keep your account secure" asks to register another method. The
  //    link has a stable id; the text is the fallback.
  const skip = document.querySelector("#skipMfaRegistrationLink, a[href*='skipmfaregistration']");
  if (skip) { click(skip); return "skip-mfa-registration"; }
  if (text.includes("Let's keep your account secure") || text.includes("More information required") ||
      text.includes("讓我們保護您的帳戶安全") || text.includes("需要更多資訊")) {
    if (clickIncluding(["現在不要", "Not now", "Skip for now", "稍後再說", "暫時略過"])) {
      return "skip-mfa-registration";
    }
  }

  // 2. "Stay signed in?": the old id first, then the exact text.
  if (text.includes("Stay signed in?") || text.includes("保持登入") || text.includes("繼續登入") ||
      document.querySelector("input#idBtn_Back")) {
    const no = document.querySelector("input#idBtn_Back");
    if (no) { click(no); return "decline-stay-signed-in"; }
    if (clickExactly(["No", "否"])) return "decline-stay-signed-in";
  }
  return null;
})()`
