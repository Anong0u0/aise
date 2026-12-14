package src

import (
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestClaudeFileReplacementAndTruncation(t *testing.T) {
	e := newEnv(t)
	p := e.claude("a", "cli", `{"type":"custom-title","customTitle":"one"}`)
	if got := e.hub.Load()[0].Name; got != "one" {
		t.Fatal(got)
	}
	st, err := os.Stat(p)
	must(t, err)
	tmp := p + ".new"
	must(t, os.WriteFile(tmp, []byte(strings.ReplaceAll(readFile(t, p), "one", "two")), 0644))
	must(t, os.Chtimes(tmp, st.ModTime(), st.ModTime()))
	must(t, os.Rename(tmp, p))
	if got := e.hub.Load()[0].Name; got != "two" && runtime.GOOS != "windows" { // Windows 的檔案資訊沒有 inode
		t.Fatalf("replaced with same size and mtime: %s", got)
	}
	must(t, os.WriteFile(p, []byte(strings.ReplaceAll(readFile(t, p), "two", "six")), 0644))
	if got := NewHub(e.home).Load()[0].Name; got != "six" {
		t.Fatalf("in-place overwrite: %s", got)
	}
	e.claude("a", "cli")
	if got := e.hub.Load()[0].Name; got != "" {
		t.Fatalf("truncated: %s", got)
	}
}
func TestNamedScopeAndExternalRefresh(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.home, ".codex/state_5.sqlite")
	execDB(t, p, "pragma journal_mode=wal", "create table threads (id text primary key,cwd,title,name,first_user_message,source,archived,updated_at,updated_at_ms,rollout_path)",
		"insert into threads values ('x','/same','project',null,'buried token','cli',0,10,0,''),('y','/same','second',null,'first','cli',0,20,0,'')")
	e.hub.tool("codex").(*codexTool).procs = func() []codexProc { return []codexProc{{cwd: "/same", start: time.Unix(0, 0)}} }
	must(t, e.hub.SetName("codex:x", "named"))
	d := newDesk(e.hub)
	if len(d.found) != 1 || d.found[0].s.Running {
		t.Fatal("unnamed newer thread owns running flag", listed(d))
	}
	press(d, "u/buried")
	if len(d.found) != 1 || d.found[0].s.ID != "x" {
		t.Fatal("search first user message", listed(d))
	}
	d.search("")
	d.mode = atList
	execDB(t, p, "update threads set title='external',first_user_message='changed' where id='x'", "update threads set archived=1 where id='y'")
	press(d, "r")
	if len(d.found) != 1 || d.found[0].s.Title != "external" || !d.found[0].s.Running {
		t.Fatal("reload", listed(d))
	}
	press(d, "/changed")
	if len(d.found) != 1 {
		t.Fatal("updated first message missing")
	}
}

func TestCodexSearchKeepsListSnapshotUntilReload(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.home, ".codex/state_5.sqlite")
	execDB(t, p, "pragma journal_mode=wal", "create table threads(id text primary key,cwd,title,name,first_user_message,source,archived,updated_at,updated_at_ms,rollout_path)",
		"insert into threads values ('top','/','top',null,'top','cli',0,30,0,''),('renamed','/','actual one','short name','actual one','cli',0,20,0,''),('archived','/','another title',null,'actual two','cli',0,10,0,'')")
	d := newDesk(e.hub)
	press(d, "u")
	execDB(t, p, "update threads set name=null where id='renamed'", "update threads set archived=1 where id='archived'")
	press(d, "/actual")
	if len(d.found) != 2 || d.found[0].s.Title != "short name" || d.found[0].s.First != "actual one" || d.found[1].s.First != "actual two" {
		t.Fatalf("search before reload: %+v", listed(d))
	}
	press(d, "enter")
	press(d, "r")
	if len(d.found) != 1 || d.found[0].s.ID != "renamed" || d.found[0].s.Title != "actual one" || d.found[0].s.First != "actual one" {
		t.Fatalf("search after reload: %+v", listed(d))
	}
}

func TestUnicodeSubstringParity(t *testing.T) {
	for _, s := range []string{"111A", "AİKΣςß", "Ａ", "工具啟動Go", "aAaAab", "\xffb"} {
		rs := []rune(s)
		for i := range rs {
			for j := i + 1; j <= len(rs); j++ {
				for _, q := range []string{string(rs[i:j]), strings.ToUpper(string(rs[i:j])), string(rs[i:j]) + "X"} {
					term := searchTerms(q)[0]
					if term.contains(s) != strings.Contains(strings.ToLower(s), strings.ToLower(q)) {
						t.Fatalf("%q in %q", q, s)
					}
				}
			}
		}
	}
}

