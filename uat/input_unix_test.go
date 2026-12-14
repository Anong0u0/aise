//go:build !windows

package uat

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
)

type inputBridge struct{}

func installPlatformHelpers(selfExe string) error {
	if runtime.GOOS == "darwin" {
		return installHelperLink(selfExe, filepath.Join(helperDir, "pbcopy"))
	}
	return nil
}

func runPlatformHelper(name string) bool {
	if name != "pbcopy" {
		return false
	}
	b, _ := io.ReadAll(os.Stdin)
	if out := os.Getenv("AISE_UAT_PBCOPY"); out != "" {
		tmp := out + ".tmp"
		_ = os.WriteFile(tmp, b, 0o644)
		_ = os.Rename(tmp, out)
	}
	return true
}

func (s *termSession) startInput() error { return nil }

func (s *termSession) writeInput(b []byte) { s.writeRaw(b) }

func (s *termSession) closeInput() {}

// Only the foreground process group of the controlling PTY receives SIGWINCH.
func attachTerminal(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
}
