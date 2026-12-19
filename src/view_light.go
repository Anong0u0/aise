package src

import (
	"math"
	"slices"
	"strings"
	"unicode"
)

// frame 是這一刻的光：重點色、底色，和照著它調好的墨色
type frame struct {
	accent, air rgb
	ink         [inkCount]rgb
	list        int // 清單多寬
	talk        int // 對話多寬；0 是窄到只放得下清單
	past        int // 更早說過的多寬；0 是沒有這一欄
	rows        int // 中間、右邊放得下幾列
}

func (d *desk) light(hour float64) *frame {
	f := &frame{accent: tint(accentStops, hour), air: tint(airStops, hour), rows: d.rows()}
	const dim, faint = "b4b1c6", "9a97b0"
	f.ink = [inkCount]rgb{inkMain: whiteColor, inkBody: hex("d8d6e2"), inkDim: hex(dim), inkFaint: hex(faint), inkCode: mix(f.accent, hex("dfe6ff"), .35),
		inkAsk: askColor, inkAlive: aliveColor, inkTitle: f.accent, inkRule: mix(nightColor, f.accent, .30), inkName: hex("c6c3d4"),
		inkLine: mix(nightColor, f.accent, .42), inkNode: mix(nightColor, f.accent, .85), inkHit: hex("17130a"),
		inkSaid: hex("d2cfdf"), inkSaid + 1: hex("b6b3c6"), inkSaid + 2: hex("a5a2b7"), inkSaid + 3: hex(faint)}
	f.list, f.talk, f.past = d.widths()
	return f
}

// widths 是三欄各多寬，中間隔一條線。拖過分隔線就照拖的，視窗放不下時再縮
func (d *desk) widths() (list, talk, past int) {
	const least, leastTalk = 24, 30
	w := d.w
	switch {
	case w < 64:
		return w, 0, 0
	case w < 150:
		if list = min(49, w*9/20); d.wide[onList] > 0 {
			list = max(least, min(w-1-leastTalk, d.wide[onList]))
		}
		return list, w - list - 1, 0
	}
	if list = 49; w >= 175 {
		list = 56
	}
	if past = max(40, min(58, (w-list-2)*2/5)); d.wide[onPast] > 0 {
		past = max(least, min(w-2-least-leastTalk, d.wide[onPast]))
	}
	if d.wide[onList] > 0 {
		list = max(least, d.wide[onList])
	}
	list = min(list, w-2-past-leastTalk)
	return list, w - list - past - 2, past
}

// shade 是天光往下照到第幾列的底色，越低越暗
func (f *frame) shade(y int, k float64) rgb {
	return mix(nightColor, f.air, round2(.74*k*math.Exp(-float64(y)/17)))
}

type brush struct {
	bg    rgb
	alpha float64 // 亮度，動畫時由暗變亮
	on    bool    // 選中的那列
	find  bool    // 搜尋的字要不要反白
}

func (d *desk) color(f *frame, r run, b brush) rgb {
	c := f.ink[r.ink]
	switch {
	case r.ink == inkTool:
		if c = r.color; b.on {
			c = mix(c, whiteColor, .35)
		}
	case b.on && r.ink == inkName:
		c = whiteColor
	case b.on && (r.ink == inkFaint || r.ink == inkDim):
		c = mix(c, whiteColor, .42)
	}
	if b.alpha < 1 {
		c = mix(b.bg, c, b.alpha)
	}
	return c
}

// pane 畫一欄裡的一列。兩側固定留白，只有收在右邊的線會一路畫到欄邊
func (d *desk) pane(f *frame, y, x, w int, l line, b brush) {
	d.canvas.fill(y, x, x+w, b.bg)
	if b.on {
		d.canvas.put(y, x, x+w, "▌", f.accent, true)
	}
	d.strips = append(d.strips, strip{y, x, w, l})
	if b.find && len(d.hits) > 0 {
		l = highlight(l, d.hits)
	}
	end := x + w - pad
	at := d.runs(f, y, x+pad, end, l, b)
	if n := len(l); n > 0 && at >= end && strings.HasSuffix(l[n-1].text, "─") {
		d.canvas.put(y, end, x+w, strings.Repeat("─", pad), d.color(f, run{ink: inkRule}, b), false)
	}
}

// write 在已經鋪好底色的地方寫一列
func (d *desk) write(f *frame, y, x int, l line) {
	d.runs(f, y, x, d.w-pad, l, brush{alpha: 1})
}

// runs 畫一列字，點得下去的順便記下位置；滑鼠移上去就亮起來
func (d *desk) runs(f *frame, y, at, end int, l line, b brush) int {
	hot := false
	for i, r := range l {
		if r.key == onField {
			d.fieldX, d.fieldY = at, y
		}
		if r.key == "" {
			hot = false
		} else if i == 0 || r.key != l[i-1].key {
			to := at
			for j := i; j < len(l) && l[j].key == r.key; j++ {
				to += cells(l[j].text)
			}
			if to = min(to, end); to > at {
				d.spot(spot{x0: at, y0: y, x1: to, y1: y + 1, key: r.key})
			}
			hot = r.key != onField && d.hot(y, at, to)
		}
		s := r.text
		if at+cells(s) > end {
			s = trim(s, end-at)
		}
		from, ink := at, d.color(f, r, b)
		if hot {
			ink = whiteColor
		}
		at = d.canvas.put(y, at, end, s, ink, r.bold || b.on && r.ink == inkName)
		if r.ink != inkHit && r.key != onField && !hot && !r.chip {
			continue
		}
		for i := from; i < at; i++ {
			if c := &d.canvas.row(y)[i]; r.ink == inkHit {
				c.bg = askColor
				if r.color != (rgb{}) {
					c.bg = r.color
				}
			} else if r.chip {
				c.bg = mix(c.bg, f.accent, .55)
			} else if r.key == onField {
				c.bg = mix(c.bg, whiteColor, .09)
			} else if hot {
				c.bg = mix(c.bg, f.accent, .35)
			}
		}
	}
	return at
}

// ruled 是左右兩段字、中間拉一條線
func (d *desk) ruled(f *frame, y int, left, right line) {
	fill := max(0, d.w-2*pad-left.cells()-right.cells())
	d.write(f, y, pad, slices.Concat(left, line{{text: strings.Repeat("─", fill), ink: inkRule}}, right))
}

func highlight(l line, hits [][]rune) line {
	if len(hits) == 0 {
		return l
	}
	var short [96]rune
	low := short[:0]
	for _, r := range l {
		for _, c := range r.text {
			if r.mute {
				low = append(low, -1)
			} else {
				low = append(low, unicode.ToLower(c))
			}
		}
	}
	var mask [96]bool
	hit, any := mask[:], false
	if len(low) > len(mask) {
		hit = make([]bool, len(low))
	}
	for _, h := range hits {
		for i := 0; i+len(h) <= len(low); i++ {
			if slices.Equal(low[i:i+len(h)], h) {
				for j := range h {
					hit[i+j] = true
				}
				i, any = i+len(h)-1, true
			}
		}
	}
	if !any {
		return l
	}
	out := make(line, 0, len(l)+2)
	n := 0
	for _, r := range l {
		from := 0
		split := func(to int, on bool) {
			if to > from {
				part := r
				if part.text = r.text[from:to]; on {
					part.ink, part.bold = inkHit, true
				}
				out, from = append(out, part), to
			}
		}
		for i := range r.text {
			if i > 0 && hit[n] != hit[n-1] {
				split(i, hit[n-1])
			}
			n++
		}
		if r.text != "" {
			split(len(r.text), hit[n-1])
		}
	}
	return out
}
