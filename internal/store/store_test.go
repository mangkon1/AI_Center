package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDefaultsMessagesAndPersistence(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if st.Warning() != "" {
		t.Fatalf("unexpected warning: %s", st.Warning())
	}
	bs := st.Bootstrap(0)
	if bs.Room.Title != DefaultRoomTitle {
		t.Errorf("room title = %q, want %q", bs.Room.Title, DefaultRoomTitle)
	}
	if len(bs.Agents) != 2 || bs.Agents[0].ID != AgentAI1 || bs.Agents[1].ID != AgentAI2 {
		t.Fatalf("agents = %+v", bs.Agents)
	}
	for _, a := range bs.Agents {
		if a.Name == "" || a.Role == "" || a.Instructions == "" {
			t.Errorf("agent %s missing defaults: %+v", a.ID, a)
		}
	}

	m1, err := st.AddMessage("AI1", "  สวัสดี AI2  ")
	if err != nil {
		t.Fatalf("AddMessage AI1: %v", err)
	}
	if m1.Seq != 1 || m1.ID != "m-000001" || m1.From != AgentAI1 || m1.Text != "สวัสดี AI2" {
		t.Errorf("unexpected message: %+v", m1)
	}
	if m1.FromName != "AI1" {
		t.Errorf("FromName = %q, want AI1", m1.FromName)
	}
	m2, err := st.AddMessage("ai2", "รับทราบครับ")
	if err != nil || m2.Seq != 2 {
		t.Fatalf("AddMessage ai2: %+v, %v", m2, err)
	}
	m3, err := st.AddMessage("User", "เริ่มงานได้")
	if err != nil || m3.Seq != 3 || m3.From != SenderUser || m3.FromName != "ผู้ใช้" {
		t.Fatalf("AddMessage user: %+v, %v", m3, err)
	}

	// Reopen from disk and verify persistence.
	st2, err := Open(dir)
	if err != nil {
		t.Fatalf("re-Open: %v", err)
	}
	bs2 := st2.Bootstrap(10)
	if bs2.TotalMessages != 3 || bs2.LatestSeq != 3 || len(bs2.Messages) != 3 {
		t.Fatalf("after reload: %+v", bs2)
	}
	if bs2.Messages[0].Text != "สวัสดี AI2" || bs2.Messages[2].From != SenderUser {
		t.Errorf("messages not persisted correctly: %+v", bs2.Messages)
	}
}

func TestValidation(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	cases := []struct {
		name string
		from string
		text string
		code string
	}{
		{"empty text", "ai1", "   \n\t ", "empty_text"},
		{"bad sender", "bot", "hello", "invalid_sender"},
		{"too long", "ai1", strings.Repeat("ก", MaxTextRunes+1), "text_too_long"},
		{"nul byte", "ai1", "hi\x00there", "invalid_text"},
	}
	for _, tc := range cases {
		_, err := st.AddMessage(tc.from, tc.text)
		var se *Error
		if !errors.As(err, &se) || se.Code != tc.code {
			t.Errorf("%s: err = %v, want code %s", tc.name, err, tc.code)
		}
	}
	if st.LatestSeq() != 0 {
		t.Errorf("LatestSeq after rejected messages = %d, want 0", st.LatestSeq())
	}
}

func TestListMessagesCursorClearAndReset(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	for i := 0; i < 5; i++ {
		if _, err := st.AddMessage("ai1", "msg"); err != nil {
			t.Fatal(err)
		}
	}
	page := st.ListMessages(1, 2)
	if len(page.Messages) != 2 || page.Messages[0].Seq != 2 || page.NextSince != 3 || !page.HasMore {
		t.Fatalf("page since=1 limit=2: %+v", page)
	}
	page = st.ListMessages(3, 10)
	if len(page.Messages) != 2 || page.NextSince != 5 || page.HasMore {
		t.Fatalf("page since=3: %+v", page)
	}
	empty := st.ListMessages(5, 10)
	if len(empty.Messages) != 0 || empty.NextSince != 5 || empty.HasMore {
		t.Fatalf("empty page: %+v", empty)
	}

	// Customize a profile so we can confirm ClearMessages keeps it.
	newName := "นักวางแผน"
	if _, err := st.UpdateAgent("ai1", AgentPatch{Name: &newName}); err != nil {
		t.Fatal(err)
	}

	cleared, err := st.ClearMessages()
	if err != nil || cleared != 5 {
		t.Fatalf("ClearMessages = %d, %v", cleared, err)
	}
	if st.LatestSeq() != 5 {
		t.Fatalf("LatestSeq after clear = %d, want 5", st.LatestSeq())
	}
	if a, _ := st.Agent("ai1"); a.Name != newName {
		t.Errorf("profile not kept after clear: %+v", a)
	}
	// A cursor at 0 should jump forward instead of re-scanning cleared history.
	jump := st.ListMessages(0, 10)
	if len(jump.Messages) != 0 || jump.NextSince != 5 {
		t.Fatalf("after clear since=0: %+v", jump)
	}
	m6, err := st.AddMessage("ai2", "after clear")
	if err != nil || m6.Seq != 6 {
		t.Fatalf("seq after clear = %+v, %v", m6, err)
	}

	if err := st.ResetAll(); err != nil {
		t.Fatalf("ResetAll: %v", err)
	}
	bs := st.Bootstrap(10)
	if bs.TotalMessages != 0 || bs.LatestSeq != 6 || bs.Room.Title != DefaultRoomTitle {
		t.Fatalf("after reset: %+v", bs)
	}
	if bs.Agents[0].Name != "AI1" {
		t.Errorf("agent ai1 not reset: %+v", bs.Agents[0])
	}
	if a, _ := st.Agent("ai1"); a.Name != "AI1" {
		t.Errorf("Agent after reset = %+v", a)
	}
	m7, err := st.AddMessage("ai1", "after reset")
	if err != nil || m7.Seq != 7 {
		t.Fatalf("seq after reset = %+v, %v", m7, err)
	}
}

