package src

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// 哪幾邊有線：1 上、2 下、4 左、8 右
var pipes = [16]rune{0, '┃', '┃', '┃', '━', '┛', '┓', '┫', '━', '┗', '┏', '┣', '━', '┻', '┳', '╋'}

type joint struct{ y, x, sides int }

// route 是選中那段的連線：從最近那天往回走，每到一天就接上那天那一條，只走直的和橫的
func route(own []*bar, width int) []joint {
	var out []joint
	draw := func(y0, x0, y1, x1, first, last int) {
		dy, dx := cmp.Compare(y1, y0), cmp.Compare(x1, x0)
		back, ahead := 1, 2
		if dy == 0 {
			back, ahead = 4, 8
		}
		if dy+dx < 0 {
			back, ahead = ahead, back
		}
		n := max((y1-y0)*dy, (x1-x0)*dx)
		for i := range n + 1 {
			sides := back
			if i == 0 {
				sides = first
			}
			if i == n {
				sides |= last
			} else {
				sides |= ahead
			}
			out = append(out, joint{y0 + dy*i, x0 + dx*i, sides})
		}
	}
	for i := range len(own) - 1 {
		new, old := own[i], own[i+1]
		if new.day-old.day == 1 && new.x0+width-old.x1 < max(new.x0-old.x1, old.x0-new.x1) { // 隔著午夜比較近：從前一天的右邊出去，隔天的左邊進來
			if new.x0 > 0 {
				draw(new.y, new.x0-1, new.y, 0, 8, 4)
			}
			if old.x1 < width {
				draw(old.y, width-1, old.y, old.x1, 8, 4)
			}
			continue
		}
		x := max(new.x0, old.x0)
		if old.x0 >= new.x1 {
			x = new.x1 - 1
		}
		if old.y > new.y+1 {
			draw(new.y+1, x, old.y-1, x, 1, 2)
		}
		switch {
		case x >= old.x1: // 轉角，再橫著接到那天那一條
			out = append(out, joint{old.y, x, 1 | 4})
			if x-1 >= old.x1 {
				draw(old.y, x-1, old.y, old.x1, 8, 4)
			}
		case x < old.x0:
			out = append(out, joint{old.y, x, 1 | 8})
			if x+1 <= old.x0-1 {
				draw(old.y, x+1, old.y, old.x0-1, 4, 8)
			}
		}
	}
	return out
}

