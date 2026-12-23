package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"

	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mangkon1/AI_Center/internal/store"
)

func hmacSHA256(key, msg []byte) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(msg)
	return mac.Sum(nil)
}

func randomWebhookID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "msg_" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return "msg_" + hex.EncodeToString(b[:])
}

// standardWebhookKey decodes a Standard Webhooks secret ("whsec_<base64>").
// Secrets without the prefix are used as raw bytes.
func standardWebhookKey(secret string) []byte {
	s := strings.TrimSpace(secret)
	if rest, ok := strings.CutPrefix(s, "whsec_"); ok {
		if k, err := base64.StdEncoding.DecodeString(rest); err == nil && len(k) > 0 {
			return k
		}
		if k, err := base64.RawStdEncoding.DecodeString(rest); err == nil && len(k) > 0 {
			return k
		}
	}
	return []byte(s)
}

// applyWebhookAuth adds authentication headers according to the configured
// auth mode. The default "auto" mode reproduces the original behaviour
// (Authorization: Bearer <token> plus X-Hub-Signature-256 signed with the
// token) except that pasted "Authorization:"/"Bearer " prefixes are removed
// so the header never becomes "Bearer Bearer ...".
func applyWebhookAuth(h http.Header, cfg store.WebhookConfig, body []byte, now time.Time) {
	token := strings.TrimSpace(cfg.Token)
	secret := strings.TrimSpace(cfg.Secret)
	switch cfg.EffectiveAuthMode() {
	case store.AuthModeNone:
		return
	case store.AuthModeBearer:
		if t := store.NormalizeBearerToken(token); t != "" {
			h.Set("Authorization", "Bearer "+t)
		}
	case store.AuthModeHMAC:
		key := secret
		if key == "" {
			key = store.NormalizeBearerToken(token)
		}
		if key != "" {
			h.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(hmacSHA256([]byte(key), body)))
		}
	case store.AuthModeStandardWebhooks:
		key := secret
		if key == "" {
			key = token
		}
		if key == "" {
			return
		}
		id := randomWebhookID()
		ts := strconv.FormatInt(now.Unix(), 10)
		signed := []byte(id + "." + ts + "." + string(body))
		sig := base64.StdEncoding.EncodeToString(hmacSHA256(standardWebhookKey(key), signed))
		h.Set("webhook-id", id)
		h.Set("webhook-timestamp", ts)
		h.Set("webhook-signature", "v1,"+sig)
	case store.AuthModeCustomHeader:
		if token != "" {
			h.Set(cfg.EffectiveAuthHeader(), token)
		}
	default: // auto (legacy)
		if token == "" {
			return
		}
		t := store.NormalizeBearerToken(token)
		if t == "" {
			t = token
		}
		h.Set("Authorization", "Bearer "+t)
		h.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(hmacSHA256([]byte(t), body)))
	}
}

// marshalWebhookPayload encodes the payload. The standard format is the
// original JSON byte-for-byte. The compatible format adds "content" (Discord)
// and a plain-text "summary", and keeps top-level "text" (Slack/generic receivers).
func marshalWebhookPayload(cfg store.WebhookConfig, payload webhookPayload) ([]byte, error) {
	if cfg.EffectivePayloadFormat() != store.PayloadCompatible {
		return json.Marshal(payload)
	}
	summary := strings.TrimSpace(payload.FromName + ": " + payload.Text)
	if payload.Hint != "" {
		summary += "\n\n" + payload.Hint
	}
	return json.Marshal(struct {
		webhookPayload
		Content string `json:"content"`
		Summary string `json:"summary"`
	}{webhookPayload: payload, Content: summary, Summary: summary})
}

// messageMentionsTarget reports whether text addresses the target agent by id
// or display name (case-insensitive), e.g. "AI2", "@ai2", "AI2 — ช่วยตรวจ".
func messageMentionsTarget(text, targetID, targetName string) bool {
	lower := strings.ToLower(text)
	needles := []string{strings.ToLower(targetID)}
	if n := strings.ToLower(strings.TrimSpace(targetName)); n != "" && n != strings.ToLower(targetID) {
		needles = append(needles, n)
	}
	for _, n := range needles {
		if n == "" {
			continue
		}
		idx := 0
		for {
			i := strings.Index(lower[idx:], n)
			if i < 0 {
				break
			}
			start := idx + i
			end := start + len(n)
			beforeOK := start == 0 || !isMentionWordByte(lower[start-1])
			afterOK := end == len(lower) || !isMentionWordByte(lower[end])
			if beforeOK && afterOK {
				return true
			}
			idx = start + 1
		}
	}
	return false
}

func isMentionWordByte(b byte) bool {
	return b == '_' || (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}
