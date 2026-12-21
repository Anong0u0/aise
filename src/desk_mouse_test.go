package src

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func click(d *desk, x, y int) tea.Cmd {
	screen(d)
	at := tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}
	d.handle(tea.MouseClickMsg(at))
	return d.handle(tea.MouseReleaseMsg(at))
}

// finish 跑完 cmd，結果交回 d
func finish(d *desk, cmd tea.Cmd) {
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			finish(d, c)
		}
		return
	}
	d.handle(msg)
}

// find 是畫面上某段字在第幾格、第幾列；從第 from 列往下找
func find(t *testing.T, d *desk, text string, from int) (int, int) {
	t.Helper()
	for y, l := range strings.Split(screen(d), "\n") {
		if before, _, ok := strings.Cut(l, text); ok && y >= from {
			return cells(before), y
		}
	}
	t.Fatalf("畫面上沒有 %q：\n%s", text, screen(d))
	return 0, 0
}

func clickOn(t *testing.T, d *desk, text string, from int) tea.Cmd {
	t.Helper()
	x, y := find(t, d, text, from)
	return click(d, x, y)
}

func roll(d *desk, x, y, n int) {
	b := tea.MouseWheelDown
	if n < 0 {
		b, n = tea.MouseWheelUp, -n
	}
	for range n {
		screen(d)
		d.handle(tea.MouseWheelMsg{X: x, Y: y, Button: b})
	}
}

func rowOf(d *desk, c *convo) int {
	screen(d)
	i := slices.IndexFunc(d.mouse.spots, func(s spot) bool { return s.c == c })
	if i < 0 {
		return -1
	}
	return d.mouse.spots[i].y0
}

func TestMouseList(t *testing.T) {
	// 清單全部放得下時，左欄滾輪也要能一格一段切換 session
	short := fakeDesk(t, 8, 2)
	short.resize(181, 53)
	o := short.order()
	if roll(short, 5, 20, 2); short.cur != o[2] {
		t.Fatalf("短清單滾輪下 2 格：停在 %s，應為 %s", short.cur.name, o[2].name)
	}
	if roll(short, 5, 20, -1); short.cur != o[1] {
		t.Fatalf("短清單滾輪上 1 格：停在 %s，應為 %s", short.cur.name, o[1].name)
	}
	short.focusOn(onTalk)
	if roll(short, 5, 20, 1); short.cur != o[2] || short.focus != onTalk {
		t.Fatalf("左欄滾輪換段不應跳焦點：cur=%s focus=%d", short.cur.name, short.focus)
	}

	d := fakeDesk(t, 200, 3)
	d.resize(181, 53)
	order := d.order()
	roll(d, 5, 20, 4)
	if d.cur != order[4] || d.list.loose {
		t.Fatalf("滾輪下 4 格：停在 %s（應為 %s），loose=%v", d.cur.name, order[4].name, d.list.loose)
	}
	roll(d, 5, 20, 40)
	if d.cur != order[44] || rowOf(d, order[44]) < 0 {
		t.Fatalf("滾輪自動跟捲失敗：cur=%s row=%d", d.cur.name, rowOf(d, order[44]))
	}
	c := order[30]
	y := rowOf(d, c)
	if click(d, 10, y); d.cur != c || rowOf(d, c) != y {
		t.Fatalf("點一下選到 %s，那列從 %d 跑到 %d", d.cur.name, y, rowOf(d, c))
	}
	if press(d, "down"); d.cur != order[31] || d.list.loose {
		t.Error("點過以後用鍵盤走，清單沒有跟著回來")
	}

	// 打字搜尋時在左欄滾輪：結束打字、留住結果並切換選中段
	press(d, "/", "名字")
	found := d.order()
	if roll(d, 5, 20, 1); d.mode != atList || d.query == "" || d.cur != found[1] {
		t.Fatalf("搜尋中左欄滾輪：mode=%d query=%q cur=%s", d.mode, d.query, d.cur.name)
	}
	press(d, "esc")

	// 依專案有窗口與折疊組時：滾輪跟鍵盤一樣順過窗口並在折疊組只停一次
	press(d, "p")
	d.fold(d.groups[0].key)
	steps := d.steps()
	d.settle(steps[0])
	if roll(d, 5, 20, 1); d.cur != steps[1] {
		t.Fatalf("折疊組滾輪下 1 格：停在 %s，應為 %s", d.cur.name, steps[1].name)
	}
}

