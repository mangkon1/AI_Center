package server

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

	"github.com/mangkon1/AI_Center/internal/store"
)

type capturedWebhook struct {
	Method string
	Path   string
	Header http.Header
	Body   []byte
}

type webhookReceiver struct {
	srv  *httptest.Server
	ch   chan capturedWebhook
	mu   sync.Mutex
	code int
	body string
}

func newWebhookReceiver(t *testing.T) *webhookReceiver {
	t.Helper()
	r := &webhookReceiver{
		ch:   make(chan capturedWebhook, 32),
		code: http.StatusOK,
		body: `{"ok":true}`,
	}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		data, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		code, body := r.code, r.body
		r.mu.Unlock()
		select {
		case r.ch <- capturedWebhook{Method: req.Method, Path: req.URL.Path, Header: req.Header.Clone(), Body: data}:
		default:
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(r.srv.Close)
	return r
}

func (r *webhookReceiver) URL() string { return r.srv.URL + "/webhook" }

func (r *webhookReceiver) setResponse(code int, body string) {
	r.mu.Lock()
	r.code, r.body = code, body
	r.mu.Unlock()
}

func (r *webhookReceiver) wait(t *testing.T, timeout time.Duration) capturedWebhook {
	t.Helper()
	select {
	case c := <-r.ch:
		return c
	case <-time.After(timeout):
		t.Fatal("timed out waiting for webhook request")
		return capturedWebhook{}
	}
}

func (r *webhookReceiver) assertNone(t *testing.T, wait time.Duration) {
	t.Helper()
	select {
	case c := <-r.ch:
		t.Fatalf("unexpected webhook request: %s %s body=%s", c.Method, c.Path, c.Body)
	case <-time.After(wait):
	}
}

func newWebhookTestServer(t *testing.T) (*httptest.Server, *Server, *store.Store) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	srv := New(Config{Store: st, Version: "test-1.0", Host: "127.0.0.1", Port: 8787})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		srv.Close()
	})
	return ts, srv, st
}

func sp(v string) *string { return &v }
func bp(v bool) *bool     { return &v }

func setStoreWebhook(t *testing.T, st *store.Store, id, url, token string, enabled bool) {
	t.Helper()
	patch := store.WebhookPatch{URL: sp(url), Enabled: bp(enabled)}
	if token != "" {
		patch.Token = sp(token)
	}
	if _, err := st.UpdateWebhook(id, patch); err != nil {
		t.Fatalf("UpdateWebhook(%s): %v", id, err)
	}
}

func decodePayload(t *testing.T, body []byte) webhookPayload {
	t.Helper()
	var p webhookPayload
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatalf("invalid webhook payload JSON: %v\n%s", err, body)
	}
	return p
}

func assertTopLevelMatchesMessage(t *testing.T, p webhookPayload) {
	t.Helper()
	if p.Seq != p.Message.Seq || p.From != p.Message.From || p.FromName != p.Message.FromName || p.Text != p.Message.Text || !p.At.Equal(p.Message.At) {
		t.Errorf("top-level message fields mismatch message: top=(%d,%q,%q,%q,%v) message=%+v",
			p.Seq, p.From, p.FromName, p.Text, p.At, p.Message)
	}
}

func assertHubSignature(t *testing.T, h http.Header, token string, body []byte) {
	t.Helper()
	mac := hmac.New(sha256.New, []byte(token))
	_, _ = mac.Write(body)
	want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if got := h.Get("X-Hub-Signature-256"); got != want {
		t.Errorf("X-Hub-Signature-256 = %q, want %q", got, want)
	}
}

func postMessage(t *testing.T, ts *httptest.Server, from, text string) {
	t.Helper()
	status, data := request(t, ts.Client(), http.MethodPost, ts.URL+"/api/messages", map[string]any{"from": from, "text": text})
	if status != http.StatusCreated {
		t.Fatalf("POST message status=%d body=%s", status, data)
	}
}

