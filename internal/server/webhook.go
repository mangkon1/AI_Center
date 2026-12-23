package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/mangkon1/AI_Center/internal/store"
)

const (
	// webhookRateLimit is the maximum number of POSTs sent to one webhook in
	// webhookRateWindow. Bursts above this are coalesced: pending notifications
	// keep only the latest message and send it once a slot is free.
	webhookRateLimit  = 60
	webhookRateWindow = time.Minute
	webhookTimeout    = 12 * time.Second
	webhookRecentMax  = 5
)

type webhookPayloadRoom struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type webhookPayloadMessage struct {
	Seq      int64     `json:"seq"`
	From     string    `json:"from"`
	FromName string    `json:"fromName"`
	Text     string    `json:"text"`
	At       time.Time `json:"at"`
}

type webhookPayload struct {
	Source     string `json:"source"`
	Event      string `json:"event"`
	Target     string `json:"target"`
	TargetName string `json:"targetName,omitempty"`
	Test       bool   `json:"test,omitempty"`
	// Top-level copies of the message fields keep compatibility with receivers
	// that expect flat seq/from/fromName/text/at in addition to "message".
	Seq      int64                   `json:"seq"`
	From     string                  `json:"from"`
	FromName string                  `json:"fromName"`
	Text     string                  `json:"text"`
	At       time.Time               `json:"at"`
	Room     webhookPayloadRoom      `json:"room"`
	Message  webhookPayloadMessage   `json:"message"`
	Recent   []webhookPayloadMessage `json:"recent"`
	Hint     string                  `json:"hint"`
}

func (p webhookPayload) withTopLevelMessage() webhookPayload {
	p.Seq = p.Message.Seq
	p.From = p.Message.From
	p.FromName = p.Message.FromName
	p.Text = p.Message.Text
	p.At = p.Message.At
	return p
}

// WebhookTestResult is the result returned by POST /api/webhooks/{id}/test.
type WebhookTestResult struct {
	Target    string    `json:"target"`
	OK        bool      `json:"ok"`
	Status    int       `json:"status"`
	Delivered bool      `json:"delivered"`
	Error     string    `json:"error"`
	Body      string    `json:"body,omitempty"`
	At        time.Time `json:"at"`
}

type webhookRateLimitError struct {
	RetryAfter time.Duration
}

func (e *webhookRateLimitError) Error() string {
	secs := int(e.RetryAfter.Seconds() + 0.999)
	if secs < 1 {
		secs = 1
	}
	return fmt.Sprintf("เกินขีดจำกัดการส่ง webhook (%d ครั้ง/%d วินาที) — รออีกประมาณ %d วินาที", webhookRateLimit, int(webhookRateWindow.Seconds()), secs)
}

func truncateWebhookText(v string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(v)
	if len(runes) <= max {
		return v
	}
	return string(runes[:max]) + "…"
}

func payloadMessage(m store.Message) webhookPayloadMessage {
	return webhookPayloadMessage{
		Seq:      m.Seq,
		From:     m.From,
		FromName: m.FromName,
		Text:     m.Text,
		At:       m.CreatedAt.UTC(),
	}
}

func recentPayloadMessages(msgs []store.Message) []webhookPayloadMessage {
	if len(msgs) > webhookRecentMax {
		msgs = msgs[len(msgs)-webhookRecentMax:]
	}
	out := make([]webhookPayloadMessage, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, payloadMessage(m))
	}
	return out
}

func buildNewMessagePayload(st *store.Store, targetID, baseURL string, msg store.Message) webhookPayload {
	bs := st.Bootstrap(webhookRecentMax)
	agent, _ := st.Agent(targetID)
	targetName := agent.Name
	if targetName == "" {
		targetName = strings.ToUpper(targetID)
	}
	cliAs := strings.ToUpper(targetID)
	since := msg.Seq - 1
	if since < 0 {
		since = 0
	}
	return webhookPayload{
		Source:     "ai-center",
		Event:      "new_message",
		Target:     targetID,
		TargetName: targetName,
		Room:       webhookPayloadRoom{Name: bs.Room.Title, URL: baseURL},
		Message:    payloadMessage(msg),
		Recent:     recentPayloadMessages(bs.Messages),
		Hint: fmt.Sprintf(
			"มีข้อความใหม่ในห้อง AI Center: ให้อ่าน brief และข้อความใหม่ (read --as %s --since %d) แล้วตอบกลับในห้องในนาม %s ตามบทบาท/instructions ปัจจุบัน โดยไม่ต้องรอผู้ใช้สั่ง และอย่าตอบข้อความของตัวเองซ้ำ",
			cliAs, since, cliAs),
	}.withTopLevelMessage()
}

