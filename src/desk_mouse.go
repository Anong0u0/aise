package src

import (
	"math"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// spot 是畫面上點得下去的一塊，畫的時候順便記下來，所以點到的一定是看到的
type spot struct {
	x0, y0, x1, y1 int    // 不含 x1、y1
	key            string // 等於按這個鍵
	c              *convo // 選這一段
	on             *bar   // 作息圖上是哪一條
	bar            *scrollbar
	edge           bool // 分隔線，拖它改 col 那一欄的寬度
	col            column
}

func (s spot) holds(x, y int) bool { return s.x0 <= x && x < s.x1 && s.y0 <= y && y < s.y1 }

type mouse struct {
	x, y   int
	over   bool // 用鍵盤之後就不算，反白才不會留在原地
	spots  []spot
	held   bool
	down   tea.Mouse
	armed  spot           // 按下時點到的，放開時還在上面才算
	drag   func(x, y int) // 正在拖捲軸、分隔線、作息圖或底列提示；nil 是沒有
	last   spot           // 上一次點的，再點一次就是連點兩下
	lastAt time.Time
	twice  bool
}

const (
	doubleClick = 400 * time.Millisecond
	onField     = "field" // 打字框：點到哪，游標就到哪
	toTalk      = "talk"
	toPast      = "past"
	toFold      = "fold " // 收起或展開某一組
	cycleScope  = "scope" // 搜尋標題列點範圍：含未命名 → 含自動化 → 只看命名
	toggleSky   = "sky"   // 點頂欄天空：在現在與選中對話之間切換
)

func (d *desk) spot(s spot) { d.mouse.spots = append(d.mouse.spots, s) }

// under 是滑鼠底下那一塊，疊在一起時取最後畫的；沒有就是 -1
func (d *desk) under() int {
	m := &d.mouse
	for i := len(m.spots) - 1; i >= 0; i-- {
		if m.over && m.spots[i].holds(m.x, m.y) {
			return i
		}
	}
	return -1
}

func (d *desk) hot(y, x0, x1 int) bool { return d.lit(spot{x0: x0, y0: y, x1: x1, y1: y + 1}) }

// lit 是這一塊要不要亮：滑鼠在上面，或正在拖它
func (d *desk) lit(s spot) bool {
	m := &d.mouse
	if m.drag != nil {
		return s.edge && m.armed.edge && s.col == m.armed.col || s.bar != nil && m.armed.bar != nil && s.x0 == m.armed.x0
	}
	return m.over && s.holds(m.x, m.y)
}

type firstSizeMsg tea.WindowSizeMsg

// settled 濾掉還在同一塊上的滑鼠移動，移動時才不會每一格都重畫
func settled(m tea.Model, msg tea.Msg) tea.Msg {
	// 首次尺寸已在 Bubble Tea 啟動時套用過，直接交給清單，避免畫完又清屏。
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		d := m.(*desk)
		if d.screen != nil && d.w == 0 {
			return firstSizeMsg(size)
		}
	}
	if move, ok := msg.(tea.MouseMotionMsg); ok {
		d := m.(*desk)
		before := d.under()
		d.mouse.x, d.mouse.y, d.mouse.over = move.X, move.Y, true
		if d.under() != before {
			d.dirty = true
		} else if !d.mouse.held {
			return nil
		}
	}
	return msg
}

