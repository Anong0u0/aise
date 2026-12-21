package src

import (
	"path/filepath"
	"strings"
	"unicode"
)

// 舊設定只有末段。同名的每個目錄都繼承，等所有工具和自動化對話載入後才移除舊鍵。
func (d *desk) inheritFolds() {
	if len(d.legacyFolds) == 0 {
		return
	}
	seen := map[string]bool{}
	for _, list := range [][]Session{d.hub.Sessions, d.hub.hidden} {
		for i := range list {
			s := &list[i]
			for _, dir := range []string{s.Cwd, s.rawCwd} {
				name := tr("未指定目錄", "No folder")
				if dir != "" {
					name = oneLine(filepath.Base(dir))
				}
				if d.legacyFolds[name] {
					seen[name] = true
					key := "path " + s.cwdKey
					if _, set := d.folds[key]; !set {
						d.folds[key] = true
					}
				}
				if s.Cwd == s.rawCwd {
					break
				}
			}
		}
	}
	if d.hub.scope == browseSessions {
		for name := range seen {
			delete(d.legacyFolds, name)
		}
		for key, folded := range d.folds {
			if !folded {
				delete(d.folds, key)
			}
		}
	}
}

func mixedCase(s string) bool {
	return strings.IndexFunc(s, unicode.IsUpper) >= 0 && strings.IndexFunc(s, unicode.IsLower) >= 0
}

// 缺失的目錄可能有多種拼法。只選群組標題，各段接續仍用自己的路徑。
func projectLabels(groups []*group) {
	counts := map[string]int{}
	paths := make([]string, len(groups))
	for i, g := range groups {
		path := g.convos[0].s.Cwd
		for _, c := range g.convos[1:] {
			if other := c.s.Cwd; other != path {
				a, b := mixedCase(c.proj), mixedCase(g.name)
				if a && !b || a == b && other < path {
					path, g.name = other, c.proj
				}
			}
		}
		if j := strings.LastIndexByte(strings.TrimSuffix(path, sep), filepath.Separator); j >= 0 {
			paths[i] = path[:j+1]
		}
		counts[g.name]++
	}
	// 只有撞名的組才逐層補上父目錄。
	for {
		changed := false
		for i, g := range groups {
			if counts[g.name] < 2 || paths[i] == "" {
				continue
			}
			prefix := paths[i]
			cut := strings.LastIndexByte(prefix[:len(prefix)-1], filepath.Separator) + 1
			g.name = oneLine(prefix[cut:]) + g.name
			paths[i] = prefix[:cut]
			changed = true
		}
		if !changed {
			return
		}
		clear(counts)
		for _, g := range groups {
			counts[g.name]++
		}
	}
}
