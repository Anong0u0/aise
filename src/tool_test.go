package src

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

type env struct {
	t    *testing.T
	home string
	cwd  string
	hub  *Hub
}

func newEnv(t *testing.T) *env {
	for _, name := range []string{claudeEnv, codexEnv, "CODEX_SQLITE_HOME"} { // 從 codex、claude 裡跑測試時可能有
		t.Setenv(name, "")
	}
	home := realPath(t.TempDir()) // macOS 的是連結，Windows 的可能是短檔名
	cwd := filepath.Join(home, "proj")
	must(t, os.MkdirAll(cwd, 0o755))
	hub := NewHub(home)
	t.Cleanup(hub.Close)
	return &env{t, home, cwd, hub}
}

// TestMain 讓測試程式自己扮演假的指令：fakeCLI 把它複製成別的名字，AISE_FAKE 是要演什麼。這樣三個平台都能跑
func TestMain(m *testing.M) {
	switch os.Getenv("AISE_FAKE") {
	case "":
		if runtime.GOOS == "windows" {
			os.Setenv("AISE_CLIPBOARD", "terminal")
		}
		os.Exit(m.Run())
	case "acp":
		playACP()
	case "cwd":
		self, _ := os.Executable()
		cwd, _ := os.Getwd()
		os.WriteFile(self+".log", []byte(cwd+"\n"+strings.Join(os.Args[1:], " ")), 0644)
	case "log":
		self, _ := os.Executable()
		os.WriteFile(self+".log", []byte(strings.Join(os.Args[1:], " ")), 0o644)
	case "hold":
		if f, err := os.Open(os.Args[1]); err == nil && lockFile(f) == nil {
			time.Sleep(30 * time.Second)
		}
	}
}