func TestMouseWheelSettings(t *testing.T) {
	d := fakeDesk(t, 4, 1)
	d.resize(181, 54)
	press(d, ",")
	n := d.settingCount()
	// 大視窗全部放得下時，設定頁滾輪一格移動一項
	if roll(d, 120, 20, 3); d.pick != 3 || !d.follow {
		t.Fatalf("設定頁滾輪下 3 格：pick=%d follow=%v", d.pick, d.follow)
	}
	if roll(d, 120, 20, -1); d.pick != 2 {
		t.Fatalf("設定頁滾輪上 1 格：pick=%d", d.pick)
	}
	// 滾過底端不累積超界值，往上 1 格立刻動
	roll(d, 120, 20, n+10)
	if d.pick != n-1 {
		t.Fatalf("設定頁滾到底：pick=%d want=%d", d.pick, n-1)
	}
	if roll(d, 120, 20, -1); d.pick != n-2 {
		t.Fatalf("設定頁從底往上 1 格：pick=%d want=%d", d.pick, n-2)
	}
	// 小視窗溢位時自動跟捲；窄視窗（talk==0）同樣有效。按鍵分頁最長
	d.resize(45, 20)
	d.openSheet(2)
	n = d.settingCount()
	roll(d, 20, 10, n+5)
	screen(d)
	if d.pick != n-1 || d.scroll == 0 {
		t.Fatalf("窄視窗設定頁滾輪未跟捲：pick=%d scroll=%d", d.pick, d.scroll)
	}
}

func TestMouseClicks(t *testing.T) {
	d := fakeDesk(t, 40, 5)
	d.resize(181, 53)
	base := d.sky.rows
	clickOn(t, d, "找名稱、你說過的", base)
	if d.mode != finding {
		t.Fatal("點搜尋框沒有開始打字")
	}
	press(d, "名字 字")
	x, y := find(t, d, "/ 名字 字", base)
	if click(d, x+2+2, y); d.field.at != 1 {
		t.Errorf("點在第二個字前面，游標在 %d", d.field.at)
	}
	if cmd := clickOn(t, d, "Enter 不再打字", base); cmd != nil || d.leaving || d.mode != atList || d.query == "" {
		t.Error("點「不再打字」不是只停下來")
	}
	press(d, "/")
	row := d.order()[3]
	if click(d, 10, rowOf(d, row)); d.mode != atList || d.cur != row || d.query == "" {
		t.Error("打字找時點結果，沒有直接選")
	}
	if clickOn(t, d, "Esc 清掉", base); d.query != "" {
		t.Error("點 Esc 沒有清掉搜尋")
	}
	if clickOn(t, d, "依時間", base); !d.byProj {
		t.Error("點「依時間」沒有換成依專案")
	}
	if clickOn(t, d, "? 全部按鍵", base); d.mode != atHelp {
		t.Fatal("點 ? 沒有開說明")
	}
	if clickOn(t, d, "忽略，之後不再列出", base); d.todo != 'I' || d.mode != atList {
		t.Fatal("在說明頁點「忽略」沒有跳視窗")
	}
	if clickOn(t, d, "忽略這段對話？", base); d.todo != 'I' {
		t.Error("點在視窗裡的空白處也關掉了")
	}
	cur := d.cur
	if click(d, 10, base+6); d.todo != 0 || d.cur != cur {
		t.Error("點視窗外面沒有取消，或點到後面的清單")
	}
	press(d, "n")
	if click(d, 10, base+6); d.mode != atList || d.cur != cur {
		t.Error("命名時點視窗外面沒有取消")
	}
	press(d, "I")
	if clickOn(t, d, "N 取消", base); d.todo != 0 || len(d.hub.ignored) > 0 {
		t.Error("點取消沒有取消")
	}
	press(d, "I")
	if clickOn(t, d, "y 忽略", base); d.hub.ignored[cur.s.Key()] == "" {
		t.Error("點 y 沒有忽略")
	}
}

