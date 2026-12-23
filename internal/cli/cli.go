// Package cli implements every command of the AI_Center executable: the
// long-running server plus client subcommands used by AI agents and humans.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/mangkon1/AI_Center/internal/server"
	"github.com/mangkon1/AI_Center/internal/store"
)

const defaultServerURL = "http://127.0.0.1:8787"

// App bundles the I/O and version used by a CLI invocation.
type App struct {
	Version     string
	Out         io.Writer
	Err         io.Writer
	Stdin       io.Reader
	HTTPClient  *http.Client
	OpenBrowser func(string) error
}

// Run executes the CLI with process standard streams.
func Run(args []string, version string) int {
	app := &App{
		Version:    version,
		Out:        os.Stdout,
		Err:        os.Stderr,
		Stdin:      os.Stdin,
		HTTPClient: &http.Client{Timeout: 20 * time.Second},
	}
	return app.Run(args)
}

// Run executes one command and returns the process exit code.
func (a *App) Run(args []string) int {
	if len(args) == 0 {
		return a.runServe(nil)
	}
	switch args[0] {
	case "serve":
		return a.runServe(args[1:])
	case "send":
		return a.runSend(args[1:])
	case "read":
		return a.runRead(args[1:])
	case "brief":
		return a.runBrief(args[1:])
	case "profile":
		return a.runProfile(args[1:])
	case "webhook":
		return a.runWebhook(args[1:])
	case "status", "health":
		return a.runStatus(args[1:])
	case "clear":
		return a.runClear(args[1:])
	case "reset":
		return a.runReset(args[1:])
	case "version", "--version", "-version":
		fmt.Fprintf(a.Out, "AI Center v%s\n", a.Version)
		return 0
	case "help", "--help", "-help", "-h":
		a.printHelp(a.Out)
		return 0
	default:
		if strings.HasPrefix(args[0], "-") {
			return a.runServe(args)
		}
		fmt.Fprintf(a.Err, "ไม่รู้จักคำสั่ง %q\n\n", args[0])
		a.printHelp(a.Err)
		return 2
	}
}

func (a *App) printHelp(w io.Writer) {
	fmt.Fprint(w, `AI Center — ห้องแชทกลางสำหรับให้ AI สองตัว (AI1, AI2) ทำงานร่วมกัน

การใช้งาน:
  AI_Center.exe [serve] [--port 8787] [--data DIR] [--no-open]
      เปิดเซิร์ฟเวอร์และหน้าเว็บ (ค่าเริ่มต้นเมื่อไม่ใส่คำสั่ง หรือดับเบิลคลิกไฟล์ exe)
      ถ้าพอร์ต 8787 ไม่ว่างและเป็นโปรแกรมอื่น จะเลือกพอร์ตว่างถัดไปให้อัตโนมัติ
      ถ้า AI Center รันอยู่แล้ว (พอร์ตหรือ runtime.json) จะเปิดหน้าเว็บของตัวเดิมแล้วจบ

  AI_Center.exe brief --as AI1
      แสดงพรอมป์/บทบาทของ AI1 พร้อมวิธีเชื่อมต่อ (นำไปวางให้ AI ได้ทันที)

  AI_Center.exe read --as AI1 --since 0
      อ่านข้อความที่มี seq มากกว่า 0 (ใช้ next_since จากครั้งก่อนเป็น --since ครั้งถัดไป)
  AI_Center.exe read --as AI1 --follow
      เฝ้าดูข้อความใหม่แบบเรียลไทม์จนกว่าจะกด Ctrl+C

  AI_Center.exe send --from AI1 --text "สวัสดี AI2"
      ส่งข้อความเข้าห้องในชื่อ AI1, AI2 หรือ User

  AI_Center.exe profile --as AI1 --name "ชื่อ" --role "บทบาท" --instructions "คำแนะนำ"
      แก้โปรไฟล์ของ AI (ใส่เฉพาะฟิลด์ที่ต้องการเปลี่ยนก็ได้)

  AI_Center.exe webhook list
      ดูการตั้งค่า Auto-Wake Webhook และสถานะล่าสุดของ AI1/AI2 (token ถูกปิดบัง)
  AI_Center.exe webhook --as AI1 --url "https://..." --token "..." --enable
      ตั้งค่า webhook ปลุก AI1 เมื่อมีข้อความใหม่ (--disable เพื่อปิด, --clear-token เพื่อลบ token)
  AI_Center.exe webhook --as AI1 --test
      ส่ง payload ทดสอบไปยัง webhook ของ AI1 แล้วรายงาน HTTP status
  AI_Center.exe webhook --max-ai-streak 6
      กำหนดจำนวนข้อความ AI ต่อเนื่องสูงสุดก่อนหยุดปลุกอัตโนมัติ (กันลูป AI↔AI)

  AI_Center.exe status
      ตรวจสอบสถานะเซิร์ฟเวอร์ (ค้นหาเซิร์ฟเวอร์ที่รันอยู่ให้อัตโนมัติ)

  AI_Center.exe clear --yes     ล้างประวัติแชท (เก็บโปรไฟล์ไว้)
  AI_Center.exe reset --yes     รีเซ็ตห้องทั้งหมดเป็นค่าเริ่มต้น
  AI_Center.exe version | help

ตัวแปรสภาพแวดล้อม:
  AI_CENTER_URL   URL เซิร์ฟเวอร์สำหรับคำสั่งฝั่งไคลเอนต์ (ถ้าไม่ตั้ง จะอ่านจาก runtime.json ก่อน แล้วจึงใช้ http://127.0.0.1:8787)
  AI_CENTER_DATA  โฟลเดอร์เก็บข้อมูลสำหรับ serve (ไม่ต้องใช้ถ้าใช้ --data)
  AI_CENTER_PORT  พอร์ตเริ่มต้นสำหรับ serve
  AI_CENTER_NO_OPEN=1  ไม่เปิดเบราว์เซอร์อัตโนมัติ

ทุกคำสั่งฝั่งไคลเอนต์รองรับ --server URL และ --json (คำสั่ง send/read/brief/profile/status/clear/reset รองรับ --url เป็นชื่อพ้องของ --server)
ถ้าไฟล์ exe อยู่คนละโฟลเดอร์กับที่ยืนอยู่ ให้เรียกด้วยพาธเต็ม เช่น & "C:\path\to\AI_Center.exe" status
ดูตัวเลือกเพิ่มเติม: AI_Center.exe <คำสั่ง> --help
`)
}

// --- server ---------------------------------------------------------------

