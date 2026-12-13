package src

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// 一個帳號一個資料夾：慣用的位置自己找到，接續、刪除、執行中、說過的話都照各自的資料夾
func TestClaudeFolders(t *testing.T) {
	e := newEnv(t)
	write := func(dir, sid string) string {
		p := filepath.Join(e.home, dir, "projects/-proj", sid+".jsonl")
		writeJSONL(t, p, m{"type": "user", "cwd": e.cwd, "entrypoint": "cli", "message": m{"content": sid}})
		writeJSONL(t, filepath.Join(e.home, dir, "history.jsonl"), m{"sessionId": sid, "timestamp": 1796000000000, "display": "說 " + sid})
		return p
	}
	ids := map[string]string{ // id 要像真的才刪得掉
		".claude": "00000000-0000-0000-0000-000000000001", ".claude-work": "00000000-0000-0000-0000-000000000002",
		".claude2": "00000000-0000-0000-0000-000000000003", ".claude-profiles/a": "00000000-0000-0000-0000-000000000004",
		".config/claude-b": "00000000-0000-0000-0000-000000000005", "work/c": "00000000-0000-0000-0000-000000000006",
		".claude-profiles/baker": "00000000-0000-0000-0000-000000000007",
	}
	for dir, sid := range ids {
		write(dir, sid)
	}
	for _, dir := range []string{".claude.bak", ".claude-backup", ".claude_old", ".claude-profiles/backup", ".claude-profiles/OLD-1"} {
		write(dir, ids[".claude"])
		write(dir, "00000000-0000-0000-0000-000000000009")
	}
	os.Symlink(filepath.Join(e.home, ".claude-work"), filepath.Join(e.home, ".claude-z")) // Windows 不一定能建，那就不測這項
	writeJSONL(t, configPath(e.home), m{"folders": m{"claude": []string{filepath.Join(e.home, "work/c") + string(filepath.Separator)}}})
	writeJSONL(t, filepath.Join(e.home, ".claude-work/sessions/1.json"), m{"pid": os.Getpid(), "sessionId": ids[".claude-work"]})

	h := NewHub(e.home)
	d := newDesk(h)
	press(d, "u")
	if len(h.Sessions) != len(ids) {
		t.Fatalf("列出 %d 段：%+v", len(h.Sessions), h.Sessions)
	}
	got := byID(h.Sessions)
	for dir, sid := range ids {
		s, want := got[sid], claudeEnv+"="+filepath.Join(e.home, dir)
		if dir == ".claude" {
			want = ""
		}
		if s.Env != want || s.Running != (dir == ".claude-work") {
			t.Errorf("%s = %+v", dir, s)
		}
		if said := d.talks.said(s); len(said) != 1 || said[0].text != "說 "+sid {
			t.Errorf("%s 說過 %v", dir, said)
		}
	}
	work := got[ids[".claude-profiles/a"]]
	extra := filepath.Join(e.home, ".claude-profiles/a/file-history", work.ID)
	must(t, os.MkdirAll(extra, 0o755))
	must(t, h.remove(work))
	if isDir(extra) || len(h.Load()) != len(ids)-1 {
		t.Error("沒刪乾淨")
	}

	// 平常用的改成別的資料夾：預設那個要拿掉變數，不是指過去
	t.Setenv(claudeEnv, filepath.Join(e.home, ".claude-work")+string(filepath.Separator))
	got = byID(NewHub(e.home).Load())
	if a, b := got[ids[".claude-work"]].Env, got[ids[".claude"]].Env; a != "" || b != claudeEnv+"=" {
		t.Errorf("現在用的 %q，預設的 %q", a, b)
	}
	if env := withEnv(claudeEnv + "="); slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, claudeEnv) }) || len(env) == 0 {
		t.Error("變數還在")
	}
	if env := withEnv(claudeEnv + "=/x"); env[len(env)-1] != claudeEnv+"=/x" {
		t.Error("沒有換過去")
	}
}