// fakeCLI 在 PATH 最前面放一個假的指令，回傳它的位置
func (e *env) fakeCLI(name, play string) string {
	self, err := os.Executable()
	must(e.t, err)
	dir := filepath.Join(e.home, "bin")
	must(e.t, os.MkdirAll(dir, 0o755))
	p := filepath.Join(dir, name)
	if runtime.GOOS == "windows" {
		p += ".exe"
	}
	if _, err := os.Stat(p); err != nil {
		b, err := os.ReadFile(self)
		must(e.t, err)
		must(e.t, os.WriteFile(p, b, 0o755))
	}
	e.t.Setenv("AISE_FAKE", play)
	e.t.Setenv("PATH", dir)
	return p
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func writeJSONL(t *testing.T, path string, rows ...any) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	var b bytes.Buffer
	for _, r := range rows {
		line, ok := r.(string) // 原樣寫入，保留 claude 的欄位順序
		if !ok {
			raw, err := json.Marshal(r)
			must(t, err)
			line = string(raw)
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	must(t, os.WriteFile(path, b.Bytes(), 0o644))
}

type m = map[string]any

func (e *env) claude(sid, entry string, extra ...any) string {
	p := filepath.Join(e.home, ".claude/projects/-proj", sid+".jsonl")
	rows := []any{
		m{"type": "mode", "mode": "normal", "sessionId": sid},
		m{"type": "user", "isMeta": true, "cwd": e.cwd, "entrypoint": entry,
			"message": m{"role": "user", "content": "<local-command-caveat>x"}},
		m{"type": "user", "cwd": e.cwd, "entrypoint": entry,
			"message": m{"role": "user", "content": []any{m{"type": "text", "text": "修好登入"}}}},
	}
	writeJSONL(e.t, p, append(rows, extra...)...)
	return p
}

func byID(ss []Session) map[string]Session {
	out := map[string]Session{}
	for _, s := range ss {
		out[s.ID] = s
	}
	return out
}

func TestClaudeParse(t *testing.T) {
	e := newEnv(t)
	e.claude("a1", "cli",
		`{"type":"ai-title","aiTitle":"登入修正","sessionId":"a1"}`,
		`{"type":"custom-title","customTitle":"舊名","sessionId":"a1"}`,
		`{"type":"custom-title","customTitle":"我的名","sessionId":"a1"}`)
	programs := []string{"sdk-cli", "sdk-ts", "sdk-py"}
	for _, entry := range programs {
		e.claude(entry, entry)
	}
	// 第一句就被 aise hook 攔下的 session：transcript 只有中繼資料，靠 names.json 的名字列出
	writeJSONL(t, filepath.Join(e.home, ".claude/projects/-proj/c3.jsonl"), m{"type": "queue-operation"})
	writeJSONL(t, filepath.Join(e.home, ".claude/projects/-proj/d4.jsonl"), m{"type": "queue-operation"})
	must(t, e.hub.SetName("claude:c3", "只有名字"))
	got := byID(e.hub.Load())
	if _, ok := got["c3"]; !ok {
		t.Fatal("named session without messages not listed")
	}
	if _, ok := got["d4"]; ok {
		t.Fatal("empty unnamed session listed")
	}
	a := got["a1"]
	if a.Tool != "claude" || a.Cwd != e.cwd || a.Name != "我的名" || a.Title != "登入修正" || a.First != "修好登入" || a.Auto {
		t.Fatalf("a1 = %+v", a)
	}
	for _, entry := range programs {
		if !got[entry].Auto {
			t.Errorf("%s session should be auto", entry)
		}
	}
}

// 在 claude 裡打 /cd 搬走的對話，接續要開在最後搬到的地方
func TestClaudeRelocated(t *testing.T) {
	e := newEnv(t)
	p := e.claude("a1", "cli", `{"type":"relocated","sessionId":"a1","relocatedCwd":"/w/one"}`)
	if got := e.hub.Load()[0].Cwd; got != "/w/one" {
		t.Fatalf("cwd = %q", got)
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	must(t, err)
	fmt.Fprintln(f, `{"type":"user","cwd":"/w/two/src","message":{"content":"後續"}}`)
	fmt.Fprintln(f, `{"type":"relocated","relocatedCwd":"/w/two","sessionId":"a1"}`)
	f.Close()
	if got := NewHub(e.home).Load()[0].Cwd; got != "/w/two" {
		t.Fatalf("cwd after second move = %q", got)
	}
}

func TestClaudeCacheRefreshesChangedFile(t *testing.T) {
	e := newEnv(t)
	p := e.claude("a1", "cli")
	if n := e.hub.Load()[0].Name; n != "" {
		t.Fatalf("name = %q", n)
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	must(t, err)
	fmt.Fprintln(f, `{"type":"custom-title","customTitle":"後改","sessionId":"a1"}`)
	f.Close()
	if n := NewHub(e.home).Load()[0].Name; n != "後改" {
		t.Fatalf("name after append = %q", n)
	}
	// 只掃新增部分：之前的名字要留著；寫到一半的行等寫完再讀
	appendRaw := func(s string) {
		f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
		must(t, err)
		f.WriteString(s)
		f.Close()
	}
	appendRaw(`{"type":"user","message":{"content":"後續"}}` + "\n" + `{"type":"custom-title","customTitle":"再`)
	if n := NewHub(e.home).Load()[0].Name; n != "後改" {
		t.Fatalf("name with partial line = %q", n)
	}
	appendRaw(`改","sessionId":"a1"}` + "\n")
	if n := NewHub(e.home).Load()[0].Name; n != "再改" {
		t.Fatalf("name after line completed = %q", n)
	}
}

func TestClaudeRunning(t *testing.T) {
	e := newEnv(t)
	e.claude("a1", "cli")
	e.claude("a2", "cli")
	dir := filepath.Join(e.home, ".claude/sessions")
	writeJSONL(t, filepath.Join(dir, fmt.Sprint(os.Getpid())+".json"), m{"pid": os.Getpid(), "sessionId": "a1"})
	writeJSONL(t, filepath.Join(dir, "999999999.json"), m{"pid": 999999999, "sessionId": "a2"})
	got := byID(e.hub.Load())
	if !got["a1"].Running || got["a2"].Running {
		t.Fatalf("running a1=%v a2=%v", got["a1"].Running, got["a2"].Running)
	}
}

func TestRenameClaudeAppendsCustomTitle(t *testing.T) {
	e := newEnv(t)
	p := e.claude("a1", "cli")
	must(t, e.hub.Rename(e.hub.Load()[0], "新名字"))
	lines := strings.Split(strings.TrimSpace(readFile(t, p)), "\n")
	if last := lines[len(lines)-1]; last != `{"type":"custom-title","customTitle":"新名字","sessionId":"a1"}` {
		t.Fatalf("last line = %s", last)
	}
	if n := NewHub(e.home).Load()[0].Name; n != "新名字" {
		t.Fatalf("reloaded name = %q", n)
	}
}

func readFile(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	must(t, err)
	return string(b)
}

func execDB(t *testing.T, path string, stmts ...string) {
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	db, err := sql.Open("sqlite", path)
	must(t, err)
	defer db.Close()
	for _, s := range stmts {
		_, err := db.Exec(s)
		must(t, err)
	}
}

func TestCodexParseAndLock(t *testing.T) {
	e := newEnv(t)
	execDB(t, filepath.Join(e.home, ".codex/state_5.sqlite"),
		"create table threads (id, cwd, title, name, first_user_message, source, archived, updated_at, updated_at_ms, rollout_path)",
		fmt.Sprintf(`insert into threads values
			('x1','%[1]s','第一句','自動名','第一句','cli',0,1796928542,1796928542351,''),
			('x2','%[1]s','t',null,'t','exec',0,1,null,''),
			('x3','%[1]s','t',null,'t','cli',1,1,1000,'')`, e.cwd))
	// 一個 codex 以 resume x1 開著；一個新 session 在 cwd 開著，但還沒有 thread 在它啟動後更新(x2 是舊的)
	e.hub.tool("codex").(*codexTool).procs = func() []codexProc {
		return []codexProc{
			{args: []string{"codex", "-p", "openai", "resume", "x1"}, cwd: "/elsewhere", start: time.Unix(0, 0)},
			{args: []string{"codex"}, cwd: e.cwd, start: time.Unix(100, 0)},
		}
	}
	got := byID(e.hub.Load())
	if _, ok := got["x3"]; ok {
		t.Fatal("archived thread listed")
	}
	x1, x2 := got["x1"], got["x2"]
	if x1.Tool != "codex" || x1.Name != "" || x1.Title != "自動名" || x1.First != "第一句" || x1.Auto || !x1.Running ||
		x1.Updated.UnixMilli() != 1796928542351 {
		t.Fatalf("x1 = %+v", x1)
	}
	if !x2.Auto || x2.Running || x2.Updated.Unix() != 1 {
		t.Fatalf("x2 = %+v", x2)
	}
	// 新 session 送出第一句後：同目錄、啟動後更新的 thread 算執行中
	ss := []Session{{ID: "old", Cwd: "/p", Updated: time.Unix(50, 0)}, {ID: "new", Cwd: "/p", Updated: time.Unix(150, 0)},
		{ID: "other", Cwd: "/q", Updated: time.Unix(200, 0)}}
	markCodexRunning(newProjectPaths(), ss, []codexProc{{args: []string{"codex"}, cwd: "/p", start: time.Unix(100, 0)}})
	if ss[0].Running || !ss[1].Running || ss[2].Running {
		t.Fatalf("by cwd: %+v", ss)
	}
}

func TestCodexWithoutNames(t *testing.T) {
	e := newEnv(t)
	execDB(t, filepath.Join(e.home, ".codex/state_5.sqlite"),
		"create table threads (id, cwd, title, first_user_message, source, archived, updated_at, updated_at_ms, rollout_path)",
		"insert into threads values ('x1','/','標題','第一句','cli',0,1,1000,'')")
	for _, scope := range []loadScope{manualSessions, browseSessions, exportSessions} {
		e.hub.load(scope, true)
		if ss := e.hub.Sessions; len(ss) != 1 || ss[0].Title != "標題" {
			t.Fatalf("scope %d：%+v", scope, ss)
		}
	}
}

// 讀不到的要說出來，不能和沒有對話一樣
func TestUnreadable(t *testing.T) {
	const table = "create table threads (id, cwd, title, name, first_user_message, source, archived, updated_at, updated_at_ms, rollout_path)"
	const row = "insert into threads values ('x1','/','標題',null,'第一句','cli',0,1,1000,'')"
	codex := func(e *env, name string) string {
		must(t, os.MkdirAll(filepath.Join(e.home, ".codex/sessions"), 0o755))
		return filepath.Join(e.home, ".codex", name)
	}
	for name, tc := range map[string]struct {
		set    func(e *env)
		listed int
		want   string
	}{
		"沒用過": {func(e *env) {}, 0, ""},
		"換了編號": {func(e *env) {
			execDB(t, codex(e, "state_5.sqlite"), table)
			execDB(t, codex(e, "state_10.sqlite"), table, row)
		}, 1, ""},
		"資料庫不見": {func(e *env) { codex(e, "") }, 0, "state_5.sqlite"},
		"資料庫壞掉": {func(e *env) {
			must(t, os.WriteFile(codex(e, "state_5.sqlite"), []byte(strings.Repeat("x", 4096)), 0o644))
		}, 0, "not a database"},
		"欄位改名": {func(e *env) { execDB(t, codex(e, "state_5.sqlite"), strings.Replace(table, "source", "origin", 1)) }, 0, "no such column: source"},
		"內容換型別": {func(e *env) {
			execDB(t, codex(e, "state_5.sqlite"), table, strings.Replace(row, "0,1,", "0,'2026-12-22',", 1))
		}, 0, "codex 有對話讀不到"},
		"agy": {func(e *env) {
			p := filepath.Join(e.home, ".gemini/antigravity-cli/conversation_summaries.db")
			execDB(t, p, "create table conversation_summaries (conversation_id)")
		}, 0, "agy 有對話讀不到"},
		"claude 檔案": {func(e *env) {
			e.claude("11111111-1111-1111-1111-111111111111", "cli")
			must(t, os.Chmod(e.claude("22222222-2222-2222-2222-222222222222", "cli"), 0o000))
		}, 1, "claude 有對話讀不到"},
		"claude 資料夾": {func(e *env) {
			e.claude("11111111-1111-1111-1111-111111111111", "cli")
			dir := filepath.Join(e.home, ".claude/projects/-other")
			must(t, os.MkdirAll(dir, 0o000))
			t.Cleanup(func() { os.Chmod(dir, 0o755) })
		}, 1, "claude 有對話讀不到"},
	} {
		t.Run(name, func(t *testing.T) {
			if strings.HasPrefix(name, "claude") && (runtime.GOOS == "windows" || os.Getuid() == 0) {
				t.Skip("這裡的權限擋不住讀取")
			}
			e := newEnv(t)
			tc.set(e)
			e.hub.Close()
			e.hub = NewHub(e.home) // 資料庫檔名在開啟時決定
			t.Cleanup(e.hub.Close)
			d := newDesk(e.hub)
			d.resize(120, 40)
			press(d, "u")
			note := e.hub.unreadNote("")
			if len(e.hub.Sessions) != tc.listed || (note == "") != (tc.want == "") {
				t.Fatalf("列出 %d 段，%q", len(e.hub.Sessions), note)
			}
			if tc.want == "" {
				return
			}
			if !strings.Contains(note, tc.want) {
				t.Errorf("沒說原因：%q", note)
			}
			if got := screen(d); !strings.Contains(got, "有對話讀不到") || strings.Contains(got, "沒有對話") {
				t.Errorf("畫面沒說讀不到：\n%s", got)
			}
			if tc.listed == 0 {
				return
			}
			press(d, "j")
			d.reread()
			if strings.Contains(screen(d), "有對話讀不到") {
				t.Error("同一個原因不該每次重讀都再說")
			}
			press(d, "r")
			if !strings.Contains(screen(d), "有對話讀不到") {
				t.Error("手動重讀應該再說一次")
			}
		})
	}
}

// source 寫 vscode 的，有自己在編輯器裡開的，也有別的程式派的工
func TestCodexAuto(t *testing.T) {
	e := newEnv(t)
	insert := []string{"create table threads (id, cwd, title, name, first_user_message, source, archived, updated_at, updated_at_ms, rollout_path)"}
	for id, from := range map[string][2]string{"editor": {"vscode", "codex_vscode"}, "terminal": {"vscode", "codex-tui"}, "sent": {"vscode", "Claude Code"},
		"child": {`{"subagent":{"thread_spawn":{}}}`, "codex-tui"}} {
		path := filepath.Join(e.home, id+".jsonl")
		writeJSONL(t, path, `{"type":"session_meta","payload":{"id":"`+id+`","originator":"`+from[1]+`"}}`)
		insert = append(insert, fmt.Sprintf("insert into threads values ('%s','/','t',null,'t','%s',0,1,0,'%s')", id, from[0], path))
	}
	insert = append(insert, "insert into threads values ('lost','/','t',null,'t','vscode',0,1,0,'/no/such/file')")
	execDB(t, filepath.Join(e.home, ".codex/state_5.sqlite"), insert...)
	for _, scope := range []loadScope{manualSessions, browseSessions} {
		e.hub.load(scope, true)
		var manual []string
		for _, s := range e.hub.Sessions {
			if !s.Auto {
				manual = append(manual, s.ID)
			}
		}
		slices.Sort(manual)
		if got := strings.Join(manual, ","); got != "editor,lost,terminal" {
			t.Fatalf("scope %d：手動開的 = %s", scope, got)
		}
	}
}

// fileURI 是 agy 記資料夾的寫法，Windows 的磁碟代號前面也有一個 /
func fileURI(p string) string {
	return (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(p), "/")}).String()
}

func TestAgyParse(t *testing.T) {
	e := newEnv(t)
	uri := fileURI(e.cwd)
	execDB(t, filepath.Join(e.home, ".gemini/antigravity-cli/conversation_summaries.db"),
		// 型別照真實 schema：datetime 欄位會被 driver 轉成 time.Time
		"create table conversation_summaries (conversation_id text, title text, preview text, last_modified_time datetime, last_user_input_time datetime, workspace_uris text, nesting_depth integer)",
		fmt.Sprintf(`insert into conversation_summaries values
			('g1','標題','預覽','2026-11-30 08:47:33.068681014+00:00','0001-01-01 00:00:00+00:00','["%s"]',0),
			('g2','','子','0001-01-01 00:00:00+00:00','2026-11-30 08:00:00+00:00','[]',1)`, uri))
	got := byID(e.hub.Load())
	g1, g2 := got["g1"], got["g2"]
	if g1.Tool != "agy" || g1.Cwd != e.cwd || g1.Title != "標題" || g1.First != "預覽" || g1.Auto ||
		g1.Updated.UnixMicro() != 1796028453068681 {
		t.Fatalf("g1 = %+v", g1)
	}
	if !g2.Auto || g2.Title != "子" || g2.Updated.Unix() != 1796025600 {
		t.Fatalf("g2 = %+v", g2)
	}
}

// 在別的目錄接續過的 agy 對話，接續要開在最後說話的地方
func TestAgyMoved(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.home, ".gemini/antigravity-cli")
	old, moved := filepath.Join(e.home, "old"), filepath.Join(e.home, "new")
	execDB(t, filepath.Join(dir, "conversation_summaries.db"),
		"create table conversation_summaries (conversation_id text, title text, preview text, last_modified_time datetime, last_user_input_time datetime, workspace_uris text, nesting_depth integer)",
		fmt.Sprintf(`insert into conversation_summaries values
			('g1','a','','2026-11-30 08:47:33+00:00','0001-01-01 00:00:00+00:00','["%[1]s"]',0),
			('g2','b','','2026-11-30 08:47:33+00:00','0001-01-01 00:00:00+00:00','["%[1]s"]',0)`, fileURI(old)))
	writeJSONL(t, filepath.Join(dir, "history.jsonl"),
		m{"display": "還沒有對話", "workspace": "/w/x"},
		m{"conversationId": "g1", "workspace": old},
		m{"conversationId": "g1", "workspace": moved})
	got := byID(e.hub.Load())
	if got["g1"].Cwd != moved || got["g2"].Cwd != old {
		t.Fatalf("g1 = %q, g2 = %q", got["g1"].Cwd, got["g2"].Cwd)
	}
}

func TestConfig(t *testing.T) {
	e := newEnv(t)
	if c, err := readConfig(e.home); err != nil || c.Resume != nil {
		t.Fatalf("no file: %+v, %v", c, err)
	}
	path := filepath.Join(e.home, ".config/aise/config.json")
	writeJSONL(t, path, `{"lang": "en", "resume": {"claude": ["fake-claude", ""]}}`)
	if c, err := readConfig(e.home); err != nil || c.Lang != "en" || len(c.Resume["claude"]) != 2 {
		t.Fatalf("config = %+v, %v", c, err)
	}
	writeJSONL(t, path, `{"lang": `)
	if _, err := readConfig(e.home); err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("broken file: %v", err)
	}
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "zh_TW.UTF-8")
	if runtime.GOOS != "windows" && wantEnglish("") || wantEnglish("zh") || !wantEnglish("en") {
		t.Fatal("language from config or system")
	}
}

