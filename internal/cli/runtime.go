package cli

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const runtimeFileName = "runtime.json"

// runtimeInfo mirrors <data>/runtime.json. It lets CLI subcommands (and a
// second double-clicked exe) find the instance that is already running.
type runtimeInfo struct {
	Port       int       `json:"port"`
	Host       string    `json:"host"`
	URL        string    `json:"url"`
	PID        int       `json:"pid"`
	StartedAt  time.Time `json:"startedAt"`
	Version    string    `json:"version,omitempty"`
	Executable string    `json:"executable,omitempty"`
	DataDir    string    `json:"dataDir,omitempty"`
}

func runtimePath(dir string) string {
	return filepath.Join(dir, runtimeFileName)
}

func readRuntime(dir string) (runtimeInfo, bool) {
	raw, err := os.ReadFile(runtimePath(dir))
	if err != nil {
		return runtimeInfo{}, false
	}
	var info runtimeInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return runtimeInfo{}, false
	}
	if strings.TrimSpace(info.URL) == "" && (info.Port <= 0 || strings.TrimSpace(info.Host) == "") {
		return runtimeInfo{}, false
	}
	return info, true
}

func runtimeURL(info runtimeInfo) string {
	if u := normalizeBaseURL(info.URL); u != "" {
		return u
	}
	host := strings.TrimSpace(info.Host)
	switch host {
	case "", "0.0.0.0", "::", "[::]":
		host = "127.0.0.1"
	}
	if info.Port <= 0 {
		return ""
	}
	return "http://" + net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(info.Port))
}

func writeRuntime(dir string, info runtimeInfo) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	path := runtimePath(dir)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	// os.Rename cannot replace an existing file on Windows, so fall back to
	// removing the old file first when the direct rename fails.
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(path)
		if err2 := os.Rename(tmp, path); err2 != nil {
			_ = os.Remove(tmp)
			return err2
		}
	}
	return nil
}

func removeRuntime(dir string, own runtimeInfo) {
	info, ok := readRuntime(dir)
	if !ok {
		return
	}
	if info.PID != own.PID {
		return
	}
	if !own.StartedAt.IsZero() && !info.StartedAt.Equal(own.StartedAt) {
		return
	}
	_ = os.Remove(runtimePath(dir))
}

type healthProbe struct {
	App     string `json:"app"`
	Status  string `json:"status"`
	Version string `json:"version"`
	DataDir string `json:"dataDir"`
}

func normalizeBaseURL(raw string) string {
	base := strings.TrimSpace(raw)
	base = strings.TrimRight(base, "/")
	if base == "" {
		return ""
	}
	if !strings.Contains(base, "://") {
		base = "http://" + base
	}
	return base
}

func (a *App) probeHTTPClient() *http.Client {
	hc := a.HTTPClient
	if hc == nil {
		hc = &http.Client{}
	}
	// Always use a short timeout for liveness checks; a stale runtime file or
	// an unrelated program on the port must not hang startup or CLI commands.
	return &http.Client{Transport: hc.Transport, Timeout: 800 * time.Millisecond}
}

func (a *App) probeHealth(base string) (healthProbe, bool) {
	base = normalizeBaseURL(base)
	if base == "" {
		return healthProbe{}, false
	}
	resp, err := a.probeHTTPClient().Get(base + "/api/health")
	if err != nil {
		return healthProbe{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return healthProbe{}, false
	}
	var hp healthProbe
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&hp); err != nil {
		return healthProbe{}, false
	}
	if hp.App != "AI Center" || hp.Status != "ok" {
		return healthProbe{}, false
	}
	return hp, true
}

func evalExistingPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(evalExistingPath(parent), filepath.Base(path))
}

func sameDir(a, b string) bool {
	ca, errA := filepath.Abs(filepath.Clean(a))
	cb, errB := filepath.Abs(filepath.Clean(b))
	if errA != nil || errB != nil {
		ca, cb = filepath.Clean(a), filepath.Clean(b)
	}
	if ca == cb {
		return true
	}
	// Resolve Windows 8.3 short names and symlinks (also for paths that do not
	// exist yet, by resolving their existing parent directories).
	ca = evalExistingPath(ca)
	cb = evalExistingPath(cb)
	if ca == cb {
		return true
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return false
}

// liveRuntimeInstance returns the URL of a live AI Center instance recorded in
// dir's runtime.json (if it still answers health and uses the same data dir).
func (a *App) liveRuntimeInstance(dir string) (string, bool) {
	info, ok := readRuntime(dir)
	if !ok {
		return "", false
	}
	url := runtimeURL(info)
	if url == "" {
		return "", false
	}
	hp, ok := a.probeHealth(url)
	if !ok {
		return "", false
	}
	if hp.DataDir != "" && !sameDir(hp.DataDir, dir) {
		return "", false
	}
	return url, true
}

// discoverServerURL finds the active server from runtime.json next to the exe
// (or in LOCALAPPDATA). It returns "" when nothing live is found so the caller
// can fall back to the default address.
func (a *App) discoverServerURL() string {
	for _, dir := range a.dataDirCandidates("") {
		if url, ok := a.liveRuntimeInstance(dir); ok {
			return url
		}
	}
	return ""
}
