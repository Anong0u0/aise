package src

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

var keyCodes = map[string]rune{"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight, "pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown,
	"home": tea.KeyHome, "end": tea.KeyEnd, "tab": tea.KeyTab, "esc": tea.KeyEscape, "enter": tea.KeyEnter, "space": tea.KeySpace, "backspace": tea.KeyBackspace, "delete": tea.KeyDelete}

// press 依序按鍵；認得的鍵名以外都當成打字
func press(d *desk, keys ...string) (cmd tea.Cmd) {
	for _, k := range keys {
		if code, ok := keyCodes[k]; ok {
			cmd = d.handle(tea.KeyPressMsg{Code: code})
			continue
		}
		if name, ok := strings.CutPrefix(k, "ctrl+"); ok {
			code := keyCodes[name]
			if code == 0 {
				code = rune(name[0])
			}
			cmd = d.handle(tea.KeyPressMsg{Code: code, Mod: tea.ModCtrl})
			continue
		}
		if name, ok := strings.CutPrefix(k, "shift+"); ok {
			code := keyCodes[name]
			if code == 0 {
				code = rune(name[0])
			}
			cmd = d.handle(tea.KeyPressMsg{Code: code, Mod: tea.ModShift})
			continue
		}
		for _, r := range k {
			cmd = d.handle(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
	}
	return cmd
}

func listed(d *desk) string {
	var out []string
	for _, c := range d.order() {
		out = append(out, c.s.ID)
	}
	return strings.Join(out, ",")
}

func screen(d *desk) string {
	d.draw()
	var out strings.Builder
	for y := range d.h {
		for _, c := range d.canvas.row(y) {
			if c.ch != 0 {
				out.WriteRune(c.ch)
			}
		}
		out.WriteByte('\n')
	}
	return out.String()
}

func TestTalks(t *testing.T) {
	e := newEnv(t)
	at := func(min int) string { return time.Unix(1796000000+int64(min)*60, 0).UTC().Format(time.RFC3339) }
	writeJSONL(t, filepath.Join(e.home, ".claude/history.jsonl"),
		m{"sessionId": "c1", "timestamp": 1796000000000, "display": "看 [Pasted text #1 +2 lines] 和 [Pasted text #2]", "pastedContents": m{
			"1": m{"content": "\n錯誤訊息\n第三行"}, "2": m{"contentHash": "abc"}}},
		m{"sessionId": "c1", "timestamp": 1796000060000, "display": "/model opus"},
		m{"sessionId": "c1", "timestamp": 1796000060000, "display": "aise 新名字"},
		m{"sessionId": "c1", "timestamp": 1796000120000, "display": "第二句"})
	must(t, os.MkdirAll(filepath.Join(e.home, ".claude/paste-cache"), 0o755))
	must(t, os.WriteFile(filepath.Join(e.home, ".claude/paste-cache/abc.txt"), []byte("快取的內容"), 0o644))
	writeJSONL(t, filepath.Join(e.home, ".codex/history.jsonl"), m{"session_id": "x1", "ts": 1796000120, "text": "問 codex"})
	talks := newTalks(e.hub.dirs)
	talks.refresh()
	var got []string
	for _, s := range talks.said(Session{Tool: "claude", ID: "c1", DataDir: filepath.Join(e.home, ".claude")}) {
		got = append(got, s.text)
	}
	if want := []string{"看 「錯誤訊息」（貼上 3 行） 和 「快取的內容」（貼上 1 行）", "第二句"}; !slices.Equal(got, want) {
		t.Errorf("claude 說過的 = %q", got)
	}
	last := talks.said(Session{Tool: "codex", ID: "x1", DataDir: filepath.Join(e.home, ".codex")})[0]
	if last.text != "問 codex" || last.at.Unix() != 1796000120 {
		t.Errorf("codex 說過的 = %+v", last)
	}

	claude := func(min int, text string, extra m) m {
		row := m{"type": "assistant", "timestamp": at(min), "message": m{"role": "assistant", "model": "x", "content": []any{m{"type": "text", "text": text}}}}
		for k, v := range extra {
			row[k] = v
		}
		return row
	}
	codex := func(min int, text, phase string) m {
		return m{"type": "response_item", "timestamp": at(min), "payload": m{"type": "message", "role": "assistant", "phase": phase, "content": []any{m{"type": "output_text", "text": text}}}}
	}
	long := strings.Repeat("長", 100_000) // 一行就超過一次讀的大小
	for _, c := range []struct {
		name, tool string
		rows       []any
		want       reply
	}{
		{"回了", "claude", []any{claude(1, "舊的", nil), claude(3, "做好了。要部署嗎？", nil), claude(4, "分支說的", m{"isSidechain": true})}, reply{text: "做好了。要部署嗎？", state: replyDone, ask: "要部署嗎？"}},
		{"還沒回這句", "claude", []any{claude(1, "舊的要嗎？", nil)}, reply{text: "舊的要嗎？", state: replyStale}},
		{"跨很多塊", "claude", []any{claude(3, "前面", nil), m{"type": "user", "x": long}, m{"type": "user", "x": long}}, reply{text: "前面", state: replyDone}},
		{"沒回過", "claude", []any{m{"type": "user"}}, reply{}},
		{"做到一半", "codex", []any{codex(1, "上一句的答覆", "final_answer"), codex(3, "先看檔案", "commentary"), codex(4, "再看測試", "commentary")}, reply{text: "再看測試", state: replyPartial}},
		{"答完了", "codex", []any{codex(3, "先看檔案", "commentary"), codex(4, "答案", "final_answer")}, reply{text: "答案", state: replyDone}},
	} {
		path := filepath.Join(e.home, "talk.jsonl")
		writeJSONL(t, path, c.rows...)
		got := lastReply(e.hub.tool(c.tool).(speaker), path, time.Unix(1796000120, 0))
		if got.at = (time.Time{}); got != c.want {
			t.Errorf("%s = %+v", c.name, got)
		}
	}

	execDB(t, filepath.Join(e.home, ".gemini/antigravity-cli/conversation_summaries.db"),
		"create table conversation_summaries (conversation_id text, title text, preview text, last_modified_time datetime, last_user_input_time datetime, workspace_uris text, nesting_depth integer)",
		"insert into conversation_summaries values ('g1','標題','','2026-11-30 08:00:00+00:00','2026-11-30 08:00:00+00:00','[]',0),('g2','標題','','2026-11-30 08:00:00+00:00','2026-11-30 08:00:00+00:00','[]',0),('g3','沒有內容','','2026-11-30 08:00:00+00:00','2026-11-30 08:00:00+00:00','[]',0)",
		"create table conversations_fts (conversation_id, chunk_index, user_body, user_step_byte_offsets, agent_body, agent_step_byte_offsets)",
		"insert into conversations_fts values ('g1',0,'第一句第二句','[[0,0],[4,9]]','好的要繼續嗎？','[[2,0],[6,6]]'),('g2',0,'問了','[[3,0]]','之前的','[[1,0]]')")
	agy := byID(e.hub.Load())
	if g := agy["g1"].Talk; len(g.said) != 2 || g.said[1].text != "第二句" || g.reply.text != "要繼續嗎？" || g.reply.state != replyDone || g.reply.ask != "要繼續嗎？" {
		t.Errorf("agy = %+v", g)
	}
	if g := agy["g2"].Talk.reply; g.state != replyStale || agy["g3"].Talk.reply.state != replyUnread {
		t.Errorf("agy 還沒回 = %+v", g)
	}
}

func TestDesk(t *testing.T) {
	e := newEnv(t)
	const a, b, c = "aaaaaaaa-0000-4000-8000-000000000001", "bbbbbbbb-0000-4000-8000-000000000002", "cccccccc-0000-4000-8000-000000000003"
	now := time.Now()
	for i, id := range []string{a, b, c} {
		p := e.claude(id, "cli")
		must(t, os.Chtimes(p, now, now.Add(-time.Duration(i)*time.Minute)))
	}
	e.claude("auto", "sdk-cli")
	writeJSONL(t, filepath.Join(e.home, ".claude/history.jsonl"), m{"sessionId": b, "timestamp": now.Add(-time.Minute).UnixMilli(), "display": "找得到這句"})
	must(t, e.hub.SetName("claude:"+a, "甲"))
	must(t, e.hub.SetName("claude:"+b, "乙"))
	d := newDesk(e.hub)
	d.resize(181, 53)
	expect := func(step, ids, cur string) {
		t.Helper()
		got := ""
		if d.cur != nil {
			got = d.cur.s.ID
		}
		if listed(d) != ids || got != cur {
			t.Fatalf("%s：列出 %s，停在 %s", step, listed(d), got)
		}
	}
	expect("打開", a+","+b, a)
	press(d, "u")
	expect("含未命名", a+","+b+","+c, a)
	press(d, "a")
	if !strings.Contains(listed(d), "auto") {
		t.Fatal("a 沒有列出自動化的")
	}
	press(d, "a", "/", "找得到")
	expect("找說過的話", b, b)
	press(d, "X")
	if s := screen(d); !strings.Contains(s, "沒有符合的對話") || !strings.Contains(s, "Enter 不再打字，然後按下面的鍵") || strings.Contains(s, "ID "+b) {
		t.Fatalf("找不到時沒有說明，或右邊還留著上一段：\n%s", s)
	}
	if press(d, "enter", "enter", "D", "n"); d.mode != atList {
		t.Fatal("清單沒有東西時還能接續、刪除、命名")
	}
	press(d, "esc")
	expect("清掉搜尋", a+","+b+","+c, b)

	press(d, "down", "n", "丙", "enter")
	if expect("命名", c+","+a+","+b, c); e.hub.names["claude:"+c] != "丙" || d.cur.name != "丙" {
		t.Fatalf("命名後 = %q", d.cur.name)
	}
	press(d, "n", "esc", "u")
	expect("命名過的留著", c+","+a+","+b, c)
	press(d, "d", "enter")
	expect("拿掉名字按 Enter 是取消", c+","+a+","+b, c)
	press(d, "d", "y", "end")
	expect("拿掉名字", a+","+b, b)
	press(d, "I", "esc")
	expect("取消忽略", a+","+b, b)
	press(d, "I", "y")
	expect("忽略", a, a)

	press(d, "D")
	if s := screen(d); !strings.Contains(s, "永久刪除這段對話？") || !strings.Contains(s, "y 永久刪除      N 取消") {
		t.Fatal("刪除前沒有問")
	}
	if press(d, "enter"); d.todo != 0 || len(d.deleting) > 0 {
		t.Fatal("取消刪除")
	}
	for _, dir := range []string{"projects/-proj/" + a + "/subagents", "file-history/" + a, "session-env/" + a} {
		must(t, os.MkdirAll(filepath.Join(e.home, ".claude", dir), 0o755))
	}
	remove := press(d, "D", "y")
	if press(d, "enter"); d.note != "這段正在刪除" {
		t.Fatalf("刪除中還能接續：%q", d.note)
	}
	if press(d, "q"); !d.quitting {
		t.Fatal("刪除中應等做完才離開")
	}
	if quit := d.handle(remove()); quit == nil || fmt.Sprintf("%T", quit()) != "tea.QuitMsg" {
		t.Fatal("刪完沒有離開")
	}
	expect("刪除", "", "")
	for _, p := range []string{"projects/-proj/" + a + ".jsonl", "projects/-proj/" + a, "file-history/" + a, "session-env/" + a} {
		if _, err := os.Stat(filepath.Join(e.home, ".claude", p)); !os.IsNotExist(err) {
			t.Errorf("%s 還在", p)
		}
	}
	if _, err := os.Stat(filepath.Join(e.home, ".claude/projects/-proj", b+".jsonl")); err != nil {
		t.Error("刪到別段")
	}
	if names := NewHub(e.home).names; names["claude:"+a] != "" || names["claude:"+b] == "" {
		t.Errorf("名字 = %v", names)
	}
	if err := e.hub.remove(Session{Tool: "claude", ID: b, Running: true}); err == nil {
		t.Error("還開著的也刪了")
	}
	d.quitting = false
	press(d, "tab", "right", "space", "enter", "down", "]", "n", "D")
	if s := screen(d); !strings.Contains(s, "還沒有命名的對話") {
		t.Fatal("一段都沒有時沒有說明")
	}
}

func TestAskModalKeys(t *testing.T) {
	e := newEnv(t)
	must(t, os.Chtimes(e.claude("a", "cli"), time.Unix(1, 0), time.Unix(1, 0))) // b 比較新，排第一
	e.claude("b", "cli")
	must(t, e.hub.SetName("claude:a", "甲"))
	must(t, e.hub.SetName("claude:b", "乙"))
	d := newDesk(e.hub)
	d.resize(120, 36)

	press(d, "d")
	if d.todo != 'd' || d.askYes {
		t.Fatalf("初始彈窗狀態不對：todo=%v askYes=%v", d.todo, d.askYes)
	}
	if press(d, "j", "x"); d.todo != 'd' || d.askYes {
		t.Fatalf("無關鍵誤關彈窗：todo=%v askYes=%v", d.todo, d.askYes)
	}
	if press(d, "enter"); d.todo != 0 || e.hub.DisplayName(d.cur.s) == "" {
		t.Fatalf("預設焦點按 Enter 應取消：todo=%v name=%q", d.todo, e.hub.DisplayName(d.cur.s))
	}

	press(d, "d", "left")
	if !d.askYes {
		t.Fatal("← 未切到確認鈕")
	}
	press(d, "right")
	if d.askYes {
		t.Fatal("→ 未切回取消鈕")
	}
	press(d, "tab")
	if !d.askYes {
		t.Fatal("Tab 未切到確認鈕")
	}
	screen(d)
	press(d, "enter")
	if d.todo != 0 || e.hub.names["claude:b"] != "" {
		t.Fatalf("焦點在確認時 Enter 未執行：todo=%v names=%v", d.todo, e.hub.names)
	}

	press(d, "I")
	if d.todo != 'I' || d.askYes {
		t.Fatalf("重開彈窗未重設焦點：todo=%v askYes=%v", d.todo, d.askYes)
	}
	clickOn(t, d, "y 忽略", d.sky.rows)
	if d.todo != 0 || len(e.hub.ignored) != 1 {
		t.Fatalf("點確認鈕未忽略：todo=%v ignored=%v", d.todo, e.hub.ignored)
	}
}

// 資料夾刪掉或搬走的對話，按 Enter 先問要在哪裡接續
func TestFolderGone(t *testing.T) {
	e := newEnv(t)
	t.Setenv("HOME", e.home) // 家目錄底下的會寫成 ~，各平台的暫存資料夾不一定在家目錄底下，固定成在
	t.Setenv("USERPROFILE", e.home)
	gone := func(sid, cwd string) {
		writeJSONL(t, filepath.Join(e.home, ".claude/projects/-x", sid+".jsonl"), m{"type": "user", "entrypoint": "cli", "cwd": cwd, "message": m{"content": "x"}})
		must(t, e.hub.SetName("claude:"+sid, sid))
	}
	moved := filepath.Join(e.home, "new/proj2")
	grouped := filepath.Join(e.cwd, "group/proj3") // 同一層的資料夾收進分類裡，還沒有對話在新位置
	must(t, os.MkdirAll(filepath.Join(moved, "sub"), 0o755))
	must(t, os.MkdirAll(grouped, 0o755))
	must(t, os.MkdirAll(filepath.Join(e.home, "old"), 0o755))
	other := filepath.Join(e.home, "other/sub") // 別的專案裡剛好也叫 sub
	must(t, os.MkdirAll(other, 0o755))
	gone("other", other)
	gone("here", moved)
	gone("moved", filepath.Join(e.home, "old/proj2"))
	gone("movedsub", filepath.Join(e.home, "old/proj2/sub"))
	gone("grouped", filepath.Join(e.cwd, "proj3"))
	gone("deleted", filepath.Join(e.cwd, "a/b"))
	d := newDesk(e.hub)
	d.resize(120, 40)
	var found tea.Msg // 背景找到的
	ask := func(sid string) string {
		d.choose(d.convos[slices.IndexFunc(d.convos, func(c *convo) bool { return c.s.ID == sid })])
		cmd := press(d, "enter")
		if d.mode != placing {
			t.Fatalf("%s 沒有問要在哪裡接續", sid)
		}
		if cmd != nil {
			found = cmd()
			d.Update(found)
		}
		return d.field.Value()
	}
	for sid, want := range map[string]string{"moved": moved, "movedsub": filepath.Join(moved, "sub"), "grouped": grouped} {
		if at := ask(sid); at != shortPath(want) {
			t.Errorf("%s 填了 %s，要 %s", sid, at, shortPath(want))
		}
		if cmd := press(d, "/", "enter"); cmd == nil || d.mode != atList { // 尾端多打斜線也一樣
			t.Errorf("%s 沒有接續", sid)
		}
		d.Update(resumedMsg{key: "claude:" + sid}) // 接續完回到清單
	}
	ask("grouped")
	d.field.SetValue("~/mine")
	if d.Update(found); d.field.Value() != "~/mine" {
		t.Errorf("已經改過的被換成 %s", d.field.Value())
	}
	press(d, "esc")
	if at := ask("deleted"); at != shortPath(e.cwd) {
		t.Errorf("刪掉的填了 %s", at)
	}
	if cmd := press(d, "x", "enter"); cmd != nil || d.mode != placing || !strings.Contains(screen(d), "沒有這個資料夾") {
		t.Error("填錯的資料夾也接續了")
	}
	if cmd := press(d, "backspace", "enter"); cmd == nil || d.mode != atList {
		t.Error("填好了沒有接續")
	}
}

// 背景刪除做完時，正在對另一段命名或忽略的不受影響；正在改同一段的就收掉
func TestDeleteInBackground(t *testing.T) {
	for _, action := range []string{"n", "I", "同一段"} {
		t.Run(action, func(t *testing.T) {
			e := newEnv(t)
			for i := range 3 {
				id := fmt.Sprintf("aaaaaaaa-0000-4000-8000-%012d", i)
				stamp := time.Now().Add(-time.Duration(i) * time.Minute)
				must(t, os.Chtimes(e.claude(id, "cli"), stamp, stamp))
				must(t, e.hub.SetName("claude:"+id, fmt.Sprint(i)))
			}
			d := newDesk(e.hub)
			if action == "同一段" { // 按 n 時還沒開始刪
				press(d, "n")
				d.deleting = map[string]bool{d.cur.s.Key(): true}
				s := d.cur.s
				if d.handle(deletedMsg{s, e.hub.remove(s)}); d.mode != atList || len(d.found) != 2 {
					t.Fatal("命名框還留著")
				}
				return
			}
			remove := press(d, "D", "y")
			press(d, "down", action)
			target := d.target.Key()
			if d.handle(remove()); d.cur.s.Key() != target || len(d.found) != 2 {
				t.Fatal("換到別段了")
			}
			if action == "n" {
				if press(d, "新名", "enter"); NewHub(e.home).names[target] != "1新名" {
					t.Fatalf("命名 = %v", NewHub(e.home).names)
				}
			} else if press(d, "y"); e.hub.ignored[target] == "" {
				t.Fatal("沒有忽略")
			}
		})
	}
}

// 切換過的看法，下次打開照舊
func TestRemember(t *testing.T) {
	e := newEnv(t)
	e.claude("a", "cli")
	e.claude("b", "sdk-cli")
	must(t, e.hub.SetName("claude:a", "甲"))
	look := func(d *desk) string {
		return fmt.Sprint(d.only, d.unnamed, d.auto, d.byProj, d.inChart, d.alone, " ", listed(d))
	}
	d := newDesk(e.hub)
	for _, keys := range []string{"t", "u", "a", "p", "tab", "v", "esc", "u"} {
		press(d, keys)
		if got := newDesk(e.hub); look(got) != look(d) {
			t.Fatalf("按 %s 後重開 = %s，原本 %s", keys, look(got), look(d))
		}
	}
}

func TestInput(t *testing.T) {
	for _, c := range []struct {
		keys string
		want string // | 是游標
	}{
		{"", "ABC 新UI試作版 v2|"},
		{"home 新", "新|ABC 新UI試作版 v2"},
		{"left left delete", "ABC 新UI試作版 |2"},
		{"right home left end backspace", "ABC 新UI試作版 v|"},
		{"ctrl+left", "ABC 新UI試作版 |v2"},
		{"ctrl+left ctrl+left", "ABC 新UI|試作版 v2"},
		{"home ctrl+right ctrl+right", "ABC 新|UI試作版 v2"},
		{"ctrl+w ctrl+w", "ABC 新UI|"},
		{"ctrl+left ctrl+u", "|v2"},
		{"home ctrl+right ctrl+k", "ABC|"},
		{"home ctrl+delete", "| 新UI試作版 v2"},
		{"ctrl+u ❤️a left backspace", "|a"},
	} {
		d := fakeDesk(t, 1, 1)
		d.resize(120, 40)
		press(d, "n")
		d.field.SetValue("ABC 新UI試作版 v2")
		press(d, strings.Fields(c.keys)...)
		if got := string(d.field.value[:d.field.at]) + "|" + string(d.field.value[d.field.at:]); got != c.want {
			t.Errorf("%s = %s，要 %s", c.keys, got, c.want)
		}
	}
	in := input{}
	in.SetValue("一二三四五六七八九十")
	for at, want := range map[int]string{10: "…七八九十|", 7: "…六七|八…", 2: "一二|三四…", 0: "|一二三四…"} {
		in.at = at
		s, x := in.view(9)
		i := 0
		for cells(s[:i]) < x {
			i += len("一")
		}
		if got := s[:i] + "|" + s[i:]; got != want {
			t.Errorf("游標在 %d：%s，要 %s", at, got, want)
		}
	}
}

// 大標題照看得到的筆畫置中，放不下才從左邊排起，也不壓到問候語
func TestTitleCentered(t *testing.T) {
	d := fakeDesk(t, 1, 1)
	for _, size := range [][2]int{{120, 40}, {181, 53}, {320, 90}} {
		d.resize(size[0], size[1])
		for n := 1; n < 40; n++ {
			d.cur.name = strings.Repeat("國", n)
			if n%2 == 0 {
				d.cur.name = "「" + d.cur.name + "」"
			}
			h := d.headline(d.cur.name)
			left, right := h.x+h.px[0].x, size[0]-h.x-h.px[len(h.px)-1].x-1
			if h.faded && left != 2 || !h.faded && max(left-right, right-left) > 1 {
				t.Errorf("%v %s：左邊空 %d、右邊空 %d、淡掉 %v", size, d.cur.name, left, right, h.faded)
			}
			d.dirty = true
			rows := strings.Split(screen(d), "\n")
			row := 0
			if h.x > 28 { // 問候語到第 27 格
				row = 1
			}
			if !strings.Contains(rows[row], "12/13 週日") {
				t.Errorf("%v %d 字：問候語不在第 %d 列", size, n, row)
			}
		}
	}
}

// fakeDesk 造一批散在一個月裡的對話
func fakeDesk(t *testing.T, n int, seed uint64) *desk {
	r := rand.New(rand.NewPCG(seed, 0))
	d := &desk{unnamed: true, folds: map[string]bool{}, listed: manualSessions, hub: &Hub{home: t.TempDir(), scope: browseSessions}, talks: newTalks(nil), dir: 1, trail: map[*convo]float64{}, touched: time.Now()}
	d.setNow(time.Date(2026, 12, 13, 15, 0, 0, 0, time.Local))
	for i := range n {
		c := &convo{s: Session{Tool: []string{"claude", "codex", "agy"}[i%3], ID: fmt.Sprint(i), Cwd: "/home/x/專案" + fmt.Sprint(i%4)}, proj: "專案" + fmt.Sprint(i%4), title: "自動取的標題",
			name: strings.Repeat("名字 name ", 1+r.IntN(6)) + fmt.Sprint(i)}
		at := d.now.Add(-time.Duration(r.IntN(30*24*60)) * time.Minute)
		for range 1 + r.IntN(12) {
			c.said = append(c.said, said{at, strings.Repeat("說過的話 words，", 1+r.IntN(20))})
			if at = at.Add(time.Duration(r.ExpFloat64()*300) * time.Minute); at.After(d.now) {
				break
			}
		}
		c.when = c.said[len(c.said)-1].at
		c.answer(reply{text: strings.Repeat("## 標題\n- **粗體** `code` 👨‍👩‍👧 é 內容\n\n| a | b |\n|---|---|\n| 一 | 二 |\n", 1+r.IntN(9)) + "要繼續嗎？", at: c.when.Add(time.Minute), state: replyDone, ask: "要繼續嗎？"})
		c.s.Running = i == 0
		d.convos = append(d.convos, c)
	}
	slices.SortStableFunc(d.convos, func(a, b *convo) int { return b.when.Compare(a.when) })
	d.search("")
	return d
}

func TestQuestionEnglish(t *testing.T) {
	for reply, want := range map[string]string{
		"I fixed v2.3.0 and the tests pass. Want me to push it?": "Want me to push it?",
		"Two ways to do it. Which one is your call.":             "Which one is your call.",
		"Done. Let me know if anything breaks.":                  "",
	} {
		if got := question(reply); got != want {
			t.Errorf("%q → %q", reply, got)
		}
	}
}

// 每種視窗大小、每個畫面，每一列都要剛好和視窗一樣寬，否則終端機會折行或留下殘影
func TestDeskFits(t *testing.T) {
	for _, english = range []bool{true, false} { // 最後留在中文，其他測試比對的是中文
		deskFits(t)
	}
}

func deskFits(t *testing.T) {
	for _, n := range []int{0, 1, 40} {
		for _, size := range [][2]int{{20, 8}, {40, 12}, {63, 20}, {64, 21}, {81, 25}, {100, 35}, {149, 36}, {150, 41}, {181, 53}, {320, 90}} {
			d := fakeDesk(t, n, 1)
			d.resize(size[0], size[1])
			for _, keys := range [][]string{{}, {"down", "down"}, {"right"}, {"end"}, {"left", "?"}, {"end"}, {"esc", "p"}, {"]", "/", "name 1"}, {"enter", "tab"}, {"v", "down"}, {"space"}, {"esc", "pgdown"}, {"v", "tab", "esc", "n"}, {"esc", "/", "沒有這個"}, {"enter", "tab"}, {"esc", "esc", "I"}, {"esc", "D"}, {"esc", "space"},
				{"right"}, {"end"}, {"left", "left", "/", "words 內容"}, {"down", "right"}, {"tab"}, {"esc", "right", ","}, {"end"}, {"home", "down", "down", "down", "enter"}, {"m", "pgdown", "enter"}} {
				press(d, keys...)
				for range 3 {
					d.t += .4
					ls := d.draw()
					if len(ls) != size[1] {
						t.Fatalf("%v 按 %v：%d 列", size, keys, len(ls))
					}
					for y, l := range ls {
						if w := ansi.StringWidth(l); w != size[0] {
							t.Fatalf("%v 按 %v：第 %d 列寬 %d：%q", size, keys, y, w, l)
						}
					}
				}
			}
		}
	}
}

// 作息圖：↓ 一直往下、不跳過有名字的列，反方向一定回得來
func TestChartWalk(t *testing.T) {
	for seed := range uint64(20) {
		d := fakeDesk(t, 30, seed)
		d.resize(181, 53)
		press(d, "tab", "home")
		d.draw()
		for step := 0; ; step++ {
			p, room := d.chart()
			from, top := d.foothold(p), d.view.top
			named := map[int]bool{}
			for _, b := range d.stops(p) {
				named[b.y] = true
			}
			was := d.cur
			press(d, "down")
			d.draw()
			if d.cur == was {
				if d.view.top <= top && top < p.tall-room {
					t.Fatalf("第 %d 組第 %d 步：↓ 沒有反應", seed, step)
				}
				if d.view.top >= p.tall-room {
					break
				}
				continue
			}
			to := d.foothold(p)
			for y := from.y + 1; y < to.y; y++ {
				if named[y] && p.window(top, room)(from.y) {
					t.Fatalf("第 %d 組第 %d 步：從第 %d 列跳到 %d，略過 %d", seed, step, from.y, to.y, y)
				}
			}
			if to.y <= from.y {
				t.Fatalf("第 %d 組第 %d 步：↓ 從 %d 走到 %d", seed, step, from.y, to.y)
			}
			for _, pair := range [][2]string{{"up", "down"}, {"right", "left"}, {"left", "right"}} {
				here := d.cur
				press(d, pair[0])
				d.draw()
				if d.cur == here {
					continue
				}
				if press(d, pair[1]); d.cur != here {
					t.Fatalf("第 %d 組第 %d 步：%s 再 %s 沒有回來", seed, step, pair[0], pair[1])
				}
				d.draw()
			}
		}
	}
}

func TestFocusRefresh(t *testing.T) {
	e := newEnv(t)
	e.claude("one", "cli")
	const key = "claude:one"
	must(t, e.hub.SetName(key, "名字一"))
	d := newDesk(e.hub)
	d.search("名字")
	d.focus, d.tops[onTalk] = onTalk, offset{top: 7, set: true}
	d.list = listView{top: 2, loose: true, around: key}
	old, gen, tops, list := d.cur, d.generation, d.tops, d.list
	d.lastAsk = time.Now()
	asked := d.lastAsk
	must(t, e.hub.SetName(key, "名字二"))
	d.Update(tea.FocusMsg{})
	if d.refreshPending || d.generation != gen {
		t.Fatal("initial focus triggered a reload")
	}
	for range 3 {
		d.Update(tea.BlurMsg{})
		d.Update(tea.FocusMsg{})
	}
	if !d.refreshTimer || !d.refreshPending || d.generation != gen {
		t.Fatal("focus changes during cooldown should queue a single refresh")
	}
	d.Update(tea.BlurMsg{})
	d.lastReload = time.Now().Add(-refreshCooldown)
	d.Update(refreshMsg{})
	if d.generation != gen {
		t.Fatal("reloaded while blurred")
	}
	d.Update(tea.FocusMsg{})
	if d.generation != gen+1 || d.cur.name != "名字二" || d.refreshPending || d.sweepUntil <= d.t || d.lastAsk != asked {
		t.Fatal("expected one visible local refresh without querying ACP again")
	}
	if d.focus != onTalk || d.tops != tops || d.list != list || d.query != "名字" || d.cur.s.Key() != key {
		t.Fatal("lost reading position or search")
	}
	d.Update(repliesMsg{gen, []*convo{old}, []storedReply{{mark: "stale"}}})
	if d.talks.replies[key].mark == "stale" {
		t.Fatal("old reply replaced the fresh one")
	}
	d.Update(tea.BlurMsg{})
	d.Update(tea.FocusMsg{})
	press(d, "r")
	d.Update(refreshMsg{})
	if d.generation != gen+2 || d.refreshPending || d.lastAsk == asked {
		t.Fatal("manual refresh should run immediately and consume the queued one")
	}
	d.leaving = true
	d.Update(tea.BlurMsg{})
	d.Update(resumedMsg{key: key})
	d.Update(tea.FocusMsg{})
	if d.generation != gen+3 || d.refreshPending {
		t.Fatal("returning from a session should refresh exactly once")
	}
}

func TestFocusWaitsForInput(t *testing.T) {
	e := newEnv(t)
	e.claude("one", "cli")
	must(t, e.hub.SetName("claude:one", "原名"))
	d := newDesk(e.hub)
	for _, key := range []string{"n", "D", "/"} {
		press(d, key)
		gen := d.generation
		d.lastReload = time.Time{}
		d.Update(tea.BlurMsg{})
		d.Update(tea.FocusMsg{})
		if d.generation != gen || !d.refreshPending {
			t.Fatalf("interrupted %s", key)
		}
		d.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		if d.generation != gen+1 || d.refreshPending {
			t.Fatalf("missing deferred reload after %s", key)
		}
	}
}

func TestRefreshSweep(t *testing.T) {
	d := fakeDesk(t, 3, 1)
	d.resize(181, 54)
	d.t = 5
	d.draw()
	before := slices.Clone(d.canvas.cells)
	seen := make([]bool, d.h)
	for i := range 10 {
		d.sweepUntil = d.t + sweepSeconds*float64(9-i)/9
		d.draw()
		for j, c := range d.canvas.cells {
			if c.ch != before[j].ch || c.mark != before[j].mark {
				t.Fatal("sweep moved text")
			}
			if c.bg != before[j].bg {
				seen[j/d.w] = true
			}
		}
	}
	if y := slices.Index(seen, false); y >= 0 {
		t.Errorf("sweep missed row %d", y)
	}
	if !slices.Equal(before, d.canvas.cells) {
		t.Error("sweep left color behind")
	}
}

func TestFocusAfterChartDrag(t *testing.T) {
	e := newEnv(t)
	e.claude("one", "cli")
	must(t, e.hub.SetName("claude:one", "跨日"))
	now := time.Now()
	early := now.AddDate(0, 0, -2)
	writeJSONL(t, filepath.Join(e.home, ".claude/history.jsonl"),
		m{"sessionId": "one", "timestamp": early.UnixMilli(), "display": "開始"},
		m{"sessionId": "one", "timestamp": now.UnixMilli(), "display": "完成"})
	d := newDesk(e.hub)
	d.resize(120, 36)
	press(d, "tab")
	p, _ := d.chart()
	for _, b := range p.bars {
		if b.day == dayOf(early) {
			d.view.on = b
		}
	}
	d.mouse.held = true
	d.lastReload = time.Time{}
	old := d.cur
	d.Update(tea.BlurMsg{})
	d.Update(tea.FocusMsg{})
	if d.cur != old {
		t.Fatal("reloaded during drag")
	}
	d.Update(tea.MouseReleaseMsg{})
	p, _ = d.chart()
	if d.cur == old || !d.chartShown() || d.foothold(p).day != dayOf(early) {
		t.Fatal("lost selected day after refresh")
	}
}

func TestShortTalkWithID(t *testing.T) {
	d := fakeDesk(t, 1, 1)
	d.resize(64, minHeight)
	c := d.cur
	c.title, c.said, c.reply.text = "", []said{{text: "好了嗎"}}, "完成"
	if _, cropped := d.layTalk(c, 35, d.rows(), false, false); !cropped {
		t.Fatal("a short screen needs scrolling after adding the ID")
	}
	press(d, "right", "end")
	if text := screen(d); !strings.Contains(text, "完成") {
		t.Fatalf("missing last line: %s", text)
	}
}

func TestReleaseTUIRegressions(t *testing.T) {
	// 縮放清熱區與選字：拖曳縮矮不 panic、視窗太小點舊按鈕不誤觸
	d := fakeDesk(t, 3, 1)
	d.resize(100, 30)
	screen(d)
	d.picked = picked{x0: 40, x1: 99, ax: 42, ay: 22, bx: 55, by: 25, on: true}
	d.mouse.held = true
	d.resize(100, 15)
	d.Update(tea.MouseReleaseMsg{})
	d.resize(100, 30)
	screen(d)
	var helpSpot spot
	for _, sp := range d.mouse.spots {
		if sp.key == "?" {
			helpSpot = sp
			break
		}
	}
	d.resize(30, 10)
	screen(d)
	d.Update(tea.MouseClickMsg(tea.Mouse{X: helpSpot.x0, Y: helpSpot.y0, Button: tea.MouseLeft}))
	d.Update(tea.MouseReleaseMsg(tea.Mouse{X: helpSpot.x0, Y: helpSpot.y0, Button: tea.MouseLeft}))
	if d.mode != atList {
		t.Fatalf("too-small window triggered spot: mode=%v", d.mode)
	}

	// nearby/namesake 不在相對路徑或空 rest 上 panic
	if at, rest := d.nearby("x"); at != d.hub.home || rest != "" {
		t.Fatalf("nearby(\"x\") = (%q, %q)", at, rest)
	}
	if got := namesake(nil, `\\server\share`, ""); got != "" {
		t.Fatalf("namesake empty rest = %q", got)
	}

	// 全部按鍵在 80 欄中英文完整折行不截斷
	for _, en := range []bool{true, false} {
		english = en
		for _, l := range d.helpLines(39) {
			if l.cells() > 39 {
				t.Fatalf("helpLine overflow (en=%v): width=%d %v", en, l.cells(), l)
			}
		}
	}
	english = false

	// 0 筆搜尋進作息圖可操作；在 onTalk 縮窄到 0 筆按 Enter 不接續錯對話
	e := newEnv(t)
	e.claude("a", "cli")
	e.claude("b", "cli")
	must(t, e.hub.SetName("claude:a", "甲"))
	writeJSONL(t, filepath.Join(e.home, ".claude/history.jsonl"), m{"sessionId": "b", "timestamp": time.Now().UnixMilli(), "display": "帆船"})
	d2 := newDesk(e.hub)
	d2.resize(120, 36)
	press(d2, "u", "/", "zzzzzz", "enter", "tab")
	if !d2.chartShown() {
		t.Fatal("should show chart on 0 search results")
	}
	press(d2, "space")
	if d2.focus != onTalk {
		t.Fatal("space in 0-match chart should open talk column")
	}
	selected := d2.cur.s.Key()
	press(d2, "[", "]")
	if d2.cur.s.Key() != selected || press(d2, "i") == nil {
		t.Fatal("cannot copy the selected ID from the 0-match chart's talk column")
	}
	press(d2, "n")
	if d2.mode != naming || d2.target.Key() != selected {
		t.Fatal("cannot name the selected session from the 0-match chart's talk column")
	}
	press(d2, "esc", "esc", "tab", "esc", "/", "帆船", "enter", "right", "u")
	if d2.focus != onList {
		t.Fatalf("focus stayed %v after search shrank to 0", d2.focus)
	}
	if cmd := press(d2, "enter"); cmd != nil {
		t.Fatal("enter on 0-match search resumed unrelated session")
	}

	// 單行輸入框捲走剛好 1 個全形字時點擊定位正確
	in := input{}
	in.SetValue("一abcdefg")
	in.point(8, 0)
	if in.at != 1 {
		t.Fatalf("click ellipsis at=%d, want 1", in.at)
	}
	in.at = len(in.value)
	in.point(8, 2)
	if in.at != 2 {
		t.Fatalf("click 'b' at=%d, want 2", in.at)
	}
	in.at = len(in.value)
	in.point(8, 8)
	if in.at != 8 {
		t.Fatalf("click end at=%d, want 8", in.at)
	}

	// 僅 1 句長前文不印「還有 0 句」
	d3 := fakeDesk(t, 1, 1)
	d3.resize(160, 16)
	d3.cur.said = []said{{at: d3.now.Add(-time.Hour), text: strings.Repeat("很長的前文內容", 40)}, {at: d3.now, text: "最後一句"}}
	if s := screen(d3); strings.Contains(s, "還有 0 句") || strings.Contains(s, "0 more") {
		t.Fatalf("showed 0 more:\n%s", s)
	}

	// 寬視窗開光束進設定頁，右欄無垂直變色帶
	d3.hub.conf.Focus = "beam"
	d3.resize(181, 54)
	press(d3, ",")
	d3.draw()
	f := d3.light(12)
	x2 := f.list + 1 + f.talk
	row := d3.canvas.row(d3.sky.rows + 3)
	if row[x2].ch == row[x2-1].ch && row[x2].fg != row[x2-1].fg {
		t.Fatalf("beam tinted settings divider x=%d: %v vs %v", x2, row[x2].fg, row[x2-1].fg)
	}
}