func TestMouseOpen(t *testing.T) {
	d := fakeDesk(t, 40, 7)
	d.hub.tools = NewHub(t.TempDir()).tools
	for _, c := range d.convos {
		c.s.Cwd = ""
	}
	d.resize(181, 53)
	c := d.order()[4]
	y := rowOf(d, c)
	if cmd := click(d, 8, y); cmd != nil || d.leaving {
		t.Fatal("點一下就接續了")
	}
	if cmd := click(d, 30, y); cmd == nil || !d.leaving || d.cur != c {
		t.Fatal("點兩下沒有接續")
	}
	if v := d.View(); v.MouseMode != tea.MouseModeNone {
		t.Error("交出終端機前沒有關掉滑鼠回報")
	}
	d.leaving = false
	click(d, 8, y)
	d.mouse.lastAt = time.Now().Add(-time.Second)
	if cmd := click(d, 8, y); cmd != nil {
		t.Error("隔很久的兩下也算連點")
	}

	// 滾輪捲中右欄不換焦點、底列不跳動；第一次 Esc 先收回捲動不離開；點欄內才進去
	c.reply.text = strings.Repeat("一行\n\n", 99)
	c.said = slices.Repeat([]said{{c.when, "更早說過的話"}}, 60)
	d.relay()
	beforeFooter := strings.Split(screen(d), "\n")[d.h-1]
	if roll(d, 100, 30, 2); d.focus != onList || d.tops[onTalk].top != 6 || !d.tops[onTalk].peek {
		t.Fatalf("在內容上捲：在第 %d 欄，捲到 %d，peek=%v", d.focus, d.tops[onTalk].top, d.tops[onTalk].peek)
	}
	if afterFooter := strings.Split(screen(d), "\n")[d.h-1]; afterFooter != beforeFooter {
		t.Errorf("滾輪捲中間欄時底列跳動：\n前：%s\n後：%s", beforeFooter, afterFooter)
	}
	if cmd := press(d, "esc"); cmd != nil || d.tops[onTalk].peek || d.focus != onList {
		t.Fatalf("捲開後按 Esc 沒有先收回捲動，或直接離開了：cmd=%v peek=%v focus=%d", cmd, d.tops[onTalk].peek, d.focus)
	}
	// 點右邊欄捲軸也不換焦點
	if click(d, d.w-1, 45); d.focus != onList || !d.tops[onPast].peek || d.tops[onPast].top == 0 {
		t.Fatalf("點右邊捲軸：focus=%d top=%d peek=%v", d.focus, d.tops[onPast].top, d.tops[onPast].peek)
	}
	if cmd := press(d, "esc"); cmd != nil || d.tops[onPast].peek {
		t.Fatalf("捲右欄後按 Esc 沒有收回：cmd=%v peek=%v", cmd, d.tops[onPast].peek)
	}
	// 捲開右欄後縮窄視窗使右欄消失，不該再吃掉 Esc
	click(d, d.w-1, 45)
	d.resize(100, 30)
	if d.peeking() {
		t.Error("縮窄讓右欄消失後，peeking() 仍為 true")
	}
	d.resize(181, 53)
	next := d.order()[6]
	if click(d, 8, rowOf(d, next)); d.cur != next || d.focus != onList {
		t.Error("點清單沒有回到清單")
	}
	if click(d, 170, 40); d.focus != onPast {
		t.Error("點右邊那欄沒有進去")
	}
	if clickOn(t, d, "← 回中間", d.sky.rows); d.focus != onTalk {
		t.Error("點 ← 沒有回中間")
	}
	press(d, "esc")

	press(d, "tab")
	screen(d)
	i := slices.IndexFunc(d.mouse.spots, func(s spot) bool { return s.on != nil && s.c != d.cur && s.x1-s.x0 > 2 })
	s := d.mouse.spots[i]
	top := d.view.top
	if click(d, s.x0+1, s.y0); d.cur != s.c || !d.foothold(d.plan).same(s.on) || d.view.top != top {
		t.Error("點作息圖的方塊，沒有停在那一條")
	}
	if roll(d, 100, 20, 3); d.cur != s.c || d.view.top == top && d.plan.tall > 45 {
		t.Error("作息圖捲不動，或換了一段")
	}
}

