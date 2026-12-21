package src

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// page 是排好的文字，換段或視窗變了才重排
type page struct {
	c       *convo
	w, rows int
	lines   []line
	cropped bool // 有東西沒放進來
}

type pageCache [4]struct{ current, previous page }

func (d *desk) page(i, w, rows int, lay func() ([]line, bool)) *page {
	pair := &d.pages[i]
	p := &pair.current
	if p.c != d.cur { // 捲軸還要用全文的列數，換回上一段時一起沿用
		*p, pair.previous = pair.previous, *p
	}
	if p.c != d.cur || p.w != w || p.rows != rows {
		*p = page{c: d.cur, w: w, rows: rows}
		p.lines, p.cropped = lay()
	}
	return p
}

func (d *desk) stamp(t time.Time) run {
	if t.IsZero() {
		return run{}
	}
	return run{text: "  " + d.dayName(dayOf(t)) + t.Local().Format(" 15:04"), ink: inkFaint}
}

// layTalk 是中間那欄：你最後說的、它回的。放不下就省略中間，留頭尾；whole 是全文，沒有右邊那欄時連更早說過的一起
func (d *desk) layTalk(c *convo, w, rows int, named, whole bool) (out []line, cropped bool) {
	n := min(w-2*pad, 100)
	fold := func(l line, most int) {
		ls := wrap(highlight(l, d.hits), n)
		if !whole && len(ls) > most {
			ls, cropped = cut(ls, most, n), true
		}
		out = append(out, ls...)
	}
	fold(line{
		{text: "ID ", ink: inkFaint, key: "i"},
		{text: oneLine(c.s.ID), ink: inkDim, key: "i"},
	}, 1)
	if named { // 上面的大字放不下全名
		fold(line{{text: c.name, ink: inkMain, bold: true}}, 99)
	}
	if c.title != "" && c.title != c.name {
		fold(line{{text: tr("自動標題：", "Auto title: "), ink: inkDim}, {text: c.title, ink: inkBody}}, 1)
	}
	if len(out) > 1 {
		out = append(out, nil)
	}
	k := len(c.said)
	if k > 0 {
		late := map[replyState]string{replyNone: tr("  它還沒回", "  No reply yet"), replyStale: tr("  它還沒回這句", "  No reply to this yet"), replyPartial: tr("  它還沒做完", "  Not finished yet")}[c.reply.state]
		if !c.known {
			late = ""
		}
		out = append(out, line{{text: tr("你", "You"), ink: inkTitle, bold: true, tag: k}, d.stamp(c.said[k-1].at), {text: late, ink: inkAsk}})
		fold(line{{text: c.said[k-1].text, ink: inkMain, bold: true}}, 5)
		out = append(out, nil)
	} else if first := oneLine(c.s.First); first != "" { // 歷史檔沒有這段，只知道第一句
		out = append(out, line{{text: tr("第一句", "First message"), ink: inkTitle, bold: true}})
		fold(line{{text: first, ink: inkMain, bold: true}}, 5)
		out = append(out, nil)
	}
	switch {
	case c.reply.text != "":
		note := map[replyState]string{replyStale: tr("  這是你上一句的回覆", "  reply to your previous message"), replyPartial: tr("  做到一半", "  unfinished")}[c.reply.state]
		out = append(out, line{{text: c.s.Tool, ink: inkTool, color: lookOf(c.s.Tool).ink, bold: true, tag: -1}, d.stamp(c.reply.at), {text: note, ink: inkDim}})
		room := rows - len(out)
		ask := d.askOf(c)
		body := markdown(c.reply.text, n, ask, !whole, d.hits) // 放得下就每一條之間空一列
		if !whole && len(body) > room {
			body = markdown(c.reply.text, n, ask, false, d.hits)
		}
		if !whole && len(body) > room {
			last := slices.IndexFunc(reversed(body), func(l line) bool { return len(l) == 0 }) // 最後一段有幾列
			if last < 0 {
				last = 4
			}
			body, cropped = slices.DeleteFunc(body, func(l line) bool { return len(l) == 0 }), true
			if room < 4 {
				body = body[:min(len(body), max(0, room))]
			} else if len(body) > room {
				last = max(3, min(max(last, room/2), room-3))
				head := max(0, room-last-1)
				skip := line{{text: fmt.Sprintf(tr("⋯ 中間還有 %d 行，按 → 看全部", "⋯ %d more lines, press → for all"), len(body)-head-last), ink: inkDim, mute: true}}
				body = slices.Concat(body[:head], []line{skip}, body[len(body)-last:])
			}
		}
		out = append(out, body...)
	case c.reply.state == replyUnread:
		out = append(out, line{{text: tr("讀不到它的回覆", "Can't read its reply"), ink: inkDim}})
	}
	if _, _, past := d.widths(); past == 0 && k > 1 {
		if cropped = true; whole {
			out = append(out, nil, line{{text: tr("更早說過的", "Earlier"), ink: inkTitle, bold: true}})
			older, _ := d.layPast(c, n+2*pad, math.MaxInt, true)
			out = append(out, older...)
		}
	}
	return out, cropped || !whole && len(out) > rows
}

