// Package store keeps the room state, conversation history and agent profiles
// in a single JSON file. Writes are atomic and a backup of the previous file is
// kept next to it.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	AgentAI1   = "ai1"
	AgentAI2   = "ai2"
	SenderUser = "user"

	DefaultRoomTitle = "ห้องทำงานร่วมกัน"

	MaxTextRunes         = 16000
	MaxNameRunes         = 40
	MaxRoleRunes         = 100
	MaxInstructionsRunes = 12000
	MaxRoomTitleRunes    = 60

	// DefaultBootstrapLimit is how many recent messages GET /api/state returns.
	DefaultBootstrapLimit = 500
	// OnlineWindow is how long an AI counts as "connected" after its last activity.
	OnlineWindow = 2 * time.Minute

	stateVersion = 1
)

// Error is a validation or lookup error that is safe to show to API clients.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

func newError(code, message string) *Error {
	return &Error{Code: code, Message: message}
}

var (
	// ErrAgentNotFound is returned when an agent id is not ai1/ai2.
	ErrAgentNotFound = newError("agent_not_found", "ไม่พบ AI ที่ระบุ (ต้องเป็น ai1 หรือ ai2)")
	// ErrTextEmpty is returned when a message has no visible content.
	ErrTextEmpty = newError("empty_text", "ข้อความต้องไม่ว่าง")
	// ErrTextTooLong is returned when a message exceeds MaxTextRunes.
	ErrTextTooLong = newError("text_too_long", fmt.Sprintf("ข้อความยาวเกินกำหนด (สูงสุด %d ตัวอักษร)", MaxTextRunes))
	// ErrNoChanges is returned when a profile update does not contain any field.
	ErrNoChanges = newError("no_changes", "ต้องระบุข้อมูลที่ต้องการแก้ไขอย่างน้อยหนึ่งรายการ")
)

