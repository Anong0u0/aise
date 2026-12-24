package src

import (
	"bytes"
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// piSessions 直接翻 pi 的對話檔。它不支援 ACP，但每個檔案的第一行就寫了 id、資料夾和開始的時間，其餘由 readFiles 補上
func piSessions(root string) []acpSession {
	files, _ := filepath.Glob(filepath.Join(root, "*", "*.jsonl"))
	found := make([]acpSession, len(files))
	parallel(len(files), func(i int) {
		f, err := os.Open(files[i])
		if err != nil {
			return
		}
		defer f.Close()
		var head struct {
			Type, ID, Cwd string
			Timestamp     time.Time
		}
		if json.NewDecoder(f).Decode(&head) == nil && head.Type == "session" {
			found[i] = acpSession{ID: head.ID, Cwd: head.Cwd, Updated: head.Timestamp, Path: files[i]}
		}
	})
	var list []acpSession
	for _, s := range found {
		if s.ID != "" {
			list = append(list, s)
		}
	}
	return list
}

// piName 是在 pi 裡用 /name 取的名字，最後一次的才算
func piName(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return ""
	}
	marker := []byte(`"session_info"`)
	for _, l := range matchingLines(f, st.Size(), marker) {
		var row struct{ Type, Name string }
		if bytes.Contains(l, marker) && json.Unmarshal(l, &row) == nil && row.Type == "session_info" {
			return strings.TrimSpace(row.Name)
		}
	}
	return ""
}

var piSkillRe = pattern(`(?s)^<skill name="([^"]+)" location="[^"]+">\n.*?\n</skill>(?:\n\n(.*))?$`)

// piSaid 把 pi 展開的 /skill:名稱 收回來：只留你自己打的字，沒打就是 skill 的名稱
func piSaid(text string) string {
	if m := piSkillRe().FindStringSubmatch(text); m != nil {
		return cmp.Or(strings.TrimSpace(m[2]), m[1])
	}
	return text
}
