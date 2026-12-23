package cli

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type cliWebhookCapture struct {
	Header http.Header
	Body   []byte
}

type cliWebhookReceiver struct {
	srv  *httptest.Server
	ch   chan cliWebhookCapture
	mu   sync.Mutex
	code int
	body string
}

func newCLIWebhookReceiver(t *testing.T) *cliWebhookReceiver {
	t.Helper()
	r := &cliWebhookReceiver{
		ch:   make(chan cliWebhookCapture, 8),
		code: http.StatusOK,
		body: `{"ok":true}`,
	}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		data, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		code, body := r.code, r.body
		r.mu.Unlock()
		r.ch <- cliWebhookCapture{Header: req.Header.Clone(), Body: data}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(r.srv.Close)
	return r
}

func (r *cliWebhookReceiver) URL() string { return r.srv.URL + "/hook" }

func (r *cliWebhookReceiver) setResponse(code int, body string) {
	r.mu.Lock()
	r.code, r.body = code, body
	r.mu.Unlock()
}

func (r *cliWebhookReceiver) wait(t *testing.T) cliWebhookCapture {
	t.Helper()
	select {
	case c := <-r.ch:
		return c
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for CLI webhook request")
		return cliWebhookCapture{}
	}
}

func TestCLIWebhookConfigureListTestAndMaxStreak(t *testing.T) {
	app, serverURL, out, errOut, st := newTestApp(t)
	recv := newCLIWebhookReceiver(t)
	const rawToken = "cli-secret-token-7788"
	rawURL := recv.URL()

	run := func(wantCode int, want, notWant string, args ...string) {
		t.Helper()
		out.Reset()
		errOut.Reset()
		argv := []string{"webhook"}
		if len(args) > 0 && args[0] == "list" {
			argv = append(argv, "list", "--server", serverURL)
			argv = append(argv, args[1:]...)
		} else {
			argv = append(argv, "--server", serverURL)
			argv = append(argv, args...)
		}
		code := app.Run(argv)
		combined := out.String() + errOut.String()
		if code != wantCode {
			t.Fatalf("%v exit=%d want=%d\n%s", args, code, wantCode, combined)
		}
		if want != "" && !strings.Contains(combined, want) {
			t.Errorf("%v output missing %q:\n%s", args, want, combined)
		}
		if notWant != "" && strings.Contains(combined, notWant) {
			t.Errorf("%v output leaked %q:\n%s", args, notWant, combined)
		}
	}

	// Configure AI1 webhook; raw token must never be echoed back.
	run(0, "อัปเดตการตั้งค่า Auto-Wake Webhook แล้ว", rawToken,
		"--as", "AI1", "--url", rawURL, "--token", rawToken, "--enable")
	cfg, err := st.Webhook("ai1")
	if err != nil || !cfg.Enabled || cfg.URL != rawURL || cfg.Token != rawToken {
		t.Fatalf("stored webhook = %+v, %v", cfg, err)
	}
	if v := st.WebhookSettingsView().Webhooks["ai1"]; v.Token != "••••••••7788" {
		t.Errorf("masked token = %q", v.Token)
	}

	// webhook list shows masked config, both human and JSON forms.
	run(0, "[AI1] เปิดใช้งาน", rawToken, "list")
	out.Reset()
	errOut.Reset()
	if code := app.Run([]string{"webhook", "list", "--server", serverURL}); code != 0 {
		t.Fatalf("list exit=%d err=%s", code, errOut.String())
	}
	listText := out.String()
	if !strings.Contains(listText, "••••••••7788") || !strings.Contains(listText, rawURL) || !strings.Contains(listText, "maxAiStreak: 6") {
		t.Errorf("list output = %s", listText)
	}
	if strings.Contains(listText, rawToken) {
		t.Errorf("list leaked raw token")
	}
	out.Reset()
	errOut.Reset()
	if code := app.Run([]string{"webhook", "list", "--server", serverURL, "--json"}); code != 0 {
		t.Fatalf("list --json exit=%d err=%s", code, errOut.String())
	}
	listJSON := out.String()
	if strings.Contains(listJSON, rawToken) {
		t.Errorf("list --json leaked raw token")
	}
	var listed map[string]any
	if err := json.Unmarshal(out.Bytes(), &listed); err != nil {
		t.Fatalf("list --json invalid JSON: %v\n%s", err, listJSON)
	}
	if listed["maxAiStreak"].(float64) != 6 {
		t.Errorf("list --json maxAiStreak = %v", listed["maxAiStreak"])
	}

	// max-ai-streak updates settings; invalid values are rejected.
	run(0, "maxAiStreak: 4", "", "--max-ai-streak", "4")
	if got := st.WebhookSettingsView().MaxAIStreak; got != 4 {
		t.Errorf("stored maxAiStreak = %d, want 4", got)
	}
	run(2, "--max-ai-streak", "", "--max-ai-streak=51")
	run(2, "ต้องระบุ --as AI1 หรือ AI2", "", "--enable")

	// Test delivery success.
	run(0, "ทดสอบ webhook AI1 สำเร็จ: HTTP 200", rawToken, "--as", "AI1", "--test")
	captured := recv.wait(t)
	if got := captured.Header.Get("Authorization"); got != "Bearer "+rawToken {
		t.Errorf("Authorization = %q", got)
	}
	var payload struct {
		Event  string `json:"event"`
		Target string `json:"target"`
		Test   bool   `json:"test"`
		Seq    int64  `json:"seq"`
		From   string `json:"from"`
		Text   string `json:"text"`
		At     string `json:"at"`
	}
	if err := json.Unmarshal(captured.Body, &payload); err != nil {
		t.Fatalf("test payload invalid JSON: %v", err)
	}
	if payload.Event != "webhook_test" || payload.Target != "ai1" || !payload.Test {
		t.Errorf("test payload = %+v", payload)
	}
	if payload.Seq != 0 || payload.From != "user" || !strings.Contains(payload.Text, "ทดสอบ") || payload.At == "" {
		t.Errorf("test payload top-level fields = %+v", payload)
	}
	mac := hmac.New(sha256.New, []byte(rawToken))
	_, _ = mac.Write(captured.Body)
	wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if got := captured.Header.Get("X-Hub-Signature-256"); got != wantSig {
		t.Errorf("X-Hub-Signature-256 = %q, want %q", got, wantSig)
	}
	if v := st.WebhookSettingsView().Webhooks["ai1"]; !v.LastDelivered || v.LastStatus != 200 || v.LastAt == nil {
		t.Errorf("status after success = %+v", v)
	}

	// Test delivery failure exits 1 and surfaces the upstream status/body.
	recv.setResponse(http.StatusUnauthorized, `{"error":"unauthorized"}`)
	run(1, "ทดสอบ webhook AI1 ไม่สำเร็จ: HTTP 401", rawToken, "--as", "AI1", "--test")
	out.Reset()
	errOut.Reset()
	if code := app.Run([]string{"webhook", "--server", serverURL, "--as", "AI1", "--test"}); code != 1 {
		t.Fatalf("test failure exit=%d", code)
	}
	failText := out.String()
	if !strings.Contains(failText, "unauthorized") || !strings.Contains(failText, "HTTP 401") {
		t.Errorf("failure output = %s", failText)
	}
	recv.wait(t)
	if v := st.WebhookSettingsView().Webhooks["ai1"]; v.LastDelivered || v.LastStatus != 401 || !strings.Contains(v.LastError, "unauthorized") {
		t.Errorf("status after failure = %+v", v)
	}

	// Configure AI2 in disabled state without a token.
	run(0, "[AI2] ปิดใช้งาน", "", "--as", "AI2", "--url", "https://example.com/ai2-hook", "--disable")
	if cfg, _ := st.Webhook("ai2"); cfg.Enabled || cfg.URL != "https://example.com/ai2-hook" || cfg.Token != "" {
		t.Errorf("ai2 disabled config = %+v", cfg)
	}

	// Conflicting flags are rejected.
	run(2, "ใช้ --test แยกจากคำสั่งตั้งค่าได้เลย", "", "--as", "AI1", "--test", "--enable")

	// Disable keeps the token; clear-token removes it.
	run(0, "[AI1] ปิดใช้งาน", "", "--as", "AI1", "--disable")
	if cfg, _ := st.Webhook("ai1"); cfg.Enabled || cfg.Token != rawToken {
		t.Errorf("after disable = %+v", cfg)
	}
	run(0, "Token         : (ไม่ได้ตั้งค่า)", "", "--as", "AI1", "--clear-token")
	if cfg, _ := st.Webhook("ai1"); cfg.Token != "" {
		t.Errorf("after clear-token = %+v", cfg)
	}
}