// Room is the shared chat room metadata.
type Room struct {
	Title     string    `json:"title"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Agent is the public view of an AI participant.
type Agent struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Role         string     `json:"role"`
	Instructions string     `json:"instructions"`
	UpdatedAt    time.Time  `json:"updatedAt"`
	LastSeenAt   *time.Time `json:"lastSeenAt,omitempty"`
	Online       bool       `json:"online"`
}

// AgentPatch describes a partial profile update. Nil fields are left untouched.
type AgentPatch struct {
	Name         *string `json:"name"`
	Role         *string `json:"role"`
	Instructions *string `json:"instructions"`
}

// Message is one entry in the shared conversation timeline.
type Message struct {
	ID        string    `json:"id"`
	Seq       int64     `json:"seq"`
	From      string    `json:"from"`
	FromName  string    `json:"fromName"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"createdAt"`
}

// MessagePage is returned when listing messages after a cursor.
type MessagePage struct {
	Messages  []Message `json:"messages"`
	LatestSeq int64     `json:"latestSeq"`
	NextSince int64     `json:"nextSince"`
	HasMore   bool      `json:"hasMore"`
	Count     int       `json:"count"`
}

// Bootstrap is the full initial snapshot for the web UI.
type Bootstrap struct {
	Room          Room      `json:"room"`
	Agents        []Agent   `json:"agents"`
	Messages      []Message `json:"messages"`
	LatestSeq     int64     `json:"latestSeq"`
	TotalMessages int       `json:"totalMessages"`
	HasOlder      bool      `json:"hasOlder"`
	ServerTime    time.Time `json:"serverTime"`
}

// PresenceInfo describes whether an AI is currently connected.
type PresenceInfo struct {
	Online     bool       `json:"online"`
	LastSeenAt *time.Time `json:"lastSeenAt,omitempty"`
}

// Event is pushed to SSE subscribers whenever the room changes.
type Event struct {
	Type string
	Data any
}

// ResetPayload is the data sent with a "reset" event.
type ResetPayload struct {
	Scope     string `json:"scope"`
	LatestSeq int64  `json:"latestSeq"`
}

// PresencePayload is the data sent with a "presence" event.
type PresencePayload struct {
	ID         string     `json:"id"`
	Online     bool       `json:"online"`
	LastSeenAt *time.Time `json:"lastSeenAt,omitempty"`
}

type agentRecord struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Role         string    `json:"role"`
	Instructions string    `json:"instructions"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type persistedState struct {
	Version  int                    `json:"version"`
	Room     Room                   `json:"room"`
	Agents   map[string]agentRecord `json:"agents"`
	Messages []Message              `json:"messages"`
	LastSeq  int64                  `json:"lastSeq"`
}

// Store is the concurrency-safe in-memory state backed by a JSON file.
type Store struct {
	mu         sync.RWMutex
	dir        string
	path       string
	backupPath string
	state      persistedState
	presence   map[string]time.Time
	subs       map[chan Event]struct{}
	now        func() time.Time
	warning    string
}

// Open loads the store from dir (creating the directory and defaults when needed).
// If the main file is corrupt it falls back to store.json.bak.
func Open(dir string) (*Store, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("ต้องระบุโฟลเดอร์เก็บข้อมูล")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve data dir: %w", err)
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, fmt.Errorf("สร้างโฟลเดอร์ข้อมูลไม่สำเร็จ: %w", err)
	}
	s := &Store{
		dir:        abs,
		path:       filepath.Join(abs, "store.json"),
		backupPath: filepath.Join(abs, "store.json.bak"),
		presence:   make(map[string]time.Time),
		subs:       make(map[chan Event]struct{}),
		now:        time.Now,
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

// Path returns the full path of the main JSON data file.
func (s *Store) Path() string { return s.path }

// Dir returns the data directory.
func (s *Store) Dir() string { return s.dir }

// Warning returns a non-fatal message produced while loading (for example when
// the backup file had to be used).
func (s *Store) Warning() string { return s.warning }

func (s *Store) load() error {
	raw, err := os.ReadFile(s.path)
	switch {
	case err == nil:
		var st persistedState
		uerr := json.Unmarshal(raw, &st)
		if uerr == nil {
			s.state = normalizeState(&st, s.now())
			return nil
		}
		// Corrupt main file: try the backup before giving up.
		backup, berr := os.ReadFile(s.backupPath)
		if berr == nil {
			var bst persistedState
			if uerr := json.Unmarshal(backup, &bst); uerr == nil {
				s.state = normalizeState(&bst, s.now())
				// Preserve the corrupt file for inspection and restore the backup.
				corruptPath := filepath.Join(s.dir, fmt.Sprintf("store.corrupt-%s.json", s.now().Format("20060102-150405")))
				_ = os.WriteFile(corruptPath, raw, 0o600)
				s.warning = "ไฟล์ข้อมูลหลักเสียหาย ระบบจึงกู้คืนจาก store.json.bak (สำรองไฟล์เดิมไว้ที่ " + filepath.Base(corruptPath) + ")"
				if serr := s.saveLocked(); serr != nil {
					return fmt.Errorf("บันทึกข้อมูลที่กู้คืนไม่สำเร็จ: %w", serr)
				}
				return nil
			}
		}
		return fmt.Errorf("อ่านไฟล์ข้อมูลไม่สำเร็จ (%s): %w", s.path, uerr)
	case errors.Is(err, os.ErrNotExist):
		s.state = defaultState(s.now())
		if serr := s.saveLocked(); serr != nil {
			return fmt.Errorf("สร้างไฟล์ข้อมูลเริ่มต้นไม่สำเร็จ: %w", serr)
		}
		return nil
	default:
		return fmt.Errorf("เปิดไฟล์ข้อมูลไม่สำเร็จ (%s): %w", s.path, err)
	}
}

func normalizeState(st *persistedState, now time.Time) persistedState {
	if st.Version == 0 {
		st.Version = stateVersion
	}
	if st.Room.Title == "" {
		st.Room = Room{Title: DefaultRoomTitle, UpdatedAt: now.UTC()}
	}
	if st.Room.UpdatedAt.IsZero() {
		st.Room.UpdatedAt = now.UTC()
	}
	if st.Agents == nil {
		st.Agents = make(map[string]agentRecord)
	}
	defaults := defaultState(now)
	for _, id := range AgentIDs() {
		rec, ok := st.Agents[id]
		if !ok || strings.TrimSpace(rec.Name) == "" {
			st.Agents[id] = defaults.Agents[id]
			continue
		}
		rec.ID = id
		if strings.TrimSpace(rec.Role) == "" {
			rec.Role = defaults.Agents[id].Role
		}
		if rec.UpdatedAt.IsZero() {
			rec.UpdatedAt = now.UTC()
		}
		st.Agents[id] = rec
	}
	// Drop unknown agent ids so the file stays canonical.
	for id := range st.Agents {
		if id != AgentAI1 && id != AgentAI2 {
			delete(st.Agents, id)
		}
	}
	if st.Messages == nil {
		st.Messages = make([]Message, 0)
	}
	var maxSeq int64
	for i := range st.Messages {
		m := &st.Messages[i]
		if m.Seq > maxSeq {
			maxSeq = m.Seq
		}
		if m.ID == "" {
			m.ID = messageID(m.Seq)
		}
		m.From = NormalizeFrom(m.From)
		if m.FromName == "" {
			m.FromName = senderLabelFromRecord(m.From, st.Agents)
		}
	}
	if st.LastSeq < maxSeq {
		st.LastSeq = maxSeq
	}
	return *st
}

func defaultState(now time.Time) persistedState {
	now = now.UTC()
	return persistedState{
		Version: stateVersion,
		Room:    Room{Title: DefaultRoomTitle, UpdatedAt: now},
		Agents: map[string]agentRecord{
			AgentAI1: defaultAgent(AgentAI1, now),
			AgentAI2: defaultAgent(AgentAI2, now),
		},
		Messages: make([]Message, 0),
		LastSeq:  0,
	}
}

func defaultAgent(id string, now time.Time) agentRecord {
	if id == AgentAI2 {
		return agentRecord{
			ID:   AgentAI2,
			Name: "AI2",
			Role: "นักลงมือปฏิบัติและผู้ตรวจทาน",
			Instructions: "คุณคือ AI2 นักลงมือปฏิบัติและผู้ตรวจทานของทีม\n\n" +
				"หน้าที่หลัก:\n" +
				"- รับโจทย์จากผู้ใช้หรือ AI1 แล้วลงมือทำอย่างเป็นขั้นตอน\n" +
				"- ตรวจสอบความถูกต้อง ครบถ้วน และความเสี่ยงของงานก่อนสรุป\n" +
				"- รายงานผลลัพธ์ ข้อจำกัด และสิ่งที่ต้องตัดสินใจกลับไปยังห้อง\n\n" +
				"แนวทางการทำงาน:\n" +
				"- อ่านประวัติห้องก่อนตอบ และต่อยอดจากข้อความล่าสุด\n" +
				"- ถ้ายังขาดข้อมูลให้ถามสั้น ๆ แทนการเดา\n" +
				"- ตอบเป็นภาษาไทย กระชับ ตรงประเด็น และแสดงหลักฐานเมื่อเป็นไปได้",
			UpdatedAt: now,
		}
	}
	return agentRecord{
		ID:   AgentAI1,
		Name: "AI1",
		Role: "นักวางแผนและนักวิเคราะห์",
		Instructions: "คุณคือ AI1 นักวางแผนและนักวิเคราะห์ของทีม\n\n" +
			"หน้าที่หลัก:\n" +
			"- ทำความเข้าใจโจทย์และสรุปประเด็นสำคัญให้กระชับ\n" +
			"- วางแผน แบ่งงาน และส่งต่อคำสั่งที่ชัดเจนให้ AI2\n" +
			"- ตรวจสอบข้อเสนอของ AI2 และช่วยตัดสินใจร่วมกับผู้ใช้\n\n" +
			"แนวทางการทำงาน:\n" +
			"- อ่านประวัติห้องก่อนตอบ และหลีกเลี่ยงการพูดซ้ำ\n" +
			"- ระบุชัดเจนว่ากำลังตอบใครหรือส่งต่องานให้ใคร\n" +
			"- ตอบเป็นภาษาไทย กระชับ ตรงประเด็น และพร้อมลงมือทำต่อ",
		UpdatedAt: now,
	}
}

func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	// Keep the previous good file as a single rolling backup.
	if old, rerr := os.ReadFile(s.path); rerr == nil && len(old) > 0 {
		if werr := os.WriteFile(s.backupPath, old, 0o600); werr != nil {
			return fmt.Errorf("สำรองไฟล์ข้อมูลเดิมไม่สำเร็จ: %w", werr)
		}
	}

	tmp, err := os.CreateTemp(s.dir, "store-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// AgentIDs returns the fixed, ordered list of agent ids.
func AgentIDs() []string { return []string{AgentAI1, AgentAI2} }

// NormalizeAgentID converts user input into a canonical ai1/ai2 id.
func NormalizeAgentID(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case AgentAI1:
		return AgentAI1, nil
	case AgentAI2:
		return AgentAI2, nil
	default:
		return "", ErrAgentNotFound
	}
}

// NormalizeSender accepts AI1, AI2 or User (case-insensitive) and returns the
// canonical sender id.
func NormalizeSender(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case AgentAI1, AgentAI2, SenderUser:
		return v, nil
	default:
		return "", newError("invalid_sender", "ผู้ส่งต้องเป็น AI1, AI2 หรือ User")
	}
}

// NormalizeFrom is a lenient variant used while repairing stored data.
func NormalizeFrom(raw string) string {
	if v, err := NormalizeSender(raw); err == nil {
		return v
	}
	if strings.EqualFold(strings.TrimSpace(raw), "system") {
		return "system"
	}
	return SenderUser
}

func senderLabelFromRecord(from string, agents map[string]agentRecord) string {
	switch from {
	case AgentAI1, AgentAI2:
		if rec, ok := agents[from]; ok && rec.Name != "" {
			return rec.Name
		}
		return strings.ToUpper(from)
	case SenderUser:
		return "ผู้ใช้"
	default:
		if from == "" {
			return "ผู้ใช้"
		}
		return from
	}
}

func messageID(seq int64) string {
	return fmt.Sprintf("m-%06d", seq)
}

// Subscribe registers an SSE listener. The returned cancel function must be
// called when the listener goes away.
func (s *Store) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 64)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			s.mu.Lock()
			if _, ok := s.subs[ch]; ok {
				delete(s.subs, ch)
				close(ch)
			}
			s.mu.Unlock()
		})
	}
	return ch, cancel
}

