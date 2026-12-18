package src

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

func fileID(_ *os.File, st os.FileInfo) identity {
	return statID(st.Sys().(*syscall.Stat_t))
}

func statID(id *syscall.Stat_t) identity {
	return identity{id.Dev, id.Ino, id.Ctim.Nano()}
}

// 掃描數千份檔案時只取版本，省去每份 os.FileInfo 的配置。
func pathVersion(path string) ([2]int64, identity, bool) {
	var st syscall.Stat_t
	if syscall.Stat(path, &st) != nil {
		return [2]int64{}, identity{}, false
	}
	return [2]int64{st.Mtim.Nano(), st.Size}, statID(&st), true
}

func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

// 每次載入只走訪一次 /proc，下一次刷新再重新判斷。
type processList struct {
	once       sync.Once
	agy, codex []string
}

func processes(lists []*processList) *processList {
	p := new(processList)
	if len(lists) > 0 && lists[0] != nil {
		p = lists[0]
	}
	p.once.Do(func() {
		d, err := os.Open("/proc")
		if err != nil {
			return
		}
		names, _ := d.Readdirnames(-1)
		d.Close()
		for _, name := range names {
			if name[0] < '0' || name[0] > '9' {
				continue
			}
			dir := "/proc/" + name
			exe, err := os.Readlink(dir + "/exe")
			if err != nil {
				continue
			}
			switch base := filepath.Base(exe); {
			case base == "codex":
				p.codex = append(p.codex, dir)
			case strings.HasPrefix(base, "agy"): // 更新後可能是 agy.N.old 或 "agy (deleted)"
				p.agy = append(p.agy, dir)
			}
		}
	})
	return p
}

// agyRunning 找開著 presence/<id>.lock 的 agy 程序。
// 不讀 /proc/locks：讀它要等 RCU，閒置一陣子後第一次讀常卡 20~40ms
func agyRunning(presence string, lists ...*processList) map[string]bool {
	presence = realPath(presence)
	out := map[string]bool{}
	for _, d := range processes(lists).agy {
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
func codexProcs(lists ...*processList) []codexProc {
	dirs := processes(lists).codex
	if len(dirs) == 0 {
		return nil
	}
	bootTime := int64(0)
	if b, err := os.ReadFile("/proc/stat"); err == nil {
		if _, rest, ok := bytes.Cut(b, []byte("\nbtime ")); ok {
			v, _, _ := bytes.Cut(rest, []byte("\n"))
			bootTime, _ = strconv.ParseInt(string(v), 10, 64)
		}
	}
	var out []codexProc
	for _, d := range dirs {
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
