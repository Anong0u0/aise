package src

import (
	"cmp"
	"math"
	"slices"
	"time"
)

// 作息圖：直的是日子，橫的是 24 小時，和天空共用同一條橫軸。每段對話一天一條，名字只寫一次。

const (
	pad    = 2       // 每欄兩側留幾格；只有線、選取底色、▌ 可以貼到欄邊
	gutter = pad + 9 // 左邊寫日期的寬度
)

// block 是一天裡連著聊的一段時間，隔一小時沒說話就算另一塊
type block struct {
	c        *convo
	day      int
	from, to time.Time
	h0, h1   float64
	count    int
}

func (b *block) extend(t time.Time) { b.to, b.h1 = t, hourOf(t) }

// blocks 由舊到新。最後一塊延伸到它回完，還開著就延伸到現在
func (c *convo) blocks(now time.Time) []*block {
	if c.spans != nil {
		return c.spans
	}
	add := func(t time.Time) {
		c.spans = append(c.spans, &block{c: c, day: dayOf(t), from: t, to: t, h0: hourOf(t), h1: hourOf(t), count: 1})
	}
	times := make([]time.Time, 0, len(c.said))
	for _, s := range c.said {
		if !s.at.IsZero() {
			times = append(times, s.at)
		}
	}
	slices.SortFunc(times, time.Time.Compare)
	for _, t := range times {
		if n := len(c.spans); n > 0 && t.Sub(c.spans[n-1].to) < time.Hour && dayOf(t) == c.spans[n-1].day {
			c.spans[n-1].extend(t)
			c.spans[n-1].count++
		} else {
			add(t)
		}
	}
	if len(c.spans) == 0 {
		add(c.when)
	}
	last, end := c.spans[len(c.spans)-1], c.reply.at
	if c.s.Running {
		end = now
	}
	if end.After(last.to) && end.Sub(last.to) < 3*time.Hour && dayOf(end) == last.day {
		last.extend(end.Local())
	}
	return c.spans
}

func (c *convo) days(now time.Time) int {
	n, last := 0, math.MinInt
	for _, b := range c.blocks(now) {
		if b.day != last {
			n, last = n+1, b.day
		}
	}
	return n
}

// bar 是一段對話在某一天的那一條，從 x0 格到 x1 格
type bar struct {
	c            *convo
	blocks       []*block
	day, y       int
	x0, x1       int
	nameX, nameW int // 名字寫在哪；nameW 是 0 就沒寫
}

// same 是不是同一段同一天，不管名字寫在哪
func (b *bar) same(o *bar) bool { return o != nil && b.c == o.c && b.day == o.day }

// mid 是眼睛會看的地方：有名字看名字，沒有看整條正中間
func (b *bar) mid() float64 {
	if b.nameW > 0 {
		return float64(b.nameX) + float64(b.nameW)/2
	}
	return float64(b.x0+b.x1) / 2
}

// sign 是寫在圖上的名字，還開著、在等你回也寫在前面
func (d *desk) sign(c *convo) string {
	s := c.name
	if d.askOf(c) != "" {
		s = "? " + s
	}
	if c.s.Running {
		s = "● " + s
	}
	return s
}

func seat(b *block, width int) (int, int) {
	x := int(b.h0 / 24 * float64(width))
	return x, min(width, max(x+1, int(math.Ceil(b.h1/24*float64(width)))))
}

// nameRoom 是名字最多寫幾格
func nameRoom(width int) int { return min(60, width-pad-2) }

