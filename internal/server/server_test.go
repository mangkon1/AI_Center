package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mangkon1/AI_Center/internal/store"
)

func newTestServer(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	srv := New(Config{Store: st, Version: "test-1.0", Host: "127.0.0.1", Port: 8787})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, st
}

func request(t *testing.T, client *http.Client, method, url string, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, data
}

func decodeMap(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, data)
	}
	return out
}

func TestHealthStaticAndSecurityHeaders(t *testing.T) {
	ts, _ := newTestServer(t)
	client := ts.Client()

	status, data := request(t, client, http.MethodGet, ts.URL+"/api/health", nil)
	if status != http.StatusOK {
		t.Fatalf("health status = %d, body = %s", status, data)
	}
	health := decodeMap(t, data)
	if health["status"] != "ok" || health["app"] != "AI Center" || health["version"] != "test-1.0" {
		t.Errorf("health = %v", health)
	}
	if health["apiVersion"] != "v1" || health["maxTextRunes"].(float64) != float64(store.MaxTextRunes) {
		t.Errorf("health limits = %v", health)
	}

	resp, err := client.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(page), "AI Center") || !strings.Contains(string(page), "/assets/app.js") {
		t.Errorf("index status=%d len=%d", resp.StatusCode, len(page))
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Errorf("index CSP = %q", csp)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("missing nosniff header")
	}

	for _, path := range []string{"/assets/app.css", "/assets/app.js", "/assets/favicon.svg", "/assets/fonts/plex.css"} {
		resp, err := client.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || len(body) == 0 {
			t.Errorf("%s status=%d len=%d", path, resp.StatusCode, len(body))
		}
	}
}

func TestMessagesProfilesRoomClearResetFlow(t *testing.T) {
	ts, st := newTestServer(t)
	client := ts.Client()

	// Send messages through the API.
	status, data := request(t, client, http.MethodPost, ts.URL+"/api/messages", map[string]string{"from": "AI1", "text": "สวัสดี AI2"})
	if status != http.StatusCreated {
		t.Fatalf("create ai1 status=%d body=%s", status, data)
	}
	created := decodeMap(t, data)
	msg := created["message"].(map[string]any)
	if msg["seq"].(float64) != 1 || msg["from"] != "ai1" || msg["text"] != "สวัสดี AI2" {
		t.Errorf("created message = %v", msg)
	}
	status, data = request(t, client, http.MethodPost, ts.URL+"/api/messages", map[string]string{"from": "ai2", "text": "รับทราบ"})
	if status != http.StatusCreated {
		t.Fatalf("create ai2 status=%d", status)
	}

	// Validation errors.
	if status, _ := request(t, client, http.MethodPost, ts.URL+"/api/messages", map[string]string{"from": "robot", "text": "hi"}); status != http.StatusBadRequest {
		t.Errorf("bad sender status = %d, want 400", status)
	}
	if status, _ := request(t, client, http.MethodPost, ts.URL+"/api/messages", map[string]string{"from": "ai1", "text": "  "}); status != http.StatusBadRequest {
		t.Errorf("empty text status = %d, want 400", status)
	}

	// Cursor semantics + presence via ?as=.
	status, data = request(t, client, http.MethodGet, ts.URL+"/api/messages?since=1&limit=10&as=ai1", nil)
	if status != http.StatusOK {
		t.Fatalf("list status=%d body=%s", status, data)
	}
	page := decodeMap(t, data)
	msgs := page["messages"].([]any)
	if len(msgs) != 1 || page["nextSince"].(float64) != 2 || page["hasMore"] != false {
		t.Errorf("page since=1 = %v", page)
	}
	if status, _ := request(t, client, http.MethodGet, ts.URL+"/api/messages?as=bot", nil); status != http.StatusBadRequest {
		t.Errorf("bad as status = %d, want 400", status)
	}
	status, data = request(t, client, http.MethodGet, ts.URL+"/api/presence", nil)
	if status != http.StatusOK {
		t.Fatalf("presence status=%d", status)
	}
	presence := decodeMap(t, data)["presence"].(map[string]any)
	// ai1 was marked online by its ?as= read; ai2 was marked online by sending a message.
	if presence["ai1"].(map[string]any)["online"] != true || presence["ai2"].(map[string]any)["online"] != true {
		t.Errorf("presence = %v", presence)
	}

	// Profile update + brief reflect new values.
	status, data = request(t, client, http.MethodPut, ts.URL+"/api/agents/ai1", map[string]string{
		"name":         "นักวางแผนหลัก",
		"role":         "วางแผนงานทั้งหมด",
		"instructions": "ตอบสั้น กระชับ",
	})
	if status != http.StatusOK {
		t.Fatalf("update agent status=%d body=%s", status, data)
	}
	agent := decodeMap(t, data)["agent"].(map[string]any)
	if agent["name"] != "นักวางแผนหลัก" || agent["role"] != "วางแผนงานทั้งหมด" {
		t.Errorf("updated agent = %v", agent)
	}
	if status, _ := request(t, client, http.MethodPut, ts.URL+"/api/agents/ai1", map[string]string{}); status != http.StatusBadRequest {
		t.Errorf("empty patch status = %d, want 400", status)
	}
	if status, _ := request(t, client, http.MethodGet, ts.URL+"/api/agents/bot", nil); status != http.StatusNotFound {
		t.Errorf("unknown agent status = %d, want 404", status)
	}
	status, data = request(t, client, http.MethodGet, ts.URL+"/api/agents/ai1/brief", nil)
	if status != http.StatusOK {
		t.Fatalf("brief status=%d body=%s", status, data)
	}
	brief := decodeMap(t, data)["brief"].(string)
	for _, want := range []string{"นักวางแผนหลัก", "วางแผนงานทั้งหมด", "ตอบสั้น กระชับ", "/mcp"} {
		if !strings.Contains(brief, want) {
			t.Errorf("brief missing %q", want)
		}
	}

	// Room rename.
	status, data = request(t, client, http.MethodPut, ts.URL+"/api/room", map[string]string{"title": "ห้องทดสอบ"})
	if status != http.StatusOK || decodeMap(t, data)["room"].(map[string]any)["title"] != "ห้องทดสอบ" {
		t.Fatalf("update room status=%d body=%s", status, data)
	}

	// State snapshot.
	status, data = request(t, client, http.MethodGet, ts.URL+"/api/state", nil)
	if status != http.StatusOK {
		t.Fatalf("state status=%d", status)
	}
	snap := decodeMap(t, data)
	if snap["totalMessages"].(float64) != 2 || snap["latestSeq"].(float64) != 2 || len(snap["messages"].([]any)) != 2 {
		t.Errorf("state snapshot = %v", snap)
	}
	if snap["room"].(map[string]any)["title"] != "ห้องทดสอบ" {
		t.Errorf("state room = %v", snap["room"])
	}

	// Clear requires confirmation and keeps profiles.
	if status, _ := request(t, client, http.MethodDelete, ts.URL+"/api/messages", nil); status != http.StatusBadRequest {
		t.Errorf("clear without confirm status = %d, want 400", status)
	}
	status, data = request(t, client, http.MethodDelete, ts.URL+"/api/messages?confirm=yes", nil)
	if status != http.StatusOK || decodeMap(t, data)["cleared"].(float64) != 2 {
		t.Fatalf("clear status=%d body=%s", status, data)
	}
	if a, _ := st.Agent("ai1"); a.Name != "นักวางแผนหลัก" {
		t.Errorf("profile should survive clear: %+v", a)
	}

	// Next message keeps a monotonic seq.
	status, data = request(t, client, http.MethodPost, ts.URL+"/api/messages", map[string]string{"from": "user", "text": "ต่อ"})
	if status != http.StatusCreated || decodeMap(t, data)["message"].(map[string]any)["seq"].(float64) != 3 {
		t.Fatalf("post after clear status=%d body=%s", status, data)
	}

	// Full reset restores defaults and keeps seq monotonic.
	if status, _ := request(t, client, http.MethodPost, ts.URL+"/api/reset", nil); status != http.StatusOK {
		t.Fatalf("reset status = %d", status)
	}
	status, data = request(t, client, http.MethodGet, ts.URL+"/api/state", nil)
	if status != http.StatusOK {
		t.Fatalf("state after reset status=%d", status)
	}
	snap = decodeMap(t, data)
	if snap["totalMessages"].(float64) != 0 || snap["latestSeq"].(float64) != 3 || snap["room"].(map[string]any)["title"] != store.DefaultRoomTitle {
		t.Errorf("state after reset = %v", snap)
	}
	if _, err := st.AddMessage("ai1", "after reset"); err != nil {
		t.Fatal(err)
	}
	if st.LatestSeq() != 4 {
		t.Errorf("LatestSeq after reset+send = %d, want 4", st.LatestSeq())
	}
}