// paintChart 畫整張圖：標題列、日子們、選中那段的摘要
func (d *desk) paintChart(f *frame) {
	p, room := d.chart()
	v := &d.view
	c, dt, du := d.cur, d.t-d.movedAt, d.t-d.turnedAt
	base, width := d.sky.rows, d.w-gutter
	me := d.foothold(p)
	most := max(0, p.tall-room)
	if !v.loose { // 放不下才捲，而且只在選中那段快出去時捲
		y := 0
		if me != nil {
			y = me.y
		}
		v.top = max(y-room+3, min(v.top, y-2))
	}
	v.top = max(0, min(most, v.top))
	seen := p.window(v.top, room)
	for y := base; y < d.h-2; y++ {
		d.canvas.fill(y, 0, d.w, f.shade(y-base, 1))
	}
	row := func(y int) int { return base + 3 + y - v.top } // 圖的第幾列 → 畫面第幾列
	v.tags = d.retag(p, seen)

	var bars, own []*bar
	lead := "  " + plural(len(d.timeline()), "段", "session") + " "
	days, first, last := p.days, p.first, p.last
	if d.alone {
		lead = tr("  只看選中這段 ", "  this session only ")
		spans := c.blocks(d.now)
		days, first, last = c.days(d.now), spans[0].day, spans[len(spans)-1].day
	}
	newest, oldest := math.MinInt, math.MaxInt
	for _, b := range p.bars {
		if b.same(v.tags[b.c]) {
			b = v.tags[b.c]
		}
		if b.c == c {
			own = append(own, b)
		}
		if seen(b.y) {
			newest, oldest = max(newest, b.day), min(oldest, b.day)
			if !d.alone || b.c == c {
				bars = append(bars, b)
			}
		}
	}
	title := line{{text: tr("作息圖", "Timeline"), ink: inkTitle, bold: true}}
	if d.query != "" {
		title[0].text = d.searched()
		if len(d.found) == 0 {
			title[0].text += tr("，沒有符合的，先列全部", ", no match, showing all")
		}
	}
	if !d.alone {
		title = append(title, run{text: "  "}, d.scopeLabel())
	}
	title = append(title, run{text: lead, ink: inkDim})
	span := d.dayName(last)
	if days > 1 {
		span = dateOf(first).Format("01/02") + tr(" 到 ", " to ") + span
	}
	d.ruled(f, base+1, title, line{{text: fmt.Sprintf(tr(" %s有對話，%s", " %s with sessions, %s"), plural(days, "天", "day"), span), ink: inkDim}})

	more := func(y int, arrow string, n int, hint line) {
		l := line{{text: arrow + tr(" 還有", " more"), ink: inkDim}}
		if n > 0 {
			l[0].text = arrow + tr(" 還有 ", " ") + plural(n, "天", "more day")
		}
		for _, r := range hint {
			r.key = "pgdown"
			l = append(l, r)
		}
		d.write(f, y, pad, l)
	}
	count := func(hit func(int) bool) (n int) {
		for _, r := range p.rows {
			if r.gap == 0 && hit(r.day) {
				n++
			}
		}
		return n
	}
	if v.top > 0 {
		more(base+3, "↑", count(func(day int) bool { return day > newest }), nil)
	}
	if v.top < most {
		more(base+2+room, "↓", count(func(day int) bool { return day < oldest }), line{{text: "   PgDn", ink: inkBody, bold: true}, {text: tr(" 往下看", " down"), ink: inkDim}})
	}
	talked := map[int]bool{}
	for _, b := range c.blocks(d.now) {
		talked[b.day] = true
	}
	for i, r := range p.rows {
		next := p.tall
		if i+1 < len(p.rows) {
			next = p.rows[i+1].y
		}
		y := r.y
		if r.gap == 0 && v.top > 0 && y <= v.top && next > v.top+1 { // 日期捲掉時釘在第一列
			y = v.top + 1
		}
		if !seen(y) {
			continue
		}
		if r.gap > 0 {
			d.write(f, row(y), pad, line{{text: padLeft(fmt.Sprintf(tr("隔 %d 天", "%dd gap"), r.gap), 8), ink: inkFaint}})
			continue
		}
		ink := inkFaint
		if talked[r.day] {
			ink = inkTitle
		}
		if me != nil && me.day == r.day {
			ink = inkMain
		}
		date := dateOf(r.day)
		name := date.Format("01/02")
		if ago := d.today - r.day; ago == 0 || ago == 1 {
			name = d.dayName(r.day)
		}
		d.write(f, row(y), pad, line{{text: padLeft(name, 5) + " " + weekday(date), ink: ink, bold: talked[r.day]}})
	}

	// 真的在聊的時段亮，其餘暗一階。其他對話都是灰的，選中的整段一起變成天光色
	e := ease(dt / .2)
	grey := func(y int, k float64) rgb { return mix(f.shade(y, 1), hex("aeb0c4"), k) }
	tone := func(b *bar) (idle, busy rgb) {
		y := row(b.y) - base
		dip := .05 * float64((b.y+1)%2) // 上下相鄰的兩條深淺差一點，才不會黏成一片
		idle, busy = grey(y, .13-dip*.6), grey(y, .28-dip)
		if b.c != c {
			return idle, busy
		}
		bright := mix(nightColor, f.accent, .92)
		if b.same(me) {
			bright = mix(f.accent, whiteColor, .5)
		}
		return mix(idle, mix(nightColor, f.accent, .72), e), mix(busy, bright, e)
	}
	for _, b := range bars {
		cells := d.canvas.row(row(b.y))[gutter:]
		idle, busy := tone(b)
		d.spot(spot{x0: gutter + b.x0, y0: row(b.y), x1: gutter + b.x1, y1: row(b.y) + 1, c: b.c, on: b})
		if d.hot(row(b.y), gutter+b.x0, gutter+b.x1) && b.c != c {
			idle, busy = mix(idle, f.accent, .3), mix(busy, f.accent, .3)
		}
		for x := b.x0; x < b.x1; x++ {
			cells[x].bg = idle
		}
		for _, k := range b.blocks {
			a, e := seat(k, width)
			for x := a; x < e; x++ {
				cells[x].bg = busy
			}
		}
	}
	way := route(own, width)
	shown := len(way)
	if du <= 1.1 || dt <= 1.1 { // 換過來時線才慢慢畫出去
		shown = int(float64(shown) * ease((min(dt, du)-.06)/.75))
	}
	pipe := mix(f.shade(8, 1), f.accent, .72)
	sides := map[[2]int]int{}
	for _, j := range way[:shown] {
		sides[[2]int{j.y, j.x}] |= j.sides
	}
	for at, k := range sides {
		if seen(at[0]) && at[1] >= 0 && at[1] < width {
			x := &d.canvas.row(row(at[0]))[gutter+at[1]]
			x.ch, x.fg, x.bold = pipes[k], pipe, false
		}
	}
	for _, b := range bars { // 名字最後寫，線從後面過
		if b.nameW == 0 {
			continue
		}
		dark := b.c == c && e > .5
		x := gutter + b.nameX
		for i, r := range trim(d.sign(b.c), b.nameW) {
			ink := hex("e2e3ee")
			switch {
			case dark:
				ink = hex("17130a")
			case b.c == c:
				ink = whiteColor
			case r == '●':
				ink = aliveColor
			case r == '?' && i < 5 && d.askOf(b.c) != "":
				ink = askColor
			}
			x = d.canvas.put(row(b.y), x, d.w-pad, string(r), ink, b.c == c)
		}
	}
	d.paintScroll(f, d.w-1, &scrollbar{y: base + 3, rows: room, all: p.tall, top: v.top, to: func(top int) { d.roll(top - v.top) }})
	if d.summed() {
		d.paintSummary(f, base+3+room+1)
	}
	if du < .9 { // 進來時光從太陽那裡往外、往下照開
		sx := float64(gutter) + wrapHour(d.sky.hour)/24*float64(width)
		for y := base; y < d.h-2; y++ {
			cells := d.canvas.row(y)
			for x := range cells {
				if a := ease((du - .05 - float64(y-base)*.009 - math.Abs(float64(x)-sx)*.0016) / .3); a < 1 {
					cells[x].fg = mix(cells[x].bg, cells[x].fg, math.RoundToEven(a*10)/10)
				}
			}
		}
	}
}

