package mcp

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mangkon1/AI_Center/internal/store"
)

type testClient struct {
	t   *testing.T
	url string
	hc  *http.Client
}

func newTestMCP(t *testing.T) (*testClient, *store.Store) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := New(st, "test", func(agentID, baseURL string) (string, error) {
		return "brief:" + agentID + "@" + baseURL, nil
	})
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return &testClient{t: t, url: ts.URL, hc: ts.Client()}, st
}

func (c *testClient) postRaw(body string) (int, []byte) {
	c.t.Helper()
	resp, err := c.hc.Post(c.url+"/mcp", "application/json", strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data
}

func (c *testClient) rpc(method string, params any) map[string]any {
	c.t.Helper()
	req := map[string]any{"jsonrpc": "2.0", "id": 1, "method": method}
	if params != nil {
		req["params"] = params
	}
	raw, _ := json.Marshal(req)
	status, data := c.postRaw(string(raw))
	if status != http.StatusOK {
		c.t.Fatalf("%s status=%d body=%s", method, status, data)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		c.t.Fatalf("%s invalid JSON: %v (%s)", method, err, data)
	}
	return out
}

func (c *testClient) callTool(name string, args map[string]any) map[string]any {
	c.t.Helper()
	res := c.rpc("tools/call", map[string]any{"name": name, "arguments": args})
	if res["error"] != nil {
		c.t.Fatalf("tools/call %s returned rpc error: %v", name, res["error"])
	}
	result, ok := res["result"].(map[string]any)
	if !ok {
		c.t.Fatalf("tools/call %s missing result: %v", name, res)
	}
	return result
}

func TestInitializeLifecycle(t *testing.T) {
	c, _ := newTestMCP(t)

	res := c.rpc("initialize", map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "1"}})
	result := res["result"].(map[string]any)
	if result["protocolVersion"] != "2025-03-26" {
		t.Errorf("negotiated protocol = %v", result["protocolVersion"])
	}
	caps := result["capabilities"].(map[string]any)
	if _, ok := caps["tools"]; !ok {
		t.Errorf("missing tools capability: %v", caps)
	}
	info := result["serverInfo"].(map[string]any)
	if info["name"] != "ai-center" || info["version"] != "test" {
		t.Errorf("serverInfo = %v", info)
	}

	// Unknown protocol version negotiates down to the latest supported one.
	res = c.rpc("initialize", map[string]any{"protocolVersion": "1999-01-01"})
	if got := res["result"].(map[string]any)["protocolVersion"]; got != latestProtocol {
		t.Errorf("unknown protocol -> %v, want %v", got, latestProtocol)
	}
	// Missing protocol version falls back to the conservative default.
	res = c.rpc("initialize", map[string]any{})
	if got := res["result"].(map[string]any)["protocolVersion"]; got != fallbackProtocol {
		t.Errorf("empty protocol -> %v, want %v", got, fallbackProtocol)
	}

	// Notifications (no id) get 202 Accepted and no body.
	status, body := c.postRaw(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if status != http.StatusAccepted || len(body) != 0 {
		t.Errorf("notification status=%d body=%q, want 202 and empty", status, body)
	}
}

func TestHTTPMethodAndParseErrors(t *testing.T) {
	c, _ := newTestMCP(t)

	resp, err := c.hc.Get(c.url + "/mcp")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET /mcp status = %d, want 405", resp.StatusCode)
	}

	if status, _ := c.postRaw(""); status != http.StatusBadRequest {
		t.Errorf("empty body status = %d, want 400", status)
	}
	if status, _ := c.postRaw("{bad json"); status != http.StatusBadRequest {
		t.Errorf("bad json status = %d, want 400", status)
	}
	res := c.rpc("does/not/exist", nil)
	errObj, ok := res["error"].(map[string]any)
	if !ok || errObj["code"].(float64) != -32601 {
		t.Errorf("unknown method response = %v", res)
	}
}