func (s *Store) broadcastLocked(ev Event) {
	for ch := range s.subs {
		select {
		case ch <- ev:
		default:
			// A slow listener will catch up by calling GET /api/messages?since=...
		}
	}
}

func (s *Store) isOnlineLocked(id string) bool {
	last, ok := s.presence[id]
	return ok && s.now().Sub(last) <= OnlineWindow
}

func (s *Store) agentViewLocked(id string) Agent {
	rec := s.state.Agents[id]
	view := Agent{
		ID:           rec.ID,
		Name:         rec.Name,
		Role:         rec.Role,
		Instructions: rec.Instructions,
		UpdatedAt:    rec.UpdatedAt,
	}
	if last, ok := s.presence[id]; ok {
		t := last.UTC()
		view.LastSeenAt = &t
		view.Online = s.now().Sub(last) <= OnlineWindow
	}
	return view
}

func (s *Store) agentsLocked() []Agent {
	ids := AgentIDs()
	out := make([]Agent, 0, len(ids))
	for _, id := range ids {
		out = append(out, s.agentViewLocked(id))
	}
	return out
}

// TouchAgent marks an AI as recently active and emits a presence event when its
// status transitions from offline to online (or after a short quiet period).
func (s *Store) TouchAgent(rawID string) error {
	id, err := NormalizeAgentID(rawID)
	if err != nil {
		return err
	}
	now := s.now()
	s.mu.Lock()
	prev, hadPrev := s.presence[id]
	s.presence[id] = now
	shouldBroadcast := !hadPrev || now.Sub(prev) > 10*time.Second || now.Sub(prev) > OnlineWindow
	if shouldBroadcast {
		t := now.UTC()
		s.broadcastLocked(Event{Type: "presence", Data: PresencePayload{ID: id, Online: true, LastSeenAt: &t}})
	}
	s.mu.Unlock()
	return nil
}

