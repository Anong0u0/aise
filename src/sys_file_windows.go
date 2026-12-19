package src

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"golang.org/x/sys/windows"
)

// 同一個計時刻度內覆寫，長度、修改時間都可能不變。讀檔案自己的更新序號。
func fileID(f *os.File, st os.FileInfo) identity {
	if st.IsDir() {
		return identity{} // 目錄仍列出檔名
	}
	var record struct {
		_ [0]uint64 // USN_RECORD 要 8 位元組對齊
		b [1024]byte
	}
	var n uint32
	b := record.b[:]
	if windows.DeviceIoControl(windows.Handle(f.Fd()), windows.FSCTL_READ_FILE_USN_DATA, nil, 0, &b[0], uint32(len(b)), &n, nil) != nil || n < 32 {
		return identity{}
	}
	// V2 用 64 位元檔號，V3 用 128 位元；檔號、父目錄檔號後面才是 USN。
	order := binary.LittleEndian
	var id identity
	switch order.Uint16(b[4:]) {
	case 2:
		id = identity{Inode: order.Uint64(b[8:]), Change: int64(order.Uint64(b[24:]))}
	case 3:
		if n >= 48 {
			id = identity{Dev: order.Uint64(b[16:]), Inode: order.Uint64(b[8:]), Change: int64(order.Uint64(b[40:]))}
		}
	}
	if id.Change == 0 {
		return identity{}
	}
	return id
}

func pathVersion(path string) ([2]int64, identity, bool) {
	f, err := os.Open(path)
	if err != nil {
		return [2]int64{}, identity{}, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return [2]int64{}, identity{}, false
	}
	sig, id := signature(f, st)
	return sig, id, true
}

func lockFile(f *os.File) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, math.MaxUint32, math.MaxUint32, new(windows.Overlapped))
}

func lockHeld(f *os.File) bool {
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_FAIL_IMMEDIATELY, 0, math.MaxUint32, math.MaxUint32, new(windows.Overlapped))
	return errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}

// localPath 是 file:// 網址裡的路徑：/C:/x 換成 C:\x
func localPath(p string) string { return filepath.FromSlash(strings.TrimPrefix(p, "/")) }

// display 讓畫面元件不要用 Tab 移動游標：它在右邊界會多送一個 Tab，Windows 10 的主控台會因此跳到下一列，
// 之後的更新全部錯一列。元件看到 TERM 開頭是 linux 就不用 Tab；後面多加字，才不會連主控台不認得的
// HPA 也跟著啟用。顏色照原本的環境判斷
func display() []tea.ProgramOption {
	return []tea.ProgramOption{
		tea.WithEnvironment(append(os.Environ(), "TERM=linux_no_tab")),
		tea.WithColorProfile(colorprofile.Detect(os.Stdout, os.Environ())),
	}
}

// writeScreen 一次送完整張畫面。os.File 每 16000 字拆成一次寫入，Windows 10 的主控台會在兩次之間重畫；
// 要是剛好有全形字只蓋掉一半，那一列會多出一欄，下面全部錯一列
func writeScreen(f *os.File, b []byte) error {
	text := make([]uint16, 0, len(b))
	for _, r := range string(b) {
		text = utf16.AppendRune(text, r)
	}
	for len(text) > 0 {
		var n uint32
		if windows.WriteConsole(windows.Handle(f.Fd()), &text[0], uint32(len(text)), &n, nil) != nil {
			_, err := f.Write(b) // 不是主控台
			return err
		}
		text = text[n:]
	}
	return nil
}

func systemLang() string {
	langs, _ := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if len(langs) == 0 {
		return ""
	}
	return langs[0]
}

func isBatch(path string) bool {
	ext := filepath.Ext(path)
	return strings.EqualFold(ext, ".cmd") || strings.EqualFold(ext, ".bat")
}

