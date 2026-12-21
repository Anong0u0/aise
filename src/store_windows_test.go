package src

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 掃毒之類的程式正開著設定檔時，還是存得進去
func TestReplaceOpenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "names.json")
	must(t, os.WriteFile(path, []byte("{}"), 0o644))
	name, err := windows.UTF16PtrFromString(path)
	must(t, err)
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	must(t, err)
	defer windows.CloseHandle(h)
	_, err = update(path, func(m map[string]string) { m["a"] = "b" })
	must(t, err)
	if m, err := readMap[string](path); err != nil || m["a"] != "b" {
		t.Fatal("not replaced")
	}
}

// 驗證 .cmd npm wrapper（%*）不會被 cmd.exe 元字元切斷或注入命令
func TestPrepareCmdBatchEscaping(t *testing.T) {
	e := newEnv(t)
	helper := e.fakeCLI("helper", "log")
	work := filepath.Join(t.TempDir(), "R&D")
	must(t, os.MkdirAll(work, 0o755))
	bat := filepath.Join(work, "wrap.cmd")
	script := "@echo off\r\n\"" + helper + "\" %*\r\n"
	must(t, os.WriteFile(bat, []byte(script), 0o755))

	pwned := filepath.Join(work, "pwned.txt")
	for _, target := range []string{bat, strings.TrimSuffix(bat, ".cmd")} {
		_ = os.Remove(helper + ".log")
		cmd := exec.Command(target, "resume", "a&echo>pwned.txt", "x|y<z>w^v", `end\`)
		cmd.Dir = work
		must(t, prepareCmd(cmd))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("batch %q failed: %v\n%s", target, err, out)
		}
		if _, err := os.Stat(pwned); err == nil {
			t.Fatalf("command injection via %q created pwned.txt", target)
		}
		if got, want := readFile(t, helper+".log"), `resume a&echo>pwned.txt x|y<z>w^v end\`; got != want {
			t.Fatalf("target %q args = %q, want %q", target, got, want)
		}
		for _, bad := range []string{`a"&calc`, "%OS%", "a\nb", "!PATH!"} {
			c := exec.Command(target, bad)
			if err := prepareCmd(c); err == nil {
				t.Errorf("target %q should reject unsafe batch arg %q", target, bad)
			}
		}
	}
}

// 驗證 Windows hook 指令格式相容 Git Bash（Claude）與 PowerShell（Codex）
func TestWindowsHookCommand(t *testing.T) {
	if got := hookCommand("claude", `C:\Users\alice\bin\aise.exe`); got != "C:/Users/alice/bin/aise.exe hook claude" {
		t.Fatalf("claude hook = %q", got)
	}
	if got := hookCommand("claude", `C:\Program Files\aise\aise.exe`); got != `"C:/Program Files/aise/aise.exe" hook claude` {
		t.Fatalf("claude spaced hook = %q", got)
	}
	spaced := hookCommand("codex", `D:\My Tools\aise.exe`)
	if spaced != `& "D:\My Tools\aise.exe" hook codex` {
		t.Fatalf("codex spaced hook = %q", spaced)
	}
	if !(hookEntry{"command", spaced}).ours() {
		t.Fatalf("ours() missed PowerShell & hook: %q", spaced)
	}
	const bin = "C:\\R&D(arm)\\$tools`1\\aise.exe"
	for tool, want := range map[string]string{
		"claude": "\"C:/R&D(arm)/\\$tools\\`1/aise.exe\" hook claude",
		"codex":  "& \"C:\\R&D(arm)\\`$tools``1\\aise.exe\" hook codex",
		"agy":    `"` + bin + `" hook agy`,
	} {
		got := hookCommand(tool, bin)
		if got != want {
			t.Errorf("%s hook = %q, want %q", tool, got, want)
		}
		if tool == "codex" && !(hookEntry{"command", got}).ours() {
			t.Errorf("ours() missed %q", got)
		}
	}
}

// 離線 UNC 根路徑不觸發 slice panic
func TestNearbyWindowsUNCRoot(t *testing.T) {
	e := newEnv(t)
	d := newDesk(e.hub)
	if at, rest := d.nearby(`\\nonexistent-host\share`); at != e.home || rest != "" {
		t.Fatalf("nearby UNC root = (%q, %q)", at, rest)
	}
}