func TestNamesResumeMatch(t *testing.T) {
	e := newEnv(t)
	s := Session{Tool: "codex", ID: "x1", Cwd: e.cwd, Title: "自動名", First: "第一句", Updated: time.Unix(1, 0)}
	must(t, e.hub.Rename(s, "接續重構"))
	var names map[string]string
	must(t, json.Unmarshal([]byte(readFile(t, filepath.Join(e.home, ".local/share/aise/names.json"))), &names))
	if len(names) != 1 || names["codex:x1"] != "接續重構" || e.hub.DisplayName(s) != "接續重構" {
		t.Fatalf("names = %v", names)
	}
	must(t, e.hub.Rename(s, ""))
	if e.hub.DisplayName(s) != "" {
		t.Fatal("cleared name still shown")
	}
	e.hub.conf.Resume = map[string][]string{"codex": {"fake-codex", ""}}
	want := map[string]string{
		"claude": "claude --resume x1",
		"codex":  "fake-codex  resume x1 -C .", // 設定檔寫的開頭
		"agy":    "agy --conversation x1",
	}
	for tool, w := range want {
		if got := strings.Join(e.hub.resumeArgv(Session{Tool: tool, ID: "x1", Cwd: "/w"}), " "); got != w {
			t.Errorf("%s argv = %q", tool, got)
		}
	}
	s2 := Session{Tool: "claude", ID: "abc123", Cwd: "/w/web-api", Title: "登入修正", First: "修好登入"}
	e.hub.names["claude:abc123"] = "週五進度"
	for _, q := range []string{"週五", "web-", "修好", "abc1", "claude 登入", "CLAUDE"} {
		if (&convo{s: s2, name: e.hub.DisplayName(s2)}).hit(searchTerms(q)) == noHit {
			t.Errorf("no match %q", q)
		}
	}
	if (&convo{s: s2, name: e.hub.DisplayName(s2)}).hit(searchTerms("codex")) != noHit {
		t.Error("matched codex")
	}
}