func waitForWebhookView(t *testing.T, st *store.Store, id string, ok func(store.WebhookView) bool) store.WebhookView {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		v := st.WebhookSettingsView().Webhooks[id]
		if ok(v) {
			return v
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for webhook %s view; last=%+v", id, v)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestWebhookAPIMaskingTestEndpointAndSettings(t *testing.T) {
	ts, _, st := newWebhookTestServer(t)
	recv := newWebhookReceiver(t)
	const rawToken = "api-secret-token-4321"
	rawURL := recv.URL()

	status, data := request(t, ts.Client(), http.MethodPut, ts.URL+"/api/webhooks/ai1", map[string]any{
		"url": rawURL, "token": rawToken, "enabled": true,
	})
	if status != http.StatusOK {
		t.Fatalf("PUT webhook status=%d body=%s", status, data)
	}
	if strings.Contains(string(data), rawToken) {
		t.Fatalf("PUT webhook response leaked raw token: %s", data)
	}
	body := decodeMap(t, data)
	wh := body["webhooks"].(map[string]any)["ai1"].(map[string]any)
	if wh["url"] != rawURL || wh["enabled"] != true || wh["hasToken"] != true {
		t.Errorf("webhook view = %v", wh)
	}
	if wh["token"] != "••••••••4321" {
		t.Errorf("masked token = %v", wh["token"])
	}
	if body["maxAiStreak"].(float64) != float64(store.DefaultMaxAIStreak) || body["rateLimitPerMinute"].(float64) != 60 {
		t.Errorf("snapshot settings = %v", body)
	}
	if cfg, _ := st.Webhook("ai1"); cfg.Token != rawToken {
		t.Errorf("raw token was not stored: %q", cfg.Token)
	}

	// GET webhooks and GET state expose only masked token.
	for _, path := range []string{"/api/webhooks", "/api/state"} {
		status, data = request(t, ts.Client(), http.MethodGet, ts.URL+path, nil)
		if status != http.StatusOK {
			t.Fatalf("GET %s status=%d body=%s", path, status, data)
		}
		if strings.Contains(string(data), rawToken) {
			t.Fatalf("GET %s leaked raw token: %s", path, data)
		}
		if path == "/api/state" && !strings.Contains(string(data), `"hasToken":true`) {
			t.Errorf("GET /api/state missing webhook info: %s", data)
		}
	}

	// Test endpoint delivers a synchronous webhook_test payload.
	status, data = request(t, ts.Client(), http.MethodPost, ts.URL+"/api/webhooks/ai1/test", nil)
	if status != http.StatusOK {
		t.Fatalf("POST test status=%d body=%s", status, data)
	}
	if strings.Contains(string(data), rawToken) {
		t.Fatalf("test response leaked raw token: %s", data)
	}
	var testResp struct {
		Result      WebhookTestResult            `json:"result"`
		Webhook     store.WebhookView            `json:"webhook"`
		Webhooks    map[string]store.WebhookView `json:"webhooks"`
		MaxAIStreak int                          `json:"maxAiStreak"`
	}
	if err := json.Unmarshal(data, &testResp); err != nil {
		t.Fatalf("decode test response: %v\n%s", err, data)
	}
	if !testResp.Result.OK || !testResp.Result.Delivered || testResp.Result.Status != 200 || testResp.Result.Target != "ai1" {
		t.Errorf("test result = %+v", testResp.Result)
	}
	if testResp.Webhook.LastStatus != 200 || !testResp.Webhook.LastDelivered || testResp.Webhook.LastAt == nil {
		t.Errorf("stored view after test = %+v", testResp.Webhook)
	}

	c := recv.wait(t, 2*time.Second)
	if c.Method != http.MethodPost {
		t.Errorf("method = %s", c.Method)
	}
	if got := c.Header.Get("Authorization"); got != "Bearer "+rawToken {
		t.Errorf("Authorization = %q, want Bearer <token>", got)
	}
	assertHubSignature(t, c.Header, rawToken, c.Body)
	if got := c.Header.Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Errorf("Content-Type = %q", got)
	}
	if got := c.Header.Get("User-Agent"); got != "AI-Center/test-1.0" {
		t.Errorf("User-Agent = %q", got)
	}
	p := decodePayload(t, c.Body)
	if p.Source != "ai-center" || p.Event != "webhook_test" || p.Target != "ai1" || p.TargetName != "AI1" || !p.Test {
		t.Errorf("test payload header fields = %+v", p)
	}
	assertTopLevelMatchesMessage(t, p)
	if p.Text != "ทดสอบ Auto-Wake Webhook จาก AI Center — ไม่มีข้อความใหม่จริงในห้อง" {
		t.Errorf("test payload top-level text = %q", p.Text)
	}
	if p.Room.URL != "http://127.0.0.1:8787" || p.Room.Name != store.DefaultRoomTitle {
		t.Errorf("test payload room = %+v", p.Room)
	}
	if p.Message.From != store.SenderUser || !strings.Contains(p.Message.Text, "ทดสอบ") {
		t.Errorf("test payload message = %+v", p.Message)
	}
	if !strings.Contains(p.Hint, "AI1") || !strings.Contains(p.Hint, "ทดสอบ") {
		t.Errorf("test payload hint = %q", p.Hint)
	}

	// Upstream failure is recorded on the webhook, while the API itself returns 200.
	recv.setResponse(http.StatusUnauthorized, `{"error":"unauthorized"}`)
	status, data = request(t, ts.Client(), http.MethodPost, ts.URL+"/api/webhooks/ai1/test", nil)
	if status != http.StatusOK {
		t.Fatalf("POST test (upstream 401) status=%d body=%s", status, data)
	}
	testResp.Result = WebhookTestResult{}
	if err := json.Unmarshal(data, &testResp); err != nil {
		t.Fatal(err)
	}
	if testResp.Result.OK || testResp.Result.Delivered || testResp.Result.Status != 401 {
		t.Errorf("failed test result = %+v", testResp.Result)
	}
	if !strings.Contains(testResp.Result.Error, "401") || !strings.Contains(testResp.Result.Error, "unauthorized") {
		t.Errorf("failed test error = %q", testResp.Result.Error)
	}
	if !strings.Contains(testResp.Result.Body, "unauthorized") {
		t.Errorf("failed test body = %q", testResp.Result.Body)
	}
	if testResp.Webhook.LastStatus != 401 || testResp.Webhook.LastDelivered || !strings.Contains(testResp.Webhook.LastError, "unauthorized") {
		t.Errorf("stored view after failure = %+v", testResp.Webhook)
	}
	c = recv.wait(t, 2*time.Second)
	if p := decodePayload(t, c.Body); p.Event != "webhook_test" {
		t.Errorf("second test payload event = %q", p.Event)
	}

	// Settings: valid update and validation failures.
	status, data = request(t, ts.Client(), http.MethodPut, ts.URL+"/api/settings", map[string]any{"maxAiStreak": 3})
	if status != http.StatusOK || decodeMap(t, data)["maxAiStreak"].(float64) != 3 {
		t.Fatalf("PUT settings status=%d body=%s", status, data)
	}
	if status, _ = request(t, ts.Client(), http.MethodPut, ts.URL+"/api/settings", map[string]any{"maxAiStreak": 51}); status != http.StatusBadRequest {
		t.Errorf("PUT settings invalid status=%d, want 400", status)
	}
	if status, _ = request(t, ts.Client(), http.MethodPut, ts.URL+"/api/webhooks/ai1", map[string]any{"url": "ftp://bad"}); status != http.StatusBadRequest {
		t.Errorf("PUT webhook invalid URL status=%d, want 400", status)
	}

	// Bulk update supports nested webhooks and maxAiStreak.
	status, data = request(t, ts.Client(), http.MethodPut, ts.URL+"/api/webhooks", map[string]any{
		"webhooks":    map[string]any{"ai2": map[string]any{"url": recv.URL() + "/ai2", "enabled": false}},
		"maxAiStreak": 5,
	})
	if status != http.StatusOK {
		t.Fatalf("PUT bulk status=%d body=%s", status, data)
	}
	if decodeMap(t, data)["maxAiStreak"].(float64) != 5 {
		t.Errorf("bulk maxAiStreak not applied: %s", data)
	}
	if v := st.WebhookSettingsView().Webhooks["ai2"]; v.URL != recv.URL()+"/ai2" || v.Enabled {
		t.Errorf("bulk ai2 webhook = %+v", v)
	}
}