func TestWindowsClipboard(t *testing.T) {
	if os.Getenv("AISE_TEST_WINDOWS_CLIPBOARD") != "1" {
		t.Skip("AISE_TEST_WINDOWS_CLIPBOARD=1 overwrites the Windows clipboard and restores only plain text")
	}
	readClip := func() (string, bool) {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		getData := user32.NewProc("GetClipboardData")
		globalSize := kernel32.NewProc("GlobalSize")
		r, _, _ := openClipboard.Call(0)
		if r == 0 {
			return "", false
		}
		defer closeClipboard.Call()
		h, _, _ := getData.Call(13)
		if h == 0 {
			return "", false
		}
		n, _, _ := globalSize.Call(h)
		if n < 2 {
			return "", false
		}
		ptr, _, _ := globalLock.Call(h)
		if ptr == 0 {
			return "", false
		}
		defer globalUnlock.Call(h)
		buf := make([]uint16, n/2)
		rtlMoveMemory.Call(uintptr(unsafe.Pointer(&buf[0])), ptr, uintptr(len(buf)*2))
		return windows.UTF16ToString(buf), true
	}
	orig, hadOrig := readClip()
	if hadOrig {
		t.Cleanup(func() { _ = desktopCopy(orig) })
	}
	const want = "aise 測試 clipboard 123"
	must(t, desktopCopy(want))
	got, ok := readClip()
	if !ok || got != want {
		t.Fatalf("clipboard = (%q, %v), want %q", got, ok, want)
	}
}

// 8.3 短檔名和完整檔名是同一個資料夾
func TestWindowsShortNames(t *testing.T) {
	e := newEnv(t)
	long := filepath.Join(e.home, "long folder")
	must(t, os.Mkdir(long, 0o755))
	short := shortWinPath(long)
	if short == long {
		t.Skip("8.3 names disabled")
	}
	e.codexFolders(long, short)
	must(t, e.hub.SetName("codex:a", "甲"))
	e.hub.tool("codex").(*codexTool).procs = func() []codexProc { return []codexProc{{cwd: long}} }
	e.hub.load(namedSessions, true)
	if byID(e.hub.Sessions)["a"].Running {
		t.Fatal("較新的 b 在同一個資料夾")
	}
	if by := byID(e.hub.Load()); by["b"].Cwd != long || by["b"].cwdKey != by["a"].cwdKey || !by["b"].Running {
		t.Fatalf("%+v", by)
	}
}

// Windows 環境變數與 Codex cwd 大小寫無關
func TestWindowsCaseInsensitiveEnvAndRunning(t *testing.T) {
	t.Setenv("codex_home", `C:\old`)
	for _, kv := range withEnv("CODEX_HOME=") {
		if k, _, _ := strings.Cut(kv, "="); strings.EqualFold(k, "CODEX_HOME") {
			t.Fatalf("lowercase codex_home not removed: %q", kv)
		}
	}

	e := newEnv(t)
	execDB(t, filepath.Join(e.home, ".codex/state_5.sqlite"),
		"create table threads (id text primary key,cwd,title,name,first_user_message,source,archived,updated_at,updated_at_ms,rollout_path)",
		`insert into threads values ('a','C:\Aise-Gone\Proj','a',null,'','cli',0,10,0,''),('b','C:\Aise-Gone\Proj','b',null,'','cli',0,20,0,'')`)
	must(t, e.hub.SetName("codex:a", "甲"))
	e.hub.tool("codex").(*codexTool).procs = func() []codexProc {
		return []codexProc{{cwd: `c:\aise-gone\proj`, start: time.Unix(0, 0)}}
	}
	e.hub.load(namedSessions, true)
	if byID(e.hub.Sessions)["a"].Running {
		t.Fatal("newer unnamed session in same case-folded cwd should own running flag")
	}
	e.hub.load(browseSessions, true)
	if by := byID(e.hub.Sessions); !by["b"].Running || by["a"].Running {
		t.Fatalf("case-folded cwd running mismatch: %+v", by)
	}
}
