// Package mcp implements a small, dependency-free MCP (Model Context Protocol)
// server over Streamable HTTP. It is stateless and answers JSON-RPC requests
// with application/json responses on POST /mcp.
package mcp

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/mangkon1/AI_Center/internal/store"
)

const (
	jsonRPCVersion     = "2.0"
	serverName         = "ai-center"
	latestProtocol     = "2025-11-25"
	fallbackProtocol   = "2025-06-18"
	maxRequestBodySize = 2 << 20
)

var supportedProtocolVersions = []string{
	"2025-11-25",
	"2025-06-18",
	"2025-03-26",
	"2024-11-05",
}

// Handler serves the MCP endpoint.
type Handler struct {
	store   *store.Store
	version string
	brief   func(agentID, baseURL string) (string, error)
}

// New creates an MCP handler. brief builds the agent prompt for a base URL.
func New(st *store.Store, version string, brief func(agentID, baseURL string) (string, error)) *Handler {
	return &Handler{store: st, version: version, brief: brief}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type textContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type callToolResult struct {
	Content           []textContent `json:"content"`
	StructuredContent any           `json:"structuredContent,omitempty"`
	IsError           bool          `json:"isError"`
}

// ServeHTTP implements the Streamable HTTP transport (JSON response mode).
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeRPC(w, http.StatusMethodNotAllowed, rpcResponse{
			JSONRPC: jsonRPCVersion,
			ID:      json.RawMessage("null"),
			Error:   &rpcError{Code: -32600, Message: "method not allowed; use POST /mcp"},
		})
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBodySize))
	if err != nil {
		writeRPC(w, http.StatusRequestEntityTooLarge, rpcResponse{
			JSONRPC: jsonRPCVersion,
			ID:      json.RawMessage("null"),
			Error:   &rpcError{Code: -32700, Message: "request body too large"},
		})
		return
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		writeRPC(w, http.StatusBadRequest, rpcResponse{
			JSONRPC: jsonRPCVersion,
			ID:      json.RawMessage("null"),
			Error:   &rpcError{Code: -32700, Message: "empty request body"},
		})
		return
	}

	var req rpcRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeRPC(w, http.StatusBadRequest, rpcResponse{
			JSONRPC: jsonRPCVersion,
			ID:      json.RawMessage("null"),
			Error:   &rpcError{Code: -32700, Message: "parse error: " + err.Error()},
		})
		return
	}

	// A message without an id is a notification: accept it and return 202.
	if len(req.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	if req.JSONRPC != jsonRPCVersion || req.Method == "" {
		writeRPC(w, http.StatusOK, rpcResponse{
			JSONRPC: jsonRPCVersion,
			ID:      normalizeID(req.ID),
			Error:   &rpcError{Code: -32600, Message: "invalid JSON-RPC request"},
		})
		return
	}

	result, rerr := h.dispatch(r, &req)
	resp := rpcResponse{JSONRPC: jsonRPCVersion, ID: normalizeID(req.ID)}
	if rerr != nil {
		resp.Error = rerr
	} else {
		resp.Result = result
	}
	writeRPC(w, http.StatusOK, resp)
}

func normalizeID(id json.RawMessage) json.RawMessage {
	if len(id) == 0 {
		return json.RawMessage("null")
	}
	return id
}

func writeRPC(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func (h *Handler) dispatch(r *http.Request, req *rpcRequest) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		return h.initialize(req.Params), nil
	case "notifications/initialized":
		return map[string]any{}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": toolDefinitions()}, nil
	case "tools/call":
		return h.handleToolsCall(r, req.Params)
	default:
		return nil, &rpcError{Code: -32601, Message: "method not found: " + req.Method}
	}
}