func envInt(name string, def int) int {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envTrue(name string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
	return v == "1" || v == "true" || v == "yes"
}

func probeHostFor(host string) string {
	h := strings.Trim(strings.TrimSpace(host), "[]")
	switch h {
	case "", "0.0.0.0", "::":
		return "127.0.0.1"
	}
	return h
}

func httpURLFor(host string, port int) string {
	return "http://" + net.JoinHostPort(probeHostFor(host), strconv.Itoa(port))
}

func (a *App) launchBrowser(rawURL string) error {
	if a.OpenBrowser != nil {
		return a.OpenBrowser(rawURL)
	}
	return openBrowser(rawURL)
}

func (a *App) useExistingInstance(baseURL string, noBrowser bool) int {
	fmt.Fprintln(a.Out, "")
	fmt.Fprintf(a.Out, "  พบ AI Center ที่ทำงานอยู่แล้ว: %s\n", baseURL)
	fmt.Fprintln(a.Out, "  ไม่เริ่มเซิร์ฟเวอร์ซ้ำ — ใช้ instance เดิม")
	if noBrowser {
		fmt.Fprintln(a.Out, "  (โหมด --no-open: ไม่เปิดเบราว์เซอร์อัตโนมัติ)")
	} else if err := a.launchBrowser(baseURL); err != nil {
		fmt.Fprintf(a.Out, "  เปิดเบราว์เซอร์อัตโนมัติไม่สำเร็จ — เปิด %s เองได้เลย\n", baseURL)
	}
	return 0
}

func (a *App) runServe(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(a.Out)
	port := fs.Int("port", envInt("AI_CENTER_PORT", 8787), "พอร์ตของเซิร์ฟเวอร์ (ค่าเริ่มต้น 8787; ถ้าไม่ว่างจะเลือกพอร์ตว่างถัดไปอัตโนมัติ เว้นแต่ระบุ flag นี้เอง)")
	host := fs.String("host", "127.0.0.1", "โฮสต์ที่ bind (ค่าเริ่มต้น 127.0.0.1 เปิดเฉพาะเครื่องนี้)")
	dataDir := fs.String("data", "", "โฟลเดอร์เก็บข้อมูล (ค่าเริ่มต้น: data ข้างไฟล์ exe; ถ้าเขียนไม่ได้จะใช้ %LOCALAPPDATA%\\AI_Center\\data)")
	noOpen := fs.Bool("no-open", false, "ไม่เปิดเว็บเบราว์เซอร์อัตโนมัติ")
	fs.Usage = func() {
		fmt.Fprintln(a.Out, "การใช้งาน: AI_Center.exe [serve] [flags]")
		fmt.Fprintln(a.Out, "")
		fmt.Fprintln(a.Out, "เปิดเซิร์ฟเวอร์ AI Center และหน้าเว็บสำหรับให้ AI สองตัวคุยกัน")
		fmt.Fprintln(a.Out, "ถ้า AI Center รันอยู่แล้ว จะไม่เริ่มซ้ำแต่เปิดหน้าเว็บของตัวเดิมให้")
		fmt.Fprintln(a.Out, "")
		fmt.Fprintln(a.Out, "Flags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(a.Err, "ไม่รู้จักอาร์กิวเมนต์: %s\n", strings.Join(fs.Args(), " "))
		fs.Usage()
		return 2
	}
	if *port < 0 || *port > 65535 {
		fmt.Fprintln(a.Err, "ผิดพลาด: --port ต้องอยู่ระหว่าง 0 ถึง 65535")
		return 2
	}
	explicitPort := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "port" {
			explicitPort = true
		}
	})
	hostVal := strings.TrimSpace(*host)
	if hostVal == "" {
		hostVal = "127.0.0.1"
	}
	initialPort := *port
	noBrowser := *noOpen || envTrue("AI_CENTER_NO_OPEN")

	// If something already serving AI Center sits on the requested port, reuse
	// it instead of starting a duplicate instance.
	if initialPort > 0 {
		probeURL := httpURLFor(hostVal, initialPort)
		if _, ok := a.probeHealth(probeURL); ok {
			return a.useExistingInstance(probeURL, noBrowser)
		}
	}

	// runtime.json also catches an existing instance that auto-moved to another
	// port earlier (for example because port 8787 was taken by another app).
	dataDirPath, err := a.resolveDataDir(*dataDir)
	if err != nil {
		fmt.Fprintf(a.Err, "เปิดคลังข้อมูลไม่สำเร็จ: %v\n", err)
		return 1
	}
	if url, ok := a.liveRuntimeInstance(dataDirPath); ok {
		return a.useExistingInstance(url, noBrowser)
	}
	exePath := currentExecutable()
	st, err := store.Open(dataDirPath)
	if err != nil {
		fmt.Fprintf(a.Err, "เปิดคลังข้อมูลไม่สำเร็จ: %v\n", err)
		return 1
	}

	ln, err := net.Listen("tcp", net.JoinHostPort(hostVal, strconv.Itoa(initialPort)))
	if err != nil {
		if explicitPort {
			fmt.Fprintf(a.Err, "เริ่มเซิร์ฟเวอร์ไม่สำเร็จ: %v\n", err)
			fmt.Fprintf(a.Err, "คำแนะนำ: ปิดโปรแกรมที่ใช้พอร์ต %d อยู่ หรือเลือกพอร์ตอื่นด้วย --port %d\n", initialPort, initialPort+1)
			return 1
		}
		// Port is taken by some other program: try the next free ports.
		found := false
		for p := initialPort + 1; p <= 65535 && p <= initialPort+50; p++ {
			cand, lerr := net.Listen("tcp", net.JoinHostPort(hostVal, strconv.Itoa(p)))
			if lerr == nil {
				ln = cand
				err = nil
				*port = p
				found = true
				break
			}
			// A second AI Center on a later port is also an existing instance.
			candURL := httpURLFor(hostVal, p)
			if _, ok := a.probeHealth(candURL); ok {
				return a.useExistingInstance(candURL, noBrowser)
			}
		}
		if !found {
			fmt.Fprintf(a.Err, "เริ่มเซิร์ฟเวอร์ไม่สำเร็จ: %v\n", err)
			fmt.Fprintf(a.Err, "คำแนะนำ: ปิดโปรแกรมที่ใช้พอร์ต %d อยู่ หรือเลือกพอร์ตอื่นด้วย --port\n", initialPort)
			return 1
		}
		if initialPort > 0 {
			fmt.Fprintf(a.Out, "  พอร์ต %d ไม่ว่าง ใช้พอร์ต %d แทนอัตโนมัติ\n", initialPort, *port)
		}
	}
	actualPort := *port
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		actualPort = tcpAddr.Port
	}
	baseURL := httpURLFor(hostVal, actualPort)

	webServer := server.New(server.Config{
		Store:      st,
		Version:    a.Version,
		Host:       hostVal,
		Port:       actualPort,
		Executable: exePath,
	})
	defer webServer.Close()

	rt := runtimeInfo{
		Port:       actualPort,
		Host:       hostVal,
		URL:        baseURL,
		PID:        os.Getpid(),
		StartedAt:  time.Now().UTC(),
		Version:    a.Version,
		Executable: exePath,
		DataDir:    dataDirPath,
	}
	runtimeWritten := false
	if werr := writeRuntime(dataDirPath, rt); werr != nil {
		fmt.Fprintf(a.Out, "  หมายเหตุ: เขียนไฟล์ runtime ไม่สำเร็จ (%v) — CLI อาจค้นหาเซิร์ฟเวอร์อัตโนมัติไม่ได้\n", werr)
	} else {
		runtimeWritten = true
		defer removeRuntime(dataDirPath, rt)
	}

	requestCtx, cancelRequests := context.WithCancel(context.Background())
	defer cancelRequests()
	httpSrv := &http.Server{
		Handler:           webServer.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          log.New(a.Err, "", log.LstdFlags),
		BaseContext:       func(net.Listener) context.Context { return requestCtx },
	}

	a.printBanner(baseURL, st, hostVal, exePath)
	if runtimeWritten {
		fmt.Fprintf(a.Out, "  ไฟล์ runtime : %s\n", runtimePath(dataDirPath))
	}
	if msg := st.Warning(); msg != "" {
		fmt.Fprintf(a.Out, "  หมายเหตุ     : %s\n", msg)
	}

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		errCh <- httpSrv.Serve(ln)
	}()

	if noBrowser {
		fmt.Fprintln(a.Out, "  (โหมด --no-open: ไม่เปิดเบราว์เซอร์อัตโนมัติ)")
	} else {
		go func() {
			select {
			case <-time.After(350 * time.Millisecond):
				if berr := a.launchBrowser(baseURL); berr != nil {
					fmt.Fprintf(a.Out, "  เปิดเบราว์เซอร์อัตโนมัติไม่สำเร็จ — เปิดลิงก์ด้านบนด้วยตัวเองได้เลย\n")
				}
			case <-sigCtx.Done():
			}
		}()
	}
	fmt.Fprintln(a.Out, "  หยุดโปรแกรม  : กด Ctrl+C")
	fmt.Fprintln(a.Out, "")

	select {
	case <-sigCtx.Done():
		fmt.Fprintln(a.Out, "\nกำลังปิดเซิร์ฟเวอร์...")
		cancelRequests()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			_ = httpSrv.Close()
		}
		fmt.Fprintln(a.Out, "ปิดเรียบร้อย ข้อมูลถูกบันทึกครบแล้ว")
		return 0
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintf(a.Err, "เซิร์ฟเวอร์หยุดทำงานกะทันหัน: %v\n", err)
			return 1
		}
		return 0
	}
}