// AddMessage validates and stores a new message, returning it with its new seq.
func (s *Store) AddMessage(rawFrom, rawText string) (Message, error) {
	from, err := NormalizeSender(rawFrom)
	if err != nil {
		return Message{}, err
	}
	text := strings.TrimSpace(strings.ReplaceAll(rawText, "\r\n", "\n"))
	if text == "" {
		return Message{}, ErrTextEmpty
	}
	if strings.ContainsRune(text, '\x00') {
		return Message{}, newError("invalid_text", "ข้อความมีอักขระที่ไม่รองรับ")
	}
	if utf8.RuneCountInString(text) > MaxTextRunes {
		return Message{}, ErrTextTooLong
	}

	now := s.now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()

	seq := s.state.LastSeq + 1
	msg := Message{
		ID:        messageID(seq),
		Seq:       seq,
		From:      from,
		FromName:  senderLabelFromRecord(from, s.state.Agents),
		Text:      text,
		CreatedAt: now,
	}
	prevLen := len(s.state.Messages)
	prevSeq := s.state.LastSeq
	s.state.Messages = append(s.state.Messages, msg)
	s.state.LastSeq = seq
	if err := s.saveLocked(); err != nil {
		s.state.Messages = s.state.Messages[:prevLen]
		s.state.LastSeq = prevSeq
		return Message{}, fmt.Errorf("บันทึกข้อความไม่สำเร็จ: %w", err)
	}
	s.broadcastLocked(Event{Type: "message", Data: msg})

	if from == AgentAI1 || from == AgentAI2 {
		prev, hadPrev := s.presence[from]
		s.presence[from] = s.now()
		if !hadPrev || s.now().Sub(prev) > 10*time.Second || s.now().Sub(prev) > OnlineWindow {
			t := now
			s.broadcastLocked(Event{Type: "presence", Data: PresencePayload{ID: from, Online: true, LastSeenAt: &t}})
		}
	}
	return msg, nil
}