func TestWebhookNewMessagePayloadSenderAndHeaders(t *testing.T) {
	ts, _, st := newWebhookTestServer(t)
	r1 := newWebhookReceiver(t)
	r2 := newWebhookReceiver(t)
	const tok1 = "tok-ai1-secret"
	const tok2 = "tok-ai2-secret"
	setStoreWebhook(t, st, "ai1", r1.URL(), tok1, true)
	setStoreWebhook(t, st, "ai2", r2.URL(), tok2, true)

	postMessage(t, ts, "user", "สวัสดีทั้งสอง")
	c1 := r1.wait(t, 2*time.Second)
	c2 := r2.wait(t, 2*time.Second)

	if got := c1.Header.Get("Authorization"); got != "Bearer "+tok1 {
		t.Errorf("ai1 Authorization = %q", got)
	}
	assertHubSignature(t, c1.Header, tok1, c1.Body)
	if got := c1.Header.Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Errorf("ai1 Content-Type = %q", got)
	}
	p1 := decodePayload(t, c1.Body)
	if p1.Source != "ai-center" || p1.Event != "new_message" || p1.Target != "ai1" || p1.TargetName != "AI1" || p1.Test {
		t.Errorf("ai1 payload header = %+v", p1)
	}
	assertTopLevelMatchesMessage(t, p1)
	if p1.Seq != 1 || p1.From != store.SenderUser || p1.FromName != "ผู้ใช้" || p1.Text != "สวัสดีทั้งสอง" || !p1.At.Equal(p1.Message.At) {
		t.Errorf("ai1 top-level fields = %+v", p1)
	}
	if p1.Room.URL != "http://127.0.0.1:8787" || p1.Room.Name != store.DefaultRoomTitle {
		t.Errorf("ai1 room = %+v", p1.Room)
	}
	if p1.Message.Seq != 1 || p1.Message.From != store.SenderUser || p1.Message.FromName != "ผู้ใช้" || p1.Message.Text != "สวัสดีทั้งสอง" || p1.Message.At.IsZero() {
		t.Errorf("ai1 message = %+v", p1.Message)
	}
	if len(p1.Recent) != 1 || p1.Recent[0].Seq != 1 || p1.Recent[0].Text != "สวัสดีทั้งสอง" {
		t.Errorf("ai1 recent = %+v", p1.Recent)
	}
	if !strings.Contains(p1.Hint, "read --as AI1 --since 0") || !strings.Contains(p1.Hint, "ในนาม AI1") {
		t.Errorf("ai1 hint = %q", p1.Hint)
	}

	if got := c2.Header.Get("Authorization"); got != "Bearer "+tok2 {
		t.Errorf("ai2 Authorization = %q", got)
	}
	assertHubSignature(t, c2.Header, tok2, c2.Body)
	p2 := decodePayload(t, c2.Body)
	if p2.Target != "ai2" || p2.Message.Seq != 1 || len(p2.Recent) != 1 {
		t.Errorf("ai2 payload = %+v", p2)
	}
	assertTopLevelMatchesMessage(t, p2)
	if !strings.Contains(p2.Hint, "read --as AI2 --since 0") || !strings.Contains(p2.Hint, "ในนาม AI2") {
		t.Errorf("ai2 hint = %q", p2.Hint)
	}

	// A message from ai1 must not wake ai1, but must wake ai2.
	postMessage(t, ts, "ai1", "ตอบจาก AI1")
	c2b := r2.wait(t, 2*time.Second)
	p2b := decodePayload(t, c2b.Body)
	if p2b.Message.Seq != 2 || p2b.Message.From != "ai1" || p2b.Message.Text != "ตอบจาก AI1" {
		t.Errorf("ai2 second payload message = %+v", p2b.Message)
	}
	if len(p2b.Recent) != 2 || p2b.Recent[0].Seq != 1 || p2b.Recent[1].Seq != 2 {
		t.Errorf("ai2 second recent = %+v", p2b.Recent)
	}
	if !strings.Contains(p2b.Hint, "read --as AI2 --since 1") {
		t.Errorf("ai2 second hint = %q", p2b.Hint)
	}
	r1.assertNone(t, 150*time.Millisecond)

	// Both stored statuses reflect successful delivery.
	v1 := waitForWebhookView(t, st, "ai1", func(v store.WebhookView) bool { return v.LastDelivered && v.LastStatus == 200 })
	v2 := waitForWebhookView(t, st, "ai2", func(v store.WebhookView) bool { return v.LastDelivered && v.LastStatus == 200 })
	if v1.LastAt == nil || v2.LastAt == nil || v2.LastDeliveredAt == nil {
		t.Errorf("missing status timestamps: ai1=%+v ai2=%+v", v1, v2)
	}
}

