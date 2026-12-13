package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTelegram(t *testing.T) {
	var gotPath string
	var got map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	tg := &Telegram{BotToken: "123:secret", ChatID: "-100", BaseURL: srv.URL}
	err := tg.Notify(context.Background(), Message{Level: Error, Title: "打卡失敗", Detail: "登入失敗", Context: "v2.0.0 · host"})
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/bot123:secret/sendMessage" {
		t.Errorf("path %q", gotPath)
	}
	if got["chat_id"] != "-100" || got["text"] != "❌ 打卡失敗\n登入失敗\n— v2.0.0 · host" {
		t.Errorf("body %q", got)
	}
}

func TestTeams(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("Content-Type %q", ct)
		}
		json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	tm := &Teams{WebhookURL: srv.URL + "/workflows/abc?sig=secret"}
	if err := tm.Notify(context.Background(), Message{Level: Success, Title: "上班打卡成功", Context: "ctx"}); err != nil {
		t.Fatal(err)
	}
	card := got["attachments"].([]any)[0].(map[string]any)
	if card["contentType"] != "application/vnd.microsoft.card.adaptive" {
		t.Errorf("contentType %v", card["contentType"])
	}
	body := card["content"].(map[string]any)["body"].([]any)
	head := body[0].(map[string]any)
	if head["text"] != "✅ 上班打卡成功" || head["color"] != "Good" {
		t.Errorf("headline %v", head)
	}
	if len(body) != 2 {
		t.Errorf("want the headline and the context, got %d blocks", len(body))
	}
}

func TestErrorsHideTheSecretURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"ok":false,"description":"Bad Request: chat not found"}`)
	}))
	defer srv.Close()

	tg := &Telegram{BotToken: "123:secret", ChatID: "x", BaseURL: srv.URL}
	err := tg.Notify(context.Background(), Message{Title: "t"})
	if err == nil || !strings.Contains(err.Error(), "chat not found") || strings.Contains(err.Error(), "secret") {
		t.Errorf("HTTP error: %v", err)
	}

	// A host that does not resolve: the error of net/http quotes the URL.
	tm := &Teams{WebhookURL: "https://nonexistent.invalid/workflows?sig=secret"}
	err = tm.Notify(context.Background(), Message{Title: "t"})
	if err == nil || strings.Contains(err.Error(), "sig=secret") {
		t.Errorf("network error: %v", err)
	}

	tg = &Telegram{BotToken: "123:secret", ChatID: "x", BaseURL: "https://nonexistent.invalid"}
	err = tg.Notify(context.Background(), Message{Title: "t"})
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("network error: %v", err)
	}
}

func TestMultiSendsToAll(t *testing.T) {
	ok := &fake{name: "a"}
	bad := &fake{name: "b", err: io.ErrUnexpectedEOF}
	ok2 := &fake{name: "c"}
	err := Multi{ok, bad, ok2}.Notify(context.Background(), Message{Title: "x"})
	if ok.n != 1 || bad.n != 1 || ok2.n != 1 {
		t.Errorf("calls %d %d %d", ok.n, bad.n, ok2.n)
	}
	if err == nil || !strings.HasPrefix(err.Error(), "b: ") {
		t.Errorf("err %v", err)
	}
}

type fake struct {
	name string
	err  error
	n    int
}

func (f *fake) Name() string { return f.name }
func (f *fake) Notify(context.Context, Message) error {
	f.n++
	return f.err
}