// codex 在 Windows 記的資料夾帶著 \\?\，要和程序的目錄對得起來
func TestCodexWindowsDir(t *testing.T) {
	e := newEnv(t)
	execDB(t, filepath.Join(e.home, ".codex/state_5.sqlite"),
		"create table threads (id text primary key,cwd,title,name,first_user_message,source,archived,updated_at,updated_at_ms,rollout_path)",
		`insert into threads values ('a','\\?\C:\w','a',null,'','cli',0,10,0,''),('b','\\?\UNC\wsl\w','b',null,'','cli',0,10,0,'')`)
	must(t, e.hub.SetName("codex:a", "甲"))
	e.hub.tool("codex").(*codexTool).procs = func() []codexProc { return []codexProc{{cwd: `C:\w`, start: time.Unix(0, 0)}} }
	for _, scope := range []loadScope{namedSessions, browseSessions} {
		e.hub.load(scope, true)
		if a := byID(e.hub.Sessions)["a"]; a.Cwd != `C:\w` || !a.Running {
			t.Errorf("範圍 %d：%+v", scope, a)
		}
	}
	if b := byID(e.hub.Sessions)["b"]; b.Cwd != `\\wsl\w` {
		t.Errorf("網路資料夾 %q", b.Cwd)
	}
}

// 開第二個帳號時常把整個資料夾複製過去，同一段就有兩份
func TestCopiedFolder(t *testing.T) {
	e := newEnv(t)
	const sid = "00000000-0000-0000-0000-000000000001"
	row := m{"type": "user", "cwd": e.cwd, "entrypoint": "cli", "message": m{"content": "x"}}
	main := filepath.Join(e.home, ".claude/projects/-proj", sid+".jsonl")
	work := filepath.Join(e.home, ".claude-work/projects/-proj", sid+".jsonl")
	backup := filepath.Join(e.home, ".claude-profiles/backup/projects/-proj", sid+".jsonl")
	writeJSONL(t, backup, row)
	writeJSONL(t, main, row)
	writeJSONL(t, work, row)
	must(t, os.Chtimes(main, time.Unix(1, 0), time.Unix(1, 0))) // 複製出來的時間比較新
	one := func() Session {
		ss := NewHub(e.home).Load()
		if len(ss) != 1 {
			t.Fatalf("列出 %d 段", len(ss))
		}
		return ss[0]
	}
	if s := one(); s.Path != main || s.Env != "" {
		t.Errorf("一樣的用了 %s（%s）", s.Path, s.Env)
	}
	writeJSONL(t, work, row, row)
	s := one()
	if s.Path != work {
		t.Errorf("在新帳號接著聊過的用了 %s", s.Path)
	}
	first := m{"sessionId": sid, "timestamp": 1000, "display": "第一句"}
	writeJSONL(t, filepath.Join(e.home, ".claude/history.jsonl"), first)
	writeJSONL(t, filepath.Join(e.home, ".claude-work/history.jsonl"), first,
		m{"sessionId": sid, "timestamp": 2000, "display": "換帳號後的訊息"})
	d := newDesk(NewHub(e.home))
	defer d.hub.Close()
	d.search("換帳號")
	if len(d.found) != 1 || d.found[0].when.UnixMilli() != 2000 {
		t.Error("搜尋和時間沒有使用接續後的歷史")
	}
	must(t, NewHub(e.home).remove(s))
	if _, err := os.Stat(backup); err != nil {
		t.Error("刪除對話動到了備份", err)
	}
	if n := len(NewHub(e.home).Load()); n != 0 {
		t.Errorf("刪掉後還有 %d 段", n)
	}
}