func reversed(ls []line) []line {
	ls = slices.Clone(ls)
	slices.Reverse(ls)
	return ls
}

func longAgo(d time.Duration) string {
	switch {
	case d < 90*time.Minute:
		return fmt.Sprintf(tr("%.0f 分鐘", "%.0f min"), d.Minutes())
	case d < 36*time.Hour:
		return fmt.Sprintf(tr("%.0f 小時", "%.0f h"), d.Hours())
	}
	return fmt.Sprintf(tr("%.0f 天", "%.0f d"), d.Hours()/24)
}

// layPast 是右邊那欄：更早說過的，一條線往回接。換日、隔很久都寫在線上
func (d *desk) layPast(c *convo, w, rows int, whole bool) ([]line, bool) {
	if len(c.said) < 2 {
		return []line{{{text: tr("沒有更早的了", "Nothing earlier"), ink: inkFaint}}}, false
	}
	if whole {
		rows = math.MaxInt
	}
	if len(c.said)-1 <= rows/2+rows%2 { // 放得下就每一句之間空一列
		if out, cut := d.pastLines(c, w, rows, true, whole); !cut {
			return out, cut
		}
	}
	return d.pastLines(c, w, rows, false, whole)
}

func (d *desk) pastLines(c *convo, w, rows int, airy, whole bool) (out []line, cropped bool) {
	width := w - 2*pad
	n := width - 10
	older := c.said[:len(c.said)-1]
	seen := c.said[len(c.said)-1].at
	day := math.MinInt
	if !seen.IsZero() {
		day = dayOf(seen)
	}
	most := 8 // 一句最多幾列
	if len(older) > rows/3 {
		most = 3
	}
	long := false
	var turns [][]line
	total := 0
	for i := range older {
		s := older[len(older)-1-i]
		if !whole && total > rows && i < len(older)-1 {
			if !s.at.IsZero() {
				day = dayOf(s.at)
			}
			seen = s.at
			continue // 只剩最早一句有機會放進節錄
		}
		var b []line
		on := day
		if !s.at.IsZero() {
			on = dayOf(s.at)
		}
		if on != day {
			far := ""
			if skip := day - on; day != math.MinInt && skip > 1 {
				far = fmt.Sprintf(tr(" 隔 %d 天 ", " %dd gap "), skip-1)
			}
			b = append(b, line{{text: padLeft(d.dayName(on), 5) + " ", ink: inkTitle, bold: true, mute: true}, {text: "─┼─", ink: inkRule}, {text: far, ink: inkFaint, mute: true},
				{text: strings.Repeat("─", max(0, width-9-cells(far))), ink: inkRule}})
		} else if !s.at.IsZero() && !seen.IsZero() && seen.Sub(s.at) > 30*time.Minute {
			b = append(b, line{{text: "       ", ink: inkFaint}, {text: "┆", ink: inkLine}, {text: fmt.Sprintf(tr("  隔 %s", "  %s gap"), longAgo(seen.Sub(s.at))), ink: inkFaint, mute: true}})
		}
		age := min(3, i/4)
		ls := wrap(highlight(line{{text: s.text, ink: inkSaid + ink(age)}}, d.hits), n)
		if !whole && len(ls) > most {
			ls, long = cut(ls, most, n), true
		}
		for k, l := range ls {
			clock, joint := run{text: "       ", ink: inkDim, mute: true}, run{text: "│", ink: inkLine}
			if age >= 2 {
				clock.ink = inkFaint
			}
			if k == 0 {
				clock.tag = len(older) - i
				if joint = (run{text: "●", ink: inkNode}); !s.at.IsZero() {
					clock.text = s.at.Format("15:04") + "  "
				}
			}
			row := make(line, 0, 3+len(l))
			row = append(row, clock, joint, run{text: "  ", ink: inkBody, mute: true})
			b = append(b, append(row, l...))
		}
		if airy && i < len(older)-1 {
			b = append(b, line{{text: "       ", ink: inkBody, mute: true}, {text: "│", ink: inkLine}})
		}
		turns, total = append(turns, b), total+len(b)
		if seen = s.at; seen.IsZero() {
			seen = time.Time{}
		}
		day = on
	}
	if total <= rows {
		return slices.Concat(turns...), long
	}
	// 放不下：從最近的往回排，最後留最早那一句
	end := turns[len(turns)-1]
	k := 0
	for k < len(turns)-1 && len(out)+len(turns[k]) <= rows-len(end)-1 {
		out = append(out, turns[k]...)
		k++
	}
	if omit := len(older) - k - 1; omit > 0 {
		out = append(out, line{{text: "       ", ink: inkFaint}, {text: "┆", ink: inkLine}, {text: fmt.Sprintf(tr("  還有 %d 句，按兩次 → 看全部", "  %d more, press → twice for all"), omit), ink: inkDim, mute: true}})
	}
	return append(out, end...), true
}

