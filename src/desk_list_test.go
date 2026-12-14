package src

import (
	"math"
	"os"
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
	if !again.folds["project "+next.name] || len(again.folds) != 1 {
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

// 依專案有窗口與折疊組時，左欄滾輪順過折疊組且不破壞清單窗口
func TestWheelWindowedFolded(t *testing.T) {
	d := fakeDesk(t, 400, 3)
	d.resize(181, 53)
	press(d, "p")
	for _, g := range d.groups[1:] {
		d.fold(g.name)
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

// 溫暖時間方向 A：剛打開時天空停在現在（右兩欄仍正常顯示第 1 段），一動就從現在飛去對話時刻；點頂欄天空可隨時切換現在↔對話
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

	// 點頂欄天空，切回現在；再換到第 2 段，立刻退出現在並飛向第 2 段時刻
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

	// 在設定頁開著時點頂欄天空不退出設定頁
	press(d, ",")
	screen(d)
	click(d, 40, 2)
	if d.mode != atSettings || !d.showingNow() {
		t.Fatalf("設定頁點頂欄不該退出設定頁且應切回現在：mode=%d showingNow=%v", d.mode, d.showingNow())
	}
}