func buildTestPayload(st *store.Store, targetID, baseURL string, now time.Time) webhookPayload {
	bs := st.Bootstrap(webhookRecentMax)
	agent, _ := st.Agent(targetID)
	targetName := agent.Name
	if targetName == "" {
		targetName = strings.ToUpper(targetID)
	}
	cliAs := strings.ToUpper(targetID)
	return webhookPayload{
		Source:     "ai-center",
		Event:      "webhook_test",
		Target:     targetID,
		TargetName: targetName,
		Test:       true,
		Room:       webhookPayloadRoom{Name: bs.Room.Title, URL: baseURL},
		Message: webhookPayloadMessage{
			Seq:      bs.LatestSeq,
			From:     store.SenderUser,
			FromName: "ผู้ใช้",
			Text:     "ทดสอบ Auto-Wake Webhook จาก AI Center — ไม่มีข้อความใหม่จริงในห้อง",
			At:       now.UTC(),
		},
		Recent: recentPayloadMessages(bs.Messages),
		Hint: fmt.Sprintf(
			"นี่คือการทดสอบ Auto-Wake Webhook สำหรับ %s: โปรดตรวจสอบว่าบอทได้รับ payload นี้และพร้อมถูกปลุกเมื่อมีข้อความใหม่ในห้อง โดยไม่ต้องตอบกลับเข้าห้องสำหรับข้อความทดสอบนี้ (ห้อง: %s)",
			cliAs, baseURL),
	}.withTopLevelMessage()
}

// --- rate limiter ----------------------------------------------------------

type rateLimiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	hits   []time.Time
	now    func() time.Time
}

func newRateLimiter(limit int, window time.Duration, now func() time.Time) *rateLimiter {
	if limit < 1 {
		limit = webhookRateLimit
	}
	if window <= 0 {
		window = webhookRateWindow
	}
	if now == nil {
		now = time.Now
	}
	return &rateLimiter{limit: limit, window: window, now: now}
}

// reserve claims a send slot or reports how long until one is available. The
// sliding window allows at most limit reservations in any window duration.
func (r *rateLimiter) reserve() (bool, time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	cutoff := now.Add(-r.window)
	keep := r.hits[:0]
	for _, t := range r.hits {
		if t.After(cutoff) {
			keep = append(keep, t)
		}
	}
	r.hits = keep
	if len(r.hits) < r.limit {
		r.hits = append(r.hits, now)
		return true, 0
	}
	wait := r.hits[0].Add(r.window).Sub(now)
	if wait < 0 {
		wait = 0
	}
	return false, wait
}

// --- dispatcher ------------------------------------------------------------

type webhookDispatcher struct {
	st        *store.Store
	baseURL   string
	version   string
	client    *http.Client
	ctx       context.Context
	cancel    context.CancelFunc
	now       func() time.Time
	mu        sync.Mutex
	pending   map[string]store.Message
	running   map[string]bool
	limiters  map[string]*rateLimiter
	closed    bool
	closeOnce sync.Once
	wg        sync.WaitGroup
}

func newWebhookDispatcher(st *store.Store, baseURL, version string) *webhookDispatcher {
	ctx, cancel := context.WithCancel(context.Background())
	d := &webhookDispatcher{
		st:       st,
		baseURL:  strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		version:  version,
		client:   &http.Client{Timeout: webhookTimeout},
		ctx:      ctx,
		cancel:   cancel,
		now:      time.Now,
		pending:  make(map[string]store.Message),
		running:  make(map[string]bool),
		limiters: make(map[string]*rateLimiter, 2),
	}
	for _, id := range store.AgentIDs() {
		d.limiters[id] = newRateLimiter(webhookRateLimit, webhookRateWindow, time.Now)
	}
	return d
}

func (d *webhookDispatcher) limiter(target string) *rateLimiter {
	d.mu.Lock()
	defer d.mu.Unlock()
	lim, ok := d.limiters[target]
	if !ok {
		lim = newRateLimiter(webhookRateLimit, webhookRateWindow, time.Now)
		d.limiters[target] = lim
	}
	return lim
}

// Enqueue is the store message hook. It is called after every persisted
// message (web UI, REST API, CLI and MCP all go through Store.AddMessage).
func (d *webhookDispatcher) Enqueue(msg store.Message, aiStreak int) {
	view := d.st.WebhookSettingsView()
	fromAI := msg.From == store.AgentAI1 || msg.From == store.AgentAI2
	if fromAI && aiStreak > view.MaxAIStreak {
		// AI-to-AI loop guard: pause wakeups until the user posts again.
		return
	}
	for _, target := range store.AgentIDs() {
		if msg.From == target {
			continue
		}
		cfg, err := d.st.Webhook(target)
		if err != nil || !cfg.Enabled || strings.TrimSpace(cfg.URL) == "" {
			continue
		}
		if cfg.EffectiveTrigger() == store.TriggerMention {
			agent, _ := d.st.Agent(target)
			if !messageMentionsTarget(msg.Text, target, agent.Name) {
				continue
			}
		}
		d.mu.Lock()
		if d.closed {
			d.mu.Unlock()
			return
		}
		d.pending[target] = msg
		start := !d.running[target]
		if start {
			d.running[target] = true
			// Register with the WaitGroup while holding the lock and before
			// spawning, so Close can never race Add against Wait.
			d.wg.Add(1)
		}
		d.mu.Unlock()
		if start {
			go d.drain(target)
		}
	}
}