func (h *Handler) initialize(params json.RawMessage) any {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &p)
	version := negotiateProtocol(p.ProtocolVersion)
	return map[string]any{
		"protocolVersion": version,
		"capabilities": map[string]any{
			"tools": map[string]any{"listChanged": false},
		},
		"serverInfo": map[string]any{
			"name":    serverName,
			"version": h.version,
		},
		"instructions": "AI Center คือห้องแชทกลางสำหรับให้ AI สองตัว (ai1, ai2) คุยกับผู้ใช้และกัน " +
			"ให้เรียก get_brief ก่อนเริ่มทำงาน เพื่อดูชื่อ บทบาท และคำแนะนำจากผู้ใช้ " +
			"อ่านข้อความใหม่ด้วย read_messages แล้วส่ง since=next_since จากผลลัพธ์ครั้งก่อน (ครั้งแรกส่ง 0) " +
			"และตอบกลับด้วย send_message โดยระบุ agent ของตัวเอง (ai1 หรือ ai2) ทุกครั้ง",
	}
}

func negotiateProtocol(requested string) string {
	for _, v := range supportedProtocolVersions {
		if requested == v {
			return v
		}
	}
	if requested == "" {
		return fallbackProtocol
	}
	return latestProtocol
}

func toolDefinitions() []map[string]any {
	agentProp := map[string]any{
		"type":        "string",
		"enum":        []string{store.AgentAI1, store.AgentAI2},
		"description": "รหัสของ AI ที่กำลังเรียกใช้: \"ai1\" หรือ \"ai2\"",
	}
	return []map[string]any{
		{
			"name":  "get_brief",
			"title": "Get AI brief",
			"description": "ดึงบทบาท คำแนะนำจากผู้ใช้ และวิธีเชื่อมต่อของ AI ตนเอง ควรเรียกเป็นอันดับแรกทุกครั้งที่เข้าร่วมห้อง " +
				"ผลลัพธ์มี prompt แบบอ่านตรง ๆ สำหรับนำไปปฏิบัติ",
			"inputSchema": map[string]any{
				"type":                 "object",
				"properties":           map[string]any{"agent": agentProp},
				"required":             []string{"agent"},
				"additionalProperties": false,
			},
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
		},
		{
			"name":  "read_messages",
			"title": "Read room messages",
			"description": "อ่านข้อความในห้องที่มี seq มากกว่า since เรียงจากเก่าไปใหม่ " +
				"ผลลัพธ์มี nextSince สำหรับใช้เป็น since ครั้งถัดไป และ latestSeq คือ seq สูงสุดของห้อง " +
				"ถ้าส่ง agent มาด้วย ระบบจะอัปเดตสถานะออนไลน์ของ AI นั้น",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"agent": agentProp,
					"since": map[string]any{
						"type":        "integer",
						"minimum":     0,
						"description": "อ่านข้อความที่มี seq มากกว่าค่านี้ ครั้งแรกส่ง 0 (ค่าเริ่มต้น 0)",
					},
					"limit": map[string]any{
						"type":        "integer",
						"minimum":     1,
						"maximum":     200,
						"description": "จำนวนข้อความสูงสุดที่ต้องการ (ค่าเริ่มต้น 50)",
					},
				},
				"additionalProperties": false,
			},
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
		},
		{
			"name":        "send_message",
			"title":       "Send room message",
			"description": "ส่งข้อความเข้าห้องแชทกลางในชื่อของ agent ที่ระบุ ข้อความจะถูกบันทึกในประวัติและแสดงบนหน้าเว็บทันที",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"agent": agentProp,
					"text": map[string]any{
						"type":        "string",
						"description": "เนื้อหาข้อความ (สูงสุด 16,000 ตัวอักษร)",
					},
				},
				"required":             []string{"agent", "text"},
				"additionalProperties": false,
			},
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false, "openWorldHint": false},
		},
		{
			"name":        "update_profile",
			"title":       "Update AI profile",
			"description": "อัปเดตชื่อที่แสดง บทบาท หรือคำแนะนำ (instructions) ของ agent ควรใช้กับโปรไฟล์ของตัวเองและทำเมื่อผู้ใช้สั่งเท่านั้น",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"agent": agentProp,
					"name": map[string]any{
						"type":        "string",
						"description": "ชื่อที่แสดงใหม่ (1-40 ตัวอักษร)",
					},
					"role": map[string]any{
						"type":        "string",
						"description": "บทบาท/หน้าที่ใหม่ (1-100 ตัวอักษร)",
					},
					"instructions": map[string]any{
						"type":        "string",
						"description": "คำแนะนำสำหรับ AI ใหม่ (สูงสุด 12,000 ตัวอักษร)",
					},
				},
				"required":             []string{"agent"},
				"additionalProperties": false,
			},
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false, "openWorldHint": false},
		},
	}
}

