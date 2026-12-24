package src

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeACP 在 PATH 放一個支援 ACP 的假工具，三段對話分兩頁給，三段的對話檔各用一種寫法
func (e *env) fakeACP(cli, help string) {
	e.fakeCLI(cli, "acp")
	e.t.Setenv("AISE_FAKE_HELP", help)
	dir := filepath.Join(e.home, "."+cli)
	writeJSONL(e.t, filepath.Join(dir, "a/2026-12-01_s1.jsonl"), m{"type": "session", "id": "s1"},
		m{"type": "message", "timestamp": "2026-12-01T00:00:00Z", "message": m{"role": "user", "content": []any{m{"type": "text", "text": "第一句"}}}},
		m{"type": "message", "timestamp": "2026-12-01T00:01:00Z", "message": m{"role": "assistant", "content": []any{m{"type": "thinking", "thinking": "想"}, m{"type": "text", "text": "好了。要部署嗎？"}}}},
		m{"type": "message", "timestamp": "2026-12-01T00:02:00Z", "message": m{"role": "toolResult", "content": "檔案"}})
	writeJSONL(e.t, filepath.Join(dir, "s2/events.jsonl"), m{"type": "user.message", "timestamp": "2026-12-02T00:00:00Z", "data": m{"content": "第二段"}},
		m{"type": "assistant.message", "timestamp": "2026-12-02T00:01:00Z", "data": m{"content": "先看看", "phase": "commentary"}})
	writeJSONL(e.t, filepath.Join(dir, "a/other.jsonl"), m{"sessionId": "s3", "type": "user", "timestamp": "2026-12-03T00:00:00Z", "message": m{"role": "user", "parts": []any{m{"text": "第三段"}}}},
		m{"type": "assistant", "timestamp": "2026-12-03T00:01:00Z", "message": m{"role": "model", "parts": []any{m{"text": "想", "thought": true}, m{"text": "答"}}}})
}

func playACP() {
	switch {
	case len(os.Args) > 1 && os.Args[1] == "--help":
		fmt.Println(os.Getenv("AISE_FAKE_HELP"))
		os.Exit(1)
	case len(os.Args) < 2 || os.Args[1] != "--acp":
		os.Exit(3)
	}
	fmt.Println("啟動中")
	for in := bufio.NewScanner(os.Stdin); in.Scan(); {
		switch l := in.Text(); {
		case strings.Contains(l, "initialize"):
			fmt.Println(`{"jsonrpc":"2.0","id":1,"result":{"agentCapabilities":{"sessionCapabilities":{"list":{}}}}}`)
		case strings.Contains(l, `"cwd"`): // qwen 只回指定的資料夾
			var ask struct {
				ID     int
				Params struct{ Cwd string }
			}
			json.Unmarshal([]byte(l), &ask)
			b, _ := json.Marshal(m{"jsonrpc": "2.0", "id": ask.ID, "result": m{"sessions": []any{m{"sessionId": "in " + ask.Params.Cwd, "cwd": "/first"}}}})
			fmt.Println(string(b))
		case strings.Contains(l, "cursor"):
			fmt.Println(`{"jsonrpc":"2.0","id":3,"result":{"sessions":[{"sessionId":"s3","cwd":"/w","title":null,"updatedAt":"2026-12-03T00:00:00Z"}]}}`)
		case strings.Contains(l, "session/list"):
			fmt.Println(`{"jsonrpc":"2.0","method":"session/update","params":{}}`)
			fmt.Println(`{"jsonrpc":"2.0","id":2,"result":{"sessions":[{"sessionId":"s1","cwd":"/w","title":"一","updatedAt":"2026-12-01T00:00:00Z"},{"sessionId":"s2","cwd":"/w","title":"二","updatedAt":"2026-12-02T00:00:00Z"},{"sessionId":"s4","cwd":"/w","title":"子代理","updatedAt":"2026-12-02T00:00:00Z","_meta":{"opencode/child-session":{"id":"s4","parentID":"s2"}}}],"nextCursor":"p2"}}`)
		}
	}
}

