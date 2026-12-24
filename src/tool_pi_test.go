package src

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPi(t *testing.T) {
	e := newEnv(t)
	bin := e.fakeCLI("pi", "log")
	at := func(name string) string { return filepath.Join(e.home, ".pi/agent/sessions/--proj--", name+".jsonl") }
	say := func(role, when, text string) m {
		return m{"type": "message", "timestamp": when, "message": m{"role": role, "content": []any{m{"type": "text", "text": text}}}}
	}
	named := []any{
		m{"type": "session", "version": 3, "id": "p1", "timestamp": "2026-12-01T00:00:00Z", "cwd": e.cwd},
		say("user", "2026-12-01T00:01:00Z", "修登入"),
		m{"type": "session_info", "name": "舊名"},
		say("assistant", "2026-12-01T00:02:00Z", "好了。要部署嗎？"),
		m{"type": "session_info", "name": "登入"},
		m{"type": "message", "timestamp": "2026-12-01T00:03:00Z", "message": m{"role": "toolResult", "content": "\"session_info\""}},
	}
	writeJSONL(t, at("2026-12-01T00-00-00-000Z_p1"), named...)
	const skill = "<skill name=\"ship\" location=\"/s/SKILL.md\">\nReferences are relative to /s.\n\n很長的說明\n</skill>"
	writeJSONL(t, at("2026-12-02T00-00-00-000Z_p2"),
		m{"type": "session", "id": "p2", "timestamp": "2026-12-02T00:00:00Z", "cwd": e.cwd},
		say("user", "2026-12-02T00:01:00Z", skill+"\n\n先出 beta"), say("user", "2026-12-02T00:02:00Z", skill))

	pi := e.hub.tool("pi").(*acpTool)
	if changed, err := pi.ask(); !changed || err != nil {
		t.Fatal(changed, err)
	}
	if changed, err := pi.ask(); changed || err != nil {
		t.Error("沒變也說有變", err)
	}
	if _, err := os.Stat(bin + ".log"); !os.IsNotExist(err) {
		t.Error("列清單不該執行 pi")
	}

	e.hub.load(namedSessions, true)
	if len(e.hub.Sessions) != 1 || e.hub.DisplayName(e.hub.Sessions[0]) != "登入" {
		t.Fatalf("只看命名的：%+v", e.hub.Sessions)
	}
	ss := byID(e.hub.Load())
	p1, p2 := ss["p1"], ss["p2"]
	if p1.Cwd != e.cwd || p1.Title != "修登入" || p1.Talk.reply.ask != "要部署嗎？" || !p1.Updated.Equal(time.Date(2026, 12, 1, 0, 2, 0, 0, time.UTC)) {
		t.Errorf("p1 = %+v %+v", p1, p1.Talk)
	}
	if p2.Title != "先出 beta" || len(p2.Talk.said) != 2 || p2.Talk.said[1].text != "ship" {
		t.Errorf("p2 = %+v %+v", p2, p2.Talk)
	}
	other := acpSession{Path: at("2026-12-02T00-00-00-000Z_p2")}
	if other.readFile(false); len(other.Said) != 2 || other.Said[1].Text == "ship" {
		t.Errorf("別家的對話也照 pi 的 skill 收短：%+v", other.Said)
	}
	if got := e.hub.resumeArgv(p1); !slices.Equal(got, []string{"pi", "--session", "p1"}) {
		t.Errorf("接續 = %q", got)
	}

	writeJSONL(t, at("2026-12-01T00-00-00-000Z_p1"), append(named, m{"type": "session_info", "name": ""})...)
	if changed, err := pi.ask(); !changed || err != nil {
		t.Fatal(changed, err)
	}
	if got := byID(e.hub.Load())["p1"].Name; got != "" {
		t.Errorf("在 pi 清掉名字後還是 %q", got)
	}

	must(t, os.Remove(at("2026-12-02T00-00-00-000Z_p2")))
	e.hub.load(exportSessions, true) // aise list 不等背景查詢
	if ss := byID(e.hub.Sessions); len(ss) != 1 || ss["p1"].ID == "" {
		t.Errorf("aise list 還是舊的：%+v", ss)
	}

	// --session-id 可以在不同專案用同一個 id
	for _, dir := range []string{"--a--", "--b--"} {
		writeJSONL(t, filepath.Join(e.home, ".pi/agent/sessions", dir, "2026-12-03T00-00-00-000Z_daily.jsonl"),
			m{"type": "session", "id": "daily", "timestamp": "2026-12-03T00:00:00Z", "cwd": dir},
			say("user", "2026-12-03T00:01:00Z", "在 "+dir), say("assistant", "2026-12-03T00:02:00Z", "要合併 "+dir+" 嗎？"))
	}
	var out strings.Builder
	must(t, asks(e.home, "", &out)) // 沒開過畫面也讀得到
	if !strings.Contains(out.String(), " ? 要合併 --a-- 嗎？") {
		t.Errorf("aise asks 沒有新的對話：\n%s", out.String())
	}
	if s := byID(e.hub.Load())["daily"]; !strings.HasSuffix(s.Cwd, "--a--") || s.Title != "在 --a--" {
		t.Errorf("兩個專案的內容混在一起：%+v", s)
	}
}