func TestToolListAndCalls(t *testing.T) {
	c, st := newTestMCP(t)

	res := c.rpc("tools/list", nil)
	tools := res["result"].(map[string]any)["tools"].([]any)
	names := map[string]bool{}
	for _, raw := range tools {
		tool := raw.(map[string]any)
		names[tool["name"].(string)] = true
		if tool["description"] == "" {
			t.Errorf("tool %v has empty description", tool["name"])
		}
		if tool["inputSchema"] == nil {
			t.Errorf("tool %v missing inputSchema", tool["name"])
		}
	}
	for _, want := range []string{"get_brief", "read_messages", "send_message", "update_profile"} {
		if !names[want] {
			t.Errorf("tools/list missing %q (got %v)", want, names)
		}
	}
	if len(tools) != 4 {
		t.Errorf("tool count = %d, want 4", len(tools))
	}

	// send_message -> stored and visible to read_messages.
	send := c.callTool("send_message", map[string]any{"agent": "AI1", "text": "สวัสดีจาก MCP"})
	if send["isError"] != false {
		t.Fatalf("send_message isError: %v", send)
	}
	structured := send["structuredContent"].(map[string]any)
	if structured["ok"] != true || structured["latestSeq"].(float64) != 1 {
		t.Errorf("send_message structured = %v", structured)
	}
	if st.LatestSeq() != 1 {
		t.Errorf("store LatestSeq = %d, want 1", st.LatestSeq())
	}

	read := c.callTool("read_messages", map[string]any{"agent": "ai2", "since": 0, "limit": 10})
	readStructured := read["structuredContent"].(map[string]any)
	if readStructured["count"].(float64) != 1 || readStructured["nextSince"].(float64) != 1 {
		t.Errorf("read_messages structured = %v", readStructured)
	}
	text := read["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "สวัสดีจาก MCP") || !strings.Contains(text, "AI1") || !strings.Contains(text, "next_since") {
		t.Errorf("read_messages text = %q", text)
	}

	// Empty page still returns cursor info.
	empty := c.callTool("read_messages", map[string]any{"agent": "ai2", "since": 1})
	if empty["structuredContent"].(map[string]any)["count"].(float64) != 0 {
		t.Errorf("empty read = %v", empty)
	}

	// get_brief returns the brief and touches presence.
	agent := st.Bootstrap(0).Agents[0]
	briefRes := c.callTool("get_brief", map[string]any{"agent": "ai1"})
	briefStructured := briefRes["structuredContent"].(map[string]any)
	if briefStructured["agentId"] != "ai1" || !strings.HasPrefix(briefStructured["brief"].(string), "brief:ai1@http://") {
		t.Errorf("get_brief structured = %v", briefStructured)
	}
	if briefStructured["name"] != agent.Name {
		t.Errorf("get_brief name = %v, want %v", briefStructured["name"], agent.Name)
	}
	if p := st.Presence(); !p["ai1"].Online {
		t.Error("get_brief should mark ai1 online")
	}

	// update_profile changes the stored profile.
	upd := c.callTool("update_profile", map[string]any{"agent": "ai2", "name": "ผู้ตรวจทาน", "role": "ตรวจงาน"})
	if upd["isError"] != false {
		t.Fatalf("update_profile isError: %v", upd)
	}
	if a, _ := st.Agent("ai2"); a.Name != "ผู้ตรวจทาน" || a.Role != "ตรวจงาน" {
		t.Errorf("ai2 after update = %+v", a)
	}
	// Instructions left untouched by a partial patch.
	before, _ := st.Agent("ai2")
	if before.Instructions == "" {
		t.Error("instructions should be preserved when omitted")
	}
}

func TestToolDomainErrors(t *testing.T) {
	c, st := newTestMCP(t)

	badAgent := c.callTool("send_message", map[string]any{"agent": "ai9", "text": "hi"})
	if badAgent["isError"] != true {
		t.Errorf("invalid agent should be a tool error: %v", badAgent)
	}
	if st.LatestSeq() != 0 {
		t.Error("invalid send must not store a message")
	}

	emptyText := c.callTool("send_message", map[string]any{"agent": "ai1", "text": "   "})
	if emptyText["isError"] != true {
		t.Errorf("empty text should be a tool error: %v", emptyText)
	}

	negSince := c.callTool("read_messages", map[string]any{"since": -5})
	if negSince["isError"] != true {
		t.Errorf("negative since should be a tool error: %v", negSince)
	}

	badProfile := c.callTool("update_profile", map[string]any{"agent": "ai1"})
	if badProfile["isError"] != true {
		t.Errorf("empty update_profile should be a tool error: %v", badProfile)
	}

	// Missing required argument surfaces as an rpc error (-32602).
	raw, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 7, "method": "tools/call",
		"params": map[string]any{"name": "send_message", "arguments": map[string]any{"agent": "ai1"}},
	})
	status, data := c.postRaw(string(raw))
	if status != http.StatusOK {
		t.Fatalf("status = %d", status)
	}
	var res map[string]any
	_ = json.Unmarshal(data, &res)
	if res["result"] == nil {
		// Missing "text" decodes as empty string -> domain error, still fine.
		t.Errorf("unexpected rpc error: %v", res["error"])
	}
	unknown := c.rpc("tools/call", map[string]any{"name": "nope", "arguments": map[string]any{}})
	if unknown["error"] == nil {
		t.Errorf("unknown tool should be an rpc error: %v", unknown)
	}

	// Notification with an id-like payload must be rejected as invalid request.
	status, body := c.postRaw(`{"jsonrpc":"1.0","id":1,"method":"ping"}`)
	if status != http.StatusOK || !bytes.Contains(body, []byte("-32600")) {
		t.Errorf("invalid jsonrpc response status=%d body=%s", status, body)
	}
}