func TestWebhookWithoutTokenOmitsAuthAndSignature(t *testing.T) {
	ts, _, st := newWebhookTestServer(t)
	recv := newWebhookReceiver(t)
	disabledRecv := newWebhookReceiver(t)
	setStoreWebhook(t, st, "ai1", recv.URL(), "", true)
	setStoreWebhook(t, st, "ai2", disabledRecv.URL(), "", false)

	postMessage(t, ts, "user", "ข้อความไม่มี token")
	c := recv.wait(t, 2*time.Second)
	if got := c.Header.Get("Authorization"); got != "" {
		t.Errorf("Authorization without token = %q, want empty", got)
	}
	if got := c.Header.Get("X-Hub-Signature-256"); got != "" {
		t.Errorf("X-Hub-Signature-256 without token = %q, want empty", got)
	}
	p := decodePayload(t, c.Body)
	assertTopLevelMatchesMessage(t, p)
	if p.Seq != 1 || p.Text != "ข้อความไม่มี token" {
		t.Errorf("top-level fields = %+v", p)
	}
	disabledRecv.assertNone(t, 120*time.Millisecond)
}

func TestWebhookAntiLoopStreakPausesUntilUser(t *testing.T) {
	ts, _, st := newWebhookTestServer(t)
	r1 := newWebhookReceiver(t)
	r2 := newWebhookReceiver(t)
	setStoreWebhook(t, st, "ai1", r1.URL(), "tok1", true)
	setStoreWebhook(t, st, "ai2", r2.URL(), "tok2", true)
	if _, err := st.UpdateMaxAIStreak(2); err != nil {
		t.Fatal(err)
	}

	// User message (streak 0) wakes both.
	postMessage(t, ts, "user", "เริ่มงาน")
	r1.wait(t, 2*time.Second)
	r2.wait(t, 2*time.Second)

	// ai1 message: streak 1 <= 2 -> wake ai2 only.
	postMessage(t, ts, "ai1", "ข้อความ AI 1")
	if p := decodePayload(t, r2.wait(t, 2*time.Second).Body); p.Message.Seq != 2 || p.Message.From != "ai1" {
		t.Errorf("streak1 payload = %+v", p)
	}

	// ai2 message: streak 2 <= 2 -> wake ai1 only.
	postMessage(t, ts, "ai2", "ข้อความ AI 2")
	if p := decodePayload(t, r1.wait(t, 2*time.Second).Body); p.Message.Seq != 3 || p.Message.From != "ai2" {
		t.Errorf("streak2 payload = %+v", p)
	}

	// ai1 message: streak 3 > 2 -> loop guard pauses both wakeups.
	postMessage(t, ts, "ai1", "ข้อความ AI 3 ควรถูกหยุด")
	r1.assertNone(t, 180*time.Millisecond)
	r2.assertNone(t, 20*time.Millisecond)

	// A new user message resets the streak and wakes both again.
	postMessage(t, ts, "user", "ปลุกใหม่")
	p1 := decodePayload(t, r1.wait(t, 2*time.Second).Body)
	p2 := decodePayload(t, r2.wait(t, 2*time.Second).Body)
	if p1.Message.Seq != 5 || p2.Message.Seq != 5 || p1.Message.From != store.SenderUser {
		t.Errorf("after user reset: ai1=%+v ai2=%+v", p1.Message, p2.Message)
	}
	if !strings.Contains(p1.Hint, "read --as AI1 --since 4") {
		t.Errorf("hint after reset = %q", p1.Hint)
	}
}

