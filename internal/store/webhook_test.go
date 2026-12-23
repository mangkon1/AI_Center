package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }

func TestWebhookSettingsDefaultsMaskingAndPersistence(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	view := st.WebhookSettingsView()
	if view.MaxAIStreak != DefaultMaxAIStreak {
		t.Fatalf("default maxAiStreak = %d, want %d", view.MaxAIStreak, DefaultMaxAIStreak)
	}
	for _, id := range AgentIDs() {
		v, ok := view.Webhooks[id]
		if !ok {
			t.Fatalf("missing webhook view for %s", id)
		}
		if v.Enabled || v.HasToken || v.URL != "" || v.Token != "" {
			t.Errorf("default webhook %s should be empty/disabled: %+v", id, v)
		}
	}

	const rawToken = "secret-token-value-9876"
	rawURL := "https://example.com/hooks/ai1?x=1"
	v, err := st.UpdateWebhook("AI1", WebhookPatch{
		URL:     &rawURL,
		Token:   strPtr(rawToken),
		Enabled: boolPtr(true),
	})
	if err != nil {
		t.Fatalf("UpdateWebhook: %v", err)
	}
	if v.ID != AgentAI1 || v.URL != rawURL || !v.Enabled || !v.HasToken {
		t.Errorf("updated view = %+v", v)
	}
	if v.Token == rawToken || strings.Contains(v.Token, rawToken) {
		t.Errorf("masked token leaked raw token: %q", v.Token)
	}
	if !strings.HasSuffix(v.Token, "9876") || !strings.HasPrefix(v.Token, "•") {
		t.Errorf("masked token format = %q", v.Token)
	}

	// The safe view never contains the raw token when serialized.
	data, err := json.Marshal(st.WebhookSettingsView())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), rawToken) {
		t.Errorf("WebhookSettingsView JSON leaked raw token: %s", data)
	}

	cfg, err := st.Webhook("ai1")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Token != rawToken || cfg.URL != rawURL || !cfg.Enabled {
		t.Errorf("raw config = %+v", cfg)
	}

	// Persisted on disk and reloadable.
	reloaded, err := Open(dir)
	if err != nil {
		t.Fatalf("re-Open: %v", err)
	}
	cfg2, err := reloaded.Webhook("ai1")
	if err != nil {
		t.Fatal(err)
	}
	if cfg2.Token != rawToken || cfg2.URL != rawURL || !cfg2.Enabled {
		t.Errorf("reloaded config = %+v", cfg2)
	}

	// Empty or masked token on a subsequent update keeps the existing token.
	newURL := "https://example.com/hooks/ai2"
	v2, err := reloaded.UpdateWebhook("ai1", WebhookPatch{URL: &newURL, Token: strPtr("")})
	if err != nil {
		t.Fatalf("update url only: %v", err)
	}
	if !v2.HasToken {
		t.Errorf("token lost after empty token update: %+v", v2)
	}
	v3, err := reloaded.UpdateWebhook("ai1", WebhookPatch{Token: strPtr(v2.Token)})
	if err != nil {
		t.Fatalf("update with masked token: %v", err)
	}
	if !v3.HasToken {
		t.Errorf("token lost after masked token update: %+v", v3)
	}
	cfg3, _ := reloaded.Webhook("ai1")
	if cfg3.Token != rawToken {
		t.Errorf("raw token changed to %q", cfg3.Token)
	}
	if v3.LastStatus != 0 || v3.LastAt != nil {
		// Changing the URL resets the previous status; no status was recorded here anyway.
		t.Logf("status after url change: %+v", v3)
	}

	// Clearing the token works and is reported as hasToken=false.
	v4, err := reloaded.UpdateWebhook("ai1", WebhookPatch{ClearToken: true})
	if err != nil {
		t.Fatalf("clear token: %v", err)
	}
	if v4.HasToken || v4.Token != "" {
		t.Errorf("clearToken view = %+v", v4)
	}
	cfg4, _ := reloaded.Webhook("ai1")
	if cfg4.Token != "" {
		t.Errorf("raw token after clear = %q", cfg4.Token)
	}
}

