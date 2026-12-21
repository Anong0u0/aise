package src

import (
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// 天空下面那一列，和每個欄名的上下，在哪個畫面都要空著
func TestGaps(t *testing.T) {
	for _, focus := range []string{"off", "", "beam"} {
		for _, size := range [][2]int{{181, 54}, {120, 30}, {60, 24}, {40, 14}} {
			d := fakeDesk(t, 40, 5)
			d.hub.conf.Focus = focus
			d.resize(size[0], size[1])
			for _, keys := range []string{"", "p", "left", "right", "right", "esc", "/", "字", "enter", "tab", "esc", "tab", "tab", "?", "esc", ",", "down", "down", "down", "down", "down", "enter"} {
				if keys != "" {
					press(d, keys)
				}
				d.t += 9
				screen(d)
				list, talk, _ := d.widths()
				blank := func(y, to int) {
					row := d.canvas.row(y)
					for x := range to {
						c := row[x]
						barTop := y == d.sky.rows && focus != "off" && c.ch == '▔'
						if c.ch != ' ' && c.ch != '│' && !barTop {
							t.Fatalf("focus=%q %v 按 %q：第 %d 列第 %d 格不是空的 %q", focus, size, keys, y, x, string(c.ch))
						}
						if focus == "off" && x > 0 && c.ch == ' ' && row[x-1].ch == ' ' && c.bg != row[x-1].bg {
							t.Fatalf("focus=%q %v 按 %q：第 %d 列第 %d 格底色不齊", focus, size, keys, y, x)
						}
					}
				}
				blank(d.sky.rows, d.w)
				blank(d.sky.rows+2, d.w)
				if !d.chartShown() && (talk > 0 || d.focus == onList && !d.mode.paged()) {
					blank(d.listTop()-1, list)
				}
			}
		}
	}
}

// 收起一組：只剩組名，↑↓ 停在上面一次，→ 展開；點組名也行；兩種排法分開記，下次打開還在
func TestFold(t *testing.T) {
	d := fakeDesk(t, 40, 5)
	d.hub.tools = NewHub(t.TempDir()).tools
	d.resize(181, 53)
	d.applyHintPreset(1)
	press(d, "p", "down")
	first, next, cur := d.groups[0], d.groups[1], d.cur
	inside := func(g *group) bool {
		return slices.ContainsFunc(g.convos, func(c *convo) bool { return rowOf(d, c) >= 0 })
	}
	if press(d, "left"); !first.folded || inside(first) || d.cur != cur || !strings.Contains(screen(d), "▸ "+first.name) {
		t.Fatalf("← 沒有收起來：\n%s", screen(d))
	}
	if s := screen(d); !strings.Contains(s, "→ 展開") || strings.Contains(s, "← 收起") {
		t.Error("停在收起來的組，底下的提示不對")
	}
	if press(d, "down"); d.cur != next.convos[0] {
		t.Errorf("往下停在 %s", d.cur.name)
	}
	if press(d, "up"); d.foldedHere() != first {
		t.Errorf("往上沒有停在收起來的組")
	}
	if press(d, "]"); d.cur != next.convos[0] {
		t.Errorf("] 跳到 %s", d.cur.name)
	}
	press(d, "[")
	if cmd := press(d, "enter"); cmd != nil || d.leaving || first.folded {
		t.Error("在收起來的組按 Enter，不是展開")
	}
	press(d, "left")
	if press(d, "right"); first.folded || d.focus != onList {
		t.Error("→ 沒有展開")
	}
	if press(d, "right"); d.focus != onTalk {
		t.Error("展開以後 → 沒有進中間欄")
	}

	clickOn(t, d, "▾ "+next.name, d.sky.rows)
	if !next.folded || inside(next) || d.focus != onList {
		t.Error("點組名沒有收起來")
	}
	again := &desk{hub: d.hub}
	again.recall()
	if !again.folds[next.key] || len(again.folds) != 1 {
		t.Errorf("記成 %v", again.folds)
	}
	if press(d, "p"); slices.ContainsFunc(d.groups, func(g *group) bool { return g.folded }) {
		t.Error("換成依時間，也跟著收起來")
	}
	press(d, "p")
	if press(d, "/", "name", "enter"); slices.ContainsFunc(d.groups, func(g *group) bool { return g.folded }) || strings.Contains(screen(d), "▾") {
		t.Error("搜尋結果被收起來，或畫了收起的記號")
	}
	press(d, "esc")
	if clickOn(t, d, "▸ "+next.name, d.sky.rows); !inside(next) {
		t.Error("點收起來的組名沒有展開")
	}
	press(d, "tab", "space")
	if clickOn(t, d, "▾ "+next.name, d.sky.rows); !next.folded || d.chartShown() {
		t.Error("從作息圖進到三欄，點組名又回作息圖了")
	}
}

func TestFoldGroups(t *testing.T) {
	d := fakeDesk(t, 400, 5)
	d.resize(120, 24)
	for _, mode := range []string{"時間", "專案"} {
		if mode == "專案" {
			press(d, "p")
		}
		press(d, "end")
		cur, last := d.cur, d.groups[len(d.groups)-1]
		check := func(key string, others, selected bool) {
			t.Helper()
			press(d, key)
			for _, g := range d.groups {
				want := others
				if g == last {
					want = selected
				}
				if g.folded != want {
					t.Fatalf("依%s按 %s 後，%s 收起 = %v", mode, key, g.name, g.folded)
				}
			}
			if d.cur != cur {
				t.Fatalf("依%s按 %s 後換了對話", mode, key)
			}
			if selected {
				find(t, d, "▸ "+last.name, d.listTop())
			} else if rowOf(d, cur) < 0 {
				t.Fatalf("依%s按 %s 後，看不到選中的對話", mode, key)
			}
		}
		screen(d)
		d.pin()
		check("-", true, true)
		check("right", true, false)
		check("*", false, true)
		check("+", false, false)
		check("left", false, true)
		check("*", true, false)
	}
	d.recall()
	for range 2 {
		press(d, "p")
		for i, g := range d.groups {
			if g.folded != (i < len(d.groups)-1) {
				t.Fatalf("重開後 %s 收起 = %v", g.name, g.folded)
			}
		}
	}
}

func TestFoldGroupKeys(t *testing.T) {
	d := fakeDesk(t, 40, 5)
	d.resize(181, 53)
	press(d, "/", "name", "enter", "-")
	if len(d.folds) != 0 || d.foldedHere() != nil {
		t.Fatal("搜尋結果被收起")
	}
	press(d, "esc", "tab", "*")
	if !d.chartShown() || len(d.folds) != 0 {
		t.Fatal("在作息圖改到了清單")
	}
	press(d, "tab", "?")
	clickOn(t, d, "收起所有群組", d.sky.rows)
	if d.mode != atList || len(d.folds) != len(d.groups) {
		t.Fatal("點說明頁沒有收起所有群組")
	}
	press(d, "?")
	clickOn(t, d, "展開所有群組", d.sky.rows)
	if len(d.folds) != 0 {
		t.Fatal("點說明頁沒有展開所有群組")
	}
}

func TestFoldGroupBinding(t *testing.T) {
	e := newEnv(t)
	e.claude("a", "cli")
	must(t, e.hub.SetName("claude:a", "甲"))
	e.hub.conf.Keys = keymap{"help": "*"}
	d := newDesk(e.hub)
	d.resize(181, 60)
	if press(d, "*"); d.mode != atHelp || d.label("*") != "?" {
		t.Fatal("新按鍵沒有和原本自訂的按鍵對調")
	}
	clickOn(t, d, "反轉每組的開合狀態", d.sky.rows)
	if d.foldedHere() == nil {
		t.Fatal("點說明頁沒有反轉")
	}
	openSetting(t, d, "反轉每組的開合狀態")
	clickOn(t, d, "反轉每組的開合狀態", d.sky.rows)
	press(d, "x", "esc", "?")
	if d.foldedHere() == nil || d.label("*") != "x" {
		t.Fatalf("自訂反轉鍵後，舊鍵仍有效或顯示錯誤：%v %v %v", d.mode, d.hub.conf.Keys, d.folds)
	}
	if press(d, "x"); d.foldedHere() != nil {
		t.Fatal("自訂的反轉鍵無效")
	}
}

// 依專案有窗口與折疊組時，左欄滾輪順過折疊組且不破壞清單窗口
func TestWheelWindowedFolded(t *testing.T) {
	d := fakeDesk(t, 400, 3)
	d.resize(181, 53)
	press(d, "p")
	for _, g := range d.groups[1:] {
		d.fold(g.key)
	}
	if !slices.ContainsFunc(d.entries(), isWindowed) {
		t.Fatal("測試前提：大專案應收成窗口")
	}
	steps := d.steps()
	press(d, "end")
	last, prev := steps[len(steps)-1], steps[len(steps)-2]
	if roll(d, 5, 20, -1); d.cur != prev || !slices.ContainsFunc(d.entries(), isWindowed) {
		t.Fatalf("左欄滾輪往上 1 格：cur=%s（應為 %s）windowed=%v", d.cur.name, prev.name, slices.ContainsFunc(d.entries(), isWindowed))
	}
	if roll(d, 5, 20, 1); d.cur != last || !slices.ContainsFunc(d.entries(), isWindowed) {
		t.Fatalf("左欄滾輪往下 1 格：cur=%s（應為 %s）windowed=%v", d.cur.name, last.name, slices.ContainsFunc(d.entries(), isWindowed))
	}
}

// 捲動、收起一組，都不會讓清單換一種疏密；放得下就沒有捲軸
func TestListSteady(t *testing.T) {
	spaced := func(d *desk) int {
		return len(slices.DeleteFunc(d.entries(), func(e entry) bool { return e != entry{} }))
	}
	for _, byProj := range []bool{true, false} {
		for h := 30; h < 110; h++ {
			d := fakeDesk(t, 40, 5)
			d.byProj = byProj
			d.regroup()
			d.resize(181, h)
			before, fits := spaced(d), len(d.entries()) <= d.listRows()
			if roll(d, 5, 20, 2); (spaced(d) > 0) != (before > 0) {
				t.Fatalf("高 %d 依專案 %v：捲動後空列從 %d 變 %d", h, byProj, before, spaced(d))
			}
			if bar := slices.ContainsFunc(d.mouse.spots, func(s spot) bool { return s.bar != nil && s.x0 < 56 }); bar && fits && !slices.ContainsFunc(d.groups, func(g *group) bool { return len(g.convos) > d.listRows()/3 }) {
				t.Fatalf("高 %d 依專案 %v：放得下還有捲軸", h, byProj)
			}
			if press(d, "left"); (spaced(d) > 0) != (before > 0) {
				t.Fatalf("高 %d 依專案 %v：收起一組，空列從 %d 變 %d", h, byProj, before, spaced(d))
			}
		}
	}
}

// 頂欄改成現在的時間：換段時太陽不動，過一分鐘才走；點是今天說過的每一句
func TestSkyNow(t *testing.T) {
	d := fakeDesk(t, 40, 5)
	d.resize(181, 53)
	d.hub.conf.Sky = "now"
	d.shine()
	for range 5 {
		press(d, "down")
	}
	if d.t += 9; wrapHour(d.sun.to) != 15 || !strings.Contains(screen(d), "現在 15:00") {
		t.Errorf("太陽在 %v：\n%s", d.sun.to, screen(d)[:900])
	}
	if d.handle(minuteMsg{}); math.Abs(wrapHour(d.sun.to)-hourOf(time.Now())) > .02 {
		t.Errorf("過一分鐘，太陽在 %v", d.sun.to)
	}
	d.hub.conf.Sky = ""
	if d.shine(); math.Abs(wrapHour(d.sun.to)-hourOf(d.cur.when)) > .001 {
		t.Errorf("換回來，太陽在 %v，這段是 %v", wrapHour(d.sun.to), d.cur.when)
	}
}

// 剛打開時天空停在現在（右兩欄仍正常顯示第 1 段），一動就從現在飛去對話時刻；點頂欄天空可隨時切換現在↔對話
func TestWarmSkyOpening(t *testing.T) {
	e := newEnv(t)
	old1 := time.Date(2026, 12, 13, 2, 30, 0, 0, time.Local)
	old2 := time.Date(2026, 12, 13, 21, 15, 0, 0, time.Local)
	for _, s := range []struct {
		id, name string
		at       time.Time
	}{{"s1", "昨晚深夜", old1}, {"s2", "昨晚九點", old2}} {
		p := e.claude(s.id, "cli")
		writeJSONL(t, p, m{"type": "user", "entrypoint": "cli", "cwd": e.cwd, "message": m{"content": s.name}})
		must(t, os.Chtimes(p, s.at, s.at))
		must(t, e.hub.SetName("claude:"+s.id, s.name))
	}
	d := newDesk(e.hub)
	d.resize(181, 53)
	d.t = 9

	if d.cur == nil || d.cur.s.ID != "s2" || !d.showingNow() || d.skyNow() {
		t.Fatalf("剛打開狀態不對：cur=%v showingNow=%v skyNow=%v", d.cur, d.showingNow(), d.skyNow())
	}
	if s := screen(d); !strings.Contains(s, "現在 ") || !strings.Contains(s, "昨晚九點") {
		t.Errorf("剛打開應顯示現在天空與第 1 段內容：\n%s", s[:1200])
	}

	screen(d)
	click(d, 10, rowOf(d, d.cur))
	d.t += 9
	if d.showingNow() || math.Abs(wrapHour(d.sun.to)-hourOf(old2)) > .01 {
		t.Fatalf("點第 1 段未飛向該段時刻：showingNow=%v sun=%v want=%v", d.showingNow(), wrapHour(d.sun.to), hourOf(old2))
	}

	click(d, 40, 2)
	d.t += 9
	if !d.showingNow() || !strings.Contains(screen(d), "現在 ") {
		t.Fatalf("點頂欄天空未切回現在：showingNow=%v", d.showingNow())
	}
	press(d, "down")
	d.t += 9
	if d.cur.s.ID != "s1" || d.showingNow() || math.Abs(wrapHour(d.sun.to)-hourOf(old1)) > .01 {
		t.Fatalf("換段未退出現在或太陽未走到第 2 段：cur=%s showingNow=%v sun=%v want=%v", d.cur.s.ID, d.showingNow(), wrapHour(d.sun.to), hourOf(old1))
	}

	press(d, ",")
	screen(d)
	click(d, 40, 2)
	if d.mode != atSettings || !d.showingNow() {
		t.Fatalf("設定頁點頂欄不該退出設定頁且應切回現在：mode=%d showingNow=%v", d.mode, d.showingNow())
	}
}

func TestFoldProjectPaths(t *testing.T) {
	e := newEnv(t)
	first := filepath.Join(e.home, "AES", "backend")
	second := filepath.Join(e.home, "donate", "backend")
	e.codexFolders(first)
	must(t, e.hub.SetName("codex:a", "甲"))
	e.cwd = second
	e.claude("b", "cli")
	e.cwd = filepath.Join(e.home, "batch", "backend")
	e.claude("c", "sdk-cli")
	must(t, writeCache(e.hub.viewPath(), []byte(`{"byProject":true,"folded":["project backend","project other"]}`)))
	d := newDesk(e.hub)
	if len(d.groups) != 1 || !d.groups[0].folded || d.groups[0].name != "backend" {
		t.Fatal("沒有繼承舊設定")
	}
	press(d, "right")
	d = newDesk(e.hub)
	d.resize(181, 53)
	check := func(n int, states map[string]bool) {
		t.Helper()
		if len(d.groups) != n {
			t.Fatalf("groups=%d want=%d", len(d.groups), n)
		}
		for _, g := range d.groups {
			if folded, ok := states[g.name]; !ok || g.folded != folded {
				t.Fatalf("%s folded=%v, want %v", g.name, g.folded, states)
			}
		}
	}
	check(1, map[string]bool{"backend": false})
	press(d, "u")
	names := map[string]bool{"AES" + sep + "backend": false, "donate" + sep + "backend": true}
	check(2, names)
	clickOn(t, d, "▸ donate"+sep+"backend", d.sky.rows)
	names["donate"+sep+"backend"] = false
	check(2, names)
	press(d, "a")
	names["batch"+sep+"backend"] = true
	check(3, names)
	d.only = "codex"
	d.gather("")
	check(1, map[string]bool{"backend": false})
	press(d, "left")
	d.only = ""
	d.gather("")
	names["AES"+sep+"backend"] = true
	check(3, names)
	d.remember()
	d = newDesk(e.hub)
	check(3, names)
	if d.legacyFolds["backend"] || !d.legacyFolds["other"] {
		t.Fatal(d.legacyFolds)
	}
}

// 有大專案時沒有捲軸，上面捲掉的要從組名看得出來
func TestPinnedGroupRange(t *testing.T) {
	d := fakeDesk(t, 60, 3)
	d.byProj = true
	for i, c := range d.convos {
		c.proj = "大" + string(rune('A'+i%4))
		if i < 6 {
			c.proj = "小"
		}
		c.s.Cwd = "/home/x/" + c.proj
	}
	d.regroup()
	d.resize(120, 30)
	d.list = listView{top: 2, loose: true, around: d.cur.s.Key()}
	s := screen(d)
	if got := regexp.MustCompile(`\d+–\d+ / \d+`).FindAllString(s, -1); !slices.Equal(got, []string{"3–6 / 6", "1–6 / 14", "1–6 / 14"}) {
		t.Errorf("組名寫的範圍和看得到的不符 %v：\n%s", got, s)
	}
}

func TestFoldMissingProjectSpelling(t *testing.T) {
	d := fakeDesk(t, 2, 7)
	d.byProj = true
	for i, c := range d.convos {
		c.proj = []string{"myapp", "MyApp"}[i]
		c.s.Cwd = filepath.Join("work", c.proj)
		c.s.cwdKey = filepath.Join("work", "myapp")
	}
	for range 2 {
		d.regroup()
		if len(d.groups) != 1 || d.groups[0].name != "MyApp" {
			t.Fatal(d.groups)
		}
		slices.Reverse(d.found)
	}
}