// pressed 是按下：選一段、拖捲軸當場就動，其他的等放開才做
func (d *desk) pressed(at tea.Mouse) tea.Cmd {
	m := &d.mouse
	m.x, m.y, m.over = at.X, at.Y, true
	m.down, m.held, m.armed, m.drag, m.twice = at, at.Button == tea.MouseLeft, spot{}, nil, false
	i := d.under()
	if !m.held || d.quitting || d.leaving {
		return nil
	}
	d.note, d.copying, d.dirty = "", nil, true
	d.grab(at)
	if i < 0 {
		if d.boxed() { // 點在小視窗外面就是取消
			m.held = false
			return d.press("esc", tea.KeyPressMsg{})
		}
		d.backToList(at)
		return nil
	}
	m.armed = m.spots[i]
	s := m.armed
	m.twice = time.Since(m.lastAt) < doubleClick && (s.c != nil && s.c == m.last.c || s.edge && m.last.edge && s.col == m.last.col)
	if m.last, m.lastAt = s, time.Now(); m.twice {
		m.last = spot{}
	}
	switch {
	case s.bar != nil:
		d.slide(s.bar, at.Y)
	case s.edge:
		d.stretch(s.col)
	case s.c != nil && s.on != nil:
		// 可能是要拖時間軸，放開才選
	case s.c != nil && !m.twice:
		if d.mode == finding {
			d.stopFinding()
		} else if d.mode != atList {
			d.turn(atList)
		}
		d.pin()
		if s.c == d.cur {
			d.leaveNow()
		}
		d.choose(s.c)
		d.focusOn(onList)
	case s.c == nil && !d.charting(): // 作息圖開著時，回清單就是回作息圖，會看不到點了的結果
		d.backToList(at)
	}
	return nil
}

// backToList 是點左欄就回清單，等於按 ←
func (d *desk) backToList(at tea.Mouse) {
	if list, talk, _ := d.widths(); talk == 0 || d.boxed() || at.X >= list || at.Y < d.sky.rows || at.Y >= d.h-2 {
		return
	}
	if d.mode.paged() {
		d.turn(atList)
	}
	d.focusOn(onList)
}

// slide 開始拖捲軸；點在空的地方，那一塊先跳過來
func (d *desk) slide(s *scrollbar, y int) {
	from, n := s.thumb()
	grip := y - s.y - from
	move := func(_, y int) {
		top := math.Round(float64((y-s.y-grip)*(s.all-s.rows)) / float64(max(1, s.rows-n)))
		s.to(max(0, min(s.all-s.rows, int(top))))
	}
	if d.mouse.drag = move; grip < 0 || grip >= n {
		grip = n / 2
		move(0, y)
	}
}

func (d *desk) stretch(col column) {
	d.mouse.drag = func(x, _ int) {
		if d.wide[col] = max(1, x); col == onPast {
			d.wide[col] = max(1, d.w-1-x)
		}
		list, _, past := d.widths()
		if d.wide[col] = list; col == onPast {
			d.wide[col] = past
		}
		d.relay()
	}
}

// dragged 是按著移動：拖捲軸、分隔線、底列提示、作息圖畫布，不然就是選字
func (d *desk) dragged(at tea.Mouse) {
	m, p := &d.mouse, &d.picked
	if m.drag != nil {
		m.drag(at.X, at.Y)
		return
	}
	if row, ok := strings.CutPrefix(m.armed.key, hintKey); ok {
		if at.Y != m.down.Y {
			m.last = spot{}
			m.drag = d.hintDrag(row)
			m.drag(at.X, at.Y)
		}
		return
	}
	if d.chartShown() && !d.boxed() {
		_, room := d.chart()
		if top := d.sky.rows + 3; m.down.Y >= top && m.down.Y < top+room {
			if at.Y != m.down.Y {
				lastY := m.down.Y
				m.last = spot{}
				m.drag = func(_, y int) {
					if dy := lastY - y; dy != 0 {
						lastY = y
						d.roll(dy)
					}
				}
				m.drag(at.X, at.Y)
			}
			return
		}
	}
	slack := 4 // 手抖一下還算是點
	if m.armed.c == nil && (m.armed.key == "" || m.armed.key == toTalk || m.armed.key == toPast) {
		slack = 2
	}
	if p.x1 == 0 || !p.on && at.Y == p.ay && at.X-p.ax < slack && p.ax-at.X < slack {
		return
	}
	p.on, p.bx, p.by = true, max(p.x0, min(p.x1-1, at.X)), at.Y
}

