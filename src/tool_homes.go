package src

import (
	"cmp"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// dataHomes 是一家放對話的資料夾，第一個是現在直接打它的指令會用的。很多人一個帳號一個資料夾，開的時候才換環境變數，
// aise 看不到那個變數，所以自己找慣用的位置；放在別處的要寫在設定檔的 folders。kept 是這種資料夾裡一定有的子目錄
func dataHomes(home, tool, env, kept string, added []string) []string {
	base := filepath.Join(home, "."+tool)
	dirs := []string{filepath.Clean(cmp.Or(os.Getenv(env), base)), base}
	for _, p := range added {
		dirs = append(dirs, filepath.Clean(untilde(home, p)))
	}
	for _, pattern := range []string{base + "?*", base + "?*/*", filepath.Join(home, ".config", tool+"*")} {
		found, _ := filepath.Glob(filepath.Join(pattern, kept))
		for _, p := range found {
			if dir := filepath.Dir(p); !backupRe().MatchString(dir[len(home):]) {
				dirs = append(dirs, dir)
			}
		}
	}
	return distinct(dirs)
}

// backupRe 認得備份的資料夾，例如 ~/.claude.bak、~/.claude-backup-1201。裡面的對話不是另一個帳號的
var backupRe = pattern(`(?i)[/\\._-](bak|backup|old|orig|copy)([/\\._0-9-]|$)`)

// distinct 把指到同一個地方的路徑只留第一個
func distinct(paths []string) []string {
	seen := map[string]bool{}
	return slices.DeleteFunc(paths, func(p string) bool {
		p = pathKey(realPath(p))
		again := seen[p]
		seen[p] = true
		return again
	})
}

func pathKey(p string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(p)
	}
	return p
}

func realPath(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return p
}

// homeEnv 是讓指令改用 dir 要設的環境變數，本來就會用它的話是空的。預設的資料夾要拿掉變數而不是指過去：
// claude 指過去會改讀裡面的 .claude.json，變成沒登入
func homeEnv(home, tool, env string, dirs []string, dir string) string {
	switch dir {
	case dirs[0]:
		return ""
	case filepath.Join(home, "."+tool):
		return env + "="
	}
	return env + "=" + dir
}

// withEnv 是改過 "名稱=值" 的環境，沒有值就拿掉那個變數；nil 是照原本的
func withEnv(set string) []string {
	name, value, _ := strings.Cut(set, "=")
	if name == "" {
		return nil
	}
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			return false
		}
		if runtime.GOOS == "windows" {
			return strings.EqualFold(k, name)
		}
		return k == name
	})
	if value != "" {
		env = append(env, set)
	}
	return env
}