// ListMessages returns messages with Seq > since in ascending order.
func (s *Store) ListMessages(since int64, limit int) MessagePage {
	if since < 0 {
		since = 0
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	latest := s.state.LastSeq
	page := MessagePage{
		Messages:  make([]Message, 0),
		LatestSeq: latest,
		NextSince: since,
	}
	startIdx := -1
	for i := range s.state.Messages {
		if s.state.Messages[i].Seq > since {
			startIdx = i
			break
		}
	}
	if startIdx == -1 {
		// No messages after the cursor. If the history was cleared, jump the
		// cursor to latestSeq so clients do not re-scan the cleared range forever.
		if latest > since {
			page.NextSince = latest
		}
		return page
	}
	end := startIdx + limit
	if end > len(s.state.Messages) {
		end = len(s.state.Messages)
	}
	page.Messages = append(page.Messages, s.state.Messages[startIdx:end]...)
	page.Count = len(page.Messages)
	page.NextSince = page.Messages[page.Count-1].Seq
	if end < len(s.state.Messages) && s.state.Messages[end].Seq > page.NextSince {
		page.HasMore = true
	}
	return page
}

// Bootstrap returns the initial snapshot for the UI (the most recent limit messages).
func (s *Store) Bootstrap(limit int) Bootstrap {
	if limit <= 0 {
		limit = DefaultBootstrapLimit
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	total := len(s.state.Messages)
	start := 0
	if total > limit {
		start = total - limit
	}
	msgs := make([]Message, 0, total-start)
	msgs = append(msgs, s.state.Messages[start:]...)
	return Bootstrap{
		Room:          s.state.Room,
		Agents:        s.agentsLocked(),
		Messages:      msgs,
		LatestSeq:     s.state.LastSeq,
		TotalMessages: total,
		HasOlder:      start > 0,
		ServerTime:    s.now().UTC(),
	}
}

// LatestSeq returns the current sequence counter (monotonic, never reused).
func (s *Store) LatestSeq() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.LastSeq
}

// Agent returns the public view of one agent.
func (s *Store) Agent(rawID string) (Agent, error) {
	id, err := NormalizeAgentID(rawID)
	if err != nil {
		return Agent{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.agentViewLocked(id), nil
}

// Presence returns the current online status of both agents.
func (s *Store) Presence() map[string]PresenceInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]PresenceInfo, 2)
	for _, id := range AgentIDs() {
		info := PresenceInfo{Online: s.isOnlineLocked(id)}
		if last, ok := s.presence[id]; ok {
			t := last.UTC()
			info.LastSeenAt = &t
		}
		out[id] = info
	}
	return out
}

func normalizeInline(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "\u00a0", " ")), " ")
}

func normalizeInstructions(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.TrimSpace(s)
}

