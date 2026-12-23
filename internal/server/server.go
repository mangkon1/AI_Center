// Package server exposes the HTTP API, SSE stream, MCP endpoint and embedded
// web UI for AI Center.
package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mangkon1/AI_Center/internal/mcp"
	"github.com/mangkon1/AI_Center/internal/store"
	"github.com/mangkon1/AI_Center/web"
)

// Config configures a Server.
type Config struct {
	Store      *store.Store
	Version    string
	Host       string
	Port       int
	Executable string
}

// Server holds the HTTP handlers and dependencies.
type Server struct {
	cfg      Config
	started  time.Time
	mux      *http.ServeMux
	mcp      *mcp.Handler
	webhooks *webhookDispatcher
}

// New constructs a Server and registers all routes.
func New(cfg Config) *Server {
	if cfg.Version == "" {
		cfg.Version = "0.0.0"
	}
	s := &Server{
		cfg:     cfg,
		started: time.Now(),
		mux:     http.NewServeMux(),
	}
	s.mcp = mcp.New(cfg.Store, cfg.Version, func(agentID, baseURL string) (string, error) {
		return BuildBriefWithExecutable(cfg.Store, agentID, baseURL, cfg.Executable)
	})
	s.webhooks = newWebhookDispatcher(cfg.Store, s.publicBaseURL(), cfg.Version)
	cfg.Store.SetMessageHook(s.webhooks.Enqueue)
	s.routes()
	return s
}

// Close stops background webhook deliveries. It is safe to call after the HTTP
// server has been shut down.
func (s *Server) Close() {
	if s.webhooks != nil {
		s.webhooks.Close()
	}
}

func (s *Server) publicBaseURL() string {
	host := strings.TrimSpace(s.cfg.Host)
	switch host {
	case "", "0.0.0.0", "::", "[::]":
		host = "127.0.0.1"
	}
	port := s.cfg.Port
	if port <= 0 {
		port = 8787
	}
	return "http://" + net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port))
}

// Handler returns the root HTTP handler with middleware applied.
func (s *Server) Handler() http.Handler {
	return s.recoverMiddleware(s.securityMiddleware(s.corsMiddleware(s.mux)))
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/presence", s.handlePresence)
	s.mux.HandleFunc("GET /api/messages", s.handleListMessages)
	s.mux.HandleFunc("POST /api/messages", s.handleCreateMessage)
	s.mux.HandleFunc("DELETE /api/messages", s.handleClearMessages)
	s.mux.HandleFunc("GET /api/agents/{id}", s.handleGetAgent)
	s.mux.HandleFunc("PUT /api/agents/{id}", s.handleUpdateAgent)
	s.mux.HandleFunc("POST /api/agents/{id}/seen", s.handleSeenAgent)
	s.mux.HandleFunc("GET /api/agents/{id}/brief", s.handleBrief)
	s.mux.HandleFunc("PUT /api/room", s.handleUpdateRoom)
	s.mux.HandleFunc("POST /api/reset", s.handleReset)
	s.mux.HandleFunc("GET /api/webhooks", s.handleGetWebhooks)
	s.mux.HandleFunc("PUT /api/webhooks", s.handleUpdateWebhooks)
	s.mux.HandleFunc("PUT /api/webhooks/{id}", s.handleUpdateWebhook)
	s.mux.HandleFunc("POST /api/webhooks/{id}/test", s.handleTestWebhook)
	s.mux.HandleFunc("PUT /api/settings", s.handleUpdateSettings)
	s.mux.HandleFunc("GET /api/events", s.handleEvents)

	s.mux.Handle("/mcp", s.mcp)

	s.mux.Handle("GET /assets/", s.staticHandler())
	s.mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/assets/favicon.svg", http.StatusMovedPermanently)
	})
	s.mux.HandleFunc("GET /{$}", s.handleIndex)
}

// --- middleware -----------------------------------------------------------

func (s *Server) recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic in %s %s: %v", r.Method, r.URL.Path, rec)
				writeError(w, http.StatusInternalServerError, "เกิดข้อผิดพลาดภายในเซิร์ฟเวอร์")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) securityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		if !strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/mcp" {
			h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		isAPI := strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/mcp"
		if isAPI {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", "*")
			h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Content-Type, Accept, MCP-Protocol-Version, Mcp-Session-Id")
			h.Set("Access-Control-Expose-Headers", "Mcp-Session-Id")
			h.Set("Access-Control-Max-Age", "86400")
		}
		if r.Method == http.MethodOptions && isAPI {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// --- static / web UI ------------------------------------------------------

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	page, err := web.Files.ReadFile("index.html")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "ไม่พบหน้าเว็บที่ฝังไว้ในโปรแกรม")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(page)
}

