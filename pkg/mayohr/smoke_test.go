package mayohr

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// TestRealLoginPageSmoke opens the real login page of Mayohr and clicks the
// Microsoft button, with no credentials, to see that the first selectors still
// match. It runs only with MAYOHR_SMOKE=1, because it needs the Internet.
func TestRealLoginPageSmoke(t *testing.T) {
	if os.Getenv("MAYOHR_SMOKE") != "1" {
		t.Skip("set MAYOHR_SMOKE=1 to open the real login page")
	}
	c := New(Options{
		Headless:      true,
		ChromePath:    findChrome(t),
		ScreenshotDir: os.Getenv("MAYOHR_SMOKE_SHOTS"),
		Logger:        slog.New(slog.NewTextHandler(testWriter{t}, nil)),
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	if err := c.do(ctx, time.Minute, chromedp.Navigate(c.ep.Login)); err != nil {
		t.Fatal(err)
	}
	if err := c.do(ctx, 30*time.Second, chromedp.Click(chromedp.CSS(".btn_microsoft>a"))); err != nil {
		t.Fatalf("the Microsoft button: %v", err)
	}
	page, err := c.waitFirst(ctx, 30*time.Second,
		check{"domain", exists("input.input-div")},
		check{"microsoft", exists("input#i0116")},
	)
	if err != nil {
		c.Screenshot(ctx, "smoke-failed")
		t.Fatal(err)
	}
	u, _ := c.location(ctx)
	t.Logf("after the Microsoft button: the %s page, at %s", page, u)
	c.pause(ctx, 4)
	c.Screenshot(ctx, "smoke-"+page)
}
