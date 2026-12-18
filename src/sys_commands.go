package src

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// 很長的 PATH 可能包含其他檔案系統。只快取每個目錄都沒有同名檔的工具，
// 不快取執行權限或連結目標。仍存在的檔案照常由 exec.LookPath 判斷。
func missingCommands(home string, tools []*acpTool) map[string]bool {
	dirs := filepath.SplitList(os.Getenv("PATH"))
	if runtime.GOOS == "windows" || len(tools) < 3 || len(dirs) < 8 {
		return nil
	}
	for i, dir := range dirs {
		if !filepath.IsAbs(dir) {
			return nil
		}
		dirs[i] = filepath.Clean(dir)
	}
	slices.Sort(dirs)
	dirs = slices.Compact(dirs)
	stats := make([]struct {
		sig [2]int64
		id  identity
	}, len(dirs))
	parallel(len(dirs), func(i int) {
		stats[i].sig, stats[i].id, _ = pathVersion(dirs[i])
	})
	var data cacheData
	for i, dir := range dirs {
		data.b = append(append(data.b, dir...), 0)
		data.addStamp(stats[i].id, stats[i].sig)
	}
	for _, t := range tools {
		data.b = append(append(data.b, t.Ask[0]...), 0)
	}
	key := sha256.Sum256(data.b)
	path := filepath.Join(home, ".cache/aise/commands1.bin")
	old := loadCache(path)
	absent := make([]byte, len(tools))
	if len(old.b) == len(key)+len(tools) && strings.HasPrefix(old.b, string(key[:])) {
		copy(absent, old.b[len(key):])
	} else {
		parallel(len(tools), func(i int) {
			name := tools[i].Ask[0]
			if strings.ContainsRune(name, '/') {
				return
			}
			for _, dir := range dirs {
				if _, err := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(err) {
					return
				}
			}
			absent[i] = 1
		})
		data.b = append(append(data.b[:cacheHeader], key[:]...), absent...)
		data.save(path)
	}
	out := map[string]bool{}
	for i, t := range tools {
		if absent[i] == 1 {
			out[t.Ask[0]] = true
		}
	}
	return out
}