// layDay 排一天：每段對話一條，最後那天把名字寫在裡面。聊得夠久就寫在最長那塊的正中間，不夠就讓這一條長到寫得下
func (d *desk) layDay(blocks []*block, width int) (bars []*bar, rows int) {
	slices.SortStableFunc(blocks, func(a, b *block) int { return cmp.Compare(a.h0, b.h0) })
	mine := map[*convo]*bar{}
	for _, b := range blocks {
		v := mine[b.c]
		if v == nil {
			v = &bar{c: b.c, day: b.day}
			mine[b.c], bars = v, append(bars, v)
		}
		v.blocks = append(v.blocks, b)
	}
	var taken [][][2]int // 每列已經佔掉的 [從, 到]
	for _, v := range bars {
		v.x0, v.x1 = width, 0
		var s0, s1 int
		for _, b := range v.blocks {
			a, e := seat(b, width)
			if v.x0 = min(v.x0, a); e-a > s1-s0 {
				s0, s1 = a, e
			}
			v.x1 = e
		}
		v.nameX = v.x0
		if v.blocks[len(v.blocks)-1] == v.c.spans[len(v.c.spans)-1] {
			n := min(nameRoom(width), cells(d.sign(v.c)))
			x := max(v.x0+1, min(s0+1, v.x1-n-1))
			if s1-s0 >= n+2 {
				x = (s0 + s1 - n) / 2
			}
			x = min(x, width-pad-n)
			v.nameX, v.nameW, v.x0, v.x1 = x, n, min(v.x0, x-1), max(v.x1, x+n+1)
		}
		v.y = slices.IndexFunc(taken, func(row [][2]int) bool {
			return !slices.ContainsFunc(row, func(o [2]int) bool { return v.x1 >= o[0] && v.x0 <= o[1] })
		})
		if v.y < 0 {
			v.y, taken = len(taken), append(taken, nil)
		}
		taken[v.y] = append(taken[v.y], [2]int{v.x0, v.x1})
	}
	return bars, len(taken)
}

type chartRow struct {
	y, day, gap int // gap 大於 0 是「隔 N 天」
}

// chart 是整張圖排在哪。只看資料和視窗大小，不看選到誰，所以移動時圖不會動
type chart struct {
	bars        []*bar
	home        map[*convo]*bar // 每段對話最後那天的那一條
	rows        []chartRow
	first, last int // 最早和最近那天
	days, tall  int
}

func (d *desk) layChart(convos []*convo, width, room int, now time.Time) *chart {
	byDay := map[int][]*block{}
	for _, c := range convos {
		for _, b := range c.blocks(now) {
			byDay[b.day] = append(byDay[b.day], b)
		}
	}
	p := &chart{home: map[*convo]*bar{}, days: len(byDay)}
	days := make([]int, 0, len(byDay))
	for d := range byDay {
		days = append(days, d)
	}
	slices.SortFunc(days, func(a, b int) int { return b - a })
	p.last, p.first = days[0], days[len(days)-1]
	laid, tall := make([][]*bar, len(days)), make([]int, len(days))
	spare := room
	for i, day := range days {
		laid[i], tall[i] = d.layDay(byDay[day], width)
		spare -= tall[i]
	}
	var gaps []int // 有空位才寫「隔 N 天」，隔最久的先寫
	for i := range len(days) - 1 {
		if days[i]-days[i+1] > 1 {
			gaps = append(gaps, i)
		}
	}
	slices.SortStableFunc(gaps, func(a, b int) int { return (days[b] - days[b+1]) - (days[a] - days[a+1]) })
	gaps = gaps[:max(0, min(len(gaps), spare))]
	for i, d := range days {
		p.rows = append(p.rows, chartRow{y: p.tall, day: d})
		for _, v := range laid[i] {
			if v.y += p.tall; v.nameW > 0 {
				p.home[v.c] = v
			}
			p.bars = append(p.bars, v)
		}
		if p.tall += tall[i]; slices.Contains(gaps, i) {
			p.rows = append(p.rows, chartRow{y: p.tall, gap: d - days[i+1] - 1})
			p.tall++
		}
	}
	return p
}

// chartView 是圖捲到哪、從哪一條走過來的
type chartView struct {
	top    int
	loose  bool // PgUp、PgDn 捲開了，不跟著選中那條
	on     *bar // 走到的那一條；nil 就是有名字的那條
	column float64
	held   bool // column 有沒有值：一路上下走時記住原本那一直行
	back   []chartStep
	tags   map[*convo]*bar // 畫面上每段的名字寫在哪一條
}

type chartStep struct {
	key    string
	c      *convo
	on     *bar
	column float64
	held   bool
}

// summed 是圖下面放不放得下選中那段的摘要
func (d *desk) summed() bool { return d.h >= 22 }

// chart 回傳目前的圖和可以放幾列，資料或視窗沒變就沿用
func (d *desk) chart() (*chart, int) {
	room := d.h - d.sky.rows - 5
	if d.summed() {
		room -= 5
	}
	if d.plan == nil {
		d.plan = d.layChart(d.timeline(), d.w-gutter, room, d.now)
	}
	return d.plan, room
}