func runHook(t *testing.T, e *env, tool string, in m) (int, string) {
	b, _ := json.Marshal(in)
	var stdout, stderr bytes.Buffer
	code := Hook(e.home, tool, bytes.NewReader(b), &stdout, &stderr)
	return code, stdout.String() + stderr.String()
}

func TestHook(t *testing.T) {
	e := newEnv(t)
	p := e.claude("a1", "cli")
	code, msg := runHook(t, e, "claude", m{"session_id": "a1", "transcript_path": p, "prompt": "aise 修登入 bug "})
	if code != 2 || !strings.Contains(msg, "修登入 bug") {
		t.Fatalf("set: code=%d msg=%q", code, msg)
	}
	if !strings.Contains(readFile(t, p), `"customTitle":"修登入 bug"`) {
		t.Fatal("claude custom-title not appended")
	}
	code, msg = runHook(t, e, "claude", m{"session_id": "a1", "transcript_path": p, "prompt": "  aise\n"})
	if code != 2 || !strings.Contains(msg, "修登入 bug") || !strings.Contains(msg, "ID  a1") {
		t.Fatalf("show: code=%d msg=%q", code, msg)
	}
	code, msg = runHook(t, e, "claude", m{"session_id": "new", "transcript_path": filepath.Join(e.home, "missing.jsonl"), "prompt": "aise 第一句就命名"})
	if code != 2 || !strings.Contains(msg, "已命名") || NewHub(e.home).names["claude:new"] != "第一句就命名" {
		t.Fatalf("first prompt: code=%d msg=%q", code, msg)
	}
	for _, prompt := range []string{"aisex 測試", "請 aise 測試", "AISE 測試", "", "aise 的 TUI 有 bug\n請看 tui.go"} {
		if code, msg := runHook(t, e, "codex", m{"session_id": "x9", "prompt": prompt}); code != 0 || msg != "" {
			t.Errorf("prompt %q: code=%d msg=%q", prompt, code, msg)
		}
	}
	code, _ = runHook(t, e, "codex", m{"session_id": "x9", "prompt": "aise 第二個"})
	if code != 2 || NewHub(e.home).names["codex:x9"] != "第二個" {
		t.Fatalf("codex: %d %v", code, NewHub(e.home).names)
	}
	if code, msg := runHook(t, e, "codex", m{"session_id": "x2", "prompt": "aise"}); code != 2 || !strings.Contains(msg, "ID  x2") {
		t.Fatalf("unnamed: %d %q", code, msg)
	}
	if code, msg := runHook(t, e, "pi", m{"session_id": "p9", "session_name": "用 /name 取的", "prompt": "aise"}); code != 2 || !strings.Contains(msg, "用 /name 取的") {
		t.Fatalf("pi 查名字: %d %q", code, msg)
	}
	if code, msg := runHook(t, e, "pi", m{"session_id": "p9", "prompt": "aise  第四個 "}); code != 2 || msg != "第四個aise: 已命名：第四個\n" || NewHub(e.home).names["pi:p9"] != "第四個" {
		t.Fatalf("pi 命名: %d %q", code, msg)
	}
	names := e.hub.namesPath()
	saved := readFile(t, names)
	must(t, os.WriteFile(names, []byte("{"), 0o600))
	if code, msg := runHook(t, e, "pi", m{"session_id": "p9", "prompt": "aise 存不了"}); code != 2 || !strings.HasPrefix(msg, "aise: 命名失敗") {
		t.Fatalf("pi 命名失敗時不能給名字: %d %q", code, msg)
	}
	must(t, os.WriteFile(names, []byte(saved), 0o600))
	code, msg = runHook(t, e, "agy", m{"hook_event_name": "UserPromptSubmit", "session_id": "g9", "prompt": "aise 第三個"})
	if want := `{"decision":"deny","reason":"aise: 已命名：第三個"}` + "\n"; code != 0 || msg != want || NewHub(e.home).names["agy:g9"] != "第三個" {
		t.Fatalf("agy: %d %q", code, msg)
	}
	if code, msg := runHook(t, e, "agy", m{"session_id": "g9", "prompt": "一般訊息"}); code != 0 || msg != "" {
		t.Fatalf("agy 放行: %d %q", code, msg)
	}
}

