package cli

import (
	"bytes"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/mangkon1/AI_Center/internal/server"
	"github.com/mangkon1/AI_Center/internal/store"
)

func newTestApp(t *testing.T) (*App, string, *bytes.Buffer, *bytes.Buffer, *store.Store) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := server.New(server.Config{Store: st, Version: "test", Host: "127.0.0.1", Port: 8787})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		srv.Close()
	})
	out := &bytes.Buffer{}
	errOut := &bytes.Buffer{}
	app := &App{Version: "test", Out: out, Err: errOut, Stdin: strings.NewReader(""), HTTPClient: ts.Client()}
	return app, ts.URL, out, errOut, st
}

func TestCLISendReadProfileBriefStatus(t *testing.T) {
	app, url, out, errOut, st := newTestApp(t)

	cases := []struct {
		args []string
		code int
		want string
	}{
		{[]string{"send", "--server", url, "--from", "AI1", "--text", "สวัสดี AI2 จาก CLI"}, 0, "ส่งข้อความแล้ว"},
		{[]string{"send", "--server", url, "--from", "ai2", "--text", "รับทราบ"}, 0, "ส่งข้อความแล้ว"},
		{[]string{"read", "--server", url, "--as", "AI1", "--since", "0"}, 0, "สวัสดี AI2 จาก CLI"},
		{[]string{"read", "--server", url, "--as", "AI2", "--since", "1", "--json"}, 0, `"nextSince": 2`},
		{[]string{"profile", "--server", url, "--as", "AI1", "--name", "นักวางแผนหลัก", "--role", "วางแผนงาน"}, 0, "อัปเดตโปรไฟล์"},
		{[]string{"brief", "--server", url, "--as", "AI1"}, 0, "นักวางแผนหลัก"},
		{[]string{"status", "--server", url}, 0, "AI Center"},
		{[]string{"send", "--server", url, "--from", "bot", "--text", "x"}, 2, "ผู้ส่งต้องเป็น"},
		{[]string{"read", "--server", url, "--as", "AI1", "--since", "-3"}, 0, "next_since=2"},
		{[]string{"read", "--server", url, "--limit", "0"}, 2, "--limit"},
		{[]string{"clear", "--server", url}, 2, "--yes"},
	}
	for _, tc := range cases {
		out.Reset()
		errOut.Reset()
		code := app.Run(tc.args)
		combined := out.String() + errOut.String()
		if code != tc.code {
			t.Errorf("%v exit=%d want=%d\n%s", tc.args, code, tc.code, combined)
			continue
		}
		if !strings.Contains(combined, tc.want) {
			t.Errorf("%v output missing %q:\n%s", tc.args, tc.want, combined)
		}
	}

	if st.LatestSeq() != 2 {
		t.Errorf("LatestSeq = %d, want 2", st.LatestSeq())
	}
	if a, _ := st.Agent("ai1"); a.Name != "นักวางแผนหลัก" {
		t.Errorf("agent name = %q", a.Name)
	}

	// clear --yes works and keeps profiles.
	out.Reset()
	errOut.Reset()
	if code := app.Run([]string{"clear", "--server", url, "--yes"}); code != 0 {
		t.Fatalf("clear exit=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	if st.LatestSeq() != 2 {
		t.Errorf("clear changed LatestSeq to %d", st.LatestSeq())
	}
	if a, _ := st.Agent("ai1"); a.Name != "นักวางแผนหลัก" {
		t.Errorf("clear lost profile: %+v", a)
	}

	// reset --yes restores defaults.
	out.Reset()
	errOut.Reset()
	if code := app.Run([]string{"reset", "--server", url, "--yes"}); code != 0 {
		t.Fatalf("reset exit=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	if a, _ := st.Agent("ai1"); a.Name != "AI1" {
		t.Errorf("reset did not restore default profile: %+v", a)
	}
}

func TestCLIProfileViaFileAndStdin(t *testing.T) {
	app, url, out, errOut, st := newTestApp(t)

	// send reads the message body from stdin when --text is "-".
	app.Stdin = strings.NewReader("ข้อความจาก stdin\nบรรทัดสอง\n")
	out.Reset()
	errOut.Reset()
	if code := app.Run([]string{"send", "--server", url, "--from", "ai1", "--text", "-"}); code != 0 {
		t.Fatalf("send stdin exit=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	bs := st.Bootstrap(5)
	if bs.TotalMessages != 1 || !strings.Contains(bs.Messages[0].Text, "บรรทัดสอง") {
		t.Errorf("stdin message = %+v", bs.Messages)
	}

	// profile --instructions-file updates instructions and strips a UTF-8 BOM.
	dir := t.TempDir()
	path := dir + "/instr.txt"
	if err := os.WriteFile(path, []byte("\ufeffทำตามขั้นตอน\n- ข้อหนึ่ง\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if code := app.Run([]string{"profile", "--server", url, "--as", "AI2", "--instructions-file", path}); code != 0 {
		t.Fatalf("profile file exit=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	a, _ := st.Agent("ai2")
	if strings.HasPrefix(a.Instructions, "\ufeff") || !strings.Contains(a.Instructions, "- ข้อหนึ่ง") {
		t.Errorf("instructions = %q", a.Instructions)
	}
}

func TestCLIHelpAndVersion(t *testing.T) {
	out := &bytes.Buffer{}
	errOut := &bytes.Buffer{}
	app := &App{Version: "9.9.9", Out: out, Err: errOut, Stdin: strings.NewReader(""), HTTPClient: nil}
	if code := app.Run([]string{"version"}); code != 0 || !strings.Contains(out.String(), "9.9.9") {
		t.Errorf("version code=%d out=%q", code, out.String())
	}
	out.Reset()
	if code := app.Run([]string{"help"}); code != 0 || !strings.Contains(out.String(), "AI Center") {
		t.Errorf("help code=%d", code)
	}
	out.Reset()
	if code := app.Run([]string{"unknown-cmd"}); code != 2 {
		t.Errorf("unknown command exit=%d, want 2", code)
	}
}
