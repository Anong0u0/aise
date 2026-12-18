package src

import (
	"math"
	"strconv"
	"unicode/utf8"
)

type rgb struct{ r, g, b uint8 }

func hex(s string) rgb {
	n, _ := strconv.ParseUint(s, 16, 32)
	return rgb{uint8(n >> 16), uint8(n >> 8), uint8(n)}
}

// mix 取兩個顏色之間，t 是 0 到 1
func mix(a, b rgb, t float64) rgb {
	ch := func(x, y uint8) uint8 { return uint8(math.RoundToEven(float64(x) + (float64(y)-float64(x))*t)) }
	return rgb{ch(a.r, b.r), ch(a.g, b.g), ch(a.b, b.b)}
}

// cell 是終端機的一格。ch 是 0 代表左邊那個寬字的右半；mark 是疊在字上的附加符號
type cell struct {
	ch, mark rune
	fg, bg   rgb
	bold     bool
}

// canvas 是整個畫面。每列組成字串後留著，沒重畫的列不再組
type canvas struct {
	w, h    int
	cells   []cell
	sent    []cell
	lines   []string
	buf     []byte
	content string
	direct  bool
	painted []bool
	drawnAt float64
	moving  bool
	soft    []float64
	swept   int
	under   []rgb
	pick    picked
	covered []pickedCell
	hints   line
}

func newCanvas(w, h int) *canvas {
	return &canvas{w: w, h: h, cells: make([]cell, w*h), sent: make([]cell, w*h), lines: make([]string, h), painted: make([]bool, h)}
}

func (c *canvas) row(y int) []cell { return c.cells[y*c.w : (y+1)*c.w] }

func sameCell(x, last *cell, p *palette) bool {
	if x.ch != last.ch || x.mark != last.mark || x.bold != last.bold {
		return false
	}
	if p != nil { // 原色只差一階，降色後也可能跨到另一種顏色。
		return p.same(x.bg, last.bg) && (x.ch == ' ' || p.same(x.fg, last.fg))
	}
	return x.bg == last.bg && (x.ch == ' ' || x.fg == last.fg)
}

// encode 把一列組成字串，只寫有變的顏色。結尾還原，每列才各自獨立，畫面更新時能只送變動的列
func (c *canvas) encode(y int) {
	if c.direct {
		c.painted[y] = true
		return
	}
	// 每格都跟上一次送出的顏色比，保留真彩畫面的每一個色階。
	line := c.sent[y*c.w : (y+1)*c.w]
	changed := false
	row := c.row(y)
	for i := range row {
		if sameCell(&row[i], &line[i], nil) {
			continue
		}
		line[i], changed = row[i], true
	}
	if !changed {
		return
	}
	c.content = ""
	p := pen{first: true}
	b := c.buf[:0]
	for _, x := range line {
		if x.ch != 0 {
			b = p.append(b, x)
		}
	}
	c.buf = append(b, "\x1b[m"...)
	c.lines[y] = string(c.buf)
}

type pen struct {
	cell
	first   bool
	palette *palette
}

func (last *pen) append(b []byte, x cell) []byte {
	bold := last.first || x.bold != last.bold
	fg := last.first || x.ch != ' ' && !last.palette.same(x.fg, last.fg)
	bg := last.first || !last.palette.same(x.bg, last.bg)
	if bold || fg || bg {
		b = append(b, "\x1b["...)
		if bold {
			if x.bold {
				b = append(b, "1;"...)
			} else {
				b = append(b, "22;"...)
			}
			last.bold = x.bold
		}
		if fg {
			b = last.palette.appendColor(b, false, x.fg)
			last.fg = x.fg
		}
		if bg {
			b = last.palette.appendColor(b, true, x.bg)
			last.bg = x.bg
		}
		b[len(b)-1] = 'm'
		last.first = false
	}
	b = utf8.AppendRune(b, x.ch)
	if x.mark != 0 {
		b = utf8.AppendRune(b, x.mark)
	}
	return b
}

func (p *palette) appendColor(b []byte, background bool, c rgb) []byte {
	offset := uint64(30)
	if background {
		offset = 40
	}
	if p != nil {
		n := uint64(p.code(c))
		if p.basic {
			if n >= 8 {
				offset += 60
				n -= 8
			}
			return append(strconv.AppendUint(b, offset+n, 10), ';')
		}
		b = append(b, byte('0'+offset/10), '8', ';', '5', ';')
		return append(strconv.AppendUint(b, n, 10), ';')
	}
	b = append(b, byte('0'+offset/10), '8', ';', '2', ';')
	for _, v := range [3]uint8{c.r, c.g, c.b} {
		b = append(strconv.AppendUint(b, uint64(v), 10), ';')
	}
	return b
}

// put 從 x 開始寫字，底色不動，寫到 end 為止；回傳下一格
func (c *canvas) put(y, x, end int, s string, fg rgb, bold bool) int {
	row := c.row(y)
	for _, r := range s {
		k := width(r)
		if k == 0 {
			if r >= 0xa0 && x > 0 && row[x-1].mark == 0 {
				row[x-1].mark = r
			}
			continue
		}
		if x < 0 || x+k > end {
			continue
		}
		row[x] = cell{ch: r, fg: fg, bg: row[x].bg, bold: bold}
		if k == 2 {
			row[x+1] = cell{bg: row[x].bg}
		}
		x += k
	}
	return x
}

func (c *canvas) fill(y, x0, x1 int, bg rgb) {
	row := c.row(y)
	for x := x0; x < x1; x++ {
		row[x] = cell{ch: ' ', bg: bg}
	}
}
