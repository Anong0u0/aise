//go:build unix

package src

import (
	"cmp"
	"os"
	"os/exec"
	"syscall"

	tea "charm.land/bubbletea/v2"
)

func lockFile(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX) }

// lockHeld 看別的程序是不是握著這個鎖
func lockHeld(f *os.File) bool {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) == syscall.EWOULDBLOCK
}

// localPath 是 file:// 網址裡的路徑
func localPath(p string) string { return p }

func display() []tea.ProgramOption { return nil }

func writeScreen(f *os.File, b []byte) error {
	_, err := f.Write(b)
	return err
}

func systemLang() string {
	return cmp.Or(os.Getenv("LC_ALL"), os.Getenv("LC_MESSAGES"), os.Getenv("LANG"))
}

func prepareCmd(*exec.Cmd) error { return nil }

func shortWinPath(p string) string { return p }
