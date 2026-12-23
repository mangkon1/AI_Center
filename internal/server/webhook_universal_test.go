package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mangkon1/AI_Center/internal/store"
)

func testDeliver(t *testing.T, patch store.WebhookPatch) (capturedWebhook, WebhookTestResult) {
	t.Helper()
	ts, _, st := newWebhookTestServer(t)
	recv := newWebhookReceiver(t)
	url := recv.URL()
	patch.URL = &url
	if _, err := st.UpdateWebhook("ai2", patch); err != nil {
		t.Fatalf("UpdateWebhook: %v", err)
	}
	status, data := request(t, ts.Client(), http.MethodPost, ts.URL+"/api/webhooks/ai2/test", nil)
	if status != http.StatusOK {
		t.Fatalf("test endpoint status=%d body=%s", status, data)
	}
	var resp struct {
		Result WebhookTestResult `json:"result"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		t.Fatal(err)
	}
	return recv.wait(t, 2*time.Second), resp.Result
}

func TestUniversalWebhookAuthModes(t *testing.T) {
	const key = "k-1234567890"

	t.Run("auto strips pasted Authorization Bearer prefix", func(t *testing.T) {
		c, res := testDeliver(t, store.WebhookPatch{Token: sp("Authorization: Bearer " + key)})
		if got := c.Header.Get("Authorization"); got != "Bearer "+key {
			t.Errorf("Authorization = %q, want %q", got, "Bearer "+key)
		}
		if c.Header.Get("X-Hub-Signature-256") == "" {
			t.Errorf("auto mode should still send X-Hub-Signature-256")
		}
		if !res.OK || res.Status != 200 {
			t.Errorf("result = %+v", res)
		}
	})

	t.Run("auto strips Bearer prefix", func(t *testing.T) {
		c, _ := testDeliver(t, store.WebhookPatch{Token: sp("Bearer " + key)})
		if got := c.Header.Get("Authorization"); got != "Bearer "+key {
			t.Errorf("Authorization = %q", got)
		}
	})

	t.Run("bearer only", func(t *testing.T) {
		c, _ := testDeliver(t, store.WebhookPatch{Token: sp("bearer " + key), AuthMode: sp("bearer")})
		if got := c.Header.Get("Authorization"); got != "Bearer "+key {
			t.Errorf("Authorization = %q", got)
		}
		if got := c.Header.Get("X-Hub-Signature-256"); got != "" {
			t.Errorf("bearer mode must not sign, got %q", got)
		}
	})

	t.Run("hmac only with separate secret", func(t *testing.T) {
		c, _ := testDeliver(t, store.WebhookPatch{Token: sp(key), Secret: sp("sign-secret"), AuthMode: sp("hmac")})
		if got := c.Header.Get("Authorization"); got != "" {
			t.Errorf("hmac mode must not send Authorization, got %q", got)
		}
		assertHubSignature(t, c.Header, "sign-secret", c.Body)
	})

	t.Run("hmac falls back to token", func(t *testing.T) {
		c, _ := testDeliver(t, store.WebhookPatch{Token: sp(key), AuthMode: sp("hmac_sha256")})
		assertHubSignature(t, c.Header, key, c.Body)
	})

	t.Run("standard webhooks", func(t *testing.T) {
		raw := []byte("0123456789abcdef01234567")
		secret := "whsec_" + base64.StdEncoding.EncodeToString(raw)
		c, _ := testDeliver(t, store.WebhookPatch{Secret: sp(secret), AuthMode: sp("standard_webhooks")})
		id := c.Header.Get("webhook-id")
		ts := c.Header.Get("webhook-timestamp")
		sig := c.Header.Get("webhook-signature")
		if id == "" || ts == "" || !strings.HasPrefix(sig, "v1,") {
			t.Fatalf("missing standard webhook headers: id=%q ts=%q sig=%q", id, ts, sig)
		}
		if _, err := strconv.ParseInt(ts, 10, 64); err != nil {
			t.Errorf("timestamp not unix seconds: %q", ts)
		}
		mac := hmac.New(sha256.New, raw)
		_, _ = mac.Write([]byte(id + "." + ts + "." + string(c.Body)))
		want := "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
		if sig != want {
			t.Errorf("webhook-signature = %q, want %q", sig, want)
		}
		if c.Header.Get("Authorization") != "" {
			t.Errorf("standard webhooks must not send Authorization")
		}
	})

	t.Run("custom header keeps raw value", func(t *testing.T) {
		c, _ := testDeliver(t, store.WebhookPatch{Token: sp("Bearer " + key), AuthMode: sp("custom_header"), AuthHeader: sp("X-API-Key")})
		if got := c.Header.Get("X-API-Key"); got != "Bearer "+key {
			t.Errorf("X-API-Key = %q", got)
		}
		if c.Header.Get("Authorization") != "" || c.Header.Get("X-Hub-Signature-256") != "" {
			t.Errorf("custom header must not add other auth headers")
		}
	})

	t.Run("custom header default name", func(t *testing.T) {
		c, _ := testDeliver(t, store.WebhookPatch{Token: sp(key), AuthMode: sp("custom_header")})
		if got := c.Header.Get("X-API-Key"); got != key {
			t.Errorf("default custom header = %q", got)
		}
	})

	t.Run("none", func(t *testing.T) {
		c, _ := testDeliver(t, store.WebhookPatch{Token: sp(key), AuthMode: sp("none")})
		if c.Header.Get("Authorization") != "" || c.Header.Get("X-Hub-Signature-256") != "" {
			t.Errorf("none mode sent auth headers: %v", c.Header)
		}
	})

	t.Run("put method", func(t *testing.T) {
		c, _ := testDeliver(t, store.WebhookPatch{Method: sp("PUT")})
		if c.Method != http.MethodPut {
			t.Errorf("method = %s, want PUT", c.Method)
		}
	})

	t.Run("compatible payload adds content and keeps standard fields", func(t *testing.T) {
		c, _ := testDeliver(t, store.WebhookPatch{PayloadFormat: sp("compatible")})
		var m map[string]any
		if err := json.Unmarshal(c.Body, &m); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"source", "event", "target", "seq", "from", "text", "message", "recent", "hint", "content", "summary"} {
			if _, ok := m[k]; !ok {
				t.Errorf("compatible payload missing %q", k)
			}
		}
		if content, _ := m["content"].(string); !strings.Contains(content, "ทดสอบ Auto-Wake") {
			t.Errorf("content = %q", content)
		}
	})

	t.Run("standard payload has no extra fields", func(t *testing.T) {
		c, _ := testDeliver(t, store.WebhookPatch{})
		var m map[string]any
		if err := json.Unmarshal(c.Body, &m); err != nil {
			t.Fatal(err)
		}
		if _, ok := m["content"]; ok {
			t.Errorf("standard payload should not contain content")
		}
	})

	t.Run("failed delivery reports status and body", func(t *testing.T) {
		ts, _, st := newWebhookTestServer(t)
		recv := newWebhookReceiver(t)
		recv.setResponse(http.StatusUnauthorized, `{"error":"bad token"}`)
		setStoreWebhook(t, st, "ai2", recv.URL(), "", false)
		status, data := request(t, ts.Client(), http.MethodPost, ts.URL+"/api/webhooks/ai2/test", nil)
		if status != http.StatusOK {
			t.Fatalf("status=%d", status)
		}
		if !strings.Contains(string(data), `"status":401`) || !strings.Contains(string(data), "bad token") {
			t.Errorf("test result should expose HTTP status and body: %s", data)
		}
	})
}

func TestWebhookMentionTrigger(t *testing.T) {
	ts, _, st := newWebhookTestServer(t)
	r2 := newWebhookReceiver(t)
	url := r2.URL()
	if _, err := st.UpdateWebhook("ai2", store.WebhookPatch{URL: &url, Enabled: bp(true), Trigger: sp("mention")}); err != nil {
		t.Fatal(err)
	}
	postMessage(t, ts, "user", "สวัสดีทุกคน")
	r2.assertNone(t, 200*time.Millisecond)
	postMessage(t, ts, "user", "AI2 ช่วยตรวจสอบหน่อย")
	c := r2.wait(t, 2*time.Second)
	if p := decodePayload(t, c.Body); p.Text != "AI2 ช่วยตรวจสอบหน่อย" {
		t.Errorf("mention payload text = %q", p.Text)
	}
	postMessage(t, ts, "user", "@ai2 ดูต่อ")
	r2.wait(t, 2*time.Second)
	postMessage(t, ts, "user", "ai22 ไม่ใช่ ai2x")
	r2.assertNone(t, 200*time.Millisecond)
}

func TestMessageMentionsTarget(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		{"AI2 ช่วยดู", true},
		{"@ai2", true},
		{"ช่วยดูหน่อย ai2.", true},
		{"(AI2)", true},
		{"ai22", false},
		{"xai2", false},
		{"ai2_bot", false},
		{"ไม่มีชื่อ", false},
	}
	for _, c := range cases {
		if got := messageMentionsTarget(c.text, "ai2", "AI2"); got != c.want {
			t.Errorf("messageMentionsTarget(%q) = %v, want %v", c.text, got, c.want)
		}
	}
	if !messageMentionsTarget("ผู้ตรวจทาน ช่วยดู", "ai2", "ผู้ตรวจทาน") {
		t.Errorf("display name mention not detected")
	}
}
