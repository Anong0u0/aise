package src

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

// 滑鼠交給 aise 之後，終端機自己的選字要按住 Shift。這裡自己做：只選拖曳的那一欄，放開就複製。

// strip 是畫面上某一欄的一列字
type strip struct {
	y, x, w int
	l       line
}

// picked 是選起來的範圍：在 x0 到 x1 這一欄裡，從按下的 a 到現在的 b
type picked struct {
	x0, x1         int
	ax, ay, bx, by int
	on             bool // 拖過了，不是只按一下
}

func (d *desk) grab(at tea.Mouse) {
	d.picked = picked{}
	for _, s := range d.strips {
		if s.y == at.Y && s.x <= at.X && at.X < s.x+s.w {
			d.picked = picked{x0: s.x, x1: s.x + s.w, ax: at.X, ay: at.Y}
		}
	}
}

// span 是第 y 列選了從哪格到哪格
func (p picked) span(y int) (from, to int) {
	ax, ay, bx, by := p.ax, p.ay, p.bx, p.by
	if by < ay || by == ay && bx < ax {
		ax, ay, bx, by = bx, by, ax, ay
	}
	if from, to = p.x0+pad, p.x1-pad; y < ay || y > by {
		return from, from
	}
	if y == ay {
		from = max(from, ax)
	}
	if y == by {
		to = min(to, bx+1)
	}
	return from, to
}

// pickedStrips 是選到的那幾列，由上到下
func (d *desk) pickedStrips() []strip {
	p, rows := d.picked, make([]*strip, d.h)
	for i := range d.strips {
		s := &d.strips[i]
		if from, to := p.span(s.y); s.y >= 0 && s.y < d.h && s.x == p.x0 && s.x+s.w == p.x1 && from < to {
			rows[s.y] = s
		}
	}
	var out []strip
	for _, s := range rows {
		if s != nil {
			out = append(out, *s)
		}
	}
	return out
}

// 同一塊裡拖曳時只換選字底色，反向拖曳還原原本的字色與底色。
type pickedCell struct {
	i      int
	fg, bg rgb
}

func (d *desk) repaintPicked(f *frame) {
	c := d.canvas
	for _, v := range c.covered {
		c.cells[v.i].fg, c.cells[v.i].bg = v.fg, v.bg
		c.painted[v.i/c.w] = true
	}
	d.paintBeats()
	d.paintPicked(f)
}

func (d *desk) paintPicked(f *frame) {
	c := d.canvas
	c.covered = c.covered[:0]
	if !d.picked.on {
		return
	}
	bg := mix(nightColor, f.accent, .5)
	for _, s := range d.pickedStrips() {
		from, to := d.picked.span(s.y)
		to = min(to, s.x+pad+s.l.cells())
		row := d.canvas.row(s.y)
		if from < to && row[from].ch == 0 { // 選到寬字的一半就整個字
			from--
		}
		if from < to && to < len(row) && row[to].ch == 0 {
			to++
		}
		if c.direct && d.mouse.held {
			c.painted[s.y] = true
			for x := from; x < to; x++ {
				c.covered = append(c.covered, pickedCell{s.y*c.w + x, row[x].fg, row[x].bg})
			}
		}
		for x := from; x < to; x++ {
			row[x].bg, row[x].fg = bg, whiteColor
		}
	}
}

// pickedText 是選起來的字。折行折開的接回去，線和時間這些排版用的不要
func (d *desk) pickedText() string {
	out := ""
	for _, s := range d.pickedStrips() {
		from, to := d.picked.span(s.y)
		var text strings.Builder
		at, how, quiet := s.x+pad, glue(0), len(s.l) > 0
		for _, r := range s.l {
			if r.cont != 0 {
				how = r.cont
				text.Reset() // 前面是縮排
			}
			mute := r.mute || r.ink == inkRule || r.ink == inkLine || r.ink == inkNode
			quiet = quiet && mute
			for _, c := range r.text {
				if at+width(c) > from && at < to && !mute {
					text.WriteRune(c)
				}
				at += width(c)
			}
		}
		switch {
		case quiet:
			continue
		case out == "" || how == joined:
		case how == spaced:
			out += " "
		default:
			out = strings.TrimRight(out, " ") + "\n"
		}
		out += text.String()
	}
	return strings.TrimRight(strings.TrimLeft(out, "\n"), " \n") // 開頭的縮排要留，可能是程式碼
}

func (d *desk) copyPicked() tea.Cmd {
	text := d.pickedText()
	if text == "" {
		d.picked = picked{}
		return nil
	}
	return d.copyText(text, fmt.Sprintf(tr("已複製 %d 個字", "Copied %d characters"), utf8.RuneCountInString(text)))
}

type copiedMsg struct {
	note string
	err  error
}

// copyText 用 OSC 52 交給終端機。macOS 內建的終端機不收，tmux 預設不讓裡面的程式設，另外走它們自己的；
// Linux 再用桌面的指令補一次：GNOME 那類終端機（有 VTE_VERSION）不收，xterm 預設也不收
func (d *desk) copyText(text, note string) tea.Cmd {
	d.copying = nil
	// run 在背景複製；counts 是由它決定要說複製了還是失敗
	run := func(counts bool, copy func() error) tea.Cmd {
		done := &copiedMsg{note: note}
		if counts {
			d.copying = done
		}
		return func() tea.Msg {
			done.err = copy()
			return done
		}
	}
	terminalOnly := runtime.GOOS == "windows" && os.Getenv("AISE_CLIPBOARD") == "terminal"
	deaf := !terminalOnly && desktopDeaf()
	var send tea.Cmd
	switch {
	case runtime.GOOS == "darwin":
		return run(true, func() error { return pipe(text, "pbcopy") })
	case os.Getenv("TMUX") != "":
		send = run(!deaf, func() error { return pipe(text, "tmux", "load-buffer", "-w", "-") })
	case d.screen == nil:
		send = tea.SetClipboard(text)
	default:
		d.screen.copyText(text)
	}
	var desktop tea.Cmd
	if !terminalOnly {
		desktop = run(deaf, func() error { return desktopCopy(text) })
	}
	if d.copying == nil {
		d.note = note
	}
	return tea.Batch(send, desktop)
}

func pipe(text string, argv ...string) error {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Env = strings.NewReader(text), append(os.Environ(), "LC_CTYPE=UTF-8") // pbcopy 照這個認編碼
	return cmd.Run()
}
