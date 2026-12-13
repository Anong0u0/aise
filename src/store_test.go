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
	} {
		must(t, os.WriteFile(path, []byte(broken), 0o600))
		if err := change(); err == nil || !strings.Contains(err.Error(), path) || readFile(t, path) != broken {
			t.Errorf("%s：err=%v\n%s", path, err, readFile(t, path))
		}
		if NewHub(e.home).err == nil {
			t.Errorf("%s 壞了還照常打開", path)
		}
		if path == e.hub.namesPath() {
			if e.hub.Load(); e.hub.names["codex:a"] != "甲" {
				t.Error("開著的時候壞掉，名字不見了")
			}
		}
		must(t, os.Remove(path))
	}
}
