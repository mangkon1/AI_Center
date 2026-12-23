package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func intPtr(v int) *int { return &v }

func TestNormalizeBearerToken(t *testing.T) {
	cases := map[string]string{
		"abc123":                       "abc123",
		"Bearer abc123":                "abc123",
		"bearer abc123":                "abc123",
		"Authorization: Bearer abc123": "abc123",
		"authorization: bearer abc123": "abc123",
		"  Bearer   abc123  ":          "abc123",
		"Bearer Bearer abc123":         "abc123",
		"Bearer":                       "",
		"BearerToken123":               "BearerToken123",
	}
	for in, want := range cases {
		if got := NormalizeBearerToken(in); got != want {
			t.Errorf("NormalizeBearerToken(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLegacyStoreWithoutOptionsLoadsAsAuto(t *testing.T) {
	dir := t.TempDir()
	legacy := `{"settings":{"maxAiStreak":6,"webhooks":{"ai1":{"url":"https://example.com/qoder","token":"legacy-token-1111","enabled":true,"lastStatus":202,"lastDelivered":true},"ai2":{"url":"https://example.com/grok","enabled":false}}}}`
	if err := os.WriteFile(filepath.Join(dir, "store.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	cfg, err := st.Webhook("ai1")
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Enabled || cfg.Token != "legacy-token-1111" || cfg.EffectiveAuthMode() != AuthModeAuto ||
		cfg.EffectivePayloadFormat() != PayloadStandard || cfg.EffectiveTrigger() != TriggerAll || cfg.EffectiveMethod() != "POST" {
		t.Errorf("legacy ai1 config not preserved: enabled=%v auth=%s", cfg.Enabled, cfg.EffectiveAuthMode())
	}
	v := st.WebhookSettingsView().Webhooks["ai2"]
	if v.AuthMode != AuthModeAuto || v.PayloadFormat != PayloadStandard || v.Trigger != TriggerAll || v.Method != "POST" || v.HasSecret {
		t.Errorf("legacy ai2 view defaults = %+v", v)
	}
}

func TestWebhookOptionsPatchValidationMaskingAndPersistence(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	v, err := st.UpdateWebhook("ai2", WebhookPatch{
		URL:           strPtr("https://example.com/hook"),
		AuthMode:      strPtr("HMAC"),
		Secret:        strPtr("signing-secret-5555"),
		PayloadFormat: strPtr("compatible"),
		Trigger:       strPtr("mention"),
		Method:        strPtr("put"),
		TimeoutSec:    intPtr(30),
	})
	if err != nil {
		t.Fatalf("UpdateWebhook: %v", err)
	}
	if v.AuthMode != AuthModeHMAC || v.PayloadFormat != PayloadCompatible || v.Trigger != TriggerMention || v.Method != "PUT" || v.TimeoutSec != 30 || !v.HasSecret {
		t.Errorf("view = %+v", v)
	}
	if strings.Contains(v.Secret, "signing-secret") || !strings.HasSuffix(v.Secret, "5555") {
		t.Errorf("secret not masked: %q", v.Secret)
	}
	data, _ := json.Marshal(st.WebhookSettingsView())
	if strings.Contains(string(data), "signing-secret-5555") {
		t.Errorf("raw secret leaked in view JSON")
	}

	// Masked secret sent back keeps the stored secret.
	if _, err := st.UpdateWebhook("ai2", WebhookPatch{Secret: strPtr(v.Secret)}); err != nil {
		t.Fatal(err)
	}
	cfg, _ := st.Webhook("ai2")
	if cfg.Secret != "signing-secret-5555" {
		t.Errorf("masked secret overwrote stored secret")
	}

	for _, bad := range []WebhookPatch{
		{AuthMode: strPtr("weird")},
		{PayloadFormat: strPtr("xml")},
		{Trigger: strPtr("sometimes")},
		{Method: strPtr("DELETE")},
		{TimeoutSec: intPtr(500)},
		{AuthHeader: strPtr("Bad Header")},
		{AuthHeader: strPtr("Content-Type")},
	} {
		if _, err := st.UpdateWebhook("ai2", bad); err == nil {
			t.Errorf("expected validation error for %+v", bad)
		}
	}

	st2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ = st2.Webhook("ai2")
	if cfg.AuthMode != AuthModeHMAC || cfg.Secret != "signing-secret-5555" || cfg.Trigger != TriggerMention || cfg.Method != "PUT" || cfg.TimeoutSec != 30 {
		t.Errorf("reloaded config = %+v", cfg)
	}

	v, err = st2.UpdateWebhook("ai2", WebhookPatch{AuthMode: strPtr("auto"), ClearSecret: true})
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ = st2.Webhook("ai2")
	if cfg.AuthMode != "" || cfg.Secret != "" || v.AuthMode != AuthModeAuto || v.HasSecret {
		t.Errorf("reset config auth=%q view=%+v", cfg.AuthMode, v)
	}
}
