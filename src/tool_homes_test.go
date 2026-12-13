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
