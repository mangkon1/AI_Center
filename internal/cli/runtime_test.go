package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mangkon1/AI_Center/internal/server"
	"github.com/mangkon1/AI_Center/internal/store"
)

// TestCLIHelperProcess is re-executed as a child process so serve lifecycle
// tests can start and stop a real server without signaling the test process.
func TestCLIHelperProcess(t *testing.T) {
	if os.Getenv("AI_CENTER_CLI_HELPER") != "1" {
		return
	}
	sep := -1
	for i, arg := range os.Args {
		if arg == "--" {
			sep = i
			break
		}
	}
	if sep < 0 {
		os.Exit(2)
	}
	os.Exit(Run(os.Args[sep+1:], "test"))
}

func helperServeCmd(t *testing.T, args []string, extraEnv ...string) *exec.Cmd {
	t.Helper()
	cmdArgs := append([]string{"-test.run=^TestCLIHelperProcess$", "--"}, args...)
	cmd := exec.Command(os.Args[0], cmdArgs...)
	cmd.Env = append(os.Environ(), "AI_CENTER_CLI_HELPER=1")
	cmd.Env = append(cmd.Env, extraEnv...)
	return cmd
}

func freeLoopbackPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func waitRuntimeInfo(t *testing.T, dir string, timeout time.Duration) runtimeInfo {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if info, ok := readRuntime(dir); ok && info.Port > 0 && info.URL != "" {
			return info
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("runtime.json was not written in %s within %s", dir, timeout)
	return runtimeInfo{}
}

func TestDataDirResolutionExeFolderAndFallback(t *testing.T) {
	oldExe := executablePath
	t.Cleanup(func() { executablePath = oldExe })

	root := t.TempDir()
	exeDir := filepath.Join(root, "AI Center ทดสอบ")
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeExe := filepath.Join(exeDir, "AI_Center.exe")
	if err := os.WriteFile(fakeExe, []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	executablePath = func() (string, error) { return fakeExe, nil }

	localAppData := filepath.Join(root, "LocalAppData")
	t.Setenv("AI_CENTER_DATA", "")
	t.Setenv("LOCALAPPDATA", localAppData)

	app := &App{Out: &bytes.Buffer{}, Err: &bytes.Buffer{}}
	candidates := app.dataDirCandidates("")
	wantFirst := filepath.Join(exeDir, "data")
	wantSecond := filepath.Join(localAppData, "AI_Center", "data")
	if len(candidates) < 2 || !sameDir(candidates[0], wantFirst) || !sameDir(candidates[1], wantSecond) {
		t.Fatalf("candidates = %v, want [%s %s ...]", candidates, wantFirst, wantSecond)
	}
	if got, err := app.resolveDataDir(""); err != nil || !sameDir(got, wantFirst) {
		t.Fatalf("resolveDataDir default = %q, %v; want %q", got, err, wantFirst)
	}

	// Make <exe dir>\data impossible to create (a regular file in the way) and
	// verify automatic fallback to %LOCALAPPDATA%\AI_Center\data.
	blockerRoot := t.TempDir()
	blockerExeDir := filepath.Join(blockerRoot, "Program Files", "AI Center")
	if err := os.MkdirAll(blockerExeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	blockerExe := filepath.Join(blockerExeDir, "AI_Center.exe")
	if err := os.WriteFile(blockerExe, []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blockerExeDir, "data"), []byte("not a dir"), 0o644); err != nil {
		t.Fatal(err)
	}
	executablePath = func() (string, error) { return blockerExe, nil }
	fallbackLocal := filepath.Join(blockerRoot, "LocalAppData")
	t.Setenv("LOCALAPPDATA", fallbackLocal)
	out := &bytes.Buffer{}
	app = &App{Out: out, Err: &bytes.Buffer{}}
	got, err := app.resolveDataDir("")
	wantFallback := filepath.Join(fallbackLocal, "AI_Center", "data")
	if err != nil || !sameDir(got, wantFallback) {
		t.Fatalf("fallback resolveDataDir = %q, %v; want %q", got, err, wantFallback)
	}
	if !strings.Contains(out.String(), "ใช้โฟลเดอร์ข้อมูลสำรอง") {
		t.Errorf("fallback notice missing from output: %q", out.String())
	}

	// Explicit --data always wins, even if the exe folder is fine or broken.
	explicit := filepath.Join(root, "custom data")
	executablePath = func() (string, error) { return fakeExe, nil }
	app = &App{Out: &bytes.Buffer{}, Err: &bytes.Buffer{}}
	if got, err := app.resolveDataDir(explicit); err != nil || !sameDir(got, explicit) {
		t.Fatalf("explicit resolveDataDir = %q, %v; want %q", got, err, explicit)
	}
}

func TestRuntimeDiscoveryAndURLFlag(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	srv := server.New(server.Config{Store: st, Version: "test", Host: "127.0.0.1", Port: 8787})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		srv.Close()
	})
	tsURL, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	tsPort, _ := strconv.Atoi(tsURL.Port())
	info := runtimeInfo{
		Port:      tsPort,
		Host:      tsURL.Hostname(),
		URL:       ts.URL,
		PID:       os.Getpid(),
		StartedAt: time.Now().UTC(),
		Version:   "test",
		DataDir:   dir,
	}
	if err := writeRuntime(dir, info); err != nil {
		t.Fatal(err)
	}

	t.Setenv("AI_CENTER_DATA", dir)
	t.Setenv("AI_CENTER_URL", "")
	out := &bytes.Buffer{}
	errOut := &bytes.Buffer{}
	app := &App{Version: "test", Out: out, Err: errOut, Stdin: strings.NewReader(""), HTTPClient: ts.Client()}

	// No --server: auto-discovered from runtime.json.
	if code := app.Run([]string{"status"}); code != 0 {
		t.Fatalf("status without --server code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), ts.URL) {
		t.Errorf("status did not use runtime URL %s: %q", ts.URL, out.String())
	}
	if !strings.Contains(out.String(), dir) {
		t.Errorf("status did not show actual data dir %s: %q", dir, out.String())
	}

	// --url alias works for commands that are not webhook.
	out.Reset()
	if code := app.Run([]string{"status", "--url", ts.URL}); code != 0 {
		t.Fatalf("status --url code=%d err=%q", code, errOut.String())
	}
	if !strings.Contains(out.String(), ts.URL) {
		t.Errorf("status --url output missing URL: %q", out.String())
	}

	// A stale runtime file must not be used; without a live runtime the default
	// fallback is 127.0.0.1:8787.
	emptyDir := t.TempDir()
	t.Setenv("AI_CENTER_DATA", emptyDir)
	if err := writeRuntime(emptyDir, runtimeInfo{
		Port: 1, Host: "127.0.0.1", URL: "http://127.0.0.1:1", PID: 999999, StartedAt: time.Now().UTC(), DataDir: emptyDir,
	}); err != nil {
		t.Fatal(err)
	}
	if got := app.client("").base; got != defaultServerURL {
		t.Errorf("stale runtime client base = %q, want %q", got, defaultServerURL)
	}

	// AI_CENTER_URL still overrides runtime discovery.
	t.Setenv("AI_CENTER_URL", "http://127.0.0.1:9123")
	if got := app.client("").base; got != "http://127.0.0.1:9123" {
		t.Errorf("AI_CENTER_URL override base = %q", got)
	}
}

func TestServeAutoPortRuntimeDiscoveryAndDuplicateLaunch(t *testing.T) {
	dir := t.TempDir()
	blockedPort := freeLoopbackPort(t)
	blocker, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(blockedPort))
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()

	// Explicit --port must fail instead of silently moving when another program
	// occupies that port.
	explicitDir := t.TempDir()
	explicitCmd := helperServeCmd(t, []string{"serve", "--data", explicitDir, "--port", strconv.Itoa(blockedPort), "--no-open"})
	explicitOut, explicitErr := explicitCmd.CombinedOutput()
	if explicitErr == nil {
		t.Fatalf("explicit occupied --port should fail, output=%s", explicitOut)
	}
	if !strings.Contains(string(explicitOut), "เริ่มเซิร์ฟเวอร์ไม่สำเร็จ") {
		t.Errorf("explicit port failure message missing: %s", explicitOut)
	}

	// AI_CENTER_PORT acts as a default (not an explicit flag), so an occupied
	// port lets the server automatically pick the next free port.
	cmd := helperServeCmd(t, []string{"serve", "--data", dir, "--no-open"}, "AI_CENTER_PORT="+strconv.Itoa(blockedPort))
	var serveOut bytes.Buffer
	cmd.Stdout = &serveOut
	cmd.Stderr = &serveOut
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
	})

	info := waitRuntimeInfo(t, dir, 10*time.Second)
	if info.Port == blockedPort {
		t.Fatalf("server kept blocked port %d", info.Port)
	}
	if info.Port <= blockedPort {
		t.Fatalf("auto-selected port = %d, expected a free port after %d", info.Port, blockedPort)
	}
	if info.URL != "http://127.0.0.1:"+strconv.Itoa(info.Port) {
		t.Errorf("runtime URL = %q, want port %d", info.URL, info.Port)
	}
	if info.Host != "127.0.0.1" || info.PID <= 0 || info.StartedAt.IsZero() {
		t.Errorf("runtime fields incomplete: %+v", info)
	}
	if !sameDir(info.DataDir, dir) {
		t.Errorf("runtime dataDir = %q, want %q", info.DataDir, dir)
	}
	rawRuntime, err := os.ReadFile(runtimePath(dir))
	if err != nil {
		t.Fatal(err)
	}
	var rawMap map[string]any
	if err := json.Unmarshal(rawRuntime, &rawMap); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"port", "host", "url", "pid", "startedAt"} {
		if _, ok := rawMap[key]; !ok {
			t.Errorf("runtime.json missing key %q: %s", key, rawRuntime)
		}
	}

	a := &App{HTTPClient: &http.Client{Timeout: 2 * time.Second}}
	hp, ok := a.probeHealth(info.URL)
	if !ok {
		t.Fatalf("server at %s is not healthy; output=%s", info.URL, serveOut.String())
	}
	if !sameDir(hp.DataDir, dir) {
		t.Errorf("health dataDir = %q, want %q", hp.DataDir, dir)
	}

	// CLI run with only AI_CENTER_DATA (no --server/--url) must discover the
	// auto-selected port from runtime.json.
	t.Setenv("AI_CENTER_DATA", dir)
	t.Setenv("AI_CENTER_URL", "")
	out := &bytes.Buffer{}
	errOut := &bytes.Buffer{}
	app := &App{Version: "test", Out: out, Err: errOut, Stdin: strings.NewReader(""), HTTPClient: &http.Client{Timeout: 5 * time.Second}}
	if code := app.Run([]string{"status"}); code != 0 {
		t.Fatalf("status via runtime discovery failed code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), info.URL) {
		t.Errorf("status output did not use discovered URL %s: %q", info.URL, out.String())
	}

	// Double-launching the exe must reuse the existing instance and exit 0
	// quickly without overwriting runtime.json or starting another server.
	dup := helperServeCmd(t, []string{"serve", "--data", dir, "--no-open"}, "AI_CENTER_PORT="+strconv.Itoa(blockedPort))
	dupOut, dupErr := dup.CombinedOutput()
	if dupErr != nil {
		t.Fatalf("duplicate launch failed: %v output=%s", dupErr, dupOut)
	}
	if !strings.Contains(string(dupOut), "พบ AI Center ที่ทำงานอยู่แล้ว") || !strings.Contains(string(dupOut), info.URL) {
		t.Errorf("duplicate launch output = %s", dupOut)
	}
	after, ok := readRuntime(dir)
	if !ok || after.PID != info.PID || after.Port != info.Port {
		t.Errorf("runtime.json changed after duplicate launch: before=%+v after=%+v", info, after)
	}
	if hp2, ok := a.probeHealth(info.URL); !ok || hp2.Status != "ok" {
		t.Errorf("original instance unhealthy after duplicate launch")
	}
}

