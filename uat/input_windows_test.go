//go:build windows

package uat

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

type inputBridge struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	ack   io.ReadCloser
}

var selfExePath string

func installPlatformHelpers(selfExe string) error {
	selfExePath = selfExe
	return nil
}

func runPlatformHelper(name string) bool {
	if name != "conin" {
		return false
	}
	coninBridgeMain()
	return true
}

// startInput launches a self-re-exec helper attached to the ConPTY child's console so VT sequences
// that Windows 10 inbox conhost.exe drops (FocusOut, SGR mouse, bracketed paste) reach CONIN$
// in strict FIFO order alongside ordinary keystrokes.
func (s *termSession) startInput() error {
	cmd := exec.Command(selfExePath)
	cmd.Env = append(os.Environ(),
		"AISE_UAT_HELPER=conin",
		"AISE_UAT_CONIN_PID="+strconv.Itoa(s.pid),
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		_ = in.Close()
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = in.Close()
		_ = out.Close()
		return err
	}
	var ready [3]byte
	if _, err := io.ReadFull(out, ready[:]); err != nil || string(ready[:]) != "OK\n" {
		_ = in.Close()
		_ = out.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return fmt.Errorf("conin bridge failed: ready=%q err=%v", string(ready[:]), err)
	}
	s.bridge = inputBridge{cmd: cmd, stdin: in, ack: out}
	return nil
}

func (s *termSession) writeInput(b []byte) {
	if len(b) == 0 {
		return
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.bridge.stdin == nil {
		_, _ = s.pty.Write(b)
		return
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(b)))
	if _, err := s.bridge.stdin.Write(hdr[:]); err != nil {
		return
	}
	if _, err := s.bridge.stdin.Write(b); err != nil {
		return
	}
	var ack [1]byte
	_, _ = io.ReadFull(s.bridge.ack, ack[:])
	// Give ultraviolet's Windows console reader time to consume readc before the next batch
	// (avoids upstream buf.Reset() reuse in ultraviolet/terminal_reader_windows.go).
	time.Sleep(5 * time.Millisecond)
}

func (s *termSession) closeInput() {
	s.writeMu.Lock()
	b := s.bridge
	s.bridge = inputBridge{}
	s.writeMu.Unlock()
	if b.stdin != nil {
		_ = b.stdin.Close()
	}
	if b.ack != nil {
		_ = b.ack.Close()
	}
	if b.cmd != nil {
		_ = b.cmd.Wait()
	}
}

type keyInputRecord struct {
	EventType       uint16
	_               uint16
	KeyDown         int32
	RepeatCount     uint16
	VirtualKeyCode  uint16
	VirtualScanCode uint16
	UnicodeChar     uint16
	ControlKeyState uint32
}

const (
	winKeyEvent     = 1
	winVKReturn     = 0x0D
	winGenericRW    = 0xC0000000
	winFileShareRW  = 0x00000003
	winOpenExisting = 3
)

var (
	kernel32DLL       = syscall.NewLazyDLL("kernel32.dll")
	procFreeConsole   = kernel32DLL.NewProc("FreeConsole")
	procAttachConsole = kernel32DLL.NewProc("AttachConsole")
	procCreateFileW   = kernel32DLL.NewProc("CreateFileW")
	procWriteInputW   = kernel32DLL.NewProc("WriteConsoleInputW")
)

func coninBridgeMain() {
	pid, err := strconv.Atoi(os.Getenv("AISE_UAT_CONIN_PID"))
	if err != nil {
		os.Exit(2)
	}
	procFreeConsole.Call()
	attached := false
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		r1, _, _ := procAttachConsole.Call(uintptr(pid))
		if r1 != 0 {
			attached = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !attached {
		os.Exit(3)
	}
	name, _ := syscall.UTF16PtrFromString("CONIN$")
	h, _, _ := procCreateFileW.Call(
		uintptr(unsafe.Pointer(name)),
		winGenericRW,
		winFileShareRW,
		0,
		winOpenExisting,
		0,
		0,
	)
	if syscall.Handle(h) == syscall.InvalidHandle {
		os.Exit(4)
	}
	defer syscall.CloseHandle(syscall.Handle(h))

	_, _ = os.Stdout.Write([]byte("OK\n"))

	var hdr [4]byte
	for {
		if _, err := io.ReadFull(os.Stdin, hdr[:]); err != nil {
			return
		}
		n := binary.BigEndian.Uint32(hdr[:])
		buf := make([]byte, n)
		if _, err := io.ReadFull(os.Stdin, buf); err != nil {
			return
		}
		units := utf16.Encode([]rune(string(buf)))
		if len(units) > 0 {
			recs := make([]keyInputRecord, len(units))
			for i, u := range units {
				var vk uint16
				if u == '\r' {
					vk = winVKReturn
				}
				recs[i] = keyInputRecord{
					EventType:      winKeyEvent,
					KeyDown:        1,
					RepeatCount:    1,
					VirtualKeyCode: vk,
					UnicodeChar:    u,
				}
			}
			var written uint32
			for off := 0; off < len(recs); {
				r1, _, _ := procWriteInputW.Call(
					h,
					uintptr(unsafe.Pointer(&recs[off])),
					uintptr(len(recs)-off),
					uintptr(unsafe.Pointer(&written)),
				)
				if r1 == 0 || written == 0 {
					break
				}
				off += int(written)
			}
		}
		_, _ = os.Stdout.Write([]byte{'A'})
	}
}

func attachTerminal(cmd *exec.Cmd) {}
