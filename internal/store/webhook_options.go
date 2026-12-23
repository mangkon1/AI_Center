package store

import (
	"net/textproto"
	"strings"
	"unicode/utf8"
)

// Webhook authentication modes. An empty AuthMode means AuthModeAuto, which
// reproduces the original AI Center behaviour exactly (Bearer + HMAC with the
// token), so configurations saved by earlier versions keep working unchanged.
const (
	AuthModeAuto             = "auto"
	AuthModeBearer           = "bearer"
	AuthModeHMAC             = "hmac_sha256"
	AuthModeStandardWebhooks = "standard_webhooks"
	AuthModeCustomHeader     = "custom_header"
	AuthModeNone             = "none"
)

// Webhook payload formats. Empty means PayloadStandard (the original JSON).
const (
	PayloadStandard   = "standard"
	PayloadCompatible = "compatible"
)

// Webhook trigger filters. Empty means TriggerAll (the original behaviour).
const (
	TriggerAll     = "all"
	TriggerMention = "mention"
)

// DefaultCustomAuthHeader is used by custom_header mode when no header name is set.
const DefaultCustomAuthHeader = "X-API-Key"

const (
	MaxWebhookHeaderLen = 128
	MaxWebhookTimeout   = 120
	MinWebhookTimeout   = 1
)

// EffectiveAuthMode returns the normalized auth mode (auto when unset).
func (c WebhookConfig) EffectiveAuthMode() string {
	m := strings.ToLower(strings.TrimSpace(c.AuthMode))
	if m == "" {
		return AuthModeAuto
	}
	return m
}

// EffectivePayloadFormat returns the normalized payload format.
func (c WebhookConfig) EffectivePayloadFormat() string {
	f := strings.ToLower(strings.TrimSpace(c.PayloadFormat))
	if f == "" {
		return PayloadStandard
	}
	return f
}

// EffectiveTrigger returns the normalized trigger filter.
func (c WebhookConfig) EffectiveTrigger() string {
	t := strings.ToLower(strings.TrimSpace(c.Trigger))
	if t == "" {
		return TriggerAll
	}
	return t
}

// EffectiveMethod returns the HTTP method used for delivery (POST default).
func (c WebhookConfig) EffectiveMethod() string {
	m := strings.ToUpper(strings.TrimSpace(c.Method))
	if m == "" {
		return "POST"
	}
	return m
}

// EffectiveAuthHeader returns the header name used by custom_header mode.
func (c WebhookConfig) EffectiveAuthHeader() string {
	h := strings.TrimSpace(c.AuthHeader)
	if h == "" {
		return DefaultCustomAuthHeader
	}
	return h
}

// NormalizeBearerToken removes accidental "Authorization:" and "Bearer"
// prefixes that users often paste together with the key (for example when
// copying a full "Authorization: Bearer <key>" header line). It is applied
// only when sending, so the stored value is never rewritten.
func NormalizeBearerToken(raw string) string {
	t := strings.TrimSpace(raw)
	for i := 0; i < 4; i++ {
		lower := strings.ToLower(t)
		switch {
		case strings.HasPrefix(lower, "authorization:"):
			t = strings.TrimSpace(t[len("authorization:"):])
			continue
		case lower == "bearer":
			return ""
		case strings.HasPrefix(lower, "bearer "):
			t = strings.TrimSpace(t[len("bearer"):])
			continue
		}
		break
	}
	return t
}

func normalizeAuthMode(raw string) (string, error) {
	m := strings.ToLower(strings.TrimSpace(raw))
	m = strings.ReplaceAll(m, "-", "_")
	switch m {
	case "", "auto", "default", "legacy":
		return "", nil // stored empty = auto (backward compatible)
	case "bearer", "bearer_token":
		return AuthModeBearer, nil
	case "hmac", "hmac_sha256", "hmacsha256", "signature", "x_hub_signature_256":
		return AuthModeHMAC, nil
	case "standard_webhooks", "standard", "svix", "standardwebhooks":
		return AuthModeStandardWebhooks, nil
	case "custom_header", "custom", "header", "api_key", "apikey":
		return AuthModeCustomHeader, nil
	case "none", "no_auth", "noauth", "open":
		return AuthModeNone, nil
	}
	return "", newError("invalid_webhook_auth_mode", "รูปแบบการยืนยันตัวตนของ webhook ไม่ถูกต้อง (auto, bearer, hmac_sha256, standard_webhooks, custom_header, none)")
}