func (s *Server) staticHandler() http.Handler {
	fileServer := http.FileServerFS(web.Files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(r.URL.Path, ".woff2") {
			w.Header().Set("Cache-Control", "public, max-age=86400")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		fileServer.ServeHTTP(w, r)
	})
}

// --- helpers --------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func storeErrorStatus(err error) int {
	var se *store.Error
	if errors.As(err, &se) {
		if se.Code == "agent_not_found" {
			return http.StatusNotFound
		}
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

func writeStoreError(w http.ResponseWriter, err error) {
	status := storeErrorStatus(err)
	if status == http.StatusInternalServerError {
		log.Printf("internal error: %v", err)
		writeError(w, status, "เกิดข้อผิดพลาดในการบันทึกข้อมูล")
		return
	}
	writeError(w, status, err.Error())
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return errors.New("ข้อมูลที่ส่งมีขนาดใหญ่เกินกำหนด")
		}
		return errors.New("รูปแบบ JSON ไม่ถูกต้อง")
	}
	return nil
}

func queryInt64(r *http.Request, name string, def int64) (int64, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return def, nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("ค่า %s ต้องเป็นจำนวนเต็ม", name)
	}
	return v, nil
}

func (s *Server) baseURL(r *http.Request) string {
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = fmt.Sprintf("127.0.0.1:%d", s.cfg.Port)
	}
	return "http://" + host
}

func (s *Server) touchIfRequested(w http.ResponseWriter, r *http.Request) bool {
	raw := strings.TrimSpace(r.URL.Query().Get("as"))
	if raw == "" {
		return true
	}
	if strings.EqualFold(raw, store.SenderUser) {
		return true
	}
	id, err := store.NormalizeAgentID(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "ค่า as ต้องเป็น ai1 หรือ ai2")
		return false
	}
	if err := s.cfg.Store.TouchAgent(id); err != nil {
		writeStoreError(w, err)
		return false
	}
	return true
}

func humanDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	secs := int64(d.Seconds())
	if secs < 60 {
		return fmt.Sprintf("%ds", secs)
	}
	mins := secs / 60
	if mins < 60 {
		return fmt.Sprintf("%dm%02ds", mins, secs%60)
	}
	hrs := mins / 60
	return fmt.Sprintf("%dh%02dm", hrs, mins%60)
}

// --- API handlers ---------------------------------------------------------

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	bs := s.cfg.Store.Bootstrap(1)
	writeJSON(w, http.StatusOK, map[string]any{
		"status":        "ok",
		"app":           "AI Center",
		"version":       s.cfg.Version,
		"time":          time.Now().UTC(),
		"uptime":        humanDuration(time.Since(s.started)),
		"uptimeSeconds": int64(time.Since(s.started).Seconds()),
		"port":          s.cfg.Port,
		"messages":      bs.TotalMessages,
		"latestSeq":     bs.LatestSeq,
		"dataDir":       s.cfg.Store.Dir(),
		"executable":    s.cfg.Executable,
		"runtimeFile":   filepath.Join(s.cfg.Store.Dir(), "runtime.json"),
		"mcpEndpoint":   s.baseURL(r) + "/mcp",
		"apiVersion":    "v1",
		"maxTextRunes":  store.MaxTextRunes,
		"onlineWindowS": int(store.OnlineWindow.Seconds()),
	})
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	bs := s.cfg.Store.Bootstrap(store.DefaultBootstrapLimit)
	webhookView := s.cfg.Store.WebhookSettingsView()
	writeJSON(w, http.StatusOK, map[string]any{
		"room":                      bs.Room,
		"agents":                    bs.Agents,
		"messages":                  bs.Messages,
		"latestSeq":                 bs.LatestSeq,
		"totalMessages":             bs.TotalMessages,
		"hasOlder":                  bs.HasOlder,
		"messageLimit":              store.DefaultBootstrapLimit,
		"serverTime":                bs.ServerTime,
		"version":                   s.cfg.Version,
		"dataDir":                   s.cfg.Store.Dir(),
		"executable":                s.cfg.Executable,
		"runtimeFile":               filepath.Join(s.cfg.Store.Dir(), "runtime.json"),
		"onlineWindowS":             int(store.OnlineWindow.Seconds()),
		"webhooks":                  webhookView.Webhooks,
		"maxAiStreak":               webhookView.MaxAIStreak,
		"maxAiStreakLimit":          store.MaxAIStreakLimit,
		"defaultMaxAiStreak":        store.DefaultMaxAIStreak,
		"webhookRateLimitPerMinute": webhookRateLimit,
		"limits": map[string]int{
			"maxTextRunes":         store.MaxTextRunes,
			"maxNameRunes":         store.MaxNameRunes,
			"maxRoleRunes":         store.MaxRoleRunes,
			"maxInstructionsRunes": store.MaxInstructionsRunes,
			"maxRoomTitleRunes":    store.MaxRoomTitleRunes,
		},
	})
}