// timeline 是圖上有哪些對話，新的在前：搜尋到的；一段都沒有就全部
func (d *desk) timeline() []*convo {
	if len(d.found) == 0 || !d.searching() {
		return d.convos
	}
	return slices.DeleteFunc(slices.Clone(d.convos), func(c *convo) bool { return c.rank == noHit })
}

func (d *desk) foothold(p *chart) *bar {
	if v := d.view.on; v != nil && v.c == d.cur {
		for _, b := range p.bars {
			if b.same(v) {
				return b
			}
		}
	}
	return p.home[d.cur]
}

// window 回傳圖的某一列看不看得到。上下還有的話，頭尾各讓一列寫「還有 N 天」
func (p *chart) window(top, room int) func(y int) bool {
	lo, hi := top, top+room
	if top > 0 {
		lo++
	}
	if top < p.tall-room {
		hi--
	}
	return func(y int) bool { return y >= lo && y < hi }
}

// retag 決定名字寫在哪。最後那天捲出畫面的，改寫在畫面裡它最長的那一條，寫了就留著，到那一條也捲走才再換。
// 塞不下名字就加長，旁邊有別段就縮短名字，都沒位置才不寫
func (d *desk) retag(p *chart, seen func(int) bool) map[*convo]*bar {
	width := d.w - gutter
	type span struct {
		x0, x1 int
		v      *bar
	}
	busy := map[int][]span{}
	mine := map[*convo][]*bar{}
	var order []*convo
	for _, v := range p.bars {
		if !seen(v.y) {
			continue
		}
		busy[v.y] = append(busy[v.y], span{v.x0, v.x1, v})
		if mine[v.c] == nil {
			order = append(order, v.c)
		}
		mine[v.c] = append(mine[v.c], v)
	}
	me := d.foothold(p)
	out := map[*convo]*bar{}
	for _, c := range order {
		if home := p.home[c]; seen(home.y) {
			out[c] = home
			continue
		}
		keep := d.view.tags[c]
		if me != nil && me.c == c {
			keep = me
		}
		vs := mine[c]
		slices.SortStableFunc(vs, func(a, b *bar) int {
			if x, y := a.same(keep), b.same(keep); x != y {
				if x {
					return -1
				}
				return 1
			}
			return (b.x1 - b.x0) - (a.x1 - a.x0)
		})
		full := min(nameRoom(width), cells(d.sign(c)))
		place := func(v *bar, least int) { // least：名字縮短後至少要剩幾格
			left, right := 0, width
			for _, o := range busy[v.y] {
				if o.x1 <= v.x0 {
					left = max(left, o.x1+1)
				}
				if o.x0 >= v.x1 {
					right = min(right, o.x0-1)
				}
			}
			right = min(right-1, width-pad)
			n := min(full, right-left-1)
			if n < min(full, least) {
				return
			}
			x := v.x0 + 1
			if v.x1-v.x0 >= n+2 {
				x = (v.x0 + v.x1 - n) / 2
			}
			x = max(left+1, min(x, right-n))
			moved := *v
			moved.nameX, moved.nameW, moved.x0, moved.x1 = x, n, min(v.x0, x-1), max(v.x1, x+n+1)
			for i, o := range busy[v.y] {
				if o.v == v {
					busy[v.y][i].x0, busy[v.y][i].x1 = moved.x0, moved.x1
				}
			}
			out[c] = &moved
		}
		for i := 0; out[c] == nil && i < 2*len(vs); i++ {
			place(vs[i%len(vs)], 8-i/len(vs)*4)
		}
	}
	return out
}

// stops 是能停在哪：看得到名字的方塊，一段一個；捲出畫面的算最後那天那條。
// 最後一個名字底下只剩舊的日子時，那裡每段留一條，往下才不會沒反應
func (d *desk) stops(p *chart) []*bar {
	var out []*bar
	end := 0
	for _, v := range p.bars {
		if p.home[v.c] == v {
			out, end = append(out, v), max(end, v.y)
		}
	}
	low := map[*convo]bool{}
	for _, v := range p.bars {
		tag := d.view.tags[v.c]
		if v.same(tag) && p.home[v.c] != v {
			out = append(out, tag)
			low[v.c] = v.y > end
		}
	}
	for _, v := range p.bars { // bars 由上到下
		if v.y > end && !low[v.c] {
			low[v.c] = true
			out = append(out, v)
		}
	}
	return out
}