func TestRepeatedCaseInsensitiveTerm(t *testing.T) {
	hay := strings.Repeat("A", 32768)
	term := searchTerms(strings.Repeat("a", 512) + "b")[0]
	if term.contains(hay) || !term.contains(hay+"B") {
		t.Fatal("repeated prefix match")
	}
}

func TestExportTitles(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.home, ".codex/state_5.sqlite")
	execDB(t, p, "create table threads(id text,cwd,title,name,first_user_message,source,archived,updated_at,updated_at_ms,rollout_path)",
		"insert into threads values('empty','/','',NULL,'','cli',0,0,0,'')",
		"insert into threads values('wide','/','"+strings.Repeat("𠮷", 82)+"',NULL,'','cli',0,1,0,'')",
		"insert into threads values('nul','/',('a'||char(0)||'b'),NULL,'','cli',0,2,0,'')")
	full := byID(e.hub.Load())
	e.hub.load(exportSessions, true)
	if len(full) != 3 || len(e.hub.Sessions) != 3 {
		t.Fatal("export lost rows", e.hub.Sessions)
	}
	for _, s := range e.hub.Sessions {
		if clip(s.Title, 80) != clip(full[s.ID].Title, 80) {
			t.Fatalf("%s: %q vs %q", s.ID, s.Title, full[s.ID].Title)
		}
	}
}

func TestBrowseDetailAndDatabaseReplacement(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.home, ".codex/state_5.sqlite")
	schema := "create table threads(id text primary key,cwd,title,name,first_user_message,source,archived,updated_at,updated_at_ms,rollout_path)"
	add := func(file, first string) {
		execDB(t, file, schema, "insert into threads values ('a','/a','one',NULL,'"+first+"','cli',0,11,0,''),('b','/b','two',NULL,'hidden 修好','cli',0,10,0,'')")
	}
	add(p, "first")
	d := newDesk(e.hub)
	press(d, "u")
	if len(d.found) != 2 || d.found[0].s.First != "first" {
		t.Fatal("first selection", listed(d))
	}
	press(d, "j")
	if d.cur.s.First != "hidden 修好" {
		t.Fatal("next selection", listed(d))
	}
	press(d, "/ 修好")
	if len(d.found) != 1 || d.found[0].s.ID != "b" {
		t.Fatal("search after leading space", listed(d))
	}
	if runtime.GOOS == "windows" {
		return // aise 開著的資料庫，Windows 不准別人換掉
	}
	add(p+".new", "after replace")
	must(t, os.Rename(p+".new", p))
	d.mode = atList
	d.search("")
	press(d, "r/after")
	if len(d.found) != 1 || d.found[0].s.First != "after replace" {
		t.Fatal("database replacement", listed(d))
	}
}

func TestClaudeHeadProgress(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.home, ".claude/projects/test/head.jsonl")
	line := `{"type":"queue-operation"}`
	writeJSONL(t, p, strings.Repeat(line+"\n", 398)+line)
	e.hub.Load()
	if e.hub.tool("claude").(*claudeTool).cache[p].HeadLines != 399 {
		t.Fatal("head cursor")
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	must(t, err)
	_, err = f.WriteString(`{"CWD":"/case","ENTRYPOINT":"cli","message":{"content":"kept"},"type":"\u0075ser","padding":"` + strings.Repeat("x", 2048) + `"}` + "\n")
	must(t, err)
	must(t, f.Close())
	got := NewHub(e.home).Load()
	if len(got) != 1 || got[0].First != "kept" || got[0].Cwd != "/case" {
		t.Fatal(got)
	}
}

func TestSQLScopeExpansion(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.home, ".codex/state_5.sqlite")
	execDB(t, p, "create table threads(id text primary key,cwd,title,name,first_user_message,source,archived,updated_at,updated_at_ms,rollout_path)",
		"insert into threads values ('manual','/','m',null,'m','cli',0,1,0,''),('named','/','n',null,'named only','exec',0,2,0,''),('auto','/','a',null,'hidden match','exec',0,3,0,'')")
	must(t, e.hub.SetName("codex:named", "shown"))
	d := newDesk(e.hub)
	check := func(want string) {
		t.Helper()
		if got := listed(d); got != want {
			t.Fatalf("got %s want %s", got, want)
		}
	}
	check("named")
	press(d, "u")
	check("named,manual")
	if len(e.hub.tool("codex").(*codexTool).stores[0].db.rows) != 2 {
		t.Fatal("loaded hidden automation on u", len(e.hub.tool("codex").(*codexTool).stores[0].db.rows))
	}
	press(d, "a")
	check("auto,named,manual")
	press(d, "/hidden")
	check("auto")
	d.mode = atList
	d.search("")
	press(d, "au")
	check("named")
	other := NewHub(e.home)
	must(t, other.Forget("codex:named"))
	must(t, other.SetName("codex:auto", "external"))
	press(d, "r")
	check("auto")
	must(t, other.SetName("codex:manual", "second name"))
	d = newDesk(other)
	t.Cleanup(other.Close)
	check("auto,manual")
}

