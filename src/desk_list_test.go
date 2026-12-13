package src

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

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