func normalizePayloadFormat(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "standard", "default":
		return "", nil
	case "compatible", "compat", "text", "slack", "discord":
		return PayloadCompatible, nil
	}
	return "", newError("invalid_webhook_payload", "รูปแบบ payload ของ webhook ไม่ถูกต้อง (standard หรือ compatible)")
}

func normalizeTrigger(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "all", "any":
		return "", nil
	case "mention", "mentions", "mentioned":
		return TriggerMention, nil
	}
	return "", newError("invalid_webhook_trigger", "เงื่อนไขการปลุกของ webhook ไม่ถูกต้อง (all หรือ mention)")
}

func normalizeMethod(raw string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "", "POST":
		return "", nil
	case "PUT":
		return "PUT", nil
	}
	return "", newError("invalid_webhook_method", "HTTP method ของ webhook ต้องเป็น POST หรือ PUT")
}

func validateHeaderName(raw string) (string, error) {
	h := strings.TrimSpace(raw)
	if h == "" {
		return "", nil
	}
	if utf8.RuneCountInString(h) > MaxWebhookHeaderLen {
		return "", newError("invalid_webhook_header", "ชื่อ header ยาวเกินกำหนด")
	}
	if textproto.CanonicalMIMEHeaderKey(h) == "" || strings.ContainsAny(h, " \t\r\n:") {
		return "", newError("invalid_webhook_header", "ชื่อ header ไม่ถูกต้อง (เช่น X-API-Key)")
	}
	for _, r := range h {
		if r <= 0x20 || r >= 0x7f {
			return "", newError("invalid_webhook_header", "ชื่อ header ไม่ถูกต้อง (เช่น X-API-Key)")
		}
	}
	switch strings.ToLower(h) {
	case "content-type", "content-length", "host":
		return "", newError("invalid_webhook_header", "ใช้ชื่อ header นี้ไม่ได้")
	}
	return h, nil
}

func validateTimeout(n int) (int, error) {
	if n == 0 {
		return 0, nil
	}
	if n < MinWebhookTimeout || n > MaxWebhookTimeout {
		return 0, newError("invalid_webhook_timeout", "timeout ของ webhook ต้องอยู่ระหว่าง 1 ถึง 120 วินาที (0 = ค่าเริ่มต้น 12)")
	}
	return n, nil
}

func applyWebhookOptionsPatch(next *WebhookConfig, cur WebhookConfig, patch WebhookPatch) error {
	var err error
	if patch.AuthMode != nil {
		if next.AuthMode, err = normalizeAuthMode(*patch.AuthMode); err != nil {
			return err
		}
	}
	if patch.AuthHeader != nil {
		if next.AuthHeader, err = validateHeaderName(*patch.AuthHeader); err != nil {
			return err
		}
	}
	if patch.PayloadFormat != nil {
		if next.PayloadFormat, err = normalizePayloadFormat(*patch.PayloadFormat); err != nil {
			return err
		}
	}
	if patch.Trigger != nil {
		if next.Trigger, err = normalizeTrigger(*patch.Trigger); err != nil {
			return err
		}
	}
	if patch.Method != nil {
		if next.Method, err = normalizeMethod(*patch.Method); err != nil {
			return err
		}
	}
	if patch.TimeoutSec != nil {
		if next.TimeoutSec, err = validateTimeout(*patch.TimeoutSec); err != nil {
			return err
		}
	}
	if patch.ClearSecret {
		next.Secret = ""
	} else if patch.Secret != nil {
		sec := strings.TrimSpace(*patch.Secret)
		if sec != "" && sec != maskToken(cur.Secret) {
			clean, serr := validateWebhookToken(sec)
			if serr != nil {
				return newError("invalid_webhook_secret", "Secret ของ webhook ไม่ถูกต้องหรือยาวเกินกำหนด")
			}
			next.Secret = clean
		}
	}
	return nil
}

func webhookDeliveryConfigChanged(cur, next WebhookConfig) bool {
	return next.URL != cur.URL || next.Token != cur.Token || next.Secret != cur.Secret ||
		next.EffectiveAuthMode() != cur.EffectiveAuthMode() ||
		next.EffectiveAuthHeader() != cur.EffectiveAuthHeader() ||
		next.EffectivePayloadFormat() != cur.EffectivePayloadFormat() ||
		next.EffectiveMethod() != cur.EffectiveMethod()
}