// released 是放開：還在按下的那一塊上、沒有拖走，才算點了
func (d *desk) released(at tea.Mouse) tea.Cmd {
	m := &d.mouse
	s, drag := m.armed, m.drag
	m.armed, m.drag, m.held = spot{}, nil, false
	d.dirty = true
	switch {
	case s.edge:
		if m.twice {
			d.wide[s.col] = 0
			d.relay()
		}
		d.remember()
		return nil
	case drag != nil:
		m.last = spot{}
		return nil
	case d.picked.on:
		m.last = spot{}
		return d.copyPicked()
	case at.Y != m.down.Y || at.X < s.x0 || at.X >= s.x1:
		m.last = spot{}
		return nil
	case m.twice:
		m.twice = false
		if s.c != nil && s.c != d.cur {
			d.choose(s.c)
		}
		return d.open()
	case s.c != nil && s.on != nil:
		if s.c == d.cur {
			d.leaveNow()
		}
		d.choose(s.c)
		d.view = chartView{top: d.view.top, loose: true, on: s.on, tags: d.view.tags}
		return nil
	case s.key == onField:
		d.field.point(d.room, at.X-s.x0)
		return nil
	case s.key == "":
		return nil
	}
	if d.mode == finding && s.key != "esc" && s.key != "enter" && s.key != cycleScope && s.key != toggleSky { // 這幾個不結束搜尋打字
		d.stopFinding()
	} else if s.key != "esc" && s.key != toggleSky && (d.mode == atHelp || d.mode == atSettings && s.key != "enter" && !strings.HasPrefix(s.key, settingKey) || d.mode == atHints && s.key != "enter" && !strings.HasPrefix(s.key, hintKey)) {
		d.turn(atList) // 點了清單才有的動作
	}
	return d.press(s.key, tea.KeyPressMsg{})
}

// wheel 捲滑鼠底下那一欄：左欄與設定頁移動選中項，其餘捲畫面
func (d *desk) wheel(at tea.Mouse) {
	step := 1
	if at.Button == tea.MouseWheelUp {
		step = -1
	} else if at.Button != tea.MouseWheelDown {
		return
	}
	by := 3 * step
	m := &d.mouse
	if m.x, m.y, m.over = at.X, at.Y, true; d.boxed() || d.quitting || d.leaving {
		return
	}
	d.dirty, d.picked = true, picked{}
	list, talk, _ := d.widths()
	switch {
	case d.chartShown():
		d.roll(by)
	case d.mode == atSettings && (talk == 0 || at.X > list):
		if n := d.settingCount(); n > 0 {
			d.pick = max(0, min(n-1, d.pick+step))
		}
		d.follow = true
	case d.mode == atHints && (talk == 0 || at.X > list):
		if n := d.hintRowCount(); n > 0 {
			d.hintPick = max(0, min(n-1, d.hintPick+step))
		}
		d.follow = true
	case d.mode.paged() && (talk == 0 || at.X > list):
		d.scroll, d.follow = d.scroll+by, false
	case talk == 0 && d.focus == onList || talk > 0 && at.X <= list:
		d.stepList(step)
	case talk == 0 || at.X <= list+talk+1:
		d.rollText(onTalk, by)
	default:
		d.rollText(onPast, by)
	}
}

func (d *desk) stepList(step int) {
	if d.mode == finding {
		d.stopFinding()
	}
	order := d.steps()
	if len(order) == 0 {
		return
	}
	i := max(0, slices.Index(order, d.cur))
	d.list = listView{}
	d.choose(order[max(0, min(len(order)-1, i+step))])
}

// rollText 捲中間或右邊那欄，不換焦點，底下那列就不會跳動
func (d *desk) rollText(col column, by int) {
	if d.cur == nil {
		return
	}
	_, w, past := d.widths()
	if col == onPast {
		w = past
	} else if w == 0 {
		w = d.w
	}
	if !d.digest(col, w, d.rows()).cropped || by < 0 && !d.unfolded(col) {
		return
	}
	top := by
	if d.unfolded(col) {
		top = max(0, d.tops[col].top+by)
	}
	d.tops[col] = offset{top: top, set: true, peek: d.focus != col}
}
