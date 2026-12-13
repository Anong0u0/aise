package src

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func fileID(st os.FileInfo) identity {
	id := st.Sys().(*syscall.Stat_t)
	return identity{id.Dev, id.Ino, id.Ctim.Nano()}
}

func pidAlive(pid int) bool {
	_, err := os.Stat("/proc/" + strconv.Itoa(pid))
	return pid > 0 && err == nil
}

// agyRunning 找開著 presence/<id>.lock 的 agy 程序。
// 不讀 /proc/locks：讀它要等 RCU，閒置一陣子後第一次讀常卡 20~40ms
func agyRunning(presence string) map[string]bool {
	presence = realPath(presence)
	out := map[string]bool{}
	dirs, _ := filepath.Glob("/proc/[0-9]*")
	for _, d := range dirs {
		if exe, err := os.Readlink(d + "/exe"); err != nil || !strings.HasPrefix(filepath.Base(exe), "agy") { // 執行中被更新換掉的會變成 agy.N.old 或 "agy (deleted)"
			continue
		}
		fds, _ := os.ReadDir(d + "/fd")
		for _, fd := range fds {
			if p, err := os.Readlink(d + "/fd/" + fd.Name()); err == nil && filepath.Dir(p) == presence {
				out[strings.TrimSuffix(filepath.Base(p), ".lock")] = true
			}
		}
	}
	return out
}

// codexProcs 列出 codex 本體程序(不含 app-server daemon)
func codexProcs() []codexProc {
	bootTime := int64(0)
	if b, err := os.ReadFile("/proc/stat"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(line, "btime "); ok {
				bootTime, _ = strconv.ParseInt(v, 10, 64)
			}
		}
	}
	dirs, _ := filepath.Glob("/proc/[0-9]*")
	var out []codexProc
	for _, d := range dirs {
		exe, err := os.Readlink(d + "/exe")
		if err != nil || filepath.Base(exe) != "codex" {
			continue
		}
		raw, _ := os.ReadFile(d + "/cmdline")
		args := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
		if slices.Contains(args, "app-server") {
			continue
		}
		cwd, _ := os.Readlink(d + "/cwd")
		stat, _ := os.ReadFile(d + "/stat")
		var start time.Time
		// comm 可能含空白，從最後一個 ')' 之後數：starttime 是第 22 欄，單位 1/100 秒
		if i := bytes.LastIndexByte(stat, ')'); i >= 0 {
			if f := strings.Fields(string(stat[i+1:])); len(f) > 19 {
				ticks, _ := strconv.ParseInt(f[19], 10, 64)
				start = time.Unix(bootTime, 0).Add(time.Duration(ticks) * 10 * time.Millisecond)
			}
		}
		out = append(out, codexProc{args, cwd, start})
	}
	return out
}