func TestCodexFolders(t *testing.T) {
	e := newEnv(t)
	add := func(dir string, ids ...string) { // "資料夾/id" 是對話檔在別的資料夾的
		must(t, os.MkdirAll(filepath.Join(e.home, dir, "sessions"), 0o755))
		sqls := []string{"create table threads (id text primary key,cwd,title,name,first_user_message,source,archived,updated_at,updated_at_ms,rollout_path)"}
		for _, id := range ids {
			at, id, ok := strings.Cut(id, "/")
			if !ok {
				at, id = dir, at
			}
			p := filepath.Join(e.home, at, "sessions", id+".jsonl")
			writeJSONL(t, p, m{})
			sqls = append(sqls, fmt.Sprintf("insert into threads values ('%s','/w','%s',null,'','cli',0,10,0,'%s')", id, id, p))
		}
		execDB(t, filepath.Join(e.home, dir, "state_5.sqlite"), sqls...)
	}
	add(".codex", "main", ".codex-work/shared")
	add(".codex-work", "work", ".codex/main") // main 是複製資料夾時帶過來的
	listed := func() string {
		h := NewHub(e.home)
		defer h.Close()
		var out []string
		for _, s := range h.Load() {
			out = append(out, s.ID+" "+strings.TrimPrefix(filepath.ToSlash(s.Env), codexEnv+"="+filepath.ToSlash(e.home)))
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}
	if got := listed(); got != "main ,shared /.codex-work,work /.codex-work" {
		t.Errorf("兩個資料夾：%s", got)
	}
	h := NewHub(e.home)
	if s := byID(h.Load())["main"]; len(s.Copies) != 0 {
		t.Errorf("同一個對話檔算成兩份：%+v", s.Copies)
	}
	defer h.Close()
	// 帳號資料夾借用主要的資料庫，不能列兩次；codex 也是設定檔優先於環境變數
	must(t, os.WriteFile(filepath.Join(e.home, ".codex-work/config.toml"), []byte("model = \"x\"\nsqlite_home = \"~/.codex\"\n"), 0o644))
	if got := listed(); got != "main ,shared /.codex-work" {
		t.Errorf("sqlite_home：%s", got)
	}
	must(t, os.Remove(filepath.Join(e.home, ".codex-work/config.toml")))
	t.Setenv(codexEnv, filepath.Join(e.home, ".codex-work"))
	t.Setenv("CODEX_SQLITE_HOME", filepath.Join(e.home, ".codex"))
	if got := listed(); got != "main CODEX_HOME=,shared " {
		t.Errorf("CODEX_SQLITE_HOME：%s", got)
	}

	t.Setenv(codexEnv, "")
	t.Setenv("CODEX_SQLITE_HOME", "")
	execDB(t, filepath.Join(e.home, ".codex/state_5.sqlite"), "delete from threads where id='main'")
	must(t, os.Remove(filepath.Join(e.home, ".codex/sessions/main.jsonl")))
	if _, ok := byID(h.Load())["main"]; ok {
		t.Error("重讀時從另一份資料庫的快取復活了 main")
	}
	if got := listed(); got != "shared /.codex-work,work /.codex-work" {
		t.Errorf("刪掉 main 後：%s", got)
	}
}

func TestCodexRunningAcrossFolders(t *testing.T) {
	e := newEnv(t)
	for i, dir := range []string{".codex", ".codex-work"} {
		must(t, os.MkdirAll(filepath.Join(e.home, dir, "sessions"), 0o755))
		execDB(t, filepath.Join(e.home, dir, "state_5.sqlite"),
			"create table threads (id text primary key,cwd,title,name,first_user_message,source,archived,updated_at,updated_at_ms,rollout_path)",
			fmt.Sprintf("insert into threads values ('x%d','/p','t',null,'','cli',0,%d,0,'')", i, 100+i))
	}
	h := NewHub(e.home)
	defer h.Close()
	must(t, h.SetName("codex:x0", "甲"))
	must(t, h.SetName("codex:x1", "乙"))
	p := codexProc{cwd: "/p", start: time.Unix(90, 0)}
	h.tool("codex").(*codexTool).procs = func() []codexProc { return []codexProc{p} }
	for _, scope := range []loadScope{namedSessions, manualSessions, browseSessions, exportSessions} {
		for _, id := range []string{"x0", "x1"} {
			p.args = []string{"codex"}
			if id == "x0" {
				p.args = append(p.args, "resume", id)
			}
			h.load(scope, true)
			by := byID(h.Sessions)
			if !by[id].Running || by["x0"].Running == by["x1"].Running {
				t.Errorf("範圍 %d，應只有 %s 在執行：%+v", scope, id, by)
			}
		}
	}
}