func TestWebhookNotFiredByClearResetProfileOrRoom(t *testing.T) {
	ts, _, st := newWebhookTestServer(t)
	recv := newWebhookReceiver(t)
	setStoreWebhook(t, st, "ai1", recv.URL(), "tok-keep", true)

	postMessage(t, ts, "user", "ข้อความแรก")
	recv.wait(t, 2*time.Second)

	if status, data := request(t, ts.Client(), http.MethodPut, ts.URL+"/api/agents/ai1", map[string]any{"name": "ชื่อที่แก้"}); status != http.StatusOK {
		t.Fatalf("update agent status=%d body=%s", status, data)
	}
	if status, data := request(t, ts.Client(), http.MethodPut, ts.URL+"/api/room", map[string]any{"title": "ห้องใหม่"}); status != http.StatusOK {
		t.Fatalf("update room status=%d body=%s", status, data)
	}
	if status, data := request(t, ts.Client(), http.MethodDelete, ts.URL+"/api/messages?confirm=yes", nil); status != http.StatusOK {
		t.Fatalf("clear status=%d body=%s", status, data)
	}
	if status, data := request(t, ts.Client(), http.MethodPost, ts.URL+"/api/reset", map[string]any{}); status != http.StatusOK {
		t.Fatalf("reset status=%d body=%s", status, data)
	}

	recv.assertNone(t, 180*time.Millisecond)

	// clear/reset must keep webhook settings intact.
	v := st.WebhookSettingsView().Webhooks["ai1"]
	if !v.Enabled || v.URL != recv.URL() || !v.HasToken {
		t.Errorf("webhook settings lost after clear/reset: %+v", v)
	}
	if cfg, _ := st.Webhook("ai1"); cfg.Token != "tok-keep" {
		t.Errorf("token lost after clear/reset: %q", cfg.Token)
	}
}

