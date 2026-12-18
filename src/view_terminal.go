package src

import (
	"bytes"
	"os"
	"strconv"
	"sync"

	"github.com/charmbracelet/x/ansi"
)

// Bubble Tea 管理終端模式、輸入與游標。彩色畫面已經是逐格排好的，
// 直接送變動的格子，省掉每張先轉成 ANSI 再拆回格子的來回。
type terminal struct {
	*os.File
	mu      sync.Mutex
	active  bool
	frame   *canvas
	palette *palette
	buf     []byte
	err     error
}

// 沿用 Bubble Tea 的降色方法，只轉換有變動的格子。
type palette struct {
	basic  bool
	colors map[rgb]uint8
}

func (p *palette) code(c rgb) uint8 {
	if v, ok := p.colors[c]; ok {
		return v
	}
	v := ansi.Convert256(ansi.RGBColor{R: c.r, G: c.g, B: c.b})
	if p.basic {
		v = ansi.IndexedColor(ansi.Convert16(v))
	}
	p.colors[c] = uint8(v)
	return uint8(v)
}

func (p *palette) same(a, b rgb) bool {
	return a == b || p != nil && p.code(a) == p.code(b)
}

// Write 和 paint 分別在 Bubble Tea 的輸出和事件迴圈執行。
// 進入替代畫面、接續返回或清屏時，補上最近一張完整畫面。
func (s *terminal) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, err := s.File.Write(b)
	if err != nil {
		return n, err
	}
	switch {
	case bytes.Contains(b, []byte(ansi.ResetModeAltScreenSaveCursor)):
		s.active = false
	case bytes.Contains(b, []byte(ansi.SetModeAltScreenSaveCursor)):
		s.active = true
	case !bytes.Contains(b, []byte(ansi.EraseEntireScreen)):
		return n, s.err
	}
	if s.active && s.frame != nil {
		s.send(s.frame.sent, true)
	}
	return n, s.err
}

func (s *terminal) paint(c *canvas) {
	s.mu.Lock()
	defer s.mu.Unlock()
	full := s.frame != c
	s.frame = c
	if !s.active {
		copy(c.sent, c.cells)
		return
	}
	s.send(c.cells, full)
	clear(c.painted)
}

func (s *terminal) copyText(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err == nil {
		_, s.err = s.File.WriteString(ansi.SetSystemClipboard(text))
	}
}

func (s *terminal) send(cells []cell, full bool) {
	if s.err != nil {
		return
	}
	c := s.frame
	const start = ansi.SetModeSynchronizedOutput + ansi.SaveCursor
	b := append(s.buf[:0], start...)
	p := pen{first: true, palette: s.palette}
	if s.palette != nil && len(s.palette.colors) > 32768 {
		clear(s.palette.colors)
	}
	for y := range c.h {
		if !full && !c.painted[y] {
			continue
		}
		next := -1
		for x := range c.w {
			i := y*c.w + x
			if !full && sameCell(&cells[i], &c.sent[i], s.palette) {
				continue
			}
			v := cells[i]
			if v.ch == 0 {
				c.sent[i] = v
				continue
			}
			block := (v.ch == '▄' || v.ch == '▀') && v.mark == 0
			c.sent[i] = v
			if block && s.palette.same(v.fg, v.bg) {
				v.ch = ' '
			}
			if x != next {
				b = append(b, '\x1b', '[')
				if next >= 0 { // 同列只指定欄位，避免依賴終端對前段文字寬度的判斷。
					b = append(strconv.AppendInt(b, int64(x+1), 10), 'G')
				} else {
					b = strconv.AppendInt(b, int64(y+1), 10)
					if x > 0 {
						b = strconv.AppendInt(append(b, ';'), int64(x+1), 10)
					}
					b = append(b, 'H')
				}
			}
			b = p.append(b, v)
			next = x + 1
			if next < c.w && cells[i+1].ch == 0 {
				next++
			}
		}
	}
	if len(b) > len(start) {
		s.buf = append(b, "\x1b[m"+ansi.RestoreCursor+ansi.ResetModeSynchronizedOutput...)
		s.err = writeScreen(s.File, s.buf)
	}
}
