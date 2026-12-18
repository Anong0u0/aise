//go:build !linux

package src

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/process"
)

func pidAlive(pid int) bool {
	ok, _ := process.PidExists(int32(pid))
	return pid > 0 && ok
}

type processList struct{}

func agyRunning(presence string, _ ...*processList) map[string]bool {
	out := map[string]bool{}
	locks, _ := filepath.Glob(filepath.Join(presence, "*.lock"))
	for _, p := range locks {
		if f, err := os.Open(p); err == nil {
			if lockHeld(f) {
				out[strings.TrimSuffix(filepath.Base(p), ".lock")] = true
			}
			f.Close()
		}
	}
	return out
}

func codexProcs(_ ...*processList) []codexProc {
	ps, _ := process.Processes()
	var out []codexProc
	for _, p := range ps {
		name, _ := p.Name()
		if runtime.GOOS == "windows" {
			name = strings.ToLower(name)
		}
		if strings.TrimSuffix(name, ".exe") != "codex" {
			continue
		}
		args, _ := p.CmdlineSlice()
		if slices.Contains(args, "app-server") {
			continue
		}
		cwd, _ := p.Cwd()
		ms, _ := p.CreateTime()
		out = append(out, codexProc{args, strings.TrimRight(cwd, `\`), time.UnixMilli(ms)})
	}
	return out
}