func (s *Server) handlePresence(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"presence":      s.cfg.Store.Presence(),
		"windowSeconds": int(store.OnlineWindow.Seconds()),
		"serverTime":    time.Now().UTC(),
	})
}

func (s *Server) handleListMessages(w http.ResponseWriter, r *http.Request) {
	since, err := queryInt64(r, "since", 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	limit64, err := queryInt64(r, "limit", 100)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if limit64 > 500 {
		limit64 = 500
	}
	if limit64 < 0 {
		limit64 = 0
	}
	if !s.touchIfRequested(w, r) {
		return
	}
	page := s.cfg.Store.ListMessages(since, int(limit64))
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) handleCreateMessage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		From string `json:"from"`
		Text string `json:"text"`
	}
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	msg, err := s.cfg.Store.AddMessage(body.From, body.Text)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"message":   msg,
		"latestSeq": s.cfg.Store.LatestSeq(),
	})
}

func (s *Server) handleClearMessages(w http.ResponseWriter, r *http.Request) {
	if !strings.EqualFold(r.URL.Query().Get("confirm"), "yes") {
		writeError(w, http.StatusBadRequest, "ต้องยืนยันการล้างประวัติด้วย ?confirm=yes")
		return
	}
	cleared, err := s.cfg.Store.ClearMessages()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"cleared":   cleared,
		"latestSeq": s.cfg.Store.LatestSeq(),
	})
}

func (s *Server) handleReset(w http.ResponseWriter, r *http.Request) {
	if err := s.cfg.Store.ResetAll(); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"latestSeq": s.cfg.Store.LatestSeq(),
	})
}

func (s *Server) handleGetAgent(w http.ResponseWriter, r *http.Request) {
	agent, err := s.cfg.Store.Agent(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agent": agent})
}

func (s *Server) handleUpdateAgent(w http.ResponseWriter, r *http.Request) {
	var patch store.AgentPatch
	if err := decodeJSONBody(w, r, &patch); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	agent, err := s.cfg.Store.UpdateAgent(r.PathValue("id"), patch)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agent": agent})
}

func (s *Server) handleSeenAgent(w http.ResponseWriter, r *http.Request) {
	id, err := store.NormalizeAgentID(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if err := s.cfg.Store.TouchAgent(id); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}

func (s *Server) handleBrief(w http.ResponseWriter, r *http.Request) {
	id, err := store.NormalizeAgentID(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if !s.touchIfRequested(w, r) {
		return
	}
	agent, err := s.cfg.Store.Agent(id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	brief, err := BuildBriefWithExecutable(s.cfg.Store, id, s.baseURL(r), s.cfg.Executable)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"agentId":    id,
		"agent":      agent,
		"brief":      brief,
		"latestSeq":  s.cfg.Store.LatestSeq(),
		"baseUrl":    s.baseURL(r),
		"mcpUrl":     s.baseURL(r) + "/mcp",
		"serverTime": time.Now().UTC(),
	})
}

func (s *Server) handleUpdateRoom(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title string `json:"title"`
	}
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	room, err := s.cfg.Store.UpdateRoom(body.Title)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"room": room})
}

// --- Auto-Wake webhooks ---------------------------------------------------

func (s *Server) webhookSnapshot() map[string]any {
	view := s.cfg.Store.WebhookSettingsView()
	return map[string]any{
		"webhooks":           view.Webhooks,
		"maxAiStreak":        view.MaxAIStreak,
		"maxAiStreakLimit":   store.MaxAIStreakLimit,
		"defaultMaxAiStreak": store.DefaultMaxAIStreak,
		"rateLimitPerMinute": webhookRateLimit,
		"rateWindowSeconds":  int(webhookRateWindow / time.Second),
		"serverTime":         time.Now().UTC(),
	}
}

func (s *Server) handleGetWebhooks(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.webhookSnapshot())
}

