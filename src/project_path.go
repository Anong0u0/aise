package src

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

type projectPath struct {
	dir, key        string
	missing, failed bool
}

// 按路徑共用同一輪載入的結果。耗時的目錄讀取可並行，相同前綴只查一次。
type pathCache[T any] struct {
	entries sync.Map
}

func (c *pathCache[T]) get(path string, load func(string) T) T {
	value, ok := c.entries.Load(path)
	if !ok {
		value, _ = c.entries.LoadOrStore(path, sync.OnceValue(func() T { return load(path) }))
	}
	return value.(func() T)()
}

type projectPaths struct {
	paths   pathCache[projectPath]
	parents pathCache[directory]
	wsl     bool
}

var runningWSL = sync.OnceValue(func() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	release, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	return strings.Contains(strings.ToLower(string(release)), "microsoft")
})

func newProjectPaths() *projectPaths {
	return &projectPaths{wsl: runningWSL()}
}

const sep = string(filepath.Separator)

// 不用 filepath.Clean，以免把 link/.. 當成 link 所在的目錄。
func projectName(raw string) string {
	p := filepath.FromSlash(raw)
	if !filepath.IsAbs(p) {
		return raw
	}
	vol := filepath.VolumeName(p)
	tail := p[len(vol):]
	if len(vol) == 2 && vol[1] == ':' {
		vol = strings.ToUpper(vol)
	}
	if strings.Contains(tail, sep+sep) || strings.Contains(tail, sep+"."+sep) || strings.HasSuffix(tail, sep+".") {
		parts := strings.Split(tail, sep)
		tail = strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" || s == "." }), sep)
		tail = sep + tail
	}
	if len(tail) <= 1 {
		if len(vol) > 2 {
			return vol
		}
		return vol + sep
	}
	return vol + strings.TrimSuffix(tail, sep)
}

func (ps *projectPaths) prepare(ss []Session) {
	seen := map[string]bool{}
	var pending []string
	for i := range ss {
		dir := ss[i].Cwd
		if _, ok := ps.paths.entries.Load(dir); !ok && !seen[dir] {
			seen[dir] = true
			pending = append(pending, dir)
		}
	}
	parallel(len(pending), func(i int) { ps.resolve(pending[i]) })
}

func (ps *projectPaths) resolve(raw string) projectPath {
	return ps.paths.get(raw, ps.lookup)
}

func (ps *projectPaths) lookup(raw string) projectPath {
	path := projectName(raw)
	root := len(filepath.VolumeName(path)) + 1
	if !filepath.IsAbs(path) || len(path) <= root {
		return projectPath{dir: path, key: path}
	}
	i := strings.LastIndexByte(path, filepath.Separator)
	parent := ps.resolve(path[:max(i, root)])
	if parent.failed {
		return projectPath{dir: raw, key: raw, failed: true}
	}
	name := path[i+1:]
	dir := strings.TrimSuffix(parent.dir, sep) + sep + name
	rule := unknown
	if !parent.missing {
		if name == ".." {
			return projectPath{dir: dir, key: dir}
		}
		d := ps.parents.get(parent.dir, readDirectory)
		actual, match := d.find(dir, name)
		if match == unreadable {
			return projectPath{dir: raw, key: raw, failed: true}
		}
		if actual != "" {
			return projectPath{dir: actual, key: actual}
		}
		rule = match
	}
	// 缺失的尾段只改比對鍵。父目錄的規則只適用於直接子項。
	key := name
	switch {
	case rule == insensitive:
		key = strings.ToLower(name)
	case rule == unknown && (ps.wsl && drivePath(dir) || len(filepath.VolumeName(dir)) == 2): // C:
		key = asciiLower(name)
	}
	return projectPath{dir: dir, key: strings.TrimSuffix(parent.key, sep) + sep + key, missing: true}
}

func drivePath(path string) bool {
	return len(path) > 7 && strings.HasPrefix(path, "/mnt/") && path[6] == '/' && (path[5] >= 'a' && path[5] <= 'z' || path[5] >= 'A' && path[5] <= 'Z')
}

func asciiLower(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}, s)
}

type caseRule uint8

const (
	unknown caseRule = iota
	sensitive
	insensitive
	unreadable
)

type directory struct {
	names []string
	rule  func() caseRule
}

func readDirectory(dir string) directory {
	f, err := os.Open(dir)
	if err != nil {
		return directory{}
	}
	defer f.Close()
	names, err := f.Readdirnames(-1)
	if err != nil {
		return directory{}
	}
	return directory{names: names, rule: sync.OnceValue(func() caseRule {
		prefix := strings.TrimSuffix(dir, sep) + sep
		for _, s := range names {
			i := strings.IndexAny(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")
			if i < 0 {
				continue
			}
			alt := s[:i] + string(s[i]^('a'-'A')) + s[i+1:]
			if slices.Contains(names, alt) {
				return sensitive
			}
			if r := compareNames(prefix+s, prefix+alt, false); r != unreadable {
				return r
			}
		}
		return unknown
	})}
}

func (d directory) find(dir, name string) (string, caseRule) {
	if d.rule == nil {
		return "", unreadable
	}
	if slices.Contains(d.names, name) {
		return dir, unknown
	}
	for _, other := range d.names {
		if strings.EqualFold(other, name) {
			candidate := dir[:len(dir)-len(name)] + other
			rule := compareNames(candidate, dir, true)
			if rule == insensitive {
				return candidate, rule
			}
			return "", rule
		}
	}
	if runtime.GOOS == "windows" && strings.Contains(name, "~") { // 8.3 短檔名，例如 RUNNER~1
		if real, err := filepath.EvalSymlinks(dir); err == nil && slices.Contains(d.names, filepath.Base(real)) {
			return dir[:len(dir)-len(name)] + filepath.Base(real), insensitive
		}
	}
	return "", d.rule()
}

func compareNames(existing, alternate string, dirOnly bool) caseRule {
	a, err := os.Stat(existing)
	if err != nil || dirOnly && !a.IsDir() {
		return unreadable
	}
	b, err := os.Stat(alternate)
	if os.IsNotExist(err) {
		return sensitive
	}
	if err != nil {
		return unreadable
	}
	if os.SameFile(a, b) {
		return insensitive
	}
	return sensitive
}