func TestAddTool(t *testing.T) {
	e := newEnv(t)
	add := func(answer string, args ...string) (string, error) {
		var out bytes.Buffer
		err := addTool(e.home, args[0], args[1:], bufio.NewReader(strings.NewReader(answer)), &out)
		return out.String(), err
	}
	e.fakeACP("mycli", "  --acp  start ACP server\n  -r, --resume=<id>  resume")
	if out, err := add("n\n", "mycli"); err == nil || !strings.Contains(out, "找到 3 段對話") || !strings.Contains(out, "mycli --resume={id}") || !strings.Contains(out, filepath.FromSlash("~/.mycli")) {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(acpTools(e.home)) != len(acpKnown) {
		t.Fatal("答 n 也加了")
	}
	if _, err := add("y\n", "mycli"); err != nil {
		t.Fatal(err)
	}
	h := NewHub(e.home)
	defer h.Close()
	ss := byID(h.Load())
	if got := h.resumeArgv(ss["s1"]); !slices.Equal(got, []string{"mycli", "--resume=s1"}) {
		t.Errorf("接續 = %q", got)
	}
	for id, want := range map[string]struct {
		title, said, reply, ask string
		state                   replyState
	}{"s1": {"一", "第一句", "好了。要部署嗎？", "要部署嗎？", replyDone}, "s2": {"二", "第二段", "先看看", "", replyPartial}, "s3": {"第三段", "第三段", "答", "", replyDone}} {
		s := ss[id]
		if r := s.Talk.reply; s.Title != want.title || len(s.Talk.said) != 1 || s.Talk.said[0].text != want.said || r.text != want.reply || r.ask != want.ask || r.state != want.state || r.at.IsZero() || s.Talk.said[0].at.Location() != time.Local {
			t.Errorf("%s = %+v %+v", id, s, s.Talk)
		}
	}
	if changed, err := h.tool("mycli").(*acpTool).ask(); changed || err != nil {
		t.Error("沒變也說有變", err)
	}
	must(t, removeTool(e.home, "mycli"))
	if len(acpTools(e.home)) != len(acpKnown) {
		t.Error("拿不掉")
	}

	e.fakeACP("other", "  --acp  start ACP server")
	out, err := add("other open {id}\ny\n", "other")
	must(t, err)
	added, err := readMap[acpSpec](addedPath(e.home))
	if err != nil || !slices.Equal(added["other"].Resume, []string{"open", "{id}"}) {
		t.Errorf("%v\n%s", err, out)
	}
	e.fakeACP("plain", "just chat")
	if _, err := add("y\n", "plain"); err == nil || !strings.Contains(err.Error(), "沒有提到 ACP") {
		t.Error(err)
	}
}

// qwen 一次只列一個資料夾，要把用過的都問到
func TestQwenFolders(t *testing.T) {
	e := newEnv(t)
	e.fakeCLI("qwen", "acp")
	repo := filepath.FromSlash("/repo")
	for name, cwd := range map[string]string{
		"-a/chats/1": "/a", "-a/chats/2": "/a", "c--b--x-/chats/3": `C:\b "x"`,
		"----/chats/6":  "/專🚀",
		"-new/chats/4":  "/old", // 用 /cd 搬過去的
		"-repo/chats/5": filepath.Join(repo, ".qwen/worktrees/x"),
	} {
		writeJSONL(t, filepath.Join(e.home, ".qwen/projects", name+".jsonl"), m{"sessionId": name, "type": "system", "cwd": cwd})
	}
	must(t, os.WriteFile(filepath.Join(e.home, ".qwen/projects/-new/chats/4.cwd.json"), []byte("{\n  \"version\": 1,\n  \"cwd\": \"/new\"\n}\n"), 0o600))
	list, err := e.hub.tool("qwen").(*acpTool).fetch()
	must(t, err)
	var got []string
	for _, s := range list {
		if s.ID != "in "+s.Cwd {
			t.Errorf("%+v", s)
		}
		got = append(got, s.Cwd)
	}
	slices.Sort(got)
	want := []string{"/a", "/new", "/專🚀", repo, `C:\b "x"`}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
}

// 有裝就自動出現：打開時沒有，背景問完才列出來，正在看的那段不動
func TestACPAppears(t *testing.T) {
	e := newEnv(t)
	e.claude("a1", "cli")
	must(t, e.hub.SetName("claude:a1", "甲"))
	e.fakeACP("copilot", "  --acp  start ACP server")
	must(t, os.Rename(filepath.Join(e.home, ".copilot"), filepath.Join(e.home, "x")))
	must(t, os.MkdirAll(filepath.Join(e.home, ".copilot"), 0o755))
	must(t, os.Rename(filepath.Join(e.home, "x"), filepath.Join(e.home, ".copilot/session-state")))
	d := newDesk(e.hub)
	d.resize(181, 53)
	press(d, "u")
	if press(d, "t", "t", "t", "t"); d.only != "" {
		t.Errorf("還沒有對話的工具也輪得到：%s", d.only)
	}
	press(d, "space")
	d.scroll = 0
	changed, err := e.hub.tool("copilot").(*acpTool).ask()
	d.handle(askedMsg{"copilot", changed, err})
	if len(d.convos) != 4 || d.cur.s.ID != "a1" || d.focus != onTalk {
		t.Fatalf("列出 %s，停在 %s", listed(d), d.cur.s.ID)
	}
	press(d, "left", "t", "t", "t", "t")
	if d.only != "copilot" || listed(d) != "s3,s2,s1" {
		t.Errorf("%s %s", d.only, listed(d))
	}
	if s := screen(d); !strings.Contains(s, "P 第三段") || !strings.Contains(s, "答") {
		t.Error(s)
	}
	if press(d, "D"); d.todo != 0 || !strings.Contains(d.note, "沒有提供刪除") {
		t.Error("刪得掉？", d.note)
	}
	must(t, os.Remove(e.fakeCLI("copilot", "acp")))
	d.note = ""
	changed, err = e.hub.tool("copilot").(*acpTool).ask()
	if d.handle(askedMsg{"copilot", changed, err}); len(d.found) != 0 || d.note != "" {
		t.Errorf("移除後還在：%s，%s", listed(d), d.note)
	}
}

// 在工具裡剛命名的對話，沒開過畫面 aise list 也列得出來；對話已刪的不會每次都問
func TestListAsksForNamed(t *testing.T) {
	e := newEnv(t)
	e.fakeACP("copilot", "  --acp  start ACP server")
	list := func() int {
		e.hub.load(exportSessions, true)
		return len(e.hub.Sessions)
	}
	if n := list(); n != 0 {
		t.Fatalf("沒有命名過也去問：%d", n)
	}
	must(t, e.hub.SetName("copilot:s1", "甲"))
	if n := list(); n != 3 {
		t.Fatalf("剛命名的沒列出來：%d", n)
	}
	must(t, e.hub.SetName("copilot:gone", "乙"))
	list()
	must(t, os.Remove(e.fakeCLI("copilot", "acp"))) // 再問就會發現沒裝，清單會變空
	if n := list(); n != 3 {
		t.Errorf("又問了一次：%d", n)
	}
}

func TestACPValidationImposterAndNamedVisibility(t *testing.T) {
	e := newEnv(t)
	for _, bad := range []string{"../evil", "/tmp/evil", `C:\bin\evil.exe`, "a:b", "."} {
		var out bytes.Buffer
		if err := addTool(e.home, bad, nil, bufio.NewReader(strings.NewReader("y\n")), &out); err == nil {
			t.Errorf("accepting invalid tool name %q", bad)
		}
	}
	// findFiles 跳過 .cargo 與非同名的 Library/Application Support，但找得到 AppData/Roaming
	writeJSONL(t, filepath.Join(e.home, ".cargo/registry/s1.jsonl"), m{"id": "s1"})
	writeJSONL(t, filepath.Join(e.home, "Library/Application Support/AddressBook/s1.jsonl"), m{"id": "s1"})
	if got := findFiles(e.home, "mytool", []acpSession{{ID: "s1"}}); got != "" {
		t.Fatalf("findFiles scanned skipped dirs: %q", got)
	}
	writeJSONL(t, filepath.Join(e.home, "AppData/Roaming/mytool/sessions/s1.jsonl"), m{"id": "s1"})
	if got := findFiles(e.home, "mytool", []acpSession{{ID: "s1"}}); got != filepath.FromSlash("~/AppData/Roaming/mytool") {
		t.Fatalf("findFiles AppData = %q", got)
	}

	// 同名非 AI CLI（如 pressly/goose）在 fetch 前就由 --help 攔下，不執行 goose acp、不報錯、不重複探測
	gooseBin := e.fakeCLI("goose", "log")
	goose := e.hub.tool("goose").(*acpTool)
	changed, err := goose.ask()
	if err != errNoTool || changed {
		t.Fatalf("imposter goose = (%v, %v)", changed, err)
	}
	if got := readFile(t, gooseBin+".log"); got != "--help" {
		t.Fatalf("imposter should only run --help, got %q", got)
	}
	must(t, os.Remove(gooseBin+".log"))
	if changed, err := goose.ask(); err != errNoTool || changed {
		t.Fatalf("second imposter ask = (%v, %v)", changed, err)
	}
	if _, err := os.Stat(gooseBin + ".log"); !os.IsNotExist(err) {
		t.Fatal("imposter should be cached and not spawned again")
	}
	d := newDesk(e.hub)
	d.handle(askedMsg{"goose", changed, err})
	if d.note != "" {
		t.Fatalf("imposter showed error: %q", d.note)
	}

	// 預設只看命名模式下，有快取對話的 ACP 工具仍出現在 t 切換與設定頁
	omp := e.hub.tool("omp").(*acpTool)
	_, err = omp.save([]acpSession{{ID: "o1", Title: "unnamed", Updated: time.Now()}})
	must(t, err)
	d = newDesk(e.hub)
	if !slices.Contains(d.toolChoices(), "omp") {
		t.Fatalf("toolChoices missing omp: %v", d.toolChoices())
	}
	foundInSettings := false
	for _, s := range d.settings()[toolSheet].items {
		if s.name == "omp" && len(s.options) > 0 {
			foundInSettings = true
		}
	}
	if !foundInSettings {
		t.Fatal("settings Tools sheet missing omp in named-only mode")
	}
}
