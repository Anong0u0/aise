package src

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// 搜尋：沒列出的也找得到，對在名稱的排前面，看不出原因的多寫一行，右邊直接捲到那句；清掉就回到原本的清單
func TestSearch(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	long := strings.Repeat("前面的話 ", 30)
	var rows []any
	for i, s := range []struct{ name, title, said string }{
		{"甲", "x", "別的"}, {"", "x", long + "這裡提到帆船" + long}, {"", "帆船怎麼修", "別的"}, {"乙", "x", "別的"}, {"帆船", "x", "別的"},
	} {
		id := fmt.Sprintf("aaaaaaaa-0000-4000-8000-%012d", i)
		at := now.Add(-time.Duration(i) * time.Minute)
		p := e.claude(id, "cli")
		writeJSONL(t, p, m{"type": "user", "entrypoint": "cli", "cwd": e.cwd, "message": m{"content": s.title}},
			m{"type": "assistant", "timestamp": at.UTC().Format(time.RFC3339), "message": m{"role": "assistant", "content": []any{m{"type": "text", "text": "好"}}}})
		must(t, os.Chtimes(p, at, at))
		rows = append(rows, m{"sessionId": id, "timestamp": at.Add(-time.Second).UnixMilli(), "display": s.said}, m{"sessionId": id, "timestamp": at.UnixMilli(), "display": "最後一句"})
		if s.name != "" {
			must(t, e.hub.SetName("claude:"+id, s.name))
		}
	}
	auto := e.claude("auto", "sdk-cli")
	writeJSONL(t, auto, m{"type": "user", "entrypoint": "sdk-cli", "cwd": e.cwd, "message": m{"content": "帆船"}})
	writeJSONL(t, filepath.Join(e.home, ".claude/history.jsonl"), rows...)
	d := newDesk(e.hub)
	d.resize(181, 53)
	last := func() (out string) {
		for _, c := range d.order() {
			out += c.s.ID[len(c.s.ID)-1:]
		}
		return out
	}
	press(d, "down")
	if last() != "034" || d.cur.name != "乙" {
		t.Fatalf("一開始 %s，停在 %s", last(), d.cur.name)
	}
	press(d, "帆") // 中文不用先按 /
	if press(d, "船"); last() != "421" || d.cur.name != "帆船" || d.mode != finding {
		t.Fatalf("找到 %s，停在 %q", last(), d.cur.name)
	}
	if s := screen(d); !strings.Contains(s, "搜尋結果  含未命名") || !strings.Contains(s, "名稱 ─") || !strings.Contains(s, "你說過的 ─") || strings.Count(s, "這裡提到帆船") != 1 {
		t.Errorf("分組、範圍標籤或對上的那一句沒寫出來：\n%s", s)
	}
	press(d, "down", "down")
	if s := screen(d); strings.Count(s, "這裡提到帆船") != 2 || d.mode != atList {
		t.Errorf("右邊沒有捲到那一句：\n%s", s)
	}
	if press(d, "right"); d.focus != onPast {
		t.Errorf("→ 進到第 %d 欄", d.focus)
	}
	press(d, "left", "left")
	if press(d, "esc"); last() != "034" || d.cur.name != "乙" {
		t.Errorf("清掉以後 %s，停在 %s", last(), d.cur.name)
	}

	// 在作息圖找，先看清單；Tab 看找到的作息圖；清掉就回作息圖
	press(d, "tab", "/", "帆船", "enter")
	if d.chartShown() {
		t.Error("找的時候還是作息圖")
	}
	if press(d, "tab", "home"); !d.chartShown() || d.cur.title != "x" || len(d.timeline()) != 3 {
		t.Errorf("找到的作息圖：停在 %q，%d 段", d.cur.title, len(d.timeline()))
	}
	if press(d, "esc"); !d.chartShown() || last() != "034" {
		t.Error("清掉以後沒有回到作息圖")
	}
	if press(d, "space"); d.chartShown() || d.focus != onTalk {
		t.Error("作息圖按空白沒有看內容")
	}
	if press(d, "left"); !d.chartShown() {
		t.Error("← 沒有回作息圖")
	}
	if press(d, "/", "帆船", "enter", "tab", "space"); !strings.Contains(screen(d), "← 回作息圖") {
		t.Error("找到的作息圖進到內容，提示寫錯回哪裡")
	}
}

