package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/mangkon1/AI_Center/internal/store"
)

func TestBriefUsesActualServerExecutableAndDataDir(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	exe := `C:\Portable Apps\AI Center ทดสอบ\AI_Center.exe`
	srv := New(Config{Store: st, Version: "test-1.2.0", Host: "127.0.0.1", Port: 8787, Executable: exe})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		srv.Close()
	})

	resp, err := http.Get(ts.URL + "/api/agents/ai1/brief")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body struct {
		Brief   string `json:"brief"`
		BaseURL string `json:"baseUrl"`
		MCPURL  string `json:"mcpUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	actualBase := "http://" + parsed.Host
	if !strings.Contains(body.Brief, "URL: "+actualBase) {
		t.Errorf("brief missing actual base URL %s", actualBase)
	}
	if !strings.Contains(body.Brief, `& "`+exe+`"`) {
		t.Errorf("brief missing quoted actual executable path")
	}
	if !strings.Contains(body.Brief, `--server "`+actualBase+`"`) {
		t.Errorf("brief CLI examples do not use actual server URL")
	}
	if !strings.Contains(body.Brief, `{"mcpServers":{"ai-center":{"type":"http","url":"`+actualBase+`/mcp"}}}`) {
		t.Errorf("brief missing MCP config with actual URL")
	}
	if !strings.Contains(body.Brief, "โฟลเดอร์ข้อมูล: "+dir) {
		t.Errorf("brief missing actual data dir %s", dir)
	}
	if strings.Contains(body.Brief, `D:\AI_Center`) {
		t.Errorf("brief contains machine-specific hardcoded path")
	}

	// Health and state also expose the actual data dir and executable.
	for _, path := range []string{"/api/health", "/api/state"} {
		res, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		err = json.NewDecoder(res.Body).Decode(&m)
		res.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if m["dataDir"] != dir {
			t.Errorf("%s dataDir = %v, want %q", path, m["dataDir"], dir)
		}
		if m["executable"] != exe {
			t.Errorf("%s executable = %v, want %q", path, m["executable"], exe)
		}
	}
}

func TestBriefWithoutExecutableUsesPortableFallbackAndNote(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	brief, err := BuildBrief(st, "ai2", "http://127.0.0.1:9123")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(brief, `.\AI_Center.exe brief --as AI2 --server "http://127.0.0.1:9123"`) {
		t.Errorf("fallback CLI command missing")
	}
	if !strings.Contains(brief, "ถ้าอยู่คนละโฟลเดอร์ ให้ใช้พาธเต็มของ AI_Center.exe") {
		t.Errorf("full-path note missing")
	}
	if !strings.Contains(brief, `"url":"http://127.0.0.1:9123/mcp"`) {
		t.Errorf("MCP config does not use actual port")
	}
}