func (s *Server) handleUpdateWebhook(w http.ResponseWriter, r *http.Request) {
	var patch store.WebhookPatch
	if err := decodeJSONBody(w, r, &patch); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	view, err := s.cfg.Store.UpdateWebhook(r.PathValue("id"), patch)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	resp := s.webhookSnapshot()
	resp["webhook"] = view
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleUpdateWebhooks(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target        string                        `json:"target"`
		URL           *string                       `json:"url"`
		Token         *string                       `json:"token"`
		Enabled       *bool                         `json:"enabled"`
		ClearToken    bool                          `json:"clearToken"`
		AuthMode      *string                       `json:"authMode"`
		AuthHeader    *string                       `json:"authHeader"`
		Secret        *string                       `json:"secret"`
		ClearSecret   bool                          `json:"clearSecret"`
		PayloadFormat *string                       `json:"payloadFormat"`
		Trigger       *string                       `json:"trigger"`
		Method        *string                       `json:"method"`
		TimeoutSec    *int                          `json:"timeoutSec"`
		MaxAIStreak   *int                          `json:"maxAiStreak"`
		Webhooks      map[string]store.WebhookPatch `json:"webhooks"`
	}
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	changed := false
	hasOptions := body.AuthMode != nil || body.AuthHeader != nil || body.Secret != nil || body.ClearSecret ||
		body.PayloadFormat != nil || body.Trigger != nil || body.Method != nil || body.TimeoutSec != nil
	if body.Target != "" || body.URL != nil || body.Token != nil || body.Enabled != nil || body.ClearToken || hasOptions {
		if strings.TrimSpace(body.Target) == "" {
			writeError(w, http.StatusBadRequest, "ต้องระบุ target (ai1 หรือ ai2)")
			return
		}
		patch := store.WebhookPatch{
			URL:           body.URL,
			Token:         body.Token,
			Enabled:       body.Enabled,
			ClearToken:    body.ClearToken,
			AuthMode:      body.AuthMode,
			AuthHeader:    body.AuthHeader,
			Secret:        body.Secret,
			ClearSecret:   body.ClearSecret,
			PayloadFormat: body.PayloadFormat,
			Trigger:       body.Trigger,
			Method:        body.Method,
			TimeoutSec:    body.TimeoutSec,
		}
		if _, err := s.cfg.Store.UpdateWebhook(body.Target, patch); err != nil {
			writeStoreError(w, err)
			return
		}
		changed = true
	}
	for _, id := range store.AgentIDs() {
		patch, ok := body.Webhooks[id]
		if !ok {
			continue
		}
		if _, err := s.cfg.Store.UpdateWebhook(id, patch); err != nil {
			writeStoreError(w, err)
			return
		}
		changed = true
	}
	if body.MaxAIStreak != nil {
		if _, err := s.cfg.Store.UpdateMaxAIStreak(*body.MaxAIStreak); err != nil {
			writeStoreError(w, err)
			return
		}
		changed = true
	}
	if !changed {
		writeError(w, http.StatusBadRequest, "ไม่มีข้อมูลการตั้งค่าที่จะอัปเดต")
		return
	}
	writeJSON(w, http.StatusOK, s.webhookSnapshot())
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		MaxAIStreak *int `json:"maxAiStreak"`
	}
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.MaxAIStreak == nil {
		writeError(w, http.StatusBadRequest, "ต้องระบุ maxAiStreak")
		return
	}
	if _, err := s.cfg.Store.UpdateMaxAIStreak(*body.MaxAIStreak); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.webhookSnapshot())
}

func (s *Server) handleTestWebhook(w http.ResponseWriter, r *http.Request) {
	result, err := s.webhooks.SendTest(r.PathValue("id"))
	if err != nil {
		var rl *webhookRateLimitError
		if errors.As(err, &rl) {
			secs := int(rl.RetryAfter.Seconds() + 0.999)
			if secs < 1 {
				secs = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			writeError(w, http.StatusTooManyRequests, err.Error())
			return
		}
		writeStoreError(w, err)
		return
	}
	resp := s.webhookSnapshot()
	resp["result"] = result
	if wh, ok := resp["webhooks"].(map[string]store.WebhookView); ok {
		resp["webhook"] = wh[result.Target]
	}
	writeJSON(w, http.StatusOK, resp)
}

// --- SSE ------------------------------------------------------------------

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	events, cancel := s.cfg.Store.Subscribe()
	defer cancel()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	if _, err := fmt.Fprint(w, "retry: 2000\n\n"); err != nil {
		return
	}
	hello, _ := json.Marshal(map[string]any{
		"latestSeq": s.cfg.Store.LatestSeq(),
		"time":      time.Now().UTC(),
		"version":   s.cfg.Version,
	})
	if _, err := fmt.Fprintf(w, "event: hello\ndata: %s\n\n", hello); err != nil {
		return
	}
	if err := rc.Flush(); err != nil {
		return
	}

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-events:
			if !ok {
				return
			}
			payload, err := json.Marshal(ev.Data)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, payload); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		}
	}
}

var _ fs.FS = web.Files // compile-time reminder that the UI is embedded in the exe