// digest、whole 是某一欄的節錄和全文
func (d *desk) digest(col column, w, rows int) *page {
	if col == onPast {
		return d.page(0, w, rows, func() ([]line, bool) { return d.layPast(d.cur, w, rows, false) })
	}
	return d.page(1, w, rows, func() ([]line, bool) { return d.layTalk(d.cur, w, rows, d.unnamedAbove(), false) })
}

func (d *desk) whole(col column, w int) []line {
	if col == onPast {
		return d.page(2, w, 0, func() ([]line, bool) { return d.layPast(d.cur, w, 0, true) }).lines
	}
	return d.page(3, w, 0, func() ([]line, bool) { return d.layTalk(d.cur, w, 0, d.unnamedAbove(), true) }).lines
}

// unnamedAbove 是上面放不下全名，要在欄裡再寫一次
func (d *desk) unnamedAbove() bool {
	if d.sky.rows == 8 {
		return d.headline(d.cur.name).faded
	}
	return cells(d.cur.name) > d.w-2*pad
}

// offset 是一欄捲到哪。剛換到這一段時還沒定，畫的時候才捲到搜尋對上的地方；peek 是用滑鼠捲開、沒換焦點
type offset struct {
	top  int
	set  bool
	peek bool
}

// unfolded 是那一欄攤開成全文：正在看那一欄、用滑鼠捲開，或搜尋對上的在那裡
func (d *desk) unfolded(col column) bool {
	return d.focus == col || d.tops[col].peek || d.searching() && d.columnOf(d.matched(d.cur).tag) == col
}

// columnOf 是某一句寫在哪一欄
func (d *desk) columnOf(tag int) column {
	_, _, past := d.widths()
	switch {
	case tag == 0:
		return onList
	case tag < 0 || tag == len(d.cur.said) || past == 0:
		return onTalk
	}
	return onPast
}

// aim 是捲到第幾列才看得到第 tag 句裡搜尋到的字
func aim(ls []line, tag, rows int) int {
	at := slices.IndexFunc(ls, func(l line) bool { return tag != 0 && len(l) > 0 && l[0].tag == tag })
	if at < 0 {
		return 0
	}
	for i, l := range ls[at:] {
		if i > 0 && len(l) > 0 && l[0].tag != 0 {
			break
		}
		if slices.ContainsFunc(l, func(r run) bool { return r.ink == inkHit }) {
			at += i
			break
		}
	}
	return max(0, at-rows/3)
}

// paintText 畫中間或右邊那欄的內容：平常是節錄，攤開時是捲到某一列的全文
func (d *desk) paintText(f *frame, col column, x, w int, k float64) {
	p := d.digest(col, w, f.rows)
	if !p.cropped {
		d.paintLines(f, x, w, k, p.lines)
		return
	}
	all, v := d.whole(col, w), &d.tops[col]
	ls, top := p.lines, 0
	if d.unfolded(col) {
		if !v.set {
			v.top, v.set = aim(all, d.matched(d.cur).tag, f.rows), true
		}
		v.top = max(0, min(v.top, len(all)-f.rows))
		top = v.top
		ls = all[top:]
	}
	d.paintLines(f, x, w, k, ls)
	d.paintScroll(f, x+w-1, &scrollbar{y: d.sky.rows + 3, rows: f.rows, all: len(all), top: top, to: func(top int) {
		d.tops[col] = offset{top: top, set: true, peek: d.focus != col}
	}})
}

func (d *desk) paintTalk(f *frame, x, w int) {
	if !d.hasSelection() {
		d.paintHead(f, 0, x, w, 1, nil, false)
		d.paintLines(f, x, w, 1, nil)
		return
	}
	d.paintHead(f, 0, x, w, 1, d.about(w-2*pad), d.focus == onTalk)
	d.paintText(f, onTalk, x, w, 1)
}

func (d *desk) paintPast(f *frame, x int) {
	if !d.hasSelection() {
		d.paintHead(f, 0, x, f.past, .8, nil, false)
		d.paintLines(f, x, f.past, .8, nil)
		return
	}
	d.paintHead(f, 0, x, f.past, .8, between(tr("更早說過的", "Earlier"), plural(max(0, len(d.cur.said)-1), "句", "message"), f.past-2*pad), d.focus == onPast)
	d.paintText(f, onPast, x, f.past, .8)
}

// about 是中間那欄的欄名：哪一家、還開不開著、幾句、在哪個目錄
func (d *desk) about(w int) line {
	c := d.cur
	out := line{{text: c.s.Tool, ink: inkTool, color: lookOf(c.s.Tool).ink, bold: true}}
	if c.s.Running {
		state := tr("  還開著", "  open")
		if c.reply.state == replyPartial {
			state = tr("  還在跑", "  running")
		}
		out = append(out, run{text: state, ink: inkAlive})
	}
	out = append(out, run{text: "  " + plural(len(c.said), "句", "message") + " ", ink: inkDim})
	path := shorten(shortPath(c.s.Cwd), w-out.cells()-5)
	return append(out, run{text: strings.Repeat("─", max(0, w-out.cells()-cells(path)-1)), ink: inkRule}, run{text: " " + path, ink: inkDim})
}