// paintSummary 是圖下面那幾列：選中那段是誰、你最後說的、它在問的
func (d *desk) paintSummary(f *frame, y int) {
	c := d.cur
	put := func(row int, l line) {
		d.write(f, row, pad, l)
		d.strips = append(d.strips, strip{row, 0, d.w, l})
	}
	spans := c.blocks(d.now)
	last := spans[len(spans)-1]
	head := line{{text: trim(c.name, d.w/3), ink: inkMain, bold: true}, {text: "  " + c.s.Tool, ink: inkTool, color: lookOf(c.s.Tool).ink, bold: true}}
	if n := len(c.said); n == 0 || c.said[n-1].at.IsZero() { // 不知道哪幾句是什麼時候說的
		head = append(head, run{text: "  " + plural(n, "句", "message") + " ", ink: inkDim})
	} else {
		head = append(head, run{text: tr("  聊過 ", "  ") + plural(c.days(d.now), "天", "day") + "  " + plural(n, "句", "message"), ink: inkDim},
			run{text: fmt.Sprintf(tr("   最後一次 %s–%s，說了 %s ", "   last %s–%s, %s "), last.from.Format("15:04"), last.to.Format("15:04"), plural(last.count, "句", "message")), ink: inkTitle})
		if head.cells() > d.w-2*pad-12 {
			head = head[:3]
			head[2].text += " "
		}
	}
	path := shorten(shortPath(c.s.Cwd), d.w-head.cells()-2*pad-6)
	right := line{{text: " " + path, ink: inkDim}}
	fill := max(0, d.w-2*pad-head.cells()-right.cells())
	put(y, slices.Concat(head, line{{text: strings.Repeat("─", fill), ink: inkRule}}, right))
	d.strips = append(d.strips, strip{y + 1, 0, d.w, nil})
	room := d.w - 2*pad - 21
	stamp := func(t time.Time) run {
		s := ""
		if !t.IsZero() {
			s = d.dayName(dayOf(t)) + t.Local().Format(" 15:04")
		}
		return run{text: padRight(s, 11) + "  ", ink: inkDim, mute: true}
	}
	if n := len(c.said); n > 0 {
		put(y+2, line{{text: padRight(tr("你", "You"), 8), ink: inkTitle, bold: true, mute: true}, stamp(c.said[n-1].at), {text: trim(c.said[n-1].text, room), ink: inkMain}})
	} else {
		d.strips = append(d.strips, strip{y + 2, 0, d.w, nil})
	}
	tell, ink := emphasis.Replace(d.askOf(c)), inkAsk
	switch {
	case tell != "" || !c.known:
	case c.reply.state == replyNone || c.reply.state == replyStale:
		tell = tr("它還沒回", "No reply yet")
	case c.reply.text == "":
		tell, ink = tr("讀不到它的回覆", "Can't read its reply"), inkBody
	default:
		tell, ink = c.reply.opening(), inkBody
	}
	tell = linkLabels(tell)
	put(y+3, line{{text: padRight(c.s.Tool, 8), ink: inkTool, color: lookOf(c.s.Tool).ink, bold: true, mute: true}, stamp(c.reply.at), {text: trim(tell, room), ink: ink}})
}