func TestWebhookDeliveryFailureRecorded(t *testing.T) {
	ts, _, st := newWebhookTestServer(t)
	recv := newWebhookReceiver(t)
	recv.setResponse(http.StatusInternalServerError, "upstream exploded")
	setStoreWebhook(t, st, "ai1", recv.URL(), "tok", true)

	postMessage(t, ts, "user", "ทำให้ล้มเหลว")
	recv.wait(t, 2*time.Second)
	v := waitForWebhookView(t, st, "ai1", func(v store.WebhookView) bool {
		return v.LastAt != nil && v.LastStatus == http.StatusInternalServerError
	})
	if v.LastDelivered {
		t.Errorf("failure recorded as delivered: %+v", v)
	}
	if !strings.Contains(v.LastError, "500") || !strings.Contains(v.LastError, "upstream exploded") {
		t.Errorf("LastError = %q", v.LastError)
	}
	if v.LastDeliveredAt != nil {
		t.Errorf("failure should not set LastDeliveredAt: %+v", v.LastDeliveredAt)
	}
}

func TestRateLimiterSlidingWindow(t *testing.T) {
	now := time.Unix(1000, 0)
	lim := newRateLimiter(2, time.Minute, func() time.Time { return now })
	if ok, wait := lim.reserve(); !ok || wait != 0 {
		t.Fatalf("reserve #1 = %v, %v", ok, wait)
	}
	if ok, wait := lim.reserve(); !ok || wait != 0 {
		t.Fatalf("reserve #2 = %v, %v", ok, wait)
	}
	if ok, wait := lim.reserve(); ok || wait != time.Minute {
		t.Fatalf("reserve #3 = %v, %v, want false, 1m", ok, wait)
	}
	now = now.Add(30 * time.Second)
	if ok, wait := lim.reserve(); ok || wait != 30*time.Second {
		t.Fatalf("reserve at +30s = %v, %v, want false, 30s", ok, wait)
	}
	now = now.Add(30 * time.Second)
	if ok, wait := lim.reserve(); !ok || wait != 0 {
		t.Fatalf("reserve at +60s = %v, %v, want true, 0", ok, wait)
	}
}