func TestSearchScopeAndTier(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	makeSession := func(id, entry, name, title, first string, age time.Duration) {
		p := e.claude(id, entry)
		at := now.Add(-age)
		rows := []any{
			m{"type": "user", "entrypoint": entry, "cwd": e.cwd, "message": m{"content": first}},
			m{"type": "assistant", "timestamp": at.UTC().Format(time.RFC3339), "message": m{"role": "assistant", "content": []any{m{"type": "text", "text": "好"}}}},
		}
		if title != "" && title != first {
			rows = append(rows, fmt.Sprintf(`{"type":"ai-title","aiTitle":%q}`, title))
		}
		writeJSONL(t, p, rows...)
		must(t, os.Chtimes(p, at, at))
		if name != "" {
			must(t, e.hub.SetName("claude:"+id, name))
		}
	}
	// 同在 hitName 層：自動化最新、未命名手動次之、已命名最舊；另加一筆只有自動化才搜得到的詞
	makeSession("auto-new", "sdk-cli", "", "燈塔自動化", "別的", 1*time.Minute)
	makeSession("man-mid", "cli", "", "燈塔手動", "別的", 2*time.Minute)
	makeSession("named-old", "cli", "燈塔命名", "別的", "別的", 3*time.Minute)
	makeSession("auto-only", "sdk-cli", "", "潛水鐘", "別的", 4*time.Minute)
	makeSession("other-named", "cli", "其他", "別的", "別的", 5*time.Minute)

	d := newDesk(e.hub)
	d.resize(181, 53)
	ids := func() string {
		var out []string
		for _, c := range d.order() {
			out = append(out, c.s.ID)
		}
		return strings.Join(out, ",")
	}
	if ids() != "named-old,other-named" {
		t.Fatalf("初始只看已命名：%s", ids())
	}

	press(d, "/", "燈塔", "enter")
	if got := ids(); got != "named-old,man-mid" {
		t.Fatalf("預設搜尋排序應為 named-old,man-mid，拿到 %s", got)
	}
	if s := screen(d); !strings.Contains(s, "搜尋結果  含未命名") {
		t.Errorf("搜尋標題未標示含未命名：\n%s", s)
	}

	press(d, "u")
	if got := ids(); got != "named-old" || !strings.Contains(screen(d), "搜尋結果  只看命名") {
		t.Fatalf("搜中按 u 應只剩 named-old 並標示只看命名：%s", got)
	}
	if _, err := os.Stat(e.hub.viewPath()); err == nil {
		t.Fatalf("搜中切 u 不該寫入 view.json：%s", readFile(t, e.hub.viewPath()))
	}

	press(d, "a")
	if got := ids(); got != "named-old,man-mid,auto-new" {
		t.Fatalf("搜中按 a 應依 命名→手動→自動化 排序，拿到 %s", got)
	}
	if s := screen(d); !strings.Contains(s, "搜尋結果  含自動化") || !strings.Contains(s, "自動 燈塔自動化") {
		t.Errorf("含自動化標題或列標記缺失：\n%s", s)
	}
	if _, err := os.Stat(e.hub.viewPath()); err == nil {
		t.Fatalf("搜中切 a 不該寫入 view.json：%s", readFile(t, e.hub.viewPath()))
	}

	press(d, "a")
	if got := ids(); got != "named-old,man-mid" || !strings.Contains(screen(d), "搜尋結果  含未命名") {
		t.Fatalf("再按 a 應退回含未命名：%s", got)
	}

	press(d, "esc")
	if got := ids(); got != "named-old,other-named" || d.unnamed || d.auto {
		t.Fatalf("清掉搜尋未復原：%s unnamed=%v auto=%v", got, d.unnamed, d.auto)
	}

	press(d, "/", "燈塔")
	if d.mode != finding || !strings.Contains(screen(d), "含未命名") {
		t.Fatalf("打字中狀態不對：mode=%d", d.mode)
	}
	clickOn(t, d, "含未命名", d.sky.rows)
	if d.mode != finding || ids() != "named-old,man-mid,auto-new" || !strings.Contains(screen(d), "含自動化") {
		t.Fatalf("打字中點含未命名應切到含自動化且維持打字：mode=%d ids=%s", d.mode, ids())
	}
	clickOn(t, d, "含自動化", d.sky.rows)
	if d.mode != finding || ids() != "named-old" || !strings.Contains(screen(d), "只看命名") {
		t.Fatalf("打字中點含自動化應切到只看命名且維持打字：mode=%d ids=%s", d.mode, ids())
	}
	clickOn(t, d, "只看命名", d.sky.rows)
	if d.mode != finding || ids() != "named-old,man-mid" {
		t.Fatalf("打字中點只看命名應回到含未命名：mode=%d ids=%s", d.mode, ids())
	}
	press(d, "esc")

	press(d, "/", "潛水鐘", "enter")
	if s := screen(d); !strings.Contains(s, "沒有符合的對話") || !strings.Contains(s, "連自動化的一起找") {
		t.Errorf("手動搜不到時未提示按 a 找自動化：\n%s", s)
	}
	press(d, "u")
	if s := screen(d); !strings.Contains(s, "連沒命名的一起找") || !strings.Contains(s, "連自動化的一起找") {
		t.Errorf("只看命名搜不到時未提示 u 與 a：\n%s", s)
	}
	press(d, "a")
	if got := ids(); got != "auto-only" {
		t.Fatalf("空結果按 a 未找到自動化對話：%s", got)
	}
	press(d, "esc")

	press(d, "u", "a")
	press(d, "/", "潛水鐘", "enter")
	if got := ids(); got != "auto-only" || !strings.Contains(screen(d), "含自動化") {
		t.Fatalf("平常開 u+a 時搜尋應保留含自動化：%s", got)
	}
	press(d, "u")
	if len(d.found) != 0 {
		t.Fatalf("搜中按 u 縮回已命名應 0 筆，拿到 %d", len(d.found))
	}
	press(d, "esc")
	if !d.unnamed || !d.auto || !strings.Contains(ids(), "auto-only") {
		t.Fatalf("Esc 後應回到原本 u+a：unnamed=%v auto=%v ids=%s", d.unnamed, d.auto, ids())
	}
	// 搜尋「自動」時，未命名自動化列的淡色前綴「自動 」（mute）不得被 highlight 反白
	for _, r := range highlight(line{{text: "自動 ", ink: inkFaint, mute: true}, {text: "修好登入", ink: inkName}}, [][]rune{[]rune("自動")}) {
		if r.ink == inkHit {
			t.Fatalf("mute 標籤不應被搜尋反白：%#v", r)
		}
	}
	press(d, "/", "燈塔", "enter")
	for _, w := range []int{40, 60, 80, 100, 181} {
		d.resize(w, 30)
		d.t = 9
		for y, l := range d.draw() {
			if aw := ansi.StringWidth(l); aw != w {
				t.Fatalf("寬 %d 第 %d 列寬度不符：%d", w, y, aw)
			}
		}
	}
}