func TestAgyRunning(t *testing.T) {
	e := newEnv(t)
	presence := filepath.Join(e.home, "presence")
	must(t, os.MkdirAll(presence, 0o755))
	for _, id := range []string{"g1", "g2"} {
		must(t, os.WriteFile(filepath.Join(presence, id+".lock"), nil, 0o644))
	}
	cmd := exec.Command(e.fakeCLI("agy", "hold"), filepath.Join(presence, "g1.lock"))
	must(t, cmd.Start())
	defer cmd.Wait()
	defer cmd.Process.Kill()
	for i := 0; i < 300 && len(agyRunning(presence)) == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if got := agyRunning(presence); !got["g1"] || got["g2"] {
		t.Fatalf("running = %v", got)
	}
	link := filepath.Join(e.home, "presence-link")
	if os.Symlink(presence, link) == nil {
		if got := agyRunning(link); !got["g1"] || got["g2"] {
			t.Fatalf("symlink running = %v", got)
		}
	}
}

// 執行中的 codex 要認得出參數、目錄和開始的時間，三個平台讀法不同
func TestCodexProcs(t *testing.T) {
	e := newEnv(t)
	lock := filepath.Join(e.home, "lock")
	must(t, os.WriteFile(lock, nil, 0o644))
	cmd := exec.Command(e.fakeCLI("codex", "hold"), lock, "resume", "x1")
	cmd.Dir = e.cwd
	before := time.Now()
	must(t, cmd.Start())
	defer cmd.Wait()
	defer cmd.Process.Kill()
	var got codexProc
	for i := 0; i < 100 && got.cwd == ""; i++ {
		for _, p := range codexProcs() {
			if slices.Contains(p.args, lock) {
				got = p
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got.cwd != e.cwd || !slices.Equal(got.args[1:], []string{lock, "resume", "x1"}) || got.start.Sub(before).Abs() > 2*time.Second {
		t.Fatalf("%+v，應該在 %s", got, e.cwd)
	}
}

// codex、agy 用它們自己的刪除指令
func TestRemoveByCLI(t *testing.T) {
	e := newEnv(t)
	for tool, want := range map[string]string{"codex": "delete --force x1", "agy": "conversations clean --yes x1"} {
		p := e.fakeCLI(tool, "log")
		must(t, e.hub.remove(Session{Tool: tool, ID: "x1"}))
		if got := readFile(t, p+".log"); got != want {
			t.Errorf("%s %s", tool, got)
		}
	}
}

func TestAgyPreInvocation(t *testing.T) {
	e := newEnv(t)
	path := filepath.Join(e.home, "transcript.jsonl")
	input := m{"type": "USER_INPUT", "source": "USER_EXPLICIT"}
	writeJSONL(t, path, input)
	p := m{"hookEventName": "PreInvocation", "conversationId": "root", "rootConversationId": "root",
		"lastUserInput": "aise 新名稱", "transcriptPath": path, "invocationNum": 0}
	call := func(handled, stop bool) {
		t.Helper()
		code, msg := runHook(t, e, "agy", p)
		if code != 0 || handled != (msg != "") {
			t.Fatalf("exit=%d, output=%q", code, msg)
		}
		if !handled {
			return
		}
		var out struct {
			TerminationBehavior string
			InjectSteps         []struct{ ErrorMessage struct{ UserMessage string } }
		}
		must(t, json.Unmarshal([]byte(msg), &out))
		if (out.TerminationBehavior == "terminate") != stop || len(out.InjectSteps) != 1 ||
			!strings.Contains(out.InjectSteps[0].ErrorMessage.UserMessage, "新名稱") {
			t.Fatal(msg)
		}
	}
	p["conversationId"] = "child"
	call(false, false)
	p["conversationId"] = "root"
	call(true, true)
	if NewHub(e.home).names["agy:root"] != "新名稱" {
		t.Fatal("name not saved")
	}
	ack := m{"type": "ERROR_MESSAGE", "source": "SYSTEM_SDK", "error": "aise: 已命名：新名稱"}
	writeJSONL(t, path, input, ack, m{"type": "GENERIC"})
	call(false, false) // 背景工作結束，仍是 invocationNum 0
	p["invocationNum"] = 2
	writeJSONL(t, path, input, ack, input, m{"type": "GENERIC"})
	call(true, false)
	p["lastUserInput"] = "一般訊息"
	call(false, false)
}

func TestAgyRename(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.home, ".gemini/antigravity-cli")
	execDB(t, filepath.Join(dir, "conversation_summaries.db"),
		"create table conversation_summaries (conversation_id text, title text, preview text, last_modified_time datetime, last_user_input_time datetime, workspace_uris text, nesting_depth integer)",
		"insert into conversation_summaries values ('g1','船','','0001-01-01 00:00:00+00:00','0001-01-01 00:00:00+00:00','[]',0),('g2','自動標題','',null,null,'[]',0)")
	history := filepath.Join(dir, "history.jsonl")
	const renamed = 1796000000000
	rename := func(s string) m {
		return m{"type": "slash_command", "conversationId": "g1", "timestamp": renamed, "display": "/rename " + s}
	}
	writeJSONL(t, history, rename("舊名"), rename("船"), m{"conversationId": "g2", "display": "/rename 討論"})
	d := newDesk(e.hub)
	if listed(d) != "g1" || d.cur.name != "船" {
		t.Fatalf("named=%q", listed(d))
	}
	if d.cur.when.UnixMilli() != renamed {
		t.Fatalf("time of /rename before first prompt = %v", d.cur.when)
	}
	writeJSONL(t, history, rename("新 船"), m{"conversationId": "g1", "display": "下一句"})
	d.reread()
	if d.cur.name != "新 船" {
		t.Fatalf("cached name: %q", d.cur.name)
	}
	if _, s := runHook(t, e, "agy", m{"session_id": "g1", "prompt": "aise"}); !strings.Contains(s, "新 船") || !strings.Contains(s, "g1") {
		t.Fatal(s)
	}
	must(t, e.hub.Rename(d.cur.s, "自訂名"))
	d.reread()
	if d.cur.name != "自訂名" {
		t.Fatal(d.cur.name)
	}
	must(t, e.hub.Rename(d.cur.s, ""))
	d.reread()
	if listed(d) != "" {
		t.Fatal("removed name came back")
	}
}
