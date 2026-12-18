package src

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestHistoryChanges(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.jsonl")
	talks := newTalks(map[string][]string{"codex": {dir}})
	s := Session{ID: "one", DataDir: dir}
	check := func(raw string, want ...string) {
		t.Helper()
		must(t, os.WriteFile(path, []byte(raw), 0600))
		ts := time.Unix(1747001000, 0)
		must(t, os.Chtimes(path, ts, ts)) // 同一個時間刻度內也可能覆寫同長度的內容
		talks.refresh()
		talks.prepare([]Session{s, s})
		var got []string
		for _, m := range talks.said(s) {
			got = append(got, m.text)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	a := `{"session_id":"one","ts":1,"text":"old"}` + "\n"
	b := `{"session_id":"one","ts":2,"text":"next"}`
	check(a, "old")
	check(a+b[:15], "old")
	check(a+b+"\n", "old", "next")
	check(a+b+"\n"+b, "old", "next", "next")
	check(b+"\n", "next")
	check(a+b+"\n", "old", "next") // 變大但連舊的部分也換了
	check(a+"\v"+b, "old")         // JSON 不接受垂直定位字元作為空白
	check(`{"session_id":"other","ts":3,"text":"not here","session_id":"one"}`, "not here")
}

func TestReverseTranscriptBlocks(t *testing.T) {
	marker := []byte(`"assistant"`)
	block := len(tailBuffer{}.data) - len(marker) + 1
	for split := 1; split < len(marker); split++ {
		early := string(marker) + " first"
		late := strings.Repeat("x", 3*block) + string(marker) + strings.Repeat("y", block-split)
		raw := early + "\n" + strings.Repeat("z", 2*block) + "\n" + late
		var got []string
		for at, line := range matchingLines(strings.NewReader(raw), int64(len(raw)), marker) {
			if !strings.HasPrefix(raw[at:], string(line)) {
				t.Fatal("wrong line offset", at)
			}
			got = append(got, string(line))
		}
		if !slices.Equal(got, []string{late, early}) {
			t.Fatal("lost a reply at block boundary", split)
		}
	}
	// 第一塊較短時，不能借用下一行的標記。
	last := string(marker) + strings.Repeat("x", block-len(marker)-2)
	raw := "ignore\nother\n" + last
	for _, line := range matchingLines(strings.NewReader(raw), int64(len(raw)), marker) {
		if string(line) != last {
			t.Fatal("included an unrelated line")
		}
	}
}

func TestReplyIndexRefresh(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "conversation.jsonl")
	writeJSONL(t, path, `{"type":"assistant","timestamp":"2026-01-01T00:00:00Z","message":{"content":[{"type":"text","text":"ready \"now\""}]}}`)
	j := replyJob{by: &claudeTool{}, path: path, index: openReplyIndex(dir), rules: compileAskRules(askConfig{})}
	first := j.read().reply
	if first.text != `ready "now"` || first.ask != "" || first.state != replyDone {
		t.Fatal(first)
	}
	j.index.save()
	j.index = openReplyIndex(dir)
	if len(j.index.rows) != 1 || j.read().reply != first {
		t.Fatal("cached reply changed")
	}
	j.rules = compileAskRules(askConfig{Add: []string{"^ready"}})
	if got := j.read(); got.ask == "" {
		t.Fatal("reused the old rule")
	}
	j.last = first.at.Add(time.Minute)
	if got := j.read(); got.state != replyStale || got.ask != "" {
		t.Fatal("reused the old timestamp", got)
	}
	writeJSONL(t, path, `{"type":"assistant","timestamp":"2026-01-01T00:01:01Z","message":{"content":[{"type":"text","text":"first"},{"type":"text","text":"second"}]}}`)
	if got := j.read(); got.text != "first\nsecond" || got.state != replyDone {
		t.Fatal("replaced transcript", got)
	}
}

func TestClaudeFirstMessage(t *testing.T) {
	var e claudeEntry
	e.readHead([]byte(`{"type":"user","message":{"content":"not a prompt"},"toolUseResult":null}`))
	e.readHead([]byte(`{"type":"user","message":{"content":[{"type":"image"},{"type":"text","text":" first prompt "}]}}`))
	if e.First != "first prompt" {
		t.Fatal(e.First)
	}
}

func TestClaudeProjectChanges(t *testing.T) {
	e := newEnv(t)
	p := e.claude("one", "cli")
	tool := e.hub.tool("claude").(*claudeTool)
	check := func(n int, name string) {
		t.Helper()
		tool.refresh()
		if len(tool.files) != n || tool.cache[p] == nil || tool.cache[p].Custom != name {
			t.Fatalf("files=%v entry=%+v", tool.files, tool.cache[p])
		}
	}
	check(1, "")
	must(t, appendCustomTitle(p, "one", "second"))
	check(1, "second")
	other := e.claude("two", "cli")
	check(2, "second")
	must(t, os.Remove(other))
	check(1, "second")
	tool.close()
	raw, err := os.ReadFile(tool.cachePath())
	must(t, err)
	raw[len(raw)-1] ^= 1
	must(t, os.WriteFile(tool.cachePath(), raw, 0600))
	tool.cache = nil
	check(1, "second")
	if repaired, err := os.ReadFile(tool.cachePath()); err != nil || bytes.Equal(raw, repaired) {
		t.Fatal("did not replace the corrupt cache", err)
	}
}

func TestCacheAppend(t *testing.T) {
	e := newEnv(t)
	for i := range 40 {
		e.claude(strconv.Itoa(i), "cli")
	}
	p := e.claude("changed", "cli")
	c := e.hub.tool("claude").(*claudeTool)
	c.refresh()
	start, err := os.Stat(c.cachePath())
	must(t, err)
	for i := range 12 {
		name := "title " + strconv.Itoa(i)
		must(t, appendCustomTitle(p, "changed", name))
		c.refresh()
		saved := c.readCache()
		if len(saved) != 41 || saved[p] == nil || saved[p].Custom != name {
			t.Fatalf("missing update %d", i)
		}
		if i == 0 {
			next, err := os.Stat(c.cachePath())
			must(t, err)
			if !os.SameFile(start, next) || next.Size() <= start.Size() {
				t.Fatal("rewrote the whole cache for one changed title")
			}
		}
		c.cache = saved
	}
}

func TestReplyIndexAppends(t *testing.T) {
	dir := t.TempDir()
	x := openReplyIndex(dir)
	for i := range 64 {
		k := [32]byte{byte(i)}
		x.rows[k] = replyLocation{Start: int64(i)}.encode()
		x.pending = append(x.pending, k)
	}
	x.save()
	a, b := openReplyIndex(dir), openReplyIndex(dir)
	for i, index := range []*replyIndex{a, b} {
		k := [32]byte{byte(i)}
		index.rows[k] = replyLocation{Start: int64(i + 100)}.encode()
		index.pending = append(index.pending, k)
		index.save()
	}
	got := openReplyIndex(dir)
	for i := range 2 {
		if decodeLocation(got.rows[[32]byte{byte(i)}]).Start != int64(i+100) {
			t.Fatal("overwrote another reader's change")
		}
	}
}

func TestCodexExportMissingFields(t *testing.T) {
	e := newEnv(t)
	execDB(t, filepath.Join(e.home, ".codex/state_5.sqlite"),
		"create table threads (id,cwd,title,name,first_user_message,source,archived,updated_at,updated_at_ms,rollout_path)",
		"insert into threads values ('one','/','t',null,'t','cli',0,1,0,''), ('two','/','t',null,'t',null,0,2,0,''), ('three','/','t',null,'t','cli',0,3,0,null)")
	e.hub.load(exportSessions, true)
	if got := e.hub.Sessions; len(got) != 1 || got[0].ID != "one" {
		t.Fatal(got)
	}
}

func TestCachedCodexRunning(t *testing.T) {
	e := newEnv(t)
	execDB(t, filepath.Join(e.home, ".codex/state_5.sqlite"),
		"create table threads (id, cwd, title, name, first_user_message, source, archived, updated_at, updated_at_ms, rollout_path)",
		"insert into threads values ('one','/here','t',null,'t','cli',0,1,0,'')")
	procs := []codexProc{{args: []string{"codex", "resume", "one"}}}
	e.hub.tool("codex").(*codexTool).procs = func() []codexProc { return procs }
	first := e.hub.Load()
	procs = nil
	second := e.hub.Load()
	if !byID(first)["one"].Running || byID(second)["one"].Running || len(second) != len(first) {
		t.Fatal("running status must belong to each snapshot", first, second)
	}
}

func TestClaudeUpdatedThroughLink(t *testing.T) {
	e := newEnv(t)
	path := e.claude("one", "cli")
	tool := e.hub.tool("claude").(*claudeTool)
	tool.refresh()
	alias := filepath.Join(e.home, "alias")
	if err := os.Link(path, alias); err != nil {
		t.Skip(err)
	}
	must(t, appendCustomTitle(alias, "one", "new title"))
	tool.refresh()
	if tool.cache[path].Custom != "new title" {
		t.Fatal("missed an edit through another name for the same transcript")
	}
}

func TestACPProjectChanges(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir()) // macOS 的暫存資料夾是連結
	must(t, err)
	dir := filepath.Join(home, "sessions")
	tool := &acpTool{home: home, cli: "demo", acpSpec: acpSpec{Files: dir}}
	path := filepath.Join(dir, "event.jsonl")
	write := func(path, id string) {
		writeJSONL(t, path, m{"sessionId": id, "type": "user", "message": m{"content": "message " + id}})
	}
	check := func(first, second string, wantChange bool) []acpSession {
		t.Helper()
		list := []acpSession{{ID: "a"}, {ID: "b"}}
		tool.readFiles(list)
		if list[0].Path != first || list[1].Path != second {
			t.Fatalf("paths %q %q, want %q %q", list[0].Path, list[1].Path, first, second)
		}
		changed, err := tool.save(list)
		if err != nil || changed != wantChange {
			t.Fatalf("save changed=%v, want %v: %v", changed, wantChange, err)
		}
		return list
	}
	write(path, "a")
	check(path, "", true)
	check(path, "", false)
	check(path, "", false)
	write(path, "b")
	check("", path, true)
	direct := filepath.Join(dir, "more", "date_a.jsonl")
	write(direct, "a")
	check(direct, path, true)
	must(t, os.Rename(direct, filepath.Join(dir, "a.jsonl")))
	list := check(filepath.Join(dir, "a.jsonl"), path, true)
	check(list[0].Path, path, false)
	other := &acpTool{home: home, cli: tool.cli}
	list[0].Title = "edited"
	_, err = other.save(list)
	must(t, err)
	check(list[0].Path, path, true)
}