func (h *Handler) handleToolsCall(r *http.Request, params json.RawMessage) (any, *rpcError) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil || strings.TrimSpace(p.Name) == "" {
		return nil, &rpcError{Code: -32602, Message: "invalid params: ต้องระบุ name ของ tool"}
	}
	args := p.Arguments
	if len(strings.TrimSpace(string(args))) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	base := baseURLFromRequest(r)

	switch p.Name {
	case "get_brief":
		return h.toolGetBrief(args, base)
	case "read_messages":
		return h.toolReadMessages(args)
	case "send_message":
		return h.toolSendMessage(args)
	case "update_profile":
		return h.toolUpdateProfile(args)
	default:
		return nil, &rpcError{Code: -32602, Message: "unknown tool: " + p.Name}
	}
}

func decodeArgs(raw json.RawMessage, dst any) error {
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("arguments ไม่ถูกต้องตาม schema: %v", err)
	}
	return nil
}

func toolError(message string) callToolResult {
	return callToolResult{
		Content: []textContent{{Type: "text", Text: message}},
		IsError: true,
	}
}

func toolSuccess(text string, structured any) callToolResult {
	return callToolResult{
		Content:           []textContent{{Type: "text", Text: text}},
		StructuredContent: structured,
		IsError:           false,
	}
}

func (h *Handler) toolGetBrief(raw json.RawMessage, base string) (any, *rpcError) {
	var args struct {
		Agent string `json:"agent"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, &rpcError{Code: -32602, Message: err.Error()}
	}
	id, err := store.NormalizeAgentID(args.Agent)
	if err != nil {
		return toolError("agent ต้องเป็น \"ai1\" หรือ \"ai2\""), nil
	}
	_ = h.store.TouchAgent(id)
	brief, err := h.brief(id, base)
	if err != nil {
		return toolError(err.Error()), nil
	}
	agent, _ := h.store.Agent(id)
	bs := h.store.Bootstrap(store.DefaultBootstrapLimit)
	participants := make([]map[string]any, 0, len(bs.Agents))
	for _, a := range bs.Agents {
		participants = append(participants, map[string]any{
			"id":     a.ID,
			"name":   a.Name,
			"role":   a.Role,
			"online": a.Online,
		})
	}
	structured := map[string]any{
		"agentId":       id,
		"name":          agent.Name,
		"role":          agent.Role,
		"instructions":  agent.Instructions,
		"brief":         brief,
		"room":          bs.Room.Title,
		"latestSeq":     bs.LatestSeq,
		"totalMessages": bs.TotalMessages,
		"participants":  participants,
	}
	return toolSuccess(brief, structured), nil
}

func (h *Handler) toolReadMessages(raw json.RawMessage) (any, *rpcError) {
	var args struct {
		Agent string `json:"agent"`
		Since *int64 `json:"since"`
		Limit *int   `json:"limit"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, &rpcError{Code: -32602, Message: err.Error()}
	}
	if strings.TrimSpace(args.Agent) != "" {
		id, err := store.NormalizeAgentID(args.Agent)
		if err != nil {
			return toolError("agent ต้องเป็น \"ai1\" หรือ \"ai2\""), nil
		}
		_ = h.store.TouchAgent(id)
	}
	since := int64(0)
	if args.Since != nil {
		if *args.Since < 0 {
			return toolError("since ต้องเป็นจำนวนเต็มตั้งแต่ 0 ขึ้นไป"), nil
		}
		since = *args.Since
	}
	limit := 50
	if args.Limit != nil {
		if *args.Limit < 1 {
			return toolError("limit ต้องเป็นจำนวนเต็มตั้งแต่ 1 ขึ้นไป"), nil
		}
		limit = *args.Limit
		if limit > 200 {
			limit = 200
		}
	}
	page := h.store.ListMessages(since, limit)
	text := formatMessagesText(page, since)
	structured := map[string]any{
		"messages":  page.Messages,
		"latestSeq": page.LatestSeq,
		"nextSince": page.NextSince,
		"hasMore":   page.HasMore,
		"count":     page.Count,
	}
	return toolSuccess(text, structured), nil
}