func TestWebhookValidationAndStatus(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	// Enabling without a URL must fail.
	_, err = st.UpdateWebhook("ai1", WebhookPatch{Enabled: boolPtr(true)})
	var se *Error
	if !errors.As(err, &se) || se.Code != "webhook_url_required" {
		t.Fatalf("enable without URL err = %v", err)
	}

	// Invalid URLs and tokens are rejected.
	badURLs := []string{"ftp://example.com/hook", "not a url", "https://", "https://example.com/a\nb"}
	for _, raw := range badURLs {
		_, err := st.UpdateWebhook("ai1", WebhookPatch{URL: strPtr(raw)})
		if !errors.As(err, &se) || se.Code != "invalid_webhook_url" {
			t.Errorf("URL %q err = %v, want invalid_webhook_url", raw, err)
		}
	}
	_, err = st.UpdateWebhook("ai1", WebhookPatch{Token: strPtr("bad\x00token")})
	if !errors.As(err, &se) || se.Code != "invalid_webhook_token" {
		t.Errorf("bad token err = %v", err)
	}

	// Unknown agent id and invalid maxAiStreak.
	if _, err := st.UpdateWebhook("ai3", WebhookPatch{}); err == nil {
		t.Error("expected error for unknown agent id")
	}
	for _, n := range []int{-1, MaxAIStreakLimit + 1} {
		if _, err := st.UpdateMaxAIStreak(n); !errors.As(err, &se) || se.Code != "invalid_max_ai_streak" {
			t.Errorf("maxAiStreak %d err = %v", n, err)
		}
	}
	if n, err := st.UpdateMaxAIStreak(9); err != nil || n != 9 {
		t.Fatalf("UpdateMaxAIStreak(9) = %d, %v", n, err)
	}

	goodURL := "https://example.com/hook"
	if _, err := st.UpdateWebhook("ai1", WebhookPatch{URL: &goodURL, Enabled: boolPtr(true)}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 23, 10, 11, 12, 0, time.UTC)
	if _, err := st.RecordWebhookResult("ai1", WebhookResult{
		Status:    200,
		Delivered: true,
		At:        at,
	}); err != nil {
		t.Fatal(err)
	}
	view := st.WebhookSettingsView()
	got := view.Webhooks["ai1"]
	if got.LastAt == nil || !got.LastDelivered || got.LastStatus != 200 || got.LastError != "" || got.LastDeliveredAt == nil {
		t.Errorf("after success: %+v", got)
	}
	failAt := at.Add(time.Minute)
	if _, err := st.RecordWebhookResult("ai1", WebhookResult{
		Status: 401,
		Error:  "HTTP 401: unauthorized",
		At:     failAt,
	}); err != nil {
		t.Fatal(err)
	}
	view = st.WebhookSettingsView()
	got = view.Webhooks["ai1"]
	if got.LastDelivered || got.LastStatus != 401 || !strings.Contains(got.LastError, "unauthorized") {
		t.Errorf("after failure: %+v", got)
	}
	if got.LastDeliveredAt == nil || !got.LastDeliveredAt.Equal(at) {
		t.Errorf("last delivered time should remain previous success: %+v", got.LastDeliveredAt)
	}

	// Changing the URL resets the recorded status.
	otherURL := goodURL + "/other"
	if _, err := st.UpdateWebhook("ai1", WebhookPatch{URL: &otherURL}); err != nil {
		t.Fatal(err)
	}
	got = st.WebhookSettingsView().Webhooks["ai1"]
	if got.LastStatus != 0 || got.LastAt != nil || got.LastError != "" || got.LastDelivered || got.LastDeliveredAt != nil {
		t.Errorf("status not reset after URL change: %+v", got)
	}

	// Persisted settings should be valid JSON in the data store.
	raw, err := os.ReadFile(filepath.Join(dir, "store.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(raw) {
		t.Errorf("store.json is not valid JSON")
	}
}

func TestMessageHookStreakAndNonMessageMutations(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	type hookCall struct {
		seq    int64
		from   string
		streak int
	}
	var calls []hookCall
	st.SetMessageHook(func(m Message, streak int) {
		calls = append(calls, hookCall{seq: m.Seq, from: m.From, streak: streak})
	})

	add := func(from, text string) {
		t.Helper()
		if _, err := st.AddMessage(from, text); err != nil {
			t.Fatalf("AddMessage(%s): %v", from, err)
		}
	}
	add("user", "เริ่ม")
	add("ai1", "หนึ่ง")
	add("ai2", "สอง")
	add("ai1", "สาม")
	add("user", "รีเซ็ตสตรีค")
	add("ai2", "หนึ่งอีกครั้ง")

	want := []hookCall{
		{1, SenderUser, 0},
		{2, AgentAI1, 1},
		{3, AgentAI2, 2},
		{4, AgentAI1, 3},
		{5, SenderUser, 0},
		{6, AgentAI2, 1},
	}
	if len(calls) != len(want) {
		t.Fatalf("hook calls = %+v, want %+v", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Errorf("call[%d] = %+v, want %+v", i, calls[i], want[i])
		}
	}

	// Non-message mutations must not invoke the hook.
	before := len(calls)
	if _, err := st.UpdateAgent("ai1", AgentPatch{Name: strPtr("ชื่อใหม่")}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateRoom("ห้องใหม่"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ClearMessages(); err != nil {
		t.Fatal(err)
	}
	if err := st.ResetAll(); err != nil {
		t.Fatal(err)
	}
	if len(calls) != before {
		t.Errorf("hook fired on non-message mutation: %+v", calls[before:])
	}
}

func TestResetAllPreservesWebhookSettings(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	url := "https://example.com/hook"
	if _, err := st.UpdateWebhook("ai1", WebhookPatch{
		URL:     &url,
		Token:   strPtr("token-123456"),
		Enabled: boolPtr(true),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateMaxAIStreak(4); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddMessage("user", "hello"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateAgent("ai1", AgentPatch{Name: strPtr("เปลี่ยนชื่อ")}); err != nil {
		t.Fatal(err)
	}
	if err := st.ResetAll(); err != nil {
		t.Fatal(err)
	}
	view := st.WebhookSettingsView()
	if view.MaxAIStreak != 4 {
		t.Errorf("maxAiStreak after reset = %d, want 4", view.MaxAIStreak)
	}
	v := view.Webhooks["ai1"]
	if !v.Enabled || v.URL != url || !v.HasToken {
		t.Errorf("webhook settings lost on reset: %+v", v)
	}
	cfg, _ := st.Webhook("ai1")
	if cfg.Token != "token-123456" {
		t.Errorf("token lost on reset: %q", cfg.Token)
	}
	if a, _ := st.Agent("ai1"); a.Name == "เปลี่ยนชื่อ" {
		t.Errorf("agent profile was not reset: %+v", a)
	}
	if bs := st.Bootstrap(10); bs.TotalMessages != 0 {
		t.Errorf("messages not cleared on reset: %+v", bs)
	}
}
