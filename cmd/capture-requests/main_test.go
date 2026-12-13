package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/chromedp"

	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/internal/browser"
	"github.com/awesome-oa-tools/mayohr-auto-punch/v2/pkg/mayohr"
)

func TestRecorder(t *testing.T) {
	if testing.Short() {
		t.Skip("starts Chrome")
	}
	chrome, err := browser.Find(os.Getenv("CHROME_PATH"), browser.Dir())
	if err != nil {
		t.Skip(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, `<form method="post" action="/login"><input name="passwd" value="s3cret"></form>
				<script>document.forms[0].submit()</script>`)
		case "/login":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"ok":true}`)
		}
	}))
	defer srv.Close()

	c := mayohr.New(mayohr.Options{Headless: true, ChromePath: chrome})
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	rec := &recorder{phase: "test"}
	tab := c.Context()
	events := chromedp.Events(tab, fetch.RequestPaused)
	if _, err := chromedp.Call(tab, fetch.Enable, fetch.EnableParams{
		Patterns: []*fetch.RequestPattern{{URLPattern: "*", RequestStage: fetch.RequestStageResponse}},
	}); err != nil {
		t.Fatal(err)
	}
	go func() {
		for ev, err := range events {
			if err != nil {
				return
			}
			rec.handle(tab, ev)
		}
	}()

	if err := chromedp.Do(tab, chromedp.Navigate(srv.URL+"/")); err != nil {
		t.Fatal(err)
	}
	var login *captured
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline) && login == nil; time.Sleep(100 * time.Millisecond) {
		rec.mu.Lock()
		for _, r := range sanitize(important(rec.all)) {
			if strings.HasSuffix(r.URL, "/login") {
				login = &r
			}
		}
		rec.mu.Unlock()
	}
	if login == nil {
		t.Fatal("the POST to /login was not recorded")
	}
	if login.Method != "POST" || login.Status != 200 || login.ResponseBody != `{"ok":true}` {
		t.Errorf("recorded %+v", login)
	}
	if login.RequestBody != "passwd=***REDACTED***" {
		t.Errorf("request body %q", login.RequestBody)
	}
}