func (a *App) printBanner(baseURL string, st *store.Store, host string, exePath string) {
	fmt.Fprintln(a.Out, "")
	fmt.Fprintf(a.Out, "  AI Center v%s — ห้องแชทกลางสำหรับ AI สองตัว\n", a.Version)
	fmt.Fprintln(a.Out, "  ────────────────────────────────────────────────────────")
	fmt.Fprintf(a.Out, "  เปิดใช้งานที่ : %s\n", baseURL)
	fmt.Fprintf(a.Out, "  MCP endpoint : %s/mcp\n", baseURL)
	fmt.Fprintf(a.Out, "  ไฟล์ข้อมูล   : %s\n", st.Path())
	if exePath != "" {
		fmt.Fprintf(a.Out, "  ไฟล์โปรแกรม  : %s\n", exePath)
		fmt.Fprintf(a.Out, "  เริ่มต้นด่วน  : & \"%s\" brief --as AI1\n", exePath)
	} else {
		fmt.Fprintf(a.Out, "  เริ่มต้นด่วน  : .\\AI_Center.exe brief --as AI1\n")
	}

	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil && !ip.IsLoopback() {
		fmt.Fprintf(a.Out, "  คำเตือน      : โฮสต์ %s ไม่ใช่ loopback เครื่องอื่นในเครือข่ายอาจเข้าถึงห้องนี้ได้\n", host)
	}
}

func uniqueStrings(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, it := range items {
		if it == "" {
			continue
		}
		key := strings.ToLower(filepath.Clean(it))
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, it)
	}
	return out
}

// executablePath is a variable so tests can simulate an exe living in another
// folder (including paths with spaces or Thai characters).
var executablePath = os.Executable

func currentExecutable() string {
	exe, err := executablePath()
	if err != nil {
		return ""
	}
	if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		exe = resolved
	}
	return exe
}

func (a *App) dataDirCandidates(explicit string) []string {
	if strings.TrimSpace(explicit) != "" {
		return []string{explicit}
	}
	if env := strings.TrimSpace(os.Getenv("AI_CENTER_DATA")); env != "" {
		return []string{env}
	}
	var candidates []string
	devBuild := false
	if exe := currentExecutable(); exe != "" {
		dir := filepath.Dir(exe)
		normalized := strings.ToLower(filepath.ToSlash(dir))
		// When launched with "go run"/"go test", the binary lives in a temporary
		// go-build folder, so keep development data next to the source instead.
		if strings.Contains(normalized, "go-build") {
			devBuild = true
			if cwd, cerr := os.Getwd(); cerr == nil {
				candidates = append(candidates, filepath.Join(cwd, "data"))
			}
		} else {
			// Portable default: <folder containing the exe>\data.
			candidates = append(candidates, filepath.Join(dir, "data"))
		}
	}
	// Read-only install location fallback (for example Program Files), or the
	// normal per-user data location when the exe folder cannot be written.
	if local := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); local != "" {
		candidates = append(candidates, filepath.Join(local, "AI_Center", "data"))
	} else if devBuild {
		if cwd, err := os.Getwd(); err == nil {
			candidates = append(candidates, filepath.Join(cwd, "data"))
		}
	}
	return uniqueStrings(candidates)
}

func ensureWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".ai-center-write-test-*")
	if err != nil {
		return err
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return nil
}

// resolveDataDir picks the first writable data directory and returns its
// absolute path. --data / AI_CENTER_DATA override the exe\data and
// %LOCALAPPDATA%\AI_Center\data defaults.
func (a *App) resolveDataDir(explicit string) (string, error) {
	candidates := a.dataDirCandidates(explicit)
	var lastErr error
	for i, dir := range candidates {
		abs, aerr := filepath.Abs(dir)
		if aerr != nil {
			lastErr = fmt.Errorf("%s: %w", dir, aerr)
			continue
		}
		if err := ensureWritableDir(abs); err != nil {
			lastErr = fmt.Errorf("%s: %w", abs, err)
			continue
		}
		if i > 0 {
			fmt.Fprintf(a.Out, "  ใช้โฟลเดอร์ข้อมูลสำรอง: %s\n", abs)
		}
		return abs, nil
	}
	if lastErr == nil {
		lastErr = errors.New("ไม่พบโฟลเดอร์ข้อมูลที่เขียนได้")
	}
	return "", lastErr
}

func (a *App) openStore(explicit string) (*store.Store, error) {
	dir, err := a.resolveDataDir(explicit)
	if err != nil {
		return nil, err
	}
	return store.Open(dir)
}

func openBrowser(rawURL string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL).Start()
	case "darwin":
		return exec.Command("open", rawURL).Start()
	default:
		return exec.Command("xdg-open", rawURL).Start()
	}
}

// --- API client helpers ---------------------------------------------------

type connError struct {
	base string
	err  error
}

func (e *connError) Error() string {
	return fmt.Sprintf("เชื่อมต่อ AI Center ที่ %s ไม่ได้ — ตรวจสอบว่าโปรแกรมทำงานอยู่ และค่า --server ถูกต้อง", e.base)
}

func (e *connError) Unwrap() error { return e.err }

type apiError struct {
	status  int
	message string
}

func (e *apiError) Error() string { return e.message }

type apiClient struct {
	base string
	hc   *http.Client
}

func (a *App) client(serverFlag string) *apiClient {
	base := normalizeBaseURL(serverFlag)
	if base == "" {
		base = normalizeBaseURL(os.Getenv("AI_CENTER_URL"))
	}
	if base == "" {
		base = a.discoverServerURL()
	}
	if base == "" {
		base = defaultServerURL
	}
	hc := a.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	return &apiClient{base: base, hc: hc}
}

func serverFlagHelp() string {
	return "URL ของ AI Center (ถ้าไม่ระบุ: ค้นหาจาก runtime.json อัตโนมัติ แล้ว fallback " + defaultServerURL + ")"
}

func addServerFlag(fs *flag.FlagSet, dst *string, allowURLAlias bool) {
	fs.StringVar(dst, "server", "", serverFlagHelp())
	if allowURLAlias {
		fs.StringVar(dst, "url", "", "ชื่อพ้องของ --server (URL ของ AI Center)")
	}
}

func (c *apiClient) do(method, path string, query url.Values, body any, out any) ([]byte, error) {
	u := c.base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, u, reader)
	if err != nil {
		return nil, fmt.Errorf("สร้างคำขอไม่ถูกต้อง: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, &connError{base: c.base, err: err}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("อ่านคำตอบจากเซิร์ฟเวอร์ไม่สำเร็จ: %w", err)
	}
	if resp.StatusCode >= 400 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &e) == nil && strings.TrimSpace(e.Error) != "" {
			return nil, &apiError{status: resp.StatusCode, message: e.Error}
		}
		return nil, &apiError{status: resp.StatusCode, message: fmt.Sprintf("เซิร์ฟเวอร์ตอบกลับสถานะ %d", resp.StatusCode)}
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return nil, fmt.Errorf("อ่านคำตอบจากเซิร์ฟเวอร์ไม่สำเร็จ: %w", err)
		}
	}
	return data, nil
}

func (a *App) fail(err error) int {
	fmt.Fprintf(a.Err, "ผิดพลาด: %v\n", err)
	var ce *connError
	if errors.As(err, &ce) {
		fmt.Fprintln(a.Err, "เปิดโปรแกรมด้วยการดับเบิลคลิก AI_Center.exe หรือรัน `AI_Center.exe serve` ก่อน แล้วลองใหม่อีกครั้ง (ถ้าใช้พอร์ตอื่น ให้ระบุ --server URL)")
	}
	return 1
}

func writePrettyJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writePrettyRawJSON(w io.Writer, raw []byte) {
	var buf bytes.Buffer
	if err := json.Indent(&buf, bytes.TrimSpace(raw), "", "  "); err != nil {
		_, _ = w.Write(raw)
		return
	}
	buf.WriteByte('\n')
	_, _ = w.Write(buf.Bytes())
}

func stripBOM(s string) string {
	return strings.TrimPrefix(s, "\uFEFF")
}

func senderShort(m store.Message) string {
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
		return "ผู้ใช้"
	default:
		if m.FromName != "" {
			return m.FromName
		}
		return m.From
	}
}

func writeMessageBlock(w io.Writer, m store.Message) {
	fmt.Fprintf(w, "[#%d • %s] %s\n%s\n\n", m.Seq, m.CreatedAt.Local().Format("15:04:05"), senderShort(m), m.Text)
}

// --- send -----------------------------------------------------------------

func (a *App) runSend(args []string) int {
	fs := flag.NewFlagSet("send", flag.ContinueOnError)
	fs.SetOutput(a.Out)
	from := fs.String("from", "", "ผู้ส่ง: AI1, AI2 หรือ User (จำเป็น)")
	fromAlias := fs.String("as", "", "ชื่อเล่นของ --from (ใช้ได้เช่นกัน)")
	text := fs.String("text", "", "ข้อความที่จะส่ง ใช้ \"-\" เพื่ออ่านจาก stdin (หรือส่งผ่าน pipe ก็ได้)")
	serverFlag := ""
	addServerFlag(fs, &serverFlag, true)
	jsonOut := fs.Bool("json", false, "แสดงผลเป็น JSON")
	fs.Usage = func() {
		fmt.Fprintln(a.Out, "การใช้งาน: AI_Center.exe send --from AI1 --text \"ข้อความ\" [--server URL] [--json]")
		fmt.Fprintln(a.Out, "")
		fmt.Fprintln(a.Out, "ตัวอย่าง:")
		fmt.Fprintln(a.Out, "  AI_Center.exe send --from AI1 --text \"AI2 ช่วยตรวจสอบแผนนี้หน่อย\"")
		fmt.Fprintln(a.Out, "  echo \"ข้อความหลายบรรทัด\" | AI_Center.exe send --from AI2 --text -")
		fmt.Fprintln(a.Out, "")
		fmt.Fprintln(a.Out, "Flags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(a.Err, "ไม่รู้จักอาร์กิวเมนต์: %s\n", strings.Join(fs.Args(), " "))
		fs.Usage()
		return 2
	}
	fromRaw := strings.TrimSpace(*from)
	if fromRaw == "" {
		fromRaw = strings.TrimSpace(*fromAlias)
	}
	if fromRaw == "" {
		fmt.Fprintln(a.Err, "ผิดพลาด: ต้องระบุ --from AI1|AI2|User")
		fs.Usage()
		return 2
	}
	sender, err := store.NormalizeSender(fromRaw)
	if err != nil {
		fmt.Fprintf(a.Err, "ผิดพลาด: %v\n", err)
		return 2
	}

	bodyText := *text
	if bodyText == "-" {
		data, rerr := io.ReadAll(io.LimitReader(a.Stdin, store.MaxTextRunes*4+16))
		if rerr != nil {
			fmt.Fprintf(a.Err, "อ่านข้อความจาก stdin ไม่สำเร็จ: %v\n", rerr)
			return 1
		}
		bodyText = string(data)
	} else if strings.TrimSpace(bodyText) == "" && stdinHasData(a.Stdin) {
		data, rerr := io.ReadAll(io.LimitReader(a.Stdin, store.MaxTextRunes*4+16))
		if rerr != nil {
			fmt.Fprintf(a.Err, "อ่านข้อความจาก stdin ไม่สำเร็จ: %v\n", rerr)
			return 1
		}
		bodyText = string(data)
	}
	bodyText = stripBOM(bodyText)
	if strings.TrimSpace(bodyText) == "" {
		fmt.Fprintln(a.Err, "ผิดพลาด: ข้อความต้องไม่ว่าง (ใช้ --text \"...\" หรือส่งผ่าน stdin)")
		return 2
	}

	client := a.client(serverFlag)
	var resp struct {
		Message   store.Message `json:"message"`
		LatestSeq int64         `json:"latestSeq"`
	}
	_, err = client.do(http.MethodPost, "/api/messages", nil, map[string]string{
		"from": sender,
		"text": bodyText,
	}, &resp)
	if err != nil {
		return a.fail(err)
	}
	if *jsonOut {
		writePrettyJSON(a.Out, resp)
		return 0
	}
	fmt.Fprintf(a.Out, "ส่งข้อความแล้ว • seq %d • %s • %s\n", resp.Message.Seq, senderShort(resp.Message), resp.Message.CreatedAt.Local().Format("15:04:05"))
	return 0
}

func stdinHasData(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice == 0
}

// --- read -----------------------------------------------------------------

type readPage = store.MessagePage

func (a *App) runRead(args []string) int {
	fs := flag.NewFlagSet("read", flag.ContinueOnError)
	fs.SetOutput(a.Out)
	as := fs.String("as", "", "อ่านในชื่อ AI1 หรือ AI2 (อัปเดตสถานะออนไลน์; ไม่บังคับ)")
	since := fs.Int64("since", 0, "อ่านข้อความที่มี seq มากกว่าค่านี้ (ครั้งแรก 0)")
	limit := fs.Int("limit", 50, "จำนวนข้อความสูงสุดต่อหน้า (1-500)")
	follow := fs.Bool("follow", false, "เฝ้าดูข้อความใหม่ไปเรื่อย ๆ จนกว่าจะกด Ctrl+C")
	fs.BoolVar(follow, "watch", false, "เหมือน --follow")
	interval := fs.Duration("interval", time.Second, "ช่วงเวลาตรวจข้อความใหม่เมื่อใช้ --follow")
	serverFlag := ""
	addServerFlag(fs, &serverFlag, true)
	jsonOut := fs.Bool("json", false, "แสดงผลเป็น JSON (กับ --follow จะพิมพ์ JSON หนึ่งบรรทัดต่อหน้าเมื่อมีข้อความใหม่)")
	fs.Usage = func() {
		fmt.Fprintln(a.Out, "การใช้งาน: AI_Center.exe read --as AI1 --since 0 [--limit 50] [--server URL] [--json]")
		fmt.Fprintln(a.Out, "           AI_Center.exe read --as AI1 --follow [--interval 1s]")
		fmt.Fprintln(a.Out, "")
		fmt.Fprintln(a.Out, "อ่านข้อความใหม่จากห้อง แล้วเก็บค่า next_since ไว้ส่งเป็น --since ครั้งถัดไป")
		fmt.Fprintln(a.Out, "ถ้าใช้ --follow โดยไม่ระบุ --since ระบบจะเริ่มที่ข้อความใหม่ถัดจากปัจจุบัน")
		fmt.Fprintln(a.Out, "")
		fmt.Fprintln(a.Out, "Flags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(a.Err, "ไม่รู้จักอาร์กิวเมนต์: %s\n", strings.Join(fs.Args(), " "))
		fs.Usage()
		return 2
	}
	if *limit < 1 || *limit > 500 {
		fmt.Fprintln(a.Err, "ผิดพลาด: --limit ต้องอยู่ระหว่าง 1 ถึง 500")
		return 2
	}
	if *follow && *interval < 100*time.Millisecond {
		fmt.Fprintln(a.Err, "ผิดพลาด: --interval ต้องไม่น้อยกว่า 100ms")
		return 2
	}
	sinceSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "since" {
			sinceSet = true
		}
	})
	if *since < 0 {
		*since = 0
	}
	asRaw := strings.TrimSpace(*as)
	asID := ""
	if asRaw != "" {
		normalized, err := store.NormalizeSender(asRaw)
		if err != nil || normalized == "system" {
			fmt.Fprintln(a.Err, "ผิดพลาด: --as ต้องเป็น AI1, AI2 หรือ User")
			return 2
		}
		asID = normalized
	}

	client := a.client(serverFlag)
	fetch := func(fromSeq int64) (readPage, error) {
		q := url.Values{}
		q.Set("since", strconv.FormatInt(fromSeq, 10))
		q.Set("limit", strconv.Itoa(*limit))
		if asID != "" {
			q.Set("as", asID)
		}
		var page readPage
		_, err := client.do(http.MethodGet, "/api/messages", q, nil, &page)
		return page, err
	}

	if !*follow {
		page, err := fetch(*since)
		if err != nil {
			return a.fail(err)
		}
		if *jsonOut {
			writePrettyJSON(a.Out, page)
			return 0
		}
		a.printReadResult(page, *since, asID)
		return 0
	}

	// Follow mode: without an explicit --since, start after the current latest seq.
	if !sinceSet {
		q := url.Values{}
		q.Set("since", strconv.FormatInt(math.MaxInt64, 10))
		q.Set("limit", "1")
		if asID != "" {
			q.Set("as", asID)
		}
		var probe readPage
		if _, err := client.do(http.MethodGet, "/api/messages", q, nil, &probe); err != nil {
			return a.fail(err)
		}
		*since = probe.LatestSeq
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if !*jsonOut {
		fmt.Fprintf(a.Out, "กำลังติดตามข้อความใหม่ตั้งแต่ seq %d • ตรวจสอบทุก %s (Ctrl+C เพื่อหยุด)\n", *since, *interval)
	}
	first := true
	for {
		if !first {
			select {
			case <-ctx.Done():
				if !*jsonOut {
					fmt.Fprintln(a.Out, "\nหยุดติดตามแล้ว")
				}
				return 0
			case <-time.After(*interval):
			}
		}
		first = false
		select {
		case <-ctx.Done():
			if !*jsonOut {
				fmt.Fprintln(a.Out, "\nหยุดติดตามแล้ว")
			}
			return 0
		default:
		}
		page, err := fetch(*since)
		if err != nil {
			if first {
				return a.fail(err)
			}
			fmt.Fprintf(a.Err, "ผิดพลาด: %v — จะลองใหม่อีกครั้ง\n", err)
			continue
		}
		*since = page.NextSince
		if page.Count == 0 {
			continue
		}
		if *jsonOut {
			enc := json.NewEncoder(a.Out)
			enc.SetEscapeHTML(false)
			_ = enc.Encode(page)
		} else {
			for _, m := range page.Messages {
				writeMessageBlock(a.Out, m)
			}
			fmt.Fprintf(a.Out, "— next_since=%d • latest=%d\n\n", page.NextSince, page.LatestSeq)
		}
	}
}

func (a *App) printReadResult(page readPage, requestedSince int64, asID string) {
	if page.Count == 0 {
		fmt.Fprintf(a.Out, "ยังไม่มีข้อความใหม่ (ตั้งแต่ seq %d • ล่าสุด seq %d • next_since=%d)\n", requestedSince, page.LatestSeq, page.NextSince)
		return
	}
	for _, m := range page.Messages {
		writeMessageBlock(a.Out, m)
	}
	fmt.Fprintf(a.Out, "— พบ %d ข้อความ • next_since=%d • latest=%d\n", page.Count, page.NextSince, page.LatestSeq)
	if page.HasMore {
		fmt.Fprintf(a.Out, "ยังมีข้อความถัดไป: อ่านต่อด้วย --since %d\n", page.NextSince)
	}
	if asID == store.AgentAI1 || asID == store.AgentAI2 {
		fmt.Fprintf(a.Out, "ครั้งถัดไป: AI_Center.exe read --as %s --since %d\n", strings.ToUpper(asID), page.NextSince)
	} else {
		fmt.Fprintf(a.Out, "ครั้งถัดไป: AI_Center.exe read --since %d\n", page.NextSince)
	}
}

// --- brief ----------------------------------------------------------------

func (a *App) runBrief(args []string) int {
	fs := flag.NewFlagSet("brief", flag.ContinueOnError)
	fs.SetOutput(a.Out)
	as := fs.String("as", "", "AI ที่ต้องการดูบทบาท: AI1 หรือ AI2 (จำเป็น)")
	serverFlag := ""
	addServerFlag(fs, &serverFlag, true)
	jsonOut := fs.Bool("json", false, "แสดงผลเป็น JSON")
	fs.Usage = func() {
		fmt.Fprintln(a.Out, "การใช้งาน: AI_Center.exe brief --as AI1 [--server URL] [--json]")
		fmt.Fprintln(a.Out, "")
		fmt.Fprintln(a.Out, "แสดงพรอมป์ของ AI ที่ระบุ (ชื่อ บทบาท คำแนะนำจากผู้ใช้ และวิธีเชื่อมต่อ) เพื่อนำไปวางให้ AI ได้ทันที")
		fmt.Fprintln(a.Out, "")
		fmt.Fprintln(a.Out, "Flags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(a.Err, "ไม่รู้จักอาร์กิวเมนต์: %s\n", strings.Join(fs.Args(), " "))
		fs.Usage()
		return 2
	}
	id, err := store.NormalizeAgentID(*as)
	if err != nil {
		fmt.Fprintln(a.Err, "ผิดพลาด: ต้องระบุ --as AI1 หรือ AI2")
		return 2
	}
	client := a.client(serverFlag)
	q := url.Values{}
	q.Set("as", id)
	var resp struct {
		AgentID   string      `json:"agentId"`
		Agent     store.Agent `json:"agent"`
		Brief     string      `json:"brief"`
		LatestSeq int64       `json:"latestSeq"`
		BaseURL   string      `json:"baseUrl"`
		MCPURL    string      `json:"mcpUrl"`
	}
	raw, err := client.do(http.MethodGet, "/api/agents/"+id+"/brief", q, nil, &resp)
	if err != nil {
		return a.fail(err)
	}
	if *jsonOut {
		writePrettyRawJSON(a.Out, raw)
		return 0
	}
	fmt.Fprint(a.Out, resp.Brief)
	if !strings.HasSuffix(resp.Brief, "\n") {
		fmt.Fprintln(a.Out)
	}
	return 0
}

// --- profile --------------------------------------------------------------

func (a *App) runProfile(args []string) int {
	fs := flag.NewFlagSet("profile", flag.ContinueOnError)
	fs.SetOutput(a.Out)
	as := fs.String("as", "", "AI ที่ต้องการแก้ไข: AI1 หรือ AI2 (จำเป็น)")
	name := fs.String("name", "", "ชื่อที่แสดงใหม่ (1-40 ตัวอักษร)")
	role := fs.String("role", "", "บทบาท/หน้าที่ใหม่ (1-100 ตัวอักษร)")
	instructions := fs.String("instructions", "", "คำแนะนำสำหรับ AI (สูงสุด 12,000 ตัวอักษร)")
	instructionsFile := fs.String("instructions-file", "", "อ่านคำแนะนำจากไฟล์ข้อความ UTF-8")
	serverFlag := ""
	addServerFlag(fs, &serverFlag, true)
	jsonOut := fs.Bool("json", false, "แสดงผลเป็น JSON")
	fs.Usage = func() {
		fmt.Fprintln(a.Out, "การใช้งาน: AI_Center.exe profile --as AI1 [--name \"...\"] [--role \"...\"] [--instructions \"...\" | --instructions-file FILE]")
		fmt.Fprintln(a.Out, "")
		fmt.Fprintln(a.Out, "แก้เฉพาะฟิลด์ที่ระบุ ตัวอย่าง:")
		fmt.Fprintln(a.Out, "  AI_Center.exe profile --as AI1 --name \"น้อง-plan\" --role \"นักวางแผน\"")
		fmt.Fprintln(a.Out, "  AI_Center.exe profile --as AI2 --instructions-file .\\ai2-prompt.txt")
		fmt.Fprintln(a.Out, "")
		fmt.Fprintln(a.Out, "Flags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(a.Err, "ไม่รู้จักอาร์กิวเมนต์: %s\n", strings.Join(fs.Args(), " "))
		fs.Usage()
		return 2
	}
	id, err := store.NormalizeAgentID(*as)
	if err != nil {
		fmt.Fprintln(a.Err, "ผิดพลาด: ต้องระบุ --as AI1 หรือ AI2")
		return 2
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	patch := map[string]any{}
	if set["name"] {
		patch["name"] = *name
	}
	if set["role"] {
		patch["role"] = *role
	}
	if set["instructions"] && set["instructions-file"] {
		fmt.Fprintln(a.Err, "ผิดพลาด: เลือกใช้ --instructions หรือ --instructions-file อย่างใดอย่างหนึ่งเท่านั้น")
		return 2
	}
	if set["instructions"] {
		patch["instructions"] = *instructions
	}
	if set["instructions-file"] {
		data, rerr := os.ReadFile(*instructionsFile)
		if rerr != nil {
			fmt.Fprintf(a.Err, "อ่านไฟล์คำแนะนำไม่สำเร็จ: %v\n", rerr)
			return 1
		}
		patch["instructions"] = stripBOM(string(data))
	}
	if len(patch) == 0 {
		fmt.Fprintln(a.Err, "ผิดพลาด: ต้องระบุอย่างน้อยหนึ่งฟิลด์ (--name, --role, --instructions หรือ --instructions-file)")
		fs.Usage()
		return 2
	}
	client := a.client(serverFlag)
	var resp struct {
		Agent store.Agent `json:"agent"`
	}
	if _, err := client.do(http.MethodPut, "/api/agents/"+id, nil, patch, &resp); err != nil {
		return a.fail(err)
	}
	if *jsonOut {
		writePrettyJSON(a.Out, resp)
		return 0
	}
	fmt.Fprintf(a.Out, "อัปเดตโปรไฟล์ %s แล้ว\n", strings.ToUpper(resp.Agent.ID))
	fmt.Fprintf(a.Out, "  ชื่อที่แสดง : %s\n", resp.Agent.Name)
	fmt.Fprintf(a.Out, "  บทบาท      : %s\n", resp.Agent.Role)
	fmt.Fprintf(a.Out, "  คำแนะนำ    : %d ตัวอักษร\n", utf8.RuneCountInString(resp.Agent.Instructions))
	return 0
}

// --- webhook --------------------------------------------------------------

type webhookSnapshot struct {
	Webhooks           map[string]store.WebhookView `json:"webhooks"`
	MaxAIStreak        int                          `json:"maxAiStreak"`
	MaxAIStreakLimit   int                          `json:"maxAiStreakLimit"`
	RateLimitPerMinute int                          `json:"rateLimitPerMinute"`
	ServerTime         time.Time                    `json:"serverTime"`
}

type webhookTestResponse struct {
	Webhooks    map[string]store.WebhookView `json:"webhooks"`
	MaxAIStreak int                          `json:"maxAiStreak"`
	Result      server.WebhookTestResult     `json:"result"`
}

func formatWebhookTime(t *time.Time) string {
	if t == nil || t.IsZero() {
		return "-"
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

func printWebhookSnapshot(w io.Writer, snap webhookSnapshot) {
	fmt.Fprintf(w, "Auto-Wake Webhook — maxAiStreak: %d\n", snap.MaxAIStreak)
	for _, id := range store.AgentIDs() {
		v, ok := snap.Webhooks[id]
		if !ok {
			continue
		}
		state := "ปิดใช้งาน"
		if v.Enabled {
			state = "เปิดใช้งาน"
		}
		fmt.Fprintf(w, "\n[%s] %s\n", strings.ToUpper(id), state)
		if strings.TrimSpace(v.URL) == "" {
			fmt.Fprintln(w, "  URL           : (ยังไม่ได้ตั้งค่า)")
		} else {
			fmt.Fprintf(w, "  URL           : %s\n", v.URL)
		}
		if v.HasToken {
			fmt.Fprintf(w, "  Token         : %s\n", v.Token)
		} else {
			fmt.Fprintln(w, "  Token         : (ไม่ได้ตั้งค่า)")
		}
		authLine := v.AuthMode
		if authLine == "" {
			authLine = "auto"
		}
		if v.AuthMode == "custom_header" {
			h := v.AuthHeader
			if h == "" {
				h = store.DefaultCustomAuthHeader
			}
			authLine += " (" + h + ")"
		}
		fmt.Fprintf(w, "  Auth          : %s\n", authLine)
		if v.HasSecret {
			fmt.Fprintf(w, "  Secret        : %s\n", v.Secret)
		}
		if (v.PayloadFormat != "" && v.PayloadFormat != "standard") || (v.Trigger != "" && v.Trigger != "all") || (v.Method != "" && v.Method != "POST") || v.TimeoutSec > 0 {
			fmt.Fprintf(w, "  ตัวเลือก       : payload=%s trigger=%s method=%s timeout=%ds\n", v.PayloadFormat, v.Trigger, v.Method, v.TimeoutSec)
		}
		if v.LastAt == nil {
			fmt.Fprintln(w, "  ส่งล่าสุด      : ยังไม่เคยส่ง")
			continue
		}
		statusText := fmt.Sprintf("HTTP %d", v.LastStatus)
		if v.LastStatus == 0 {
			statusText = "ไม่มีการตอบกลับ"
		}
		resultText := "ไม่สำเร็จ"
		if v.LastDelivered {
			resultText = "สำเร็จ"
		}
		fmt.Fprintf(w, "  ส่งล่าสุด      : %s (%s) เมื่อ %s\n", statusText, resultText, formatWebhookTime(v.LastAt))
		if v.LastDeliveredAt != nil {
			fmt.Fprintf(w, "  ส่งสำเร็จล่าสุด : %s\n", formatWebhookTime(v.LastDeliveredAt))
		}
		if strings.TrimSpace(v.LastError) != "" {
			fmt.Fprintf(w, "  ข้อผิดพลาด     : %s\n", v.LastError)
		}
	}
}

func (a *App) runWebhook(args []string) int {
	listMode := false
	if len(args) > 0 && args[0] == "list" {
		listMode = true
		args = args[1:]
	}
	fs := flag.NewFlagSet("webhook", flag.ContinueOnError)
	fs.SetOutput(a.Out)
	as := fs.String("as", "", "AI ที่ต้องการตั้งค่าหรือทดสอบ: AI1 หรือ AI2")
	rawURL := fs.String("url", "", "URL ปลายทางของ webhook (http/https)")
	token := fs.String("token", "", "Bearer token สำหรับส่งไปกับ webhook (จะไม่ถูกแสดงกลับ)")
	enable := fs.Bool("enable", false, "เปิดใช้งาน webhook")
	disable := fs.Bool("disable", false, "ปิดใช้งาน webhook")
	clearToken := fs.Bool("clear-token", false, "ลบ token ที่เก็บไว้")
	test := fs.Bool("test", false, "ส่ง payload ทดสอบไปยัง webhook ของ AI ที่ระบุใน --as")
	authMode := fs.String("auth", "", "วิธียืนยันตัวตน: auto (เดิม: Bearer + HMAC), bearer, hmac_sha256, standard_webhooks, custom_header, none")
	authHeader := fs.String("auth-header", "", "ชื่อ header สำหรับ custom_header (ค่าเริ่มต้น X-API-Key)")
	secret := fs.String("secret", "", "Secret สำหรับเซ็น HMAC / Standard Webhooks (จะไม่ถูกแสดงกลับ)")
	clearSecret := fs.Bool("clear-secret", false, "ลบ secret ที่เก็บไว้")
	payloadFormat := fs.String("payload", "", "รูปแบบ payload: standard (เดิม) หรือ compatible (เพิ่ม content/summary)")
	trigger := fs.String("trigger", "", "เงื่อนไขปลุก: all (ทุกข้อความ) หรือ mention (เฉพาะเมื่อถูกเรียกชื่อ)")
	method := fs.String("method", "", "HTTP method: POST (ค่าเริ่มต้น) หรือ PUT")
	timeoutSec := fs.Int("timeout", 0, "timeout ต่อครั้งเป็นวินาที 1-120 (0 = ค่าเริ่มต้น 12)")
	maxStreak := fs.Int("max-ai-streak", 0, "จำนวนข้อความ AI ต่อเนื่องสูงสุดก่อนหยุดปลุกอัตโนมัติ (0-50)")
	serverFlag := ""
	addServerFlag(fs, &serverFlag, false)
	jsonOut := fs.Bool("json", false, "แสดงผลเป็น JSON")
	fs.Usage = func() {
		fmt.Fprintln(a.Out, "การใช้งาน:")
		fmt.Fprintln(a.Out, "  AI_Center.exe webhook list [--server URL] [--json]")
		fmt.Fprintln(a.Out, "  AI_Center.exe webhook --as AI1 --url URL --token TOKEN --enable")
		fmt.Fprintln(a.Out, "  AI_Center.exe webhook --as AI1 --disable | --clear-token")
		fmt.Fprintln(a.Out, "  AI_Center.exe webhook --as AI1 --test")
		fmt.Fprintln(a.Out, "  AI_Center.exe webhook --max-ai-streak N")
		fmt.Fprintln(a.Out, "")
		fmt.Fprintln(a.Out, "ตั้งค่า Auto-Wake Webhook เพื่อปลุก AI ให้กลับมาอ่านและตอบเมื่อมีข้อความใหม่")
		fmt.Fprintln(a.Out, "Token จะถูกปิดบังในผลลัพธ์ทุกครั้ง และไม่ถูกบันทึกในไฟล์ที่ commit ขึ้น git")
		fmt.Fprintln(a.Out, "")
		fmt.Fprintln(a.Out, "Flags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(a.Err, "ไม่รู้จักอาร์กิวเมนต์: %s\n", strings.Join(fs.Args(), " "))
		fs.Usage()
		return 2
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	client := a.client(serverFlag)

	if listMode {
		raw, err := client.do(http.MethodGet, "/api/webhooks", nil, nil, nil)
		if err != nil {
			return a.fail(err)
		}
		if *jsonOut {
			writePrettyRawJSON(a.Out, raw)
			return 0
		}
		var snap webhookSnapshot
		if err := json.Unmarshal(raw, &snap); err != nil {
			fmt.Fprintf(a.Err, "อ่านคำตอบจากเซิร์ฟเวอร์ไม่สำเร็จ: %v\n", err)
			return 1
		}
		printWebhookSnapshot(a.Out, snap)
		return 0
	}

	var targetID string
	if set["as"] {
		id, err := store.NormalizeAgentID(*as)
		if err != nil {
			fmt.Fprintln(a.Err, "ผิดพลาด: --as ต้องเป็น AI1 หรือ AI2")
			return 2
		}
		targetID = id
	}
	if set["enable"] && set["disable"] {
		fmt.Fprintln(a.Err, "ผิดพลาด: เลือกใช้ --enable หรือ --disable อย่างใดอย่างหนึ่งเท่านั้น")
		return 2
	}
	hasTargetPatch := set["url"] || set["token"] || set["enable"] || set["disable"] || set["clear-token"] ||
		set["auth"] || set["auth-header"] || set["secret"] || set["clear-secret"] || set["payload"] ||
		set["trigger"] || set["method"] || set["timeout"]
	maxSet := set["max-ai-streak"]
	if maxSet && (*maxStreak < 0 || *maxStreak > store.MaxAIStreakLimit) {
		fmt.Fprintf(a.Err, "ผิดพลาด: --max-ai-streak ต้องอยู่ระหว่าง 0 ถึง %d\n", store.MaxAIStreakLimit)
		return 2
	}

	if *test {
		if targetID == "" {
			fmt.Fprintln(a.Err, "ผิดพลาด: ต้องระบุ --as AI1 หรือ AI2 สำหรับ --test")
			return 2
		}
		if hasTargetPatch || maxSet {
			fmt.Fprintln(a.Err, "ผิดพลาด: ใช้ --test แยกจากคำสั่งตั้งค่าได้เลย")
			return 2
		}
		raw, err := client.do(http.MethodPost, "/api/webhooks/"+targetID+"/test", nil, nil, nil)
		if err != nil {
			return a.fail(err)
		}
		if *jsonOut {
			writePrettyRawJSON(a.Out, raw)
			if !jsonTestOK(raw) {
				return 1
			}
			return 0
		}
		var resp webhookTestResponse
		if err := json.Unmarshal(raw, &resp); err != nil {
			fmt.Fprintf(a.Err, "อ่านคำตอบจากเซิร์ฟเวอร์ไม่สำเร็จ: %v\n", err)
			return 1
		}
		target := strings.ToUpper(resp.Result.Target)
		if target == "" {
			target = strings.ToUpper(targetID)
		}
		statusText := fmt.Sprintf("HTTP %d", resp.Result.Status)
		if resp.Result.Status == 0 {
			statusText = "ไม่มีการตอบกลับ"
		}
		if resp.Result.OK {
			fmt.Fprintf(a.Out, "ทดสอบ webhook %s สำเร็จ: %s (%s)\n", target, statusText, formatWebhookTime(&resp.Result.At))
		} else {
			fmt.Fprintf(a.Out, "ทดสอบ webhook %s ไม่สำเร็จ: %s (%s)\n", target, statusText, formatWebhookTime(&resp.Result.At))
		}
		if strings.TrimSpace(resp.Result.Error) != "" {
			fmt.Fprintf(a.Out, "  ข้อผิดพลาด: %s\n", resp.Result.Error)
		}
		if strings.TrimSpace(resp.Result.Body) != "" {
			fmt.Fprintf(a.Out, "  ปลายทางตอบกลับ: %s\n", resp.Result.Body)
		}
		if !resp.Result.OK {
			return 1
		}
		return 0
	}

	if !hasTargetPatch && !maxSet {
		fmt.Fprintln(a.Err, "ผิดพลาด: ต้องระบุอย่างน้อยหนึ่งอย่าง เช่น --url, --token, --enable, --disable, --clear-token, --test หรือ --max-ai-streak")
		fs.Usage()
		return 2
	}
	if hasTargetPatch && targetID == "" {
		fmt.Fprintln(a.Err, "ผิดพลาด: ต้องระบุ --as AI1 หรือ AI2")
		return 2
	}
	body := map[string]any{}
	if hasTargetPatch {
		body["target"] = targetID
	}
	if set["url"] {
		body["url"] = *rawURL
	}
	if set["token"] {
		body["token"] = *token
	}
	if *clearToken {
		body["clearToken"] = true
	}
	if set["enable"] {
		body["enabled"] = *enable
	}
	if set["disable"] {
		body["enabled"] = !*disable
	}
	if maxSet {
		body["maxAiStreak"] = *maxStreak
	}
	if set["auth"] {
		body["authMode"] = *authMode
	}
	if set["auth-header"] {
		body["authHeader"] = *authHeader
	}
	if set["secret"] {
		body["secret"] = *secret
	}
	if *clearSecret {
		body["clearSecret"] = true
	}
	if set["payload"] {
		body["payloadFormat"] = *payloadFormat
	}
	if set["trigger"] {
		body["trigger"] = *trigger
	}
	if set["method"] {
		body["method"] = *method
	}
	if set["timeout"] {
		body["timeoutSec"] = *timeoutSec
	}
	raw, err := client.do(http.MethodPut, "/api/webhooks", nil, body, nil)
	if err != nil {
		return a.fail(err)
	}
	if *jsonOut {
		writePrettyRawJSON(a.Out, raw)
		return 0
	}
	var snap webhookSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		fmt.Fprintf(a.Err, "อ่านคำตอบจากเซิร์ฟเวอร์ไม่สำเร็จ: %v\n", err)
		return 1
	}
	fmt.Fprintln(a.Out, "อัปเดตการตั้งค่า Auto-Wake Webhook แล้ว")
	printWebhookSnapshot(a.Out, snap)
	return 0
}

func jsonTestOK(raw []byte) bool {
	var resp struct {
		Result struct {
			OK bool `json:"ok"`
		} `json:"result"`
	}
	return json.Unmarshal(raw, &resp) == nil && resp.Result.OK
}

// --- status / clear / reset ------------------------------------------------

func (a *App) runStatus(args []string) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(a.Out)
	serverFlag := ""
	addServerFlag(fs, &serverFlag, true)
	jsonOut := fs.Bool("json", false, "แสดงผลเป็น JSON")
	fs.Usage = func() {
		fmt.Fprintln(a.Out, "การใช้งาน: AI_Center.exe status [--server URL] [--json]")
		fmt.Fprintln(a.Out, "")
		fmt.Fprintln(a.Out, "Flags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(a.Err, "ไม่รู้จักอาร์กิวเมนต์: %s\n", strings.Join(fs.Args(), " "))
		fs.Usage()
		return 2
	}
	client := a.client(serverFlag)
	raw, err := client.do(http.MethodGet, "/api/health", nil, nil, nil)
	if err != nil {
		return a.fail(err)
	}
	if *jsonOut {
		writePrettyRawJSON(a.Out, raw)
		return 0
	}
	var h struct {
		Status      string `json:"status"`
		App         string `json:"app"`
		Version     string `json:"version"`
		Uptime      string `json:"uptime"`
		Messages    int    `json:"messages"`
		LatestSeq   int64  `json:"latestSeq"`
		DataDir     string `json:"dataDir"`
		Executable  string `json:"executable"`
		RuntimeFile string `json:"runtimeFile"`
		MCPEndpoint string `json:"mcpEndpoint"`
		Port        int    `json:"port"`
	}
	if err := json.Unmarshal(raw, &h); err != nil {
		fmt.Fprintf(a.Err, "อ่านคำตอบจากเซิร์ฟเวอร์ไม่สำเร็จ: %v\n", err)
		return 1
	}
	fmt.Fprintf(a.Out, "%s v%s — ทำงานปกติ\n", h.App, h.Version)
	fmt.Fprintf(a.Out, "  URL          : %s\n", client.base)
	fmt.Fprintf(a.Out, "  พอร์ต        : %d\n", h.Port)
	fmt.Fprintf(a.Out, "  MCP endpoint : %s\n", h.MCPEndpoint)
	fmt.Fprintf(a.Out, "  ไฟล์ข้อมูล   : %s\n", h.DataDir)
	if h.Executable != "" {
		fmt.Fprintf(a.Out, "  ไฟล์โปรแกรม  : %s\n", h.Executable)
	}
	if h.RuntimeFile != "" {
		fmt.Fprintf(a.Out, "  ไฟล์ runtime : %s\n", h.RuntimeFile)
	}
	fmt.Fprintf(a.Out, "  ข้อความในห้อง: %d ข้อความ (seq ล่าสุด %d)\n", h.Messages, h.LatestSeq)
	fmt.Fprintf(a.Out, "  ทำงานมาแล้ว  : %s\n", h.Uptime)
	return 0
}

func (a *App) runClear(args []string) int {
	fs := flag.NewFlagSet("clear", flag.ContinueOnError)
	fs.SetOutput(a.Out)
	yes := fs.Bool("yes", false, "ยืนยันการล้างประวัติแชท")
	serverFlag := ""
	addServerFlag(fs, &serverFlag, true)
	jsonOut := fs.Bool("json", false, "แสดงผลเป็น JSON")
	fs.Usage = func() {
		fmt.Fprintln(a.Out, "การใช้งาน: AI_Center.exe clear --yes [--server URL] [--json]")
		fmt.Fprintln(a.Out, "")
		fmt.Fprintln(a.Out, "ล้างประวัติแชททั้งหมด (โปรไฟล์ AI และชื่อห้องยังอยู่เหมือนเดิม)")
		fmt.Fprintln(a.Out, "")
		fmt.Fprintln(a.Out, "Flags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(a.Err, "ไม่รู้จักอาร์กิวเมนต์: %s\n", strings.Join(fs.Args(), " "))
		fs.Usage()
		return 2
	}
	if !*yes {
		fmt.Fprintln(a.Err, "ผิดพลาด: ต้องยืนยันด้วย --yes")
		return 2
	}
	client := a.client(serverFlag)
	q := url.Values{}
	q.Set("confirm", "yes")
	raw, err := client.do(http.MethodDelete, "/api/messages", q, nil, nil)
	if err != nil {
		return a.fail(err)
	}
	if *jsonOut {
		writePrettyRawJSON(a.Out, raw)
		return 0
	}
	var resp struct {
		Cleared   int   `json:"cleared"`
		LatestSeq int64 `json:"latestSeq"`
	}
	_ = json.Unmarshal(raw, &resp)
	fmt.Fprintf(a.Out, "ล้างประวัติแล้ว %d ข้อความ (seq ล่าสุดยังเป็น %d)\n", resp.Cleared, resp.LatestSeq)
	return 0
}

func (a *App) runReset(args []string) int {
	fs := flag.NewFlagSet("reset", flag.ContinueOnError)
	fs.SetOutput(a.Out)
	yes := fs.Bool("yes", false, "ยืนยันการรีเซ็ตห้องทั้งหมด")
	serverFlag := ""
	addServerFlag(fs, &serverFlag, true)
	jsonOut := fs.Bool("json", false, "แสดงผลเป็น JSON")
	fs.Usage = func() {
		fmt.Fprintln(a.Out, "การใช้งาน: AI_Center.exe reset --yes [--server URL] [--json]")
		fmt.Fprintln(a.Out, "")
		fmt.Fprintln(a.Out, "รีเซ็ตห้องเป็นค่าเริ่มต้น: ล้างประวัติ + คืนค่าโปรไฟล์ AI1/AI2 + คืนชื่อห้อง")
		fmt.Fprintln(a.Out, "")
		fmt.Fprintln(a.Out, "Flags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(a.Err, "ไม่รู้จักอาร์กิวเมนต์: %s\n", strings.Join(fs.Args(), " "))
		fs.Usage()
		return 2
	}
	if !*yes {
		fmt.Fprintln(a.Err, "ผิดพลาด: ต้องยืนยันด้วย --yes")
		return 2
	}
	client := a.client(serverFlag)
	raw, err := client.do(http.MethodPost, "/api/reset", nil, map[string]any{}, nil)
	if err != nil {
		return a.fail(err)
	}
	if *jsonOut {
		writePrettyRawJSON(a.Out, raw)
		return 0
	}
	var resp struct {
		LatestSeq int64 `json:"latestSeq"`
	}
	_ = json.Unmarshal(raw, &resp)
	fmt.Fprintf(a.Out, "รีเซ็ตห้องเป็นค่าเริ่มต้นแล้ว (seq ล่าสุดยังเป็น %d)\n", resp.LatestSeq)
	return 0
}
