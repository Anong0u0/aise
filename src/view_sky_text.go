package src

import (
	"fmt"
	"math"
	"time"
)

func (d *desk) headline(name string) headline {
	h, ok := d.heads[name]
	if !ok {
		if len(d.heads) > 64 {
			clear(d.heads)
		}
		h = place(name, d.w)
		d.heads[name] = h
	}
	return h
}

func (d *desk) paintSky(hour float64) {
	s := &d.sky
	dt, t := d.t-d.movedAt, d.t
	if dt > .8 {
		t = math.Floor(t*18) / 18
	}
	// 作息圖左邊讓出寫日期的寬度，太陽正下方就是選中的那塊
	k := ease((d.t - d.turnedAt) / .45)
	if !d.chartShown() {
		if k = 1 - k; !d.hadChart {
			k = 0
		}
	}
	x0 := math.RoundToEven(gutter * k)
	s.paint(d.w, s.rows, axis{x0, float64(d.w) - x0}, hour, t)
	if d.hasSelection() && s.rows == 8 {
		old := headline{}
		if d.was != nil {
			old = d.headline(d.was.name)
		}
		age := d.now.Sub(d.cur.when).Hours() / 24 / 14
		s.title(d.headline(d.title()), old, t-d.movedAt, d.dir, min(1, max(0, age)))
	}
	d.paintSkyText()
}

// title 是天空上的大字。命名時跟著打的字變
func (d *desk) title() string {
	if d.mode == naming {
		if name := oneLine(d.field.Value()); name != "" {
			return name
		}
	}
	return d.cur.name
}

func greeting(hour int) string {
	switch {
	case hour < 5:
		return tr("夜深了", "Up late")
	case hour < 11:
		return tr("早安", "Good morning")
	case hour < 14:
		return tr("午安", "Hello")
	case hour < 18:
		return tr("下午好", "Good afternoon")
	}
	return tr("晚安", "Good evening")
}

type skyGlyph struct {
	ch   rune
	c    rgb
	bold bool
	kind uint8
}

func (d *desk) paintSkyText() {
	s := &d.sky
	const (
		plain uint8 = iota + 1
		tick
		label
	)
	clear(s.text)
	put := func(y, x int, text string, c rgb, bold bool, k uint8) int {
		for _, r := range text {
			n := width(r)
			if n == 0 || x < 0 || x > d.w-n {
				continue
			}
			s.text[y*d.w+x] = skyGlyph{r, c, bold, k}
			if n == 2 {
				s.text[y*d.w+x+1] = skyGlyph{0, c, bold, k}
			}
			x += n
		}
		return x
	}
	soft := hex("c3c6dc")
	hello, clock := greeting(d.now.Hour()), fmt.Sprintf(tr("   %d/%d 週%s", "   %d/%d %s"), d.now.Month(), d.now.Day(), weekday(d.now))
	if !d.showingNow() { // 不然太陽底下已經寫了
		clock += d.now.Format("  15:04")
	}
	// 大字左邊放得下問候語就排成幾列，放不下就全部收到大字上面那一列
	stacked := s.rows == 8 && (d.cur == nil || d.headline(d.title()).x > pad+cells(hello+clock))
	row := 0
	if stacked {
		row = 1
	}
	if !d.counted {
		d.running, d.waiting = 0, 0
		for _, c := range d.convos {
			if c.s.Running {
				d.running++
			}
			if d.askOf(c) != "" {
				d.waiting++
			}
		}
		d.counted = true
	}
	x := put(row, put(row, pad, hello, whiteColor, true, plain), clock, soft, false, plain)
	y := 3
	count := func(mark string, c rgb, n int, text string) {
		if n == 0 {
			return
		}
		if stacked {
			put(y, put(y, pad, mark+" ", c, true, plain), fmt.Sprintf("%d %s", n, text), soft, false, plain)
			y++
		} else {
			x = put(0, put(0, x+3, mark+" ", c, true, plain), fmt.Sprintf("%d %s", n, text), soft, false, plain)
		}
	}
	count("●", aliveColor, d.running, tr("段還開著", "still open"))
	count("?", askColor, d.waiting, tr("段在等你回", "waiting for you"))
	bottom := s.rows - 1
	for h := 0; h < 24; h += 3 {
		at := int(math.RoundToEven(s.axis.at(float64(h))))
		if h == 0 && s.axis.x0 <= 1 {
			at += 2
		}
		put(bottom, at, fmt.Sprint(h), hex("e2e5f3"), false, tick)
	}
	if d.hasSelection() && s.rows < 8 {
		title := trim(d.title(), d.w-2*pad)
		put(1, (d.w-cells(title))/2, title, whiteColor, true, plain)
	}
	if d.hasSelection() || d.showingNow() {
		at := d.skyTime()
		name, lit, since := d.dayName(dayOf(at)), []*convo{d.cur}, d.movedAt
		if d.showingNow() { // 今天每一段說過的都點上去
			name, lit, since = tr("現在", "Now"), d.convos, 0
		}
		text := " " + name + at.Format(" 15:04") + " "
		n := cells(text) - 2
		x := int(s.axis.at(wrapHour(s.hour))) - n/2
		put(bottom, max(1, min(d.w-n-3, x)), text, whiteColor, true, label)
		// 那一天你在哪些時刻說過話：一句一點，同一刻說得多就往上疊
		times := map[float64]int{}
		k := ease((s.t - since - .35) / .5)
		from := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, at.Location())
		for _, c := range lit {
			if c.when.Before(from) { // 新的在前，後面的都更早
				break
			}
			for _, m := range c.said {
				if m.at.Before(from) || dayOf(m.at) != dayOf(at) {
					continue
				}
				at := math.Trunc(s.axis.at(hourOf(m.at))*2) / 2
				if times[at] < 3 {
					s.speck(at, float64(s.rows*2)-2.4-float64(times[at])*.5, whiteColor.light(), k)
					times[at]++
				}
			}
		}
	}
	shown := ease((s.t - .25) / .6)
	for y := range s.rows {
		row := d.canvas.row(y)
		for x := range row {
			a, b := s.at(x, 2*y), s.at(x, 2*y+1)
			mid := light{(a[0] + b[0]) / 2, (a[1] + b[1]) / 2, (a[2] + b[2]) / 2}
			if g := s.text[y*d.w+x]; g.kind != 0 {
				dark := 1.
				switch g.kind {
				case label:
					dark = .38
				case plain:
					dark = 1 - .62*smooth((mid[0]+mid[1]+mid[2]-90)/200)
				}
				for i := range mid {
					mid[i] *= dark
				}
				ink := mid
				ink.blend(g.c.light(), shown)
				row[x] = cell{ch: g.ch, fg: ink.rgb(), bg: rgb{uint8(mid[0]), uint8(mid[1]), uint8(mid[2])}, bold: g.bold}
				continue
			}
			if p := s.specks[y*s.w+x]; p.dots != 0 && math.Abs(a[0]-b[0]) < 30 && math.Abs(a[1]-b[1]) < 30 && math.Abs(a[2]-b[2]) < 30 { // 字的筆畫上不畫細點
				ink := mid
				ink.blend(p.color, min(1, p.k))
				row[x] = cell{ch: 0x2800 + rune(p.dots), fg: ink.rgb(), bg: mid.rgb()}
				continue
			}
			row[x] = cell{ch: '▄', fg: b.rgb(), bg: a.rgb()}
		}
	}
}