// roll 只捲作息圖，不換段
func (d *desk) roll(n int) {
	p, room := d.chart()
	d.view.top = max(0, min(p.tall-room, d.view.top+n))
	d.view.loose, d.view.back = true, nil
}

// walk 在作息圖裡照畫面走，每按一下換到另一段對話。
// ↑↓ 一次一列，有名字的列不跳過；同列有好幾個就停在原本那一直行最近的，所以一路往下不會越走越偏。
// ←→ 走同一列；同一列沒有了，才找名字偏那一邊、離得最近的，偏上下多過偏左右的不算。按反方向一定回到剛才那個。
// PgUp、PgDn 只捲畫面，不換段；走到最後再往下也是捲
func (d *desk) walk(key string) {
	p, room := d.chart()
	v := &d.view
	me := d.foothold(p)
	if me == nil {
		return
	}
	seen := p.window(v.top, room)
	to := func(c *convo, on *bar, column float64, held bool) {
		d.choose(c)
		v.on, v.column, v.held, v.loose = on, column, held, false
	}
	switch key {
	case "pgup":
		d.roll(-max(1, room-4))
		return
	case "pgdown":
		d.roll(max(1, room-4))
		return
	case "home", "end":
		all := d.timeline()
		c := all[0]
		if key == "end" {
			c = all[len(all)-1]
		}
		v.back = nil
		to(c, nil, 0, false)
		return
	}
	opposite := map[string]string{"up": "down", "down": "up", "left": "right", "right": "left"}[key]
	if n := len(v.back); n > 0 && v.back[n-1].key == opposite {
		b := v.back[n-1]
		v.back = v.back[:n-1]
		to(b.c, b.on, b.column, b.held)
		return
	}
	sign := 1
	if key == "up" || key == "left" {
		sign = -1
	}
	var can []*bar
	for _, b := range d.stops(p) {
		if b.same(me) {
			me = b
		} else if b.c != d.cur {
			can = append(can, b)
		}
	}
	column := v.column
	if !v.held {
		column = me.mid()
	}
	var best *bar
	if key == "up" || key == "down" {
		type score struct {
			row       int
			gap, away float64
		}
		rate := func(b *bar) score {
			return score{b.y * sign, max(float64(b.x0)-column, column-float64(b.x1)+1, 0), math.Abs(b.mid() - column)}
		}
		var top score
		for _, b := range can {
			if seen(me.y) && (b.y-me.y)*sign <= 0 || !seen(me.y) && !seen(b.y) { // 捲開之後再按，就從看得到的裡面挑
				continue
			}
			r := rate(b)
			if best == nil || cmp.Or(cmp.Compare(r.row, top.row), cmp.Compare(r.gap, top.gap), cmp.Compare(r.away, top.away)) < 0 {
				best, top = b, r
			}
		}
		if best == nil {
			d.roll(3 * sign)
			return
		}
	} else {
		lead := func(b *bar) float64 { return (b.mid() - me.mid()) * float64(sign) }
		near := math.Inf(1)
		for _, b := range can {
			if b.y == me.y && (sign > 0 && b.x0 >= me.x1 || sign < 0 && b.x1 <= me.x0) && lead(b) < near {
				best, near = b, lead(b)
			}
		}
		if best == nil {
			for _, b := range can { // 一列高約等於兩格寬，橫的比直的遠才算那一邊
				off := math.Abs(float64(b.y - me.y))
				if b.nameW == 0 || !seen(b.y) || off == 0 || lead(b) <= 2*off {
					continue
				}
				if far := 4*off + lead(b); far < near || far == near && b.y < best.y {
					best, near = b, far
				}
			}
		}
		if best == nil {
			return
		}
		column = best.mid()
	}
	if v.back = append(v.back, chartStep{key, d.cur, me, v.column, v.held}); len(v.back) > 200 {
		v.back = v.back[1:]
	}
	to(best.c, best, column, true)
}
