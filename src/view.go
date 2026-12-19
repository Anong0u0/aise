package src

import (
	"fmt"
	"math"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// beat 是一個會呼吸的點，代表那段還開著
type beat struct {
	y, x int
	bg   rgb
}

func (d *desk) resize(w, h int) {
	d.w, d.h = w, h
	d.canvas = newCanvas(w, h)
	d.canvas.direct = d.screen != nil
	if d.sky.rows = 8; h < 36 || d.hub.conf.Title == "small" {
		d.sky.rows = 3 // 矮視窗：大字換成一般字
	}
	_, talk, past := d.widths()
	if past == 0 {
		d.tops[onPast].peek = false
		if d.focus == onPast {
			d.focus = onTalk
		}
	}
	if talk == 0 {
		d.tops[onTalk].peek = false
	}
	d.strips, d.picked = d.strips[:0], picked{}
	d.mouse.spots, d.mouse.held, d.mouse.drag, d.mouse.armed, d.mouse.last = d.mouse.spots[:0], false, nil, spot{}, spot{}
	d.heads, d.plan, d.pages, d.dirty = map[string]headline{}, nil, pageCache{}, true
	d.matches = nil
}

const minWidth, minHeight = 40, 12

func (d *desk) View() tea.View {
	v := tea.NewView("")
	if d.w > 0 && (d.screen == nil || d.dirty || d.canvas.drawnAt != d.t || d.canvas.pick != d.picked) {
		lines := d.draw()
		d.canvas.drawnAt = d.t
		if d.screen != nil {
			d.screen.paint(d.canvas)
		} else {
			if d.canvas.content == "" {
				d.canvas.content = strings.Join(lines, "\n")
			}
			v = tea.NewView(d.canvas.content)
		}
	}
	v.AltScreen, v.ReportFocus = true, true
	if !d.leaving {
		v.MouseMode = tea.MouseModeAllMotion
	}
	if d.mode.typing() && d.w >= minWidth && d.h >= minHeight { // 用真的游標，輸入法的候選字才會跟著它
		_, x := d.field.view(d.room)
		v.Cursor = tea.NewCursor(d.fieldX+x, d.fieldY)
		v.Cursor.Shape = tea.CursorBar
	}
	return v
}

// draw 畫好整個畫面，回傳每一列。天色和文字都靜下來時只重畫天空
func (d *desk) draw() []string {
	if d.w < minWidth || d.h < minHeight {
		d.mouse.spots, d.strips = d.mouse.spots[:0], d.strips[:0]
		for y := range d.h {
			d.canvas.fill(y, 0, d.w, nightColor)
			if y == d.h/2 {
				d.canvas.put(y, 0, d.w, trim(tr("視窗太小", "Window too small"), d.w), whiteColor, false)
			}
			d.canvas.encode(y)
		}
		return d.canvas.lines
	}
	h, speed := d.sun.at(d.t)
	if math.Abs(speed) < .02 && math.Abs(h-d.sun.to) < .02 {
		h = d.sun.to
	}
	f := d.light(h)
	c := d.canvas
	if c.pick != d.picked {
		c.pick = d.picked
		if c.direct && !d.dirty && c.drawnAt == d.t && d.t >= d.sweepUntil && !d.boxed() {
			d.repaintPicked(f)
			return c.lines
		}
		d.dirty = true
	}
	d.paintSky(h)
	animating := d.moving() && !d.holdingTitle()
	from, to := d.h, 0
	if d.dirty || animating || c.moving {
		d.dirty, c.moving = false, animating // 動完還要再畫最後一張
		d.beats = d.beats[:0]
		d.paintBody(f)
		from, to = d.sky.rows, d.h
	} else {
		// 掃光只改底色。還原前一張經過的列，不必重新排版整頁。
		if len(c.under) > 0 {
			from, to = c.swept, c.swept+len(c.under)/c.w
			for i, bg := range c.under {
				c.cells[from*c.w+i].bg = bg
			}
		}
		d.paintBeats()
	}
	c.under = c.under[:0]
	d.sweep(f)
	if len(c.under) > 0 {
		from, to = min(from, c.swept), max(to, c.swept+len(c.under)/c.w)
	}
	for y := range d.sky.rows {
		c.encode(y)
	}
	for y := from; y < to; y++ {
		c.encode(y)
	}
	for _, b := range d.beats {
		if b.y < from || b.y >= to {
			c.encode(b.y)
		}
	}
	return c.lines
}

const sweepSeconds = .30

func (d *desk) startSweep() {
	d.last = d.lastReload // 重讀資料花的時間不算在動畫裡
	d.sweepUntil = d.t + sweepSeconds
}

// 由天空掃到底列，文字留在原位。天空的半格色塊同時用了前景和背景色。
func (d *desk) sweep(f *frame) {
	if d.t >= d.sweepUntil {
		return
	}
	progress := 1 - (d.sweepUntil-d.t)/sweepSeconds
	center := 1.2*progress - .1
	for y := range d.h {
		dist := math.Abs((float64(y)+.5)/float64(d.h)-center) / .17
		if dist >= 1 {
			continue
		}
		alpha := .05 * (1 + math.Cos(math.Pi*dist))
		row := d.canvas.row(y)
		if y >= d.sky.rows && len(d.canvas.under) == 0 {
			d.canvas.swept = y
		}
		for x := range row {
			c := &row[x]
			if y >= d.sky.rows {
				d.canvas.under = append(d.canvas.under, c.bg)
			}
			c.bg = mix(c.bg, f.accent, alpha)
			if y < d.sky.rows && (c.ch == '▄' || c.ch == '▀') {
				c.fg = mix(c.fg, f.accent, alpha)
			}
		}
	}
}

func (d *desk) paintBeats() {
	k := math.RoundToEven((1+math.Cos(d.t*2.1))/2*8) / 8
	for _, b := range d.beats {
		d.canvas.put(b.y, b.x, d.w, "●", mix(b.bg, aliveColor, .35+.65*k), true)
	}
}

// charting 是回到最左邊時看的是作息圖。找東西時先看清單，按 Tab 才看找到的那些的作息圖
func (d *desk) charting() bool {
	if d.searching() || d.mode == finding {
		return d.chartFound
	}
	return d.inChart
}

func (d *desk) chartShown() bool {
	return d.charting() && d.cur != nil && d.focus == onList && !d.mode.paged()
}

func (d *desk) paintBody(f *frame) {
	rule, ink := []rune(strings.Repeat("─", d.w)), f.ink[inkRule]
	wide := d.mode.paged()
	over, boxed := d.mouse.over, d.boxed()
	d.mouse.spots, d.strips, d.mouse.over = d.mouse.spots[:0], d.strips[:0], over && !boxed // 小視窗開著時，後面的都點不到
	if !d.skyNow() && d.cur != nil {
		d.spot(spot{x0: 0, y0: 0, x1: d.w, y1: d.sky.rows, key: toggleSky})
	}
	switch {
	case d.chartShown():
		d.paintChart(f)
	case wide && f.talk == 0: // 窄視窗佔滿
		d.paintWide(f, 0, d.w)
	case f.talk == 0 && d.focus != onList:
		d.paintTalk(f, 0, d.w)
	default:
		d.paintList(f)
		if f.talk == 0 {
			break
		}
		rule[f.list] = '┴'
		if wide {
			d.paintBar(f, f.list, onList)
			d.paintWide(f, f.list+1, d.w-f.list-1)
			d.paintFocus(f)
			break
		}
		x := f.list + 1 + f.talk
		d.spot(spot{x0: f.list + 1, y0: d.sky.rows, x1: x, y1: d.h - 2, key: toTalk})
		d.paintTalk(f, f.list+1, f.talk)
		if f.past > 0 {
			rule[x] = '┴'
			d.spot(spot{x0: x + 1, y0: d.sky.rows, x1: d.w, y1: d.h - 2, key: toPast})
			d.paintPast(f, x+1)
			d.paintBar(f, x, onPast)
		}
		d.paintBar(f, f.list, onList)
		d.paintFocus(f)
	}
	d.paintBeats()
	d.canvas.fill(d.h-2, 0, d.w, nightColor)
	d.canvas.put(d.h-2, 0, d.w, string(rule), ink, false)
	d.canvas.fill(d.h-1, 0, d.w, nightColor)
	footer := d.footer()
	if width := d.w - 2*pad; d.note != "" && footer.cells() > width {
		// 窄視窗借用分隔線放提示，讓完整 ID 留在底列，不蓋住對話。
		if lines := cut(wrap(footer, width), 2, width); len(lines) == 2 {
			d.canvas.fill(d.h-2, 0, d.w, nightColor)
			d.write(f, d.h-2, pad, lines[0])
			footer = lines[1]
		}
	}
	d.write(f, d.h-1, pad, footer)
	d.paintPicked(f)
	if d.mouse.over = over; boxed {
		d.mouse.spots, d.strips = d.mouse.spots[:0], d.strips[:0]
		if d.todo != 0 {
			d.paintAsk(f)
		} else {
			d.paintForm(f)
		}
	}
}

// arrive 是換段或開合之後，第 y 列亮到幾分
func (d *desk) arrive(y int) float64 {
	if d.t < 1.2 { // 打開時由上往下亮起來
		return round2(max(0, min(1, (d.t-.15-float64(y)*.008)/.35)))
	}
	since := d.t - d.movedAt - .03
	if d.t-d.turnedAt < .5 {
		since = d.t - d.turnedAt
	}
	return round2(.42 + .58*ease((since-float64(y)*.005)/.24))
}

// paintHead 是欄名那三列：上下各空一列，每欄一致。y 是從天空下面第幾列開始，on 是正在看這一欄
func (d *desk) paintHead(f *frame, y, x, w int, k float64, l line, on bool) {
	base := d.sky.rows + y
	b := brush{bg: f.shade(y+1, 1), alpha: 1, on: on && !d.focusActive(f)}
	if b.on {
		b.bg = mix(b.bg, f.accent, .24)
	}
	d.canvas.fill(base, x, x+w, f.shade(y, 1))
	d.pane(f, base+1, x, w, l, b)
	d.canvas.fill(base+2, x, x+w, f.shade(y+2, k))
}

// paintBar 是兩欄之間的直線，拖它改 col 那一欄的寬度
func (d *desk) paintBar(f *frame, x int, col column) {
	zone := spot{x0: x, y0: d.sky.rows, x1: x + 2, y1: d.h - 2, edge: true, col: col}
	ink := mix(nightColor, f.accent, .34)
	if d.lit(zone) {
		ink = f.accent
	}
	d.spot(zone)
	head := 1 // 到欄名為止亮一點，和旁邊那欄一樣
	if col == onList {
		head += findRows
	}
	for y := range f.rows + 3 {
		k := 1.
		if y > head {
			k = .8
		}
		d.canvas.fill(d.sky.rows+y, x, x+1, f.shade(y, k))
		d.canvas.put(d.sky.rows+y, x, d.w, "│", ink, false)
	}
}

// scrollbar 是一條捲軸：all 列裡看得到 rows 列，從第 top 列開始；to 是捲到第幾列
type scrollbar struct {
	y, rows, all, top int
	to                func(top int)
}

// thumb 是捲軸上那一塊從第幾列開始、有幾列高
func (s *scrollbar) thumb() (from, n int) {
	n = max(1, s.rows*s.rows/s.all)
	return int(math.Round(float64((s.rows-n)*s.top) / float64(s.all-s.rows))), n
}

// paintScroll 畫在欄邊的留白裡，放得下就不畫
func (d *desk) paintScroll(f *frame, x int, s *scrollbar) {
	if s.all <= s.rows {
		return
	}
	s.top = max(0, min(s.top, s.all-s.rows))
	from, n := s.thumb()
	zone := spot{x0: x - 1, y0: s.y, x1: x + 1, y1: s.y + s.rows, bar: s}
	near := d.lit(zone)
	d.spot(zone)
	for y := range s.rows {
		ink := mix(nightColor, f.accent, .16)
		if y >= from && y < from+n {
			if ink = mix(nightColor, f.accent, .55); near {
				ink = f.accent
			}
		}
		d.canvas.put(s.y+y, x, x+1, "▐", ink, false)
	}
}

func (d *desk) paintLines(f *frame, x, w int, k float64, ls []line) {
	deferFade := d.focusActive(f)
	for y := range f.rows {
		var l line
		if y < len(ls) {
			l = ls[y]
		}
		alpha := 1.
		if !deferFade {
			alpha = d.arrive(y)
		}
		d.pane(f, d.sky.rows+3+y, x, w, l, brush{bg: f.shade(y+3, k), alpha: alpha})
	}
}

// between 是欄名：左邊一段字、右邊一段字，中間拉線
func between(a, b string, w int) line {
	return line{{text: a + " ", ink: inkTitle, bold: true}, {text: strings.Repeat("─", max(0, w-cells(a)-cells(b)-2)), ink: inkRule}, {text: " " + b, ink: inkDim}}
}

// paintWide 畫佔掉右邊整塊的內容：全部按鍵、設定、底列提示編輯頁
func (d *desk) paintWide(f *frame, x, w int) {
	var (
		name string
		ls   []line
		at   = -1
		end  = -1 // 選中的那項佔 at 到 end 列
	)
	switch d.mode {
	case atHelp:
		name, ls = tr("全部按鍵", "All keys"), d.helpLines(w-2*pad)
	case atHints:
		name = tr("底列提示", "Footer hints")
		ls, at = d.hintLines(w - 2*pad)
		end = at
		if d.follow && d.hintPick == 0 {
			d.scroll = 0
		} else if y := at - d.scroll; d.follow && (y < 1 || y > f.rows-2) {
			d.scroll = at - f.rows/2
		}
	default:
		ls, at, end = d.settingLines(w-2*pad, f.rows)
		if d.follow && (at-d.scroll < 1 || end-d.scroll > f.rows-2) { // 用鍵盤走時，選中的那項整個看得到
			d.scroll = min(at, max(at-f.rows/2, end-f.rows+2))
		}
	}
	d.scroll = max(0, min(d.scroll, len(ls)-f.rows))
	pos := ""
	if len(ls) > f.rows && !d.mode.configuring() {
		pos = fmt.Sprintf(tr("%d–%d / %d 行", "%d–%d / %d lines"), d.scroll+1, min(len(ls), d.scroll+f.rows), len(ls))
	}
	head := between(name, pos, w-2*pad)
	if d.mode.configuring() {
		head = d.sheetLine(w - 2*pad)
	}
	d.paintHead(f, 0, x, w, 1, head, false)
	d.paintLines(f, x, w, 1, ls[d.scroll:])
	for i := max(at, d.scroll); at >= 0 && i <= end && i-d.scroll < f.rows; i++ {
		y := i - d.scroll
		d.pane(f, d.sky.rows+3+y, x, w, ls[i], brush{bg: mix(f.shade(y+3, 1), f.accent, .24), alpha: 1, on: true})
	}
	d.paintScroll(f, x+w-1, &scrollbar{y: d.sky.rows + 3, rows: f.rows, all: len(ls), top: d.scroll, to: func(top int) { d.scroll, d.follow = top, false }})
}