func TestWebhookRateLimitQueueCoalescesLatest(t *testing.T) {
	ts, srv, st := newWebhookTestServer(t)
	recv := newWebhookReceiver(t)
	setStoreWebhook(t, st, "ai1", recv.URL(), "tok", true)

	// Allow only one delivery per 120ms so follow-up messages must wait and coalesce.
	srv.webhooks.mu.Lock()
	srv.webhooks.limiters["ai1"] = newRateLimiter(1, 120*time.Millisecond, time.Now)
	srv.webhooks.mu.Unlock()

	postMessage(t, ts, "user", "ข้อความ 1")
	first := decodePayload(t, recv.wait(t, 2*time.Second).Body)
	if first.Message.Seq != 1 {
		t.Fatalf("first delivery seq = %d, want 1", first.Message.Seq)
	}

	postMessage(t, ts, "user", "ข้อความ 2")
	postMessage(t, ts, "user", "ข้อความ 3")

	second := decodePayload(t, recv.wait(t, 2*time.Second).Body)
	if second.Message.Seq != 3 || second.Message.Text != "ข้อความ 3" {
		t.Fatalf("coalesced delivery = seq %d text %q, want seq 3", second.Message.Seq, second.Message.Text)
	}
	if len(second.Recent) != 3 || second.Recent[0].Seq != 1 || second.Recent[2].Seq != 3 {
		t.Errorf("coalesced recent = %+v", second.Recent)
	}
	if !strings.Contains(second.Hint, "read --as AI1 --since 2") {
		t.Errorf("coalesced hint = %q", second.Hint)
	}
	recv.assertNone(t, 200*time.Millisecond)
}

func TestWebhookTestEndpointRateLimit(t *testing.T) {
	ts, srv, st := newWebhookTestServer(t)
	recv := newWebhookReceiver(t)
	setStoreWebhook(t, st, "ai1", recv.URL(), "tok", true)
	srv.webhooks.mu.Lock()
	srv.webhooks.limiters["ai1"] = newRateLimiter(1, time.Minute, time.Now)
	srv.webhooks.mu.Unlock()

	status, data := request(t, ts.Client(), http.MethodPost, ts.URL+"/api/webhooks/ai1/test", nil)
	if status != http.StatusOK {
		t.Fatalf("first test status=%d body=%s", status, data)
	}
	recv.wait(t, 2*time.Second)

	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/webhooks/ai1/test", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second test status=%d body=%s, want 429", resp.StatusCode, body)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Errorf("missing Retry-After header")
	}
	if !strings.Contains(string(body), "เกินขีดจำกัด") {
		t.Errorf("rate limit error body = %s", body)
	}
	recv.assertNone(t, 120*time.Millisecond)
}