func TestServeReusesExistingAICenterOnRequestedPort(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	srv := server.New(server.Config{Store: st, Version: "test", Host: "127.0.0.1", Port: 8787})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		srv.Close()
	})
	tsURL, _ := url.Parse(ts.URL)
	port, _ := strconv.Atoi(tsURL.Port())

	newDir := t.TempDir()
	cmd := helperServeCmd(t, []string{"serve", "--data", newDir, "--port", strconv.Itoa(port), "--no-open"})
	done := make(chan struct{})
	var out []byte
	var runErr error
	go func() {
		out, runErr = cmd.CombinedOutput()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("reuse-existing launch did not exit; it may have started a duplicate server")
	}
	if runErr != nil {
		t.Fatalf("reuse launch failed: %v output=%s", runErr, out)
	}
	if !strings.Contains(string(out), "พบ AI Center ที่ทำงานอยู่แล้ว") || !strings.Contains(string(out), ts.URL) {
		t.Errorf("reuse output = %s", out)
	}
	if _, ok := readRuntime(newDir); ok {
		t.Errorf("reuse launch should not write runtime.json in %s", newDir)
	}
}

func TestUseExistingInstanceOpensBrowser(t *testing.T) {
	t.Setenv("AI_CENTER_NO_OPEN", "")
	out := &bytes.Buffer{}
	var opened string
	app := &App{Out: out, Err: &bytes.Buffer{}, OpenBrowser: func(u string) error {
		opened = u
		return nil
	}}
	if code := app.useExistingInstance("http://127.0.0.1:8899", false); code != 0 {
		t.Fatalf("useExistingInstance code = %d", code)
	}
	if opened != "http://127.0.0.1:8899" {
		t.Errorf("browser opened %q, want existing instance URL", opened)
	}
	if !strings.Contains(out.String(), "http://127.0.0.1:8899") {
		t.Errorf("output missing existing URL: %q", out.String())
	}

	out.Reset()
	opened = ""
	app.OpenBrowser = func(u string) error {
		opened = u
		return errors.New("browser failed")
	}
	if code := app.useExistingInstance("http://127.0.0.1:8899", true); code != 0 {
		t.Fatalf("useExistingInstance noBrowser code = %d", code)
	}
	if opened != "" {
		t.Errorf("browser should not be launched in no-open mode, got %q", opened)
	}
}