func TestSQLiteScopeReadIsOneSnapshot(t *testing.T) {
	p := filepath.Join(t.TempDir(), "source.db")
	execDB(t, p, "pragma journal_mode=wal", "create table threads(id text)", "insert into threads values('before')")
	var db sessionDB
	defer db.close()
	must(t, db.beginRead(p))
	version := db.version
	execDB(t, p, "update threads set id='after'")
	var id string
	must(t, db.conn.QueryRowContext(t.Context(), "select id from threads").Scan(&id))
	if id != "before" {
		t.Fatal("scope query saw a newer commit than data_version")
	}
	db.endRead()
	must(t, db.beginRead(p))
	defer db.endRead()
	if db.version == version {
		t.Fatal("external commit not visible to next refresh")
	}
}

func TestSQLiteBusyTimeoutAndPermissions(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.home, ".codex/state_5.sqlite")
	execDB(t, p, "create table threads(id text primary key,cwd,title,name,first_user_message,source,archived,updated_at,updated_at_ms,rollout_path)",
		"insert into threads values('x','/w','t',null,'first','cli',0,10,0,'')")
	lockDB, err := sql.Open("sqlite", p)
	must(t, err)
	defer lockDB.Close()
	conn, err := lockDB.Conn(t.Context())
	must(t, err)
	defer conn.Close()
	_, err = conn.ExecContext(t.Context(), "BEGIN EXCLUSIVE")
	must(t, err)
	_, err = conn.ExecContext(t.Context(), "update threads set title='locked' where id='x'")
	must(t, err)
	done := make(chan struct{})
	go func() {
		defer close(done)
		time.Sleep(80 * time.Millisecond)
		_, _ = conn.ExecContext(t.Context(), "COMMIT")
	}()
	ss := e.hub.Load()
	<-done
	if len(ss) != 1 || ss[0].Title != "locked" {
		t.Fatalf("SQLite busy lock dropped sessions: %+v", ss)
	}

	must(t, e.hub.SetName("codex:x", "私密"))
	if runtime.GOOS != "windows" {
		dirSt, err := os.Stat(filepath.Dir(e.hub.namesPath()))
		must(t, err)
		if dirSt.Mode().Perm() != 0o700 {
			t.Errorf("data dir mode = %o, want 700", dirSt.Mode().Perm())
		}
		for _, f := range []string{e.hub.namesPath(), e.hub.namesPath() + ".lock"} {
			st, err := os.Stat(f)
			must(t, err)
			if st.Mode().Perm() != 0o600 {
				t.Errorf("%s mode = %o, want 600", f, st.Mode().Perm())
			}
		}
	}
}

// 自己存的檔案讀不懂就停下來，不當成空的蓋掉
func TestBrokenSavedFiles(t *testing.T) {
	const broken = "{\n \"codex:a\": \"甲\",\n}"
	e := newEnv(t)
	must(t, e.hub.SetName("codex:a", "甲"))
	for path, change := range map[string]func() error{
		e.hub.namesPath():   func() error { return e.hub.SetName("codex:b", "乙") },
		e.hub.ignoredPath(): func() error { return e.hub.Ignore("codex:b") },
		addedPath(e.home):   func() error { return removeTool(e.home, "qwen") },
	} {
		must(t, os.WriteFile(path, []byte(broken), 0o600))
		if err := change(); err == nil || !strings.Contains(err.Error(), path) || readFile(t, path) != broken {
			t.Errorf("%s：err=%v\n%s", path, err, readFile(t, path))
		}
		if NewHub(e.home).err == nil {
			t.Errorf("%s 壞了還照常打開", path)
		}
		if path == e.hub.namesPath() {
			for _, prompt := range []string{"aise", "aise 乙"} {
				if _, msg := runHook(t, e, "codex", m{"session_id": "a", "prompt": prompt}); !strings.Contains(msg, path) {
					t.Errorf("%s：%s", prompt, msg)
				}
			}
			if e.hub.Load(); e.hub.names["codex:a"] != "甲" {
				t.Error("開著的時候壞掉，名字不見了")
			}
		}
		must(t, os.Remove(path))
	}
}