// 焦點在別欄、或右邊開著設定時，點左欄哪裡都回清單，不換對話；捲軸只捲動
func TestMouseBackToList(t *testing.T) {
	for _, keys := range [][]string{{"right"}, {"right", "right"}, {","}, {"right", "?"}} {
		for _, place := range []string{"清單下方", "搜尋框上方", "欄名橫線", "依時間"} {
			d := fakeDesk(t, 8, 2)
			d.resize(181, 53)
			press(d, keys...)
			cur, x, y := d.cur, 40, d.h-4
			switch place {
			case "搜尋框上方":
				y = d.sky.rows
			case "欄名橫線":
				_, y = find(t, d, "依時間", d.sky.rows)
			case "依時間":
				x, y = find(t, d, "依時間", d.sky.rows)
			}
			if click(d, x, y); d.mode != atList || d.focus != onList || d.cur != cur || d.byProj != (place == "依時間") {
				t.Errorf("按 %v 後點%s：mode=%d focus=%d 換段=%v 依專案=%v", keys, place, d.mode, d.focus, d.cur != cur, d.byProj)
			}
		}
	}

	// 作息圖開著時等於按 ←，回到作息圖；欄名和組名留在三欄，才看得到結果
	d := fakeDesk(t, 8, 2)
	d.resize(181, 53)
	press(d, "tab", "space")
	if clickOn(t, d, "依時間", d.sky.rows); d.focus != onTalk || !d.byProj {
		t.Fatalf("從作息圖點欄名：focus=%d 依專案=%v", d.focus, d.byProj)
	}
	if clickOn(t, d, "▾", d.listTop()); d.focus != onTalk || len(d.folds) != 1 {
		t.Fatalf("從作息圖點組名：focus=%d 收起=%v", d.focus, d.folds)
	}
	if click(d, 40, d.h-4); !d.chartShown() {
		t.Fatal("點空白沒有回作息圖")
	}

	d = fakeDesk(t, 200, 3)
	d.resize(181, 53)
	press(d, "right")
	list, _, _ := d.widths()
	if click(d, list-1, d.h-5); d.focus != onTalk || d.list.top == 0 {
		t.Fatalf("點左欄捲軸：focus=%d top=%d", d.focus, d.list.top)
	}
	d.resize(100, 30)
	list, _, _ = d.widths()
	press(d, "I")
	if x, y := find(t, d, "忽略這段對話？", d.sky.rows); x >= list {
		t.Fatalf("測試前提：小視窗應蓋到左欄，x=%d list=%d", x, list)
	} else if click(d, x, y); d.todo != 'I' || d.focus != onTalk {
		t.Fatalf("點小視窗換了焦點：todo=%c focus=%d", d.todo, d.focus)
	}
}

// 在同一塊上移動不重畫，換到別塊才重畫
func TestMouseMove(t *testing.T) {
	d := fakeDesk(t, 40, 9)
	d.resize(181, 53)
	screen(d)
	y := rowOf(d, d.order()[2])
	move := func(x, y int) bool { return settled(d, tea.MouseMotionMsg{X: x, Y: y}) != nil }
	if !move(5, y) || move(6, y) || !move(5, y+1) {
		t.Error("移動時重畫的時機不對")
	}
	if press(d, "down"); d.mouse.over {
		t.Error("按了鍵盤，滑鼠的反白還在")
	}
}