// 好幾個詞對在不同地方，算最後面的那個；顯示的是清單上看不到的那個詞
func TestSearchRank(t *testing.T) {
	d := fakeDesk(t, 1, 1)
	d.resize(181, 53)
	c := d.cur
	c.name, c.title, c.said = "帆船計畫", "", []said{{c.when, "先看桅杆"}, {c.when, "帆船好了嗎"}}
	c.answer(reply{text: "沒關係\n**船錨**已經放下", state: replyDone})
	for q, want := range map[string]struct {
		rank int
		text string
	}{"帆船": {hitName, ""}, "帆船 桅杆": {hitSaid, "先看桅杆"}, "船錨 計畫": {hitReply, "**船錨**已經放下"}, "專案": {hitPlace, ""}, "沒有": {noHit, ""}} {
		if d.search(q); c.rank != want.rank || d.matched(c).text != want.text {
			t.Errorf("%s：第 %d 組，%q", q, c.rank, d.matched(c).text)
		}
	}
	// 標題只是第一句話時，算你說過的，要捲到那一句；/rename 取的名字也找得到
	c.said = []said{{c.when, "先看桅杆"}, {c.when, "好了嗎"}}
	c.s.Title, c.s.First, c.title, c.s.Name = "先看桅杆", "先看桅杆", "先看桅杆", "燈塔"
	if d.search("桅杆"); c.rank != hitSaid || d.matched(c).tag != 1 {
		t.Errorf("對在第一句：第 %d 組，第 %d 句", c.rank, d.matched(c).tag)
	}
	if d.search("燈塔"); c.rank != hitName || d.matched(c).text != "燈塔" {
		t.Errorf("/rename 的名字：第 %d 組，%q", c.rank, d.matched(c).text)
	}
	if got := near("一二三四五六七八九十一二三四五六a目標", [][]rune{[]rune("目標")}, 20); !strings.HasSuffix(got, "目標") {
		t.Errorf("在句尾的被截掉 %q", got)
	}
	if got := near("一二三四五六七八九十目標在這裡一二三四五六", [][]rune{[]rune("目標")}, 20); got != "…九十目標在這裡一二…" {
		t.Errorf("取出來 %q", got)
	}
}