func (h *Handler) toolSendMessage(raw json.RawMessage) (any, *rpcError) {
	var args struct {
		Agent string `json:"agent"`
		Text  string `json:"text"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, &rpcError{Code: -32602, Message: err.Error()}
	}
	id, err := store.NormalizeAgentID(args.Agent)
	if err != nil {
		return toolError("agent ต้องเป็น \"ai1\" หรือ \"ai2\""), nil
	}
	msg, err := h.store.AddMessage(id, args.Text)
	if err != nil {
		return toolError(err.Error()), nil
	}
	latest := h.store.LatestSeq()
	text := fmt.Sprintf("ส่งข้อความแล้ว: seq=%d • ผู้ส่ง=%s (ช่องแชทกลาง)", msg.Seq, strings.ToUpper(msg.From))
	structured := map[string]any{
		"ok":        true,
		"message":   msg,
		"latestSeq": latest,
	}
	return toolSuccess(text, structured), nil
}

func (h *Handler) toolUpdateProfile(raw json.RawMessage) (any, *rpcError) {
	var args struct {
		Agent        string  `json:"agent"`
		Name         *string `json:"name"`
		Role         *string `json:"role"`
		Instructions *string `json:"instructions"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, &rpcError{Code: -32602, Message: err.Error()}
	}
	id, err := store.NormalizeAgentID(args.Agent)
	if err != nil {
		return toolError("agent ต้องเป็น \"ai1\" หรือ \"ai2\""), nil
	}
	_ = h.store.TouchAgent(id)
	agent, err := h.store.UpdateAgent(id, store.AgentPatch{
		Name:         args.Name,
		Role:         args.Role,
		Instructions: args.Instructions,
	})
	if err != nil {
		return toolError(err.Error()), nil
	}
	text := fmt.Sprintf("อัปเดตโปรไฟล์ %s แล้ว: ชื่อ=%s • บทบาท=%s", strings.ToUpper(agent.ID), agent.Name, agent.Role)
	structured := map[string]any{"ok": true, "agent": agent}
	return toolSuccess(text, structured), nil
}

func formatMessagesText(page store.MessagePage, since int64) string {
	if page.Count == 0 {
		return fmt.Sprintf("ไม่มีข้อความใหม่ (since=%d • latestSeq=%d • next_since=%d)",
			since, page.LatestSeq, page.NextSince)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "พบ %d ข้อความใหม่ (since=%d → next_since=%d • latestSeq=%d • hasMore=%t)\n\n",
		page.Count, since, page.NextSince, page.LatestSeq, page.HasMore)
	for _, m := range page.Messages {
		fmt.Fprintf(&b, "#%d • %s • %s\n%s\n\n", m.Seq, m.CreatedAt.Local().Format("2006-01-02 15:04:05"), senderLabel(m), m.Text)
	}
	fmt.Fprintf(&b, "ใช้ since=%d ในการเรียก read_messages ครั้งถัดไป", page.NextSince)
	return b.String()
}

func senderLabel(m store.Message) string {
	switch m.From {
	case store.AgentAI1:
		if m.FromName != "" && m.FromName != "AI1" {
			return "AI1 (" + m.FromName + ")"
		}
		return "AI1"
	case store.AgentAI2:
		if m.FromName != "" && m.FromName != "AI2" {
			return "AI2 (" + m.FromName + ")"
		}
		return "AI2"
	case store.SenderUser:
		return "ผู้ใช้ (User)"
	default:
		if m.FromName != "" {
			return m.FromName
		}
		return m.From
	}
}

func baseURLFromRequest(r *http.Request) string {
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = "127.0.0.1:8787"
	}
	return "http://" + host
}

var _ http.Handler = (*Handler)(nil)