// quoteBatchArg 用雙引號包住已驗證不含引號與百分比的參數，尾端反斜線加倍以免跳脫結尾引號。
func quoteBatchArg(s string) string {
	slashes := 0
	for i := len(s) - 1; i >= 0 && s[i] == '\\'; i-- {
		slashes++
	}
	if slashes == 0 {
		return `"` + s + `"`
	}
	return `"` + s + strings.Repeat(`\`, slashes) + `"`
}

// shortWinPath 轉成不含空白的 8.3 短路徑，讓 PowerShell 與 cmd.exe 都不必對執行檔路徑加引號。
func shortWinPath(p string) string {
	if !strings.Contains(p, " ") {
		return p
	}
	in, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return p
	}
	buf := make([]uint16, len(p)+1)
	n, err := windows.GetShortPathName(in, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 {
		return p
	}
	if int(n) >= len(buf) {
		buf = make([]uint16, n+1)
		n, err = windows.GetShortPathName(in, &buf[0], uint32(len(buf)))
		if err != nil || n == 0 || int(n) >= len(buf) {
			return p
		}
	}
	return windows.UTF16ToString(buf[:n])
}

// prepareCmd 保護透過 .cmd/.bat（如 npm wrapper）啟動的外部指令，避免 cmd.exe 展開元字元造成命令注入。
func prepareCmd(cmd *exec.Cmd) error {
	if cmd.Err != nil {
		return nil
	}
	// argv[0] 含路徑但省略副檔名（如 C:\...\npm\codex）時，exec.Command 不會先補 .cmd，需自行解析。
	path := cmd.Path
	if !isBatch(path) {
		resolved, err := exec.LookPath(path)
		if err != nil || !isBatch(resolved) {
			return nil
		}
		path = resolved
	}
	if strings.ContainsAny(path, "\r\n\x00\"%") {
		return fmt.Errorf(tr("批次檔路徑含不安全字元：%q", "unsafe character in batch path: %q"), path)
	}
	for _, arg := range cmd.Args[1:] {
		if strings.ContainsAny(arg, "\r\n\x00\"%!") {
			return fmt.Errorf(tr("批次檔參數含不安全字元：%q", "unsafe character in batch argument: %q"), arg)
		}
	}
	sysDir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	cmdExe := filepath.Join(sysDir, "cmd.exe")
	var b strings.Builder
	b.WriteString(quoteBatchArg(cmdExe))
	b.WriteString(` /d /s /c "`)
	b.WriteString(quoteBatchArg(path))
	for _, arg := range cmd.Args[1:] {
		b.WriteByte(' ')
		b.WriteString(quoteBatchArg(arg))
	}
	b.WriteByte('"')
	cmd.Path = cmdExe
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CmdLine = b.String()
	return nil
}

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	openClipboard    = user32.NewProc("OpenClipboard")
	closeClipboard   = user32.NewProc("CloseClipboard")
	emptyClipboard   = user32.NewProc("EmptyClipboard")
	setClipboardData = user32.NewProc("SetClipboardData")
	globalAlloc      = kernel32.NewProc("GlobalAlloc")
	globalFree       = kernel32.NewProc("GlobalFree")
	globalLock       = kernel32.NewProc("GlobalLock")
	globalUnlock     = kernel32.NewProc("GlobalUnlock")
	rtlMoveMemory    = kernel32.NewProc("RtlMoveMemory")
)

func desktopDeaf() bool {
	return os.Getenv("WT_SESSION") == "" && os.Getenv("SSH_CONNECTION") == "" && os.Getenv("SSH_TTY") == ""
}

func desktopCopy(text string) error {
	const (
		cfUnicodeText = 13
		gmemMoveable  = 0x0002
	)
	u16 := utf16.Encode([]rune(strings.ReplaceAll(text, "\x00", "")))
	u16 = append(u16, 0)
	size := uintptr(len(u16) * 2)
	hMem, _, err := globalAlloc.Call(gmemMoveable, size)
	if hMem == 0 {
		return err
	}
	ptr, _, err := globalLock.Call(hMem)
	if ptr == 0 {
		globalFree.Call(hMem)
		return err
	}
	rtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&u16[0])), size)
	globalUnlock.Call(hMem)

	// OpenClipboard 與 CloseClipboard 必須在同一個 OS 執行緒上配對呼叫，否則剪貼簿會被鎖死。
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var opened uintptr
	for i := range 5 {
		opened, _, err = openClipboard.Call(0)
		if opened != 0 {
			break
		}
		if i < 4 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if opened == 0 {
		globalFree.Call(hMem)
		return err
	}
	defer closeClipboard.Call()
	if r, _, err := emptyClipboard.Call(); r == 0 {
		globalFree.Call(hMem)
		return err
	}
	if r, _, err := setClipboardData.Call(cfUnicodeText, hMem); r == 0 {
		globalFree.Call(hMem)
		return err
	}
	return nil
}