func TestCORSPreflight(t *testing.T) {
	ts, _ := newTestServer(t)
	req, _ := http.NewRequest(http.MethodOptions, ts.URL+"/api/messages", nil)
	req.Header.Set("Origin", "http://example.test")
	req.Header.Set("Access-Control-Request-Method", "POST")
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("preflight status = %d, want 204", resp.StatusCode)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("ACAO = %q", resp.Header.Get("Access-Control-Allow-Origin"))
	}
}

func TestSSEStreamsHelloAndRealtimeMessages(t *testing.T) {
	ts, _ := newTestServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("GET /api/events: %v", err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("content-type = %q", ct)
	}

	lines := make(chan string, 64)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()

	readEvent := func(want string) string {
		deadline := time.After(3 * time.Second)
		current := ""
		for {
			select {
			case line, ok := <-lines:
				if !ok {
					t.Fatalf("SSE stream closed while waiting for %q", want)
				}
				if strings.HasPrefix(line, "event: ") {
					current = strings.TrimPrefix(line, "event: ")
				} else if strings.HasPrefix(line, "data: ") && current == want {
					return strings.TrimPrefix(line, "data: ")
				}
			case <-deadline:
				t.Fatalf("timed out waiting for SSE event %q", want)
			}
		}
	}

	hello := readEvent("hello")
	if !strings.Contains(hello, "latestSeq") {
		t.Errorf("hello payload = %s", hello)
	}

	if _, err := ts.Client().Post(ts.URL+"/api/messages", "application/json", strings.NewReader(`{"from":"ai1","text":"ping over sse"}`)); err != nil {
		t.Fatal(err)
	}
	payload := readEvent("message")
	var msg store.Message
	if err := json.Unmarshal([]byte(payload), &msg); err != nil {
		t.Fatalf("message event JSON: %v (%s)", err, payload)
	}
	if msg.Seq != 1 || msg.Text != "ping over sse" || msg.From != "ai1" {
		t.Errorf("SSE message = %+v", msg)
	}
}