func TestProfileRoomAndPresence(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	name := "  แพลนเนอร์  "
	role := "วางแผน\r\nงาน"
	instr := "  ทำตามขั้นตอน\n- ข้อหนึ่ง\n- ข้อสอง  "
	a, err := st.UpdateAgent("AI1", AgentPatch{Name: &name, Role: &role, Instructions: &instr})
	if err != nil {
		t.Fatalf("UpdateAgent: %v", err)
	}
	if a.Name != "แพลนเนอร์" || a.Role != "วางแผน งาน" || a.Instructions != "ทำตามขั้นตอน\n- ข้อหนึ่ง\n- ข้อสอง" {
		t.Errorf("normalized agent = %+v", a)
	}
	if _, err := st.UpdateAgent("ai1", AgentPatch{}); !errors.As(err, &ErrNoChanges) {
		t.Errorf("expected ErrNoChanges, got %v", err)
	}
	empty := "  "
	if _, err := st.UpdateAgent("ai1", AgentPatch{Name: &empty}); err == nil {
		t.Error("expected empty name error")
	}
	if _, err := st.UpdateAgent("ai9", AgentPatch{Name: &name}); !errors.As(err, &ErrAgentNotFound) {
		t.Errorf("expected ErrAgentNotFound, got %v", err)
	}
	if _, err := st.UpdateAgent("ai1", AgentPatch{Name: stringPtr(strings.Repeat("ก", MaxNameRunes+1))}); err == nil {
		t.Error("expected name too long error")
	}

	room, err := st.UpdateRoom("  ห้อง ประชุม   ทีม ")
	if err != nil || room.Title != "ห้อง ประชุม ทีม" {
		t.Fatalf("UpdateRoom = %+v, %v", room, err)
	}
	if _, err := st.UpdateRoom("   "); err == nil {
		t.Error("expected empty title error")
	}

	if p := st.Presence(); p[AgentAI1].Online || p[AgentAI2].Online {
		t.Errorf("agents should start offline: %+v", p)
	}
	if err := st.TouchAgent("AI2"); err != nil {
		t.Fatal(err)
	}
	if p := st.Presence(); !p[AgentAI2].Online || p[AgentAI2].LastSeenAt == nil || p[AgentAI1].Online {
		t.Errorf("presence after TouchAgent(ai2): %+v", p)
	}
	// Sending a message as an agent also marks it online.
	if _, err := st.AddMessage("ai1", "hello"); err != nil {
		t.Fatal(err)
	}
	if p := st.Presence(); !p[AgentAI1].Online {
		t.Errorf("ai1 should be online after sending: %+v", p)
	}
}

func TestSubscribeEvents(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ch, cancel := st.Subscribe()
	defer cancel()

	if _, err := st.AddMessage("ai1", "hello"); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-ch:
		if ev.Type != "message" {
			t.Fatalf("first event = %q, want message", ev.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for message event")
	}
	select {
	case ev := <-ch:
		if ev.Type != "presence" {
			t.Fatalf("second event = %q, want presence", ev.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for presence event")
	}

	if _, err := st.ClearMessages(); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-ch:
		if ev.Type != "reset" {
			t.Fatalf("clear event = %q, want reset", ev.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for reset event")
	}
}

func TestCorruptFileRecoveryFromBackup(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddMessage("ai1", "first"); err != nil {
		t.Fatal(err)
	}
	// Second save rolls the previous good file (containing "first") into the backup.
	if _, err := st.AddMessage("ai2", "second"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "store.json"), []byte("{not valid json"), 0o600); err != nil {
		t.Fatal(err)
	}

	st2, err := Open(dir)
	if err != nil {
		t.Fatalf("Open corrupt: %v", err)
	}
	if st2.Warning() == "" {
		t.Error("expected a recovery warning")
	}
	bs := st2.Bootstrap(10)
	if bs.TotalMessages != 1 || bs.Messages[0].Text != "first" || bs.LatestSeq != 1 {
		t.Errorf("recovered state = %+v", bs)
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "store.corrupt-*.json"))
	if len(matches) != 1 {
		t.Errorf("corrupt quarantine files = %v, want 1", matches)
	}
	// The recovered file should now be valid and survive another reload without warning.
	st3, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st3.Warning() != "" {
		t.Errorf("unexpected warning after recovery: %s", st3.Warning())
	}
}

func stringPtr(s string) *string { return &s }