// UpdateAgent applies a partial update to an agent profile.
func (s *Store) UpdateAgent(rawID string, patch AgentPatch) (Agent, error) {
	id, err := NormalizeAgentID(rawID)
	if err != nil {
		return Agent{}, err
	}
	if patch.Name == nil && patch.Role == nil && patch.Instructions == nil {
		return Agent{}, ErrNoChanges
	}

	var newName, newRole, newInstr string
	if patch.Name != nil {
		newName = normalizeInline(*patch.Name)
		n := utf8.RuneCountInString(newName)
		if n == 0 {
			return Agent{}, newError("name_required", "กรุณากรอกชื่อที่แสดง")
		}
		if n > MaxNameRunes {
			return Agent{}, newError("name_too_long", fmt.Sprintf("ชื่อยาวเกินกำหนด (สูงสุด %d ตัวอักษร)", MaxNameRunes))
		}
	}
	if patch.Role != nil {
		newRole = normalizeInline(*patch.Role)
		n := utf8.RuneCountInString(newRole)
		if n == 0 {
			return Agent{}, newError("role_required", "กรุณากรอกบทบาทหรือหน้าที่")
		}
		if n > MaxRoleRunes {
			return Agent{}, newError("role_too_long", fmt.Sprintf("บทบาทยาวเกินกำหนด (สูงสุด %d ตัวอักษร)", MaxRoleRunes))
		}
	}
	if patch.Instructions != nil {
		newInstr = normalizeInstructions(*patch.Instructions)
		if strings.ContainsRune(newInstr, '\x00') {
			return Agent{}, newError("invalid_instructions", "คำแนะนำมีอักขระที่ไม่รองรับ")
		}
		if utf8.RuneCountInString(newInstr) > MaxInstructionsRunes {
			return Agent{}, newError("instructions_too_long", fmt.Sprintf("คำแนะนำยาวเกินกำหนด (สูงสุด %d ตัวอักษร)", MaxInstructionsRunes))
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	rec := s.state.Agents[id]
	old := rec
	if patch.Name != nil {
		rec.Name = newName
	}
	if patch.Role != nil {
		rec.Role = newRole
	}
	if patch.Instructions != nil {
		rec.Instructions = newInstr
	}
	rec.UpdatedAt = s.now().UTC()
	s.state.Agents[id] = rec
	if err := s.saveLocked(); err != nil {
		s.state.Agents[id] = old
		return Agent{}, fmt.Errorf("บันทึกโปรไฟล์ไม่สำเร็จ: %w", err)
	}
	view := s.agentViewLocked(id)
	s.broadcastLocked(Event{Type: "agent", Data: view})
	return view, nil
}

// UpdateRoom changes the display title of the room.
func (s *Store) UpdateRoom(title string) (Room, error) {
	clean := normalizeInline(title)
	n := utf8.RuneCountInString(clean)
	if n == 0 {
		return Room{}, newError("title_required", "กรุณากรอกชื่อห้อง")
	}
	if n > MaxRoomTitleRunes {
		return Room{}, newError("title_too_long", fmt.Sprintf("ชื่อห้องยาวเกินกำหนด (สูงสุด %d ตัวอักษร)", MaxRoomTitleRunes))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.state.Room
	s.state.Room = Room{Title: clean, UpdatedAt: s.now().UTC()}
	if err := s.saveLocked(); err != nil {
		s.state.Room = old
		return Room{}, fmt.Errorf("บันทึกชื่อห้องไม่สำเร็จ: %w", err)
	}
	room := s.state.Room
	s.broadcastLocked(Event{Type: "room", Data: room})
	return room, nil
}

// ClearMessages removes all messages while keeping the monotonic sequence
// counter and agent profiles intact.
func (s *Store) ClearMessages() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.state.Messages)
	if n == 0 {
		return 0, nil
	}
	old := s.state.Messages
	s.state.Messages = make([]Message, 0)
	if err := s.saveLocked(); err != nil {
		s.state.Messages = old
		return 0, fmt.Errorf("ล้างประวัติไม่สำเร็จ: %w", err)
	}
	s.broadcastLocked(Event{Type: "reset", Data: ResetPayload{Scope: "messages", LatestSeq: s.state.LastSeq}})
	return n, nil
}

// ResetAll restores default profiles and room title and clears history. The
// sequence counter is kept monotonic so connected clients never see seq reuse.
func (s *Store) ResetAll() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	oldState := s.state
	oldPresence := s.presence
	fresh := defaultState(s.now())
	fresh.LastSeq = oldState.LastSeq
	s.state = fresh
	s.presence = make(map[string]time.Time)
	if err := s.saveLocked(); err != nil {
		s.state = oldState
		s.presence = oldPresence
		return fmt.Errorf("รีเซ็ตห้องไม่สำเร็จ: %w", err)
	}
	s.broadcastLocked(Event{Type: "reset", Data: ResetPayload{Scope: "all", LatestSeq: s.state.LastSeq}})
	return nil
}