// 三欄各自捲，離開再回來還在原地；窄到只有一欄時整個換過去
func TestFocus(t *testing.T) {
	d := fakeDesk(t, 40, 5)
	c := d.cur
	c.reply.text = strings.Repeat("一行\n\n", 99) + "結尾"
	c.said = slices.Repeat([]said{{c.when, "說過的"}}, 99)
	for _, w := range []int{181, 100, 60} {
		d.resize(w, 41)
		press(d, "right", "down", "down", "pgdown")
		rows := d.rows()
		if screen(d); d.focus != onTalk || d.tops[onTalk].top != rows || d.cur != c {
			t.Errorf("寬 %d：在第 %d 欄，捲到 %d", w, d.focus, d.tops[onTalk].top)
		}
		press(d, "right", "end", "left")
		if w == 181 && (d.focus != onTalk || d.tops[onTalk].top != rows) {
			t.Error("去右邊再回來，中間捲到別的地方")
		}
		if press(d, "end"); !strings.Contains(screen(d), map[bool]string{true: "結尾", false: "說過的"}[w == 181]) {
			t.Errorf("寬 %d：捲到底看不到結尾", w)
		}
		if press(d, "esc"); d.focus != onList || !strings.Contains(screen(d), "名字 name") {
			t.Errorf("寬 %d：Esc 沒有回清單", w)
		}
		d.settle(c)
	}
	d.resize(181, 41) // 右邊欄隨著視窗變窄不見了，就退到中間
	press(d, "right", "right")
	if d.resize(120, 30); d.focus != onTalk {
		t.Errorf("縮窄以後在第 %d 欄", d.focus)
	}
}

