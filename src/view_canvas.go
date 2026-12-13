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
	w, h  int
	cells []cell
	lines []string
	buf   []byte
}

func newCanvas(w, h int) *canvas {
	return &canvas{w: w, h: h, cells: make([]cell, w*h), lines: make([]string, h)}
}

func (c *canvas) row(y int) []cell { return c.cells[y*c.w : (y+1)*c.w] }

// encode 把一列組成字串，只寫有變的顏色。結尾還原，每列才各自獨立，畫面更新時能只送變動的列
func (c *canvas) encode(y int) {
	b, last, first := c.buf[:0], cell{}, true
	for _, x := range c.row(y) {
		if x.ch == 0 {
			continue
		}
		bold, fg, bg := first || x.bold != last.bold, first || x.fg != last.fg && x.ch != ' ', first || x.bg != last.bg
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
				b = appendColor(b, "38;2;", x.fg)
				last.fg = x.fg
			}
			if bg {
				b = appendColor(b, "48;2;", x.bg)
				last.bg = x.bg
			}
			b[len(b)-1] = 'm'
			first = false
		}
		b = utf8.AppendRune(b, x.ch)
		if x.mark != 0 {
			b = utf8.AppendRune(b, x.mark)
		}
	}
	c.buf = append(b, "\x1b[m"...)
	c.lines[y] = string(c.buf)
}

func appendColor(b []byte, prefix string, c rgb) []byte {
	b = append(b, prefix...)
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
			if x > 0 && row[x-1].mark == 0 {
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
