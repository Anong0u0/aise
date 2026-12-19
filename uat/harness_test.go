package uat

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/cvt"
	"github.com/charmbracelet/x/xpty"
)

var (
	aiseBin   string
	helperDir string
)

func TestMain(m *testing.M) {
	if helper := detectHelper(); helper != "" {
		if helper == "fake-claude" {
			fakeClaudeMain()
			os.Exit(0)
		}
		if runPlatformHelper(helper) {
			os.Exit(0)
		}
	}
	os.Exit(runMain(m))
}

func detectHelper() string {
	if h := os.Getenv("AISE_UAT_HELPER"); h != "" {
		return h
	}
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(os.Args[0])), ".exe")
	switch base {
	case "fake-claude", "pbcopy":
		return base
	}
	return ""
}

func runMain(m *testing.M) int {
	tmp, err := os.MkdirTemp("", "aise-uat-bin-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(tmp)

	helperDir = filepath.Join(tmp, "bin")
	if err := os.MkdirAll(helperDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	if envBin := os.Getenv("AISE_BIN"); envBin != "" {
		abs, err := filepath.Abs(envBin)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		aiseBin = abs
	} else {
		out := filepath.Join(tmp, exeName("aise"))
		cmd := exec.Command("go", "build", "-o", out, ".")
		cmd.Dir = ".."
		if b, err := cmd.CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "build aise failed: %v\n%s\n", err, b)
			return 1
		}
		aiseBin = out
	}

	selfExe, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "os.Executable: %v\n", err)
		return 1
	}
	if err := installHelperLink(selfExe, filepath.Join(helperDir, exeName("fake-claude"))); err != nil {
		fmt.Fprintf(os.Stderr, "install fake-claude helper failed: %v\n", err)
		return 1
	}
	if err := installPlatformHelpers(selfExe); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}

	return m.Run()
}

func exeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func installHelperLink(src, dst string) error {
	if runtime.GOOS != "windows" {
		if err := os.Symlink(src, dst); err == nil {
			return nil
		}
	} else if err := os.Link(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func sameDir(a, b string) bool {
	if ra, err := filepath.EvalSymlinks(a); err == nil {
		a = ra
	}
	if rb, err := filepath.EvalSymlinks(b); err == nil {
		b = rb
	}
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func fakeClaudeMain() {
	wd, _ := os.Getwd()
	want := os.Getenv("AISE_UAT_EXPECT_CWD")
	if len(os.Args) != 4 || os.Args[1] != "" || os.Args[2] != "--resume" ||
		(os.Args[3] != "alpha" && os.Args[3] != "gamma") || !sameDir(wd, want) {
		fmt.Fprintf(os.Stderr, "bad resume invocation: args=%q wd=%q want=%q\n", os.Args, wd, want)
		os.Exit(3)
	}
	fmt.Println("CHILD_READY")
	var buf [64]byte
	_, _ = os.Stdin.Read(buf[:])
}

func cleanEnv(home string, extraPath []string, extra ...string) []string {
	var pathDirs []string
	pathDirs = append(pathDirs, helperDir)
	pathDirs = append(pathDirs, extraPath...)
	if runtime.GOOS == "windows" {
		if sysRoot := os.Getenv("SystemRoot"); sysRoot != "" {
			pathDirs = append(pathDirs, filepath.Join(sysRoot, "System32"))
		} else {
			pathDirs = append(pathDirs, `C:\Windows\System32`)
		}
	} else {
		pathDirs = append(pathDirs, "/usr/bin", "/bin")
	}
	env := []string{
		"HOME=" + home,
		"USERPROFILE=" + home,
		"PATH=" + strings.Join(pathDirs, string(os.PathListSeparator)),
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"AISE_UAT_EXPECT_CWD=" + home,
	}
	if runtime.GOOS == "darwin" {
		env = append(env, "LANG=en_US.UTF-8", "LC_CTYPE=UTF-8")
	} else {
		env = append(env, "LANG=C.UTF-8")
	}
	if tz := os.Getenv("TZ"); tz != "" {
		env = append(env, "TZ="+tz)
	}
	if runtime.GOOS == "windows" {
		env = append(env,
			"AISE_CLIPBOARD=terminal", // The emulator captures OSC 52. Leave the Windows clipboard alone.
			"APPDATA="+filepath.Join(home, "AppData", "Roaming"),
			"LOCALAPPDATA="+filepath.Join(home, "AppData", "Local"),
		)
		for _, k := range []string{"SystemRoot", "WINDIR", "COMSPEC", "TEMP", "TMP"} {
			if v := os.Getenv(k); v != "" {
				env = append(env, k+"="+v)
			}
		}
		if pathext := os.Getenv("PATHEXT"); pathext != "" {
			env = append(env, "PATHEXT="+pathext)
		} else {
			env = append(env, "PATHEXT=.COM;.EXE;.BAT;.CMD")
		}
	}
	return append(env, extra...)
}

type termSession struct {
	t         *testing.T
	pty       xpty.Pty
	cmd       *exec.Cmd
	pid       int
	home      string
	pbcopyOut string

	writeMu   sync.Mutex
	bridge    inputBridge
	mu        sync.Mutex
	cond      *sync.Cond
	emu       *cvt.Emulator
	bytesOut  int64
	lastWrite time.Time
	clip      string
	clipSeq   int
	closed    bool

	doneRead  chan struct{}
	doneReply chan struct{}
	waitDone  chan struct{}
	waitErr   error
	closeOnce sync.Once
}

func startSession(t *testing.T, w, h int, home string) *termSession {
	t.Helper()
	p, err := xpty.NewPty(w, h)
	if err != nil {
		t.Fatalf("NewPty(%d,%d): %v", w, h, err)
	}
	emu := cvt.NewEmulator(w, h)
	s := &termSession{
		t:         t,
		pty:       p,
		home:      home,
		pbcopyOut: filepath.Join(home, "pbcopy.txt"),
		emu:       emu,
		lastWrite: time.Now(),
		doneRead:  make(chan struct{}),
		doneReply: make(chan struct{}),
		waitDone:  make(chan struct{}),
	}
	s.cond = sync.NewCond(&s.mu)

	// OSC 52 clipboard capture (called synchronously inside emu.Write while s.mu is held).
	emu.RegisterOscHandler(52, func(data []byte) bool {
		parts := bytes.SplitN(data, []byte{';'}, 3)
		if len(parts) != 3 {
			return true
		}
		dec, err := base64.StdEncoding.DecodeString(string(parts[2]))
		if err != nil {
			return true
		}
		s.clip = string(dec)
		s.clipSeq++
		return true
	})

	// Forward terminal query responses from cvt back into the PTY so Bubble Tea never blocks.
	go func() {
		defer close(s.doneReply)
		buf := make([]byte, 4096)
		for {
			n, err := emu.Read(buf)
			if n > 0 {
				s.writeRaw(buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()

	cmd := exec.Command(aiseBin)
	cmd.Dir = home
	cmd.Env = cleanEnv(home, nil, "AISE_UAT_PBCOPY="+s.pbcopyOut)
	attachTerminal(cmd)
	if err := p.Start(cmd); err != nil {
		emu.Close()
		p.Close()
		<-s.doneReply
		t.Fatalf("pty.Start: %v", err)
	}
	s.cmd = cmd
	s.pid = cmd.Process.Pid

	go func() {
		defer close(s.waitDone)
		s.waitErr = xpty.WaitProcess(context.Background(), s.cmd)
	}()

	go func() {
		defer close(s.doneRead)
		buf := make([]byte, 32*1024)
		for {
			n, err := p.Read(buf)
			if n > 0 {
				s.mu.Lock()
				s.bytesOut += int64(n)
				s.lastWrite = time.Now()
				_, _ = s.emu.Write(buf[:n])
				s.cond.Broadcast()
				s.mu.Unlock()
			}
			if err != nil {
				s.mu.Lock()
				s.closed = true
				s.cond.Broadcast()
				s.mu.Unlock()
				return
			}
		}
	}()

	t.Cleanup(s.close)
	if err := s.startInput(); err != nil {
		t.Fatalf("startInput: %v", err)
	}
	return s
}

func (s *termSession) writeRaw(b []byte) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, _ = s.pty.Write(b)
}

func (s *termSession) sendText(str string) { s.writeInput([]byte(str)) }

func (s *termSession) sendKey(names ...string) {
	s.t.Helper()
	seq := map[string]string{
		"Enter":  "\r",
		"Escape": "\x1b",
		"Tab":    "\t",
		"Left":   "\x1b[D",
		"Right":  "\x1b[C",
		"Up":     "\x1b[A",
		"Down":   "\x1b[B",
		"Home":   "\x1b[H",
		"End":    "\x1b[F",
		"BSpace": "\x7f",
		"C-u":    "\x15",
	}
	var b bytes.Buffer
	for _, name := range names {
		raw, ok := seq[name]
		if !ok {
			s.t.Fatalf("unknown key %q", name)
		}
		b.WriteString(raw)
	}
	s.writeInput(b.Bytes())
}

func (s *termSession) paste(text string) {
	s.writeInput([]byte("\x1b[200~" + text + "\x1b[201~"))
}

func (s *termSession) focusOut() { s.writeInput([]byte("\x1b[O")) }

func sgrMouse(b, x, y int, up bool) []byte {
	ch := 'M'
	if up {
		ch = 'm'
	}
	return []byte(fmt.Sprintf("\x1b[<%d;%d;%d%c", b, x+1, y+1, ch))
}

func (s *termSession) click(x, y int) {
	s.writeInput(append(sgrMouse(0, x, y, false), sgrMouse(0, x, y, true)...))
}

func (s *termSession) drag(x0, y0, x1, y1 int) {
	s.writeInput(sgrMouse(0, x0, y0, false))
	for k := 1; k <= 8; k++ {
		x := x0 + (x1-x0)*k/8
		y := y0 + (y1-y0)*k/8
		s.writeInput(sgrMouse(32, x, y, false))
		time.Sleep(8 * time.Millisecond)
	}
	s.writeInput(sgrMouse(0, x1, y1, true))
}

func (s *termSession) wheel(x, y int, down bool) {
	b := 64
	if down {
		b = 65
	}
	s.writeInput(sgrMouse(b, x, y, false))
}

func (s *termSession) resize(w, h int) {
	s.t.Helper()
	s.mu.Lock()
	s.emu.Resize(w, h)
	s.mu.Unlock()
	if err := s.pty.Resize(w, h); err != nil {
		s.t.Fatalf("pty.Resize(%d,%d): %v", w, h, err)
	}
}

// rowLocked returns the trimmed text of row y and the starting terminal column of each byte offset.
func (s *termSession) rowLocked(y int) (string, []int) {
	w := s.emu.Width()
	var b strings.Builder
	colAt := make([]int, 0, w)
	for x := 0; x < w; {
		c := s.emu.CellAt(x, y)
		ch, cw := " ", 1
		if c != nil && c.Width > 0 && c.Content != "" {
			ch, cw = c.Content, c.Width
		}
		for range len(ch) {
			colAt = append(colAt, x)
		}
		b.WriteString(ch)
		x += cw
	}
	return strings.TrimRight(b.String(), " "), colAt
}

func (s *termSession) screenLocked() string {
	h := s.emu.Height()
	lines := make([]string, h)
	for y := range h {
		lines[y], _ = s.rowLocked(y)
	}
	return strings.Join(lines, "\n")
}

func (s *termSession) screen() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.screenLocked()
}

func (s *termSession) waitCond(timeout time.Duration, pred func() bool) bool {
	deadline := time.Now().Add(timeout)
	timer := time.AfterFunc(timeout, func() {
		s.mu.Lock()
		s.cond.Broadcast()
		s.mu.Unlock()
	})
	defer timer.Stop()

	s.mu.Lock()
	defer s.mu.Unlock()
	for !pred() {
		if time.Now().After(deadline) {
			return false
		}
		s.cond.Wait()
	}
	return true
}

func (s *termSession) waitAll(wants, absents []string) string {
	s.t.Helper()
	var out string
	ok := s.waitCond(5*time.Second, func() bool {
		out = s.screenLocked()
		for _, w := range wants {
			if w != "" && !strings.Contains(out, w) {
				return false
			}
		}
		for _, a := range absents {
			if a != "" && strings.Contains(out, a) {
				return false
			}
		}
		return true
	})
	if !ok {
		s.t.Fatalf("timeout waiting for wants=%q absents=%q:\n%s", wants, absents, out)
	}
	return out
}

func (s *termSession) waitScreen(want, absent string) string {
	s.t.Helper()
	var absents []string
	if absent != "" {
		absents = []string{absent}
	}
	return s.waitAll([]string{want}, absents)
}

func (s *termSession) waitPred(desc string, fn func(string) bool) string {
	s.t.Helper()
	var out string
	ok := s.waitCond(5*time.Second, func() bool {
		out = s.screenLocked()
		return fn(out)
	})
	if !ok {
		s.t.Fatalf("timeout waiting for %s:\n%s", desc, out)
	}
	return out
}

func (s *termSession) waitCursor(wantX, wantY int) {
	s.t.Helper()
	var gotX, gotY int
	ok := s.waitCond(4*time.Second, func() bool {
		pos := s.emu.CursorPosition()
		gotX, gotY = pos.X, pos.Y
		return gotX == wantX && gotY == wantY
	})
	if !ok {
		s.t.Fatalf("cursor = (%d,%d), want (%d,%d)\n%s", gotX, gotY, wantX, wantY, s.screen())
	}
}

func (s *termSession) clipSequence() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if runtime.GOOS == "darwin" {
		_ = os.Remove(s.pbcopyOut)
	}
	return s.clipSeq
}

func (s *termSession) waitClipboard(afterSeq int) string {
	s.t.Helper()
	if runtime.GOOS == "darwin" {
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			if b, err := os.ReadFile(s.pbcopyOut); err == nil && len(b) > 0 {
				return string(b)
			}
			time.Sleep(15 * time.Millisecond)
		}
		s.t.Fatalf("timeout waiting for darwin pbcopy output at %s", s.pbcopyOut)
	}
	var got string
	ok := s.waitCond(4*time.Second, func() bool {
		if s.clipSeq > afterSeq {
			got = s.clip
			return true
		}
		return false
	})
	if !ok {
		s.t.Fatalf("timeout waiting for OSC 52 clipboard:\n%s", s.screen())
	}
	return got
}

func (s *termSession) findWord(word string, nth, fromRow int) (int, int) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.emu.Height()
	n := 0
	for y := fromRow; y < h; y++ {
		text, colAt := s.rowLocked(y)
		if i := strings.Index(text, word); i >= 0 {
			if n == nth {
				return colAt[i], y
			}
			n++
		}
	}
	s.t.Fatalf("cannot find %q (nth=%d from=%d):\n%s", word, nth, fromRow, s.screenLocked())
	return 0, 0
}

func (s *termSession) waitQuiet(quietFor, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for {
		s.mu.Lock()
		rem := quietFor - time.Since(s.lastWrite)
		closed := s.closed
		s.mu.Unlock()
		if closed || rem <= 0 || time.Now().After(deadline) {
			return
		}
		time.Sleep(min(rem, 50*time.Millisecond))
	}
}

// checkIdle verifies the process stops emitting PTY frames and consumes near-zero CPU when idle.
// On Linux it additionally checks context switches aggregated across all OS threads (< 5/s).
func (s *termSession) checkIdle(label string) {
	s.t.Helper()
	s.waitQuiet(500*time.Millisecond, 6*time.Second)

	var lastReport string
	for range 3 {
		s.mu.Lock()
		b0 := s.bytesOut
		s.mu.Unlock()
		p0, err := sampleProc(s.pid)
		if err != nil {
			s.t.Fatalf("%s: sampleProc: %v", label, err)
		}
		start := time.Now()
		time.Sleep(2 * time.Second)
		elapsed := time.Since(start).Seconds()

		s.mu.Lock()
		b1 := s.bytesOut
		s.mu.Unlock()
		p1, err := sampleProc(s.pid)
		if err != nil {
			s.t.Fatalf("%s: sampleProc after: %v", label, err)
		}
		cpuPct := (p1.cpuSec - p0.cpuSec) / elapsed * 100
		deltaBytes := b1 - b0
		swRate := 0.0
		if p0.hasSw && p1.hasSw {
			swRate = float64(p1.sw-p0.sw) / elapsed
			lastReport = fmt.Sprintf("%s: %d bytes, %.3f%% core, %.2f sw/s", label, deltaBytes, cpuPct, swRate)
		} else {
			lastReport = fmt.Sprintf("%s: %d bytes, %.3f%% core", label, deltaBytes, cpuPct)
		}
		s.t.Log(lastReport)
		if deltaBytes == 0 && cpuPct < 0.2 && (!p0.hasSw || swRate < 5) {
			return
		}
		// Allow retry if Go GC or a minute-boundary sky clock tick happened mid-sample.
		s.waitQuiet(500*time.Millisecond, 2*time.Second)
	}
	s.t.Errorf("idle check failed (%s)", lastReport)
}

func (s *termSession) waitExit() {
	s.t.Helper()
	select {
	case <-s.waitDone:
		if s.waitErr != nil {
			s.t.Fatalf("process did not exit cleanly: %v", s.waitErr)
		}
	case <-time.After(4 * time.Second):
		if s.cmd != nil && s.cmd.Process != nil {
			_ = s.cmd.Process.Kill()
		}
		select {
		case <-s.waitDone:
		case <-time.After(2 * time.Second):
		}
		s.t.Fatalf("process did not exit within 4s")
	}
}

func (s *termSession) close() {
	s.closeOnce.Do(func() {
		s.closeInput()
		select {
		case <-s.waitDone:
		default:
			if s.cmd != nil && s.cmd.Process != nil {
				_ = s.cmd.Process.Kill()
			}
			select {
			case <-s.waitDone:
			case <-time.After(3 * time.Second):
			}
		}
		_ = s.pty.Close()
		_ = s.emu.Close()
		<-s.doneRead
		<-s.doneReply
	})
}

func writeJSONL(t *testing.T, path string, rows ...any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	for _, r := range rows {
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readJSONMap(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("unmarshal %s: %v (%s)", path, err, b)
	}
	return m
}

func waitJSON(t *testing.T, path string, pred func(map[string]any) bool) map[string]any {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	var last map[string]any
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(path); err == nil {
			var m map[string]any
			if json.Unmarshal(b, &m) == nil {
				last = m
				if pred(m) {
					return m
				}
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for JSON condition on %s (last=%v)", path, last)
	return nil
}