// 拖捲軸、分隔線、作息圖畫布
func TestMouseDrag(t *testing.T) {
	d := fakeDesk(t, 200, 3)
	d.resize(181, 53)
	drag := func(x0, y0, x1, y1 int) tea.Cmd {
		screen(d)
		d.handle(tea.MouseClickMsg{X: x0, Y: y0, Button: tea.MouseLeft})
		d.handle(tea.MouseMotionMsg{X: x1, Y: y1, Button: tea.MouseLeft})
		screen(d)
		return d.handle(tea.MouseReleaseMsg{X: x1, Y: y1, Button: tea.MouseLeft})
	}
	list, _, past := d.widths()
	cur, all := d.cur, len(d.entries())
	if drag(list-1, d.listTop(), list-1, 60); d.list.top != all-d.listRows() || d.cur != cur {
		t.Errorf("清單捲軸拖到底：%d，共 %d", d.list.top, all)
	}
	if click(d, list-1, d.listTop()); d.list.top != 0 {
		t.Errorf("點捲軸最上面：%d", d.list.top)
	}

	press(d, "tab")
	screen(d)
	base, most := d.sky.rows+3, d.plan.tall-(d.h-d.sky.rows-10)
	if drag(d.w-1, base, d.w-1, 60); d.view.top != most || d.cur != cur {
		t.Errorf("作息圖捲軸拖到底：%d，共 %d", d.view.top, most)
	}
	if click(d, d.w-1, base); d.view.top != 0 {
		t.Errorf("點作息圖捲軸最上面：%d", d.view.top)
	}

	// 先備好可接續的假環境，讓誤觸連點時 d.open() 會立刻離開或開視窗，不會被不存在的 Cwd 掩蓋
	d.hub.tools = NewHub(t.TempDir()).tools
	for _, c := range d.convos {
		c.s.Cwd, c.s.Running = "", false
	}

	// 作息圖畫布上下拖曳：1:1 捲動時間軸，且從方塊起手拖曳不會誤換段或誤觸連點
	screen(d)
	barSpot := d.mouse.spots[slices.IndexFunc(d.mouse.spots, func(s spot) bool { return s.on != nil && s.c != d.cur && s.y0 >= base+6 })]
	if drag(barSpot.x0+1, barSpot.y0, barSpot.x0+1, barSpot.y0-5); d.view.top != 5 || d.cur != cur {
		t.Fatalf("作息圖方塊往上拖 5 列：top=%d cur=%s（應留在 %s）", d.view.top, d.cur.name, cur.name)
	}
	screen(d)
	bar2 := d.mouse.spots[slices.IndexFunc(d.mouse.spots, func(s spot) bool { return s.on != nil && s.c == barSpot.c })]
	if cmd := click(d, bar2.x0+1, bar2.y0); cmd != nil || d.leaving || d.boxed() || d.cur != bar2.c {
		t.Fatalf("拖曳後單點不該接續：cmd=%v leaving=%v boxed=%v cur=%s", cmd, d.leaving, d.boxed(), d.cur.name)
	}
	d.roll(-d.view.top)
	screen(d)
	d.handle(tea.MouseClickMsg{X: 40, Y: base + 5, Button: tea.MouseLeft})
	d.handle(tea.MouseMotionMsg{X: 40, Y: base + 10, Button: tea.MouseLeft}) // 撞頂 clamp 在 0
	d.handle(tea.MouseMotionMsg{X: 40, Y: base + 8, Button: tea.MouseLeft})  // 立刻反轉往上 2 列
	d.handle(tea.MouseReleaseMsg{X: 40, Y: base + 8, Button: tea.MouseLeft})
	if d.view.top != 2 {
		t.Fatalf("作息圖撞頂反轉死區：top=%d want=2", d.view.top)
	}
	press(d, "I")
	screen(d)
	topBefore := d.view.top
	d.handle(tea.MouseClickMsg{X: 5, Y: base + 5, Button: tea.MouseLeft})
	d.handle(tea.MouseMotionMsg{X: 5, Y: base + 2, Button: tea.MouseLeft})
	d.handle(tea.MouseReleaseMsg{X: 5, Y: base + 2, Button: tea.MouseLeft})
	if d.todo != 0 || d.view.top != topBefore {
		t.Fatalf("取消小視窗順手拖到作息圖：todo=%v top=%d->%d", d.todo, topBefore, d.view.top)
	}
	// 在未選中方塊按下後同列滑出取消，400ms 內緊接著單點該方塊只會選中、不能誤判連點接續
	screen(d)
	barCancel := d.mouse.spots[slices.IndexFunc(d.mouse.spots, func(s spot) bool { return s.on != nil && s.c != d.cur })]
	prevCur := d.cur
	d.handle(tea.MouseClickMsg{X: barCancel.x0 + 1, Y: barCancel.y0, Button: tea.MouseLeft})
	d.handle(tea.MouseReleaseMsg{X: barCancel.x1 + 2, Y: barCancel.y0, Button: tea.MouseLeft})
	if d.cur != prevCur {
		t.Fatalf("滑出取消仍選中了：%s", d.cur.name)
	}
	if cmd := click(d, barCancel.x0+1, barCancel.y0); cmd != nil || d.leaving || d.boxed() || d.cur != barCancel.c {
		t.Fatalf("取消後單點誤判成連點：cmd=%v leaving=%v boxed=%v cur=%s", cmd, d.leaving, d.boxed(), d.cur.name)
	}
	screen(d)
	barOpen := d.mouse.spots[slices.IndexFunc(d.mouse.spots, func(s spot) bool { return s.on != nil && s.c != d.cur })]
	click(d, barOpen.x0+1, barOpen.y0)
	if cmd := click(d, barOpen.x0+1, barOpen.y0); cmd == nil || !d.leaving || d.cur != barOpen.c {
		t.Fatalf("作息圖連點方塊沒有接續：cmd=%v leaving=%v cur=%s", cmd, d.leaving, d.cur.name)
	}
	d.leaving = false
	press(d, "tab")

	drag(list, 20, 70, 20)
	if got, _, p := d.widths(); got != 70 || p != past {
		t.Errorf("拖第一條線到 70：清單 %d，右邊從 %d 變 %d", got, past, p)
	}
	drag(d.w-1-past, 20, d.w-1-30, 20)
	if _, _, p := d.widths(); p != 30 {
		t.Errorf("拖第二條線：%d", p)
	}
	again := &desk{hub: d.hub, w: d.w}
	if again.recall(); again.wide != d.wide {
		t.Errorf("沒有記住：%v", again.wide)
	}
	drag(70, 20, 170, 20)
	if _, talk, _ := d.widths(); talk < 30 {
		t.Errorf("拖過頭，中間剩 %d", talk)
	}
	x, _, _ := d.widths()
	click(d, x, 20)
	if click(d, x, 20); d.wide[onList] != 0 {
		t.Error("點兩下分隔線沒有還原")
	}
}