func TestSettings(t *testing.T) {
	e := newEnv(t)
	e.claude("a", "cli")
	e.claude("b", "cli")
	must(t, e.hub.SetName("claude:a", "甲"))
	must(t, e.hub.Ignore("claude:b"))
	writeJSONL(t, configPath(e.home), `{"resume": {"codex": ["fake-codex", ""]}, "mine": 1}`)
	e.hub.conf, _ = readConfig(e.home)
	must(t, os.MkdirAll(filepath.Join(e.home, "bin"), 0o755))
	e.fakeCLI("my claude", "log")
	d := newDesk(e.hub)
	d.resize(181, 60)
	choose := func(name string) tea.Cmd {
		t.Helper()
		list, _, _ := d.widths()
		return click(d, list+5, openSetting(t, d, name).y)
	}
	saved := func() string { return strings.Join(strings.Fields(readFile(t, configPath(e.home))), "") }

	// 按鍵：換掉、撞到就對調、按了真的有用、提示跟著變
	choose("命名")
	// 等按鍵的小視窗開著時，背後仍是設定頁的分頁列與焦點光
	if s := screen(d); d.mode != binding || strings.Contains(s, "全部按鍵 ─") || !strings.Contains(s, "清單   按鍵") || !d.focusActive(d.light(9)) {
		t.Errorf("等按鍵時背後不是設定頁：mode=%d\n%s", d.mode, s)
	}
	if press(d, "m"); d.mode != atSettings || d.hub.conf.Keys["name"] != "m" {
		t.Fatalf("改按鍵：%v", d.hub.conf.Keys)
	}
	choose("忽略")
	press(d, "m")
	if press(d, "esc"); d.hub.conf.Keys["ignore"] != "m" || d.hub.conf.Keys["name"] != "I" {
		t.Errorf("沒有對調：%v", d.hub.conf.Keys)
	}
	if !strings.Contains(saved(), `"keys":{"ignore":"m","name":"I"}`) || !strings.Contains(saved(), `"mine":1`) {
		t.Errorf("存成 %s", saved())
	}
	if press(d, "n"); d.mode != atList {
		t.Error("換掉的鍵還有作用")
	}
	if press(d, "I"); d.mode != naming {
		t.Error("新的鍵沒有作用")
	}
	if press(d, "mI"); d.field.Value() != "甲mI" {
		t.Errorf("打字時變成 %q", d.field.Value())
	}
	if press(d, "esc"); !strings.Contains(screen(d), "I 命名") {
		t.Error("底下的提示沒有跟著變")
	}
	choose("找")
	if press(d, "j"); !strings.Contains(d.note, "不能") {
		t.Error("j 也收了")
	}
	choose("找")
	if press(d, "up"); !strings.Contains(d.note, "不能") || d.hub.conf.Keys["find"] != "" {
		t.Error("方向鍵也收了")
	}
	if choose("全部還原預設"); len(d.hub.conf.Keys) > 0 || strings.Contains(saved(), "keys") {
		t.Errorf("沒有還原：%s", saved())
	}

	choose("claude")
	press(d, "ctrl+u", `"my claude" ""`, "enter")
	if got := d.hub.conf.Resume["claude"]; !slices.Equal(got, []string{"my claude", ""}) || !strings.Contains(saved(), `"codex":["fake-codex",""]`) {
		t.Errorf("接續的指令 %q，存成 %s", got, saved())
	}
	choose("claude")
	if press(d, "ctrl+u", "nothere", "enter"); !strings.Contains(d.note, "找不到") || d.hub.conf.Resume["claude"][0] != "my claude" {
		t.Error("沒有的指令也收了")
	}
	choose("claude")
	if press(d, "ctrl+u", "enter"); d.hub.conf.Resume["claude"] != nil {
		t.Error("清空沒有還原預設")
	}

	if choose("標題"); d.sky.rows != 3 || !strings.Contains(saved(), `"title":"small"`) {
		t.Errorf("標題：%d 列，%s", d.sky.rows, saved())
	}
	if choose("頂欄時間"); !d.skyNow() || !strings.Contains(saved(), `"sky":"now"`) || !strings.Contains(screen(d), "現在 ") {
		t.Errorf("頂欄時間：%s", saved())
	}
	if choose("頂欄時間"); d.skyNow() || strings.Contains(saved(), "sky") {
		t.Errorf("頂欄時間換回來：%s", saved())
	}
	choose("語言")
	if choose("Language"); slices.ContainsFunc(openSetting(t, d, "修好登入").l, func(r run) bool { return strings.Contains(r.text, "gone") }) {
		t.Error("換語言以後，忽略的對話認不出來")
	}
	if choose("修好登入"); len(e.hub.ignored) != 0 {
		t.Error("沒有還原忽略的")
	}
	if press(d, "esc", "u"); len(d.found) != 2 {
		t.Errorf("還原後列出 %s", listed(d))
	}
	defer func() { english = false }()
	if choose("語言"); !english || !strings.Contains(screen(d), "Appearance") || !strings.Contains(saved(), `"lang":"en"`) {
		t.Error("沒有換成英文")
	}
}

func TestArgs(t *testing.T) {
	for _, argv := range [][]string{{"fake-claude", ""}, {"a b", `C:\x\y.exe`, "--flag=1"}, {"sh", "-c", `echo "x y"`}, {"codex"}} {
		if got := splitArgs(joinArgs(argv)); !slices.Equal(got, argv) {
			t.Errorf("%q → %s → %q", argv, joinArgs(argv), got)
		}
	}
	if got := splitArgs(`  a  "b c`); !slices.Equal(got, []string{"a", "b c"}) {
		t.Errorf("少一個引號：%q", got)
	}
}