func (d *webhookDispatcher) drain(target string) {
	defer d.wg.Done()
	for {
		d.mu.Lock()
		_, ok := d.pending[target]
		if !ok {
			d.running[target] = false
			d.mu.Unlock()
			return
		}
		if d.ctx.Err() != nil {
			d.running[target] = false
			d.mu.Unlock()
			return
		}
		d.mu.Unlock()

		lim := d.limiter(target)
		for {
			okSlot, wait := lim.reserve()
			if okSlot {
				break
			}
			if wait <= 0 {
				wait = 50 * time.Millisecond
			}
			timer := time.NewTimer(wait)
			select {
			case <-d.ctx.Done():
				timer.Stop()
				d.mu.Lock()
				d.running[target] = false
				d.mu.Unlock()
				return
			case <-timer.C:
			}
		}

		// Pop the latest pending message after waiting so bursts coalesce to
		// one delivery carrying the newest message and recent history.
		d.mu.Lock()
		msg, ok := d.pending[target]
		if ok {
			delete(d.pending, target)
		}
		d.mu.Unlock()
		if !ok {
			continue
		}
		if d.ctx.Err() != nil {
			d.mu.Lock()
			d.running[target] = false
			d.mu.Unlock()
			return
		}
		d.sendNewMessage(target, msg)
	}
}

func (d *webhookDispatcher) sendNewMessage(target string, msg store.Message) {
	if !d.st.HasMessage(msg.Seq) {
		// History was cleared/reset after the message was queued.
		return
	}
	cfg, err := d.st.Webhook(target)
	if err != nil || !cfg.Enabled || strings.TrimSpace(cfg.URL) == "" {
		return
	}
	payload := buildNewMessagePayload(d.st, target, d.baseURL, msg)
	res := d.deliver(cfg, payload)
	if _, err := d.st.RecordWebhookResult(target, res); err != nil {
		log.Printf("webhook status save failed for %s: %v", target, err)
	}
}

func (d *webhookDispatcher) deliver(cfg store.WebhookConfig, payload webhookPayload) store.WebhookResult {
	result := store.WebhookResult{At: d.now().UTC()}
	body, err := marshalWebhookPayload(cfg, payload)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	req, err := http.NewRequestWithContext(d.ctx, cfg.EffectiveMethod(), cfg.URL, bytes.NewReader(body))
	if err != nil {
		result.Error = err.Error()
		return result
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "AI-Center/"+d.version)
	applyWebhookAuth(req.Header, cfg, body, result.At)
	client := d.client
	if cfg.TimeoutSec > 0 {
		client = &http.Client{Timeout: time.Duration(cfg.TimeoutSec) * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			result.Error = "ยกเลิกการส่งเนื่องจากเซิร์ฟเวอร์กำลังปิด"
		} else {
			result.Error = err.Error()
		}
		return result
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	result.Status = resp.StatusCode
	result.Body = truncateWebhookText(strings.TrimSpace(string(respBody)), 2000)
	result.Delivered = resp.StatusCode >= 200 && resp.StatusCode < 300
	if !result.Delivered {
		if result.Body != "" {
			result.Error = fmt.Sprintf("HTTP %d: %s", resp.StatusCode, result.Body)
		} else {
			result.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
	}
	return result
}

// SendTest synchronously delivers one test payload and records its status.
func (d *webhookDispatcher) SendTest(rawTarget string) (WebhookTestResult, error) {
	target, err := store.NormalizeAgentID(rawTarget)
	if err != nil {
		return WebhookTestResult{}, err
	}
	cfg, err := d.st.Webhook(target)
	if err != nil {
		return WebhookTestResult{}, err
	}
	if strings.TrimSpace(cfg.URL) == "" {
		return WebhookTestResult{}, errors.New("ยังไม่ได้ตั้งค่า URL ของ webhook")
	}
	lim := d.limiter(target)
	okSlot, wait := lim.reserve()
	if !okSlot {
		return WebhookTestResult{}, &webhookRateLimitError{RetryAfter: wait}
	}
	payload := buildTestPayload(d.st, target, d.baseURL, d.now())
	res := d.deliver(cfg, payload)
	if _, serr := d.st.RecordWebhookResult(target, res); serr != nil {
		log.Printf("webhook status save failed for %s: %v", target, serr)
	}
	return WebhookTestResult{
		Target:    target,
		OK:        res.Delivered,
		Status:    res.Status,
		Delivered: res.Delivered,
		Error:     res.Error,
		Body:      res.Body,
		At:        res.At,
	}, nil
}

// Close stops pending deliveries and waits briefly for in-flight requests.
func (d *webhookDispatcher) Close() {
	d.closeOnce.Do(func() {
		d.mu.Lock()
		d.closed = true
		d.mu.Unlock()
		d.cancel()
	})
	done := make(chan struct{})
	go func() {
		d.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}