// 拖曳選字：只選那一欄，折行接回來，時間和線不要
func TestCopy(t *testing.T) {
	d := fakeDesk(t, 1, 3)
	d.resize(181, 53)
	c := d.cur
	c.name, c.title = "短", ""
	c.said = []said{{c.when.Add(-time.Hour), strings.Repeat("更早說的話", 9)}, {c.when, "最後 " + strings.Repeat("一二三四五", 20) + " end of the line"}}
	c.reply = reply{text: "第一行\n\n- 重點 `code`\n- 第二點", state: replyDone}
	d.relay()
	pick := func(from, to string) string {
		t.Helper()
		x0, y0 := find(t, d, from, d.sky.rows)
		x1, y1 := find(t, d, to, d.sky.rows)
		d.handle(tea.MouseClickMsg{X: x0, Y: y0, Button: tea.MouseLeft})
		d.handle(tea.MouseMotionMsg{X: x1 + cells(to) - 1, Y: y1, Button: tea.MouseLeft})
		screen(d)
		text := d.pickedText()
		if cmd := d.handle(tea.MouseReleaseMsg{X: x1 + cells(to) - 1, Y: y1, Button: tea.MouseLeft}); cmd == nil || d.focus != onList {
			t.Error("放開沒有複製，或當成點了一下")
		}
		return text
	}
	if got := pick("最後 一二", "the line"); got != c.said[1].text {
		t.Errorf("折行沒有接回來：%q", got)
	}
	if got := pick("第一行", "第二點"); got != "第一行\n\n• 重點 code\n• 第二點" {
		t.Errorf("回覆 = %q", got)
	}
	x, y := find(t, d, "更早說的話", d.sky.rows)
	d.handle(tea.MouseClickMsg{X: x - 8, Y: y, Button: tea.MouseLeft})
	d.handle(tea.MouseMotionMsg{X: 178, Y: y + 5, Button: tea.MouseLeft})
	if got := d.pickedText(); got != c.said[0].text {
		t.Errorf("更早說過的 = %q", got)
	}
	// 節錄裡截短的那一列，看得到的都要複製到
	c.said = append([]said{{c.when, strings.Repeat("the fox keeps running ", 20)}}, c.said...)
	d.relay()
	x, y = find(t, d, "the fox", d.sky.rows)
	d.handle(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	d.handle(tea.MouseMotionMsg{X: 178, Y: y + 2, Button: tea.MouseLeft})
	if got := d.pickedText(); !strings.HasPrefix(c.said[0].text, strings.TrimSuffix(got, "…")) || len(got) < 80 {
		t.Errorf("截短的 = %q", got)
	}
	c.reply.text = "```\n    if x:\n        return 1\n```"
	d.relay()
	if x, y = find(t, d, "    if x:", d.sky.rows); true {
		d.handle(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		d.handle(tea.MouseMotionMsg{X: x + 30, Y: y + 1, Button: tea.MouseLeft})
	}
	if got := d.pickedText(); got != "    if x:\n        return 1" {
		t.Errorf("程式碼的縮排 = %q", got)
	}
	if press(d, "down"); d.picked.on {
		t.Error("按了鍵，選取還在")
	}
	screen(d)
	d.handle(tea.MouseClickMsg{X: 100, Y: 30, Button: tea.MouseLeft})
	d.handle(tea.MouseMotionMsg{X: 101, Y: 30, Button: tea.MouseLeft})
	if d.handle(tea.MouseReleaseMsg{X: 101, Y: 30, Button: tea.MouseLeft}); d.focus != onTalk {
		t.Error("移一格就不算點了")
	}

	// 作息圖下方摘要區可拖曳選字複製（不含左側角色／時間欄位，多拖到底列也不會把底列提示算進去）
	d.focusOn(onList)
	press(d, "tab")
	screen(d)
	sx, sy := find(t, d, "最後 一二", d.sky.rows)
	d.handle(tea.MouseClickMsg{X: 2, Y: sy, Button: tea.MouseLeft})
	d.handle(tea.MouseMotionMsg{X: sx + 12, Y: d.h - 1, Button: tea.MouseLeft})
	screen(d)
	got := d.pickedText()
	if cmd := d.handle(tea.MouseReleaseMsg{X: sx + 12, Y: d.h - 1, Button: tea.MouseLeft}); cmd == nil || !strings.HasPrefix(got, "最後 一二") || strings.Contains(got, "你") || strings.Contains(got, "Enter") {
		t.Fatalf("作息圖摘要選字複製失敗：cmd=%v got=%q", cmd, got)
	}
}

// GNOME 那類終端機不收 OSC 52，要靠桌面的指令；沒裝就要說沒複製到
func TestCopyOnDesktop(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("只有 Linux 這樣複製")
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("TMUX", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", ":9")
	copied := func(vte string) (string, string) {
		t.Helper()
		t.Setenv("VTE_VERSION", vte)
		d := fakeDesk(t, 1, 1)
		out := filepath.Join(t.TempDir(), "out")
		t.Setenv("COPIED", out)
		finish(d, d.copyText("中文", "已複製"))
		got, _ := os.ReadFile(out)
		return d.note, string(got)
	}
	if note, _ := copied("7600"); !strings.Contains(note, "複製失敗") || !strings.Contains(note, "xclip") {
		t.Errorf("沒裝指令卻說 %q", note)
	}
	if note, _ := copied(""); note != "已複製" {
		t.Errorf("收 OSC 52 的終端機說 %q", note)
	}
	must(t, os.WriteFile(filepath.Join(bin, "xclip"), []byte("#!/bin/sh\n/bin/cat > \"$COPIED\"\n"), 0o755))
	for _, vte := range []string{"7600", ""} {
		if note, got := copied(vte); note != "已複製" || got != "中文" {
			t.Errorf("VTE_VERSION=%q：%q，複製到 %q", vte, note, got)
		}
	}
}
