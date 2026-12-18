package src

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestStatusExpiry(t *testing.T) {
	d := fakeDesk(t, 1, 0)
	d.resize(120, 36)
	r := reply{at: d.now, state: replyDone, ask: "Ready?"}
	d.answers(d.convos, []storedReply{{reply: r}})
	d.draw()
	if d.running != 1 || d.waiting != 1 {
		t.Fatal("missing status counts")
	}
	d.setNow(d.now.Add((defaultAskDays*24 + 1) * time.Hour))
	d.draw()
	if d.waiting != 0 || d.running != 1 {
		t.Fatal("expired question is still counted")
	}
	r.at = d.now
	d.answers(d.convos, []storedReply{{reply: r}})
	d.draw()
	if d.waiting != 1 {
		t.Fatal("new reply was not counted")
	}
}

func TestBlurDuringSweep(t *testing.T) {
	d := fakeDesk(t, 3, 1)
	d.screen = &terminal{}
	d.resize(120, 36)
	d.t = 5
	d.View()
	before := slices.Clone(d.canvas.cells)
	d.sweepUntil, d.dirty = d.t+sweepSeconds/2, true
	d.View()
	if slices.Equal(before, d.canvas.cells) {
		t.Fatal("missing sweep")
	}
	d.handle(tea.BlurMsg{})
	d.View()
	if !slices.Equal(before, d.canvas.cells) {
		t.Fatal("sweep frozen while blurred")
	}
}

func TestCopyConfirmation(t *testing.T) {
	e := newEnv(t)
	t.Setenv("TMUX", "active")
	cmd := "tmux"
	if runtime.GOOS == "darwin" {
		cmd = "pbcopy"
	}
	e.fakeCLI(cmd, "log")
	d := fakeDesk(t, 2, 3)
	d.resize(120, 36)
	copyID := press(d, "i")
	if copyID == nil || d.note != "" {
		t.Fatal("announced copy before the command ran")
	}
	d.handle(copyID())
	if !strings.Contains(d.note, "ID  "+d.cur.s.ID) {
		t.Fatal("missing copy confirmation", d.note)
	}
	copyID = press(d, "i")
	press(d, "down")
	d.handle(copyID())
	if d.note != "" {
		t.Fatal("old confirmation after moving to another session")
	}
}

func TestReverseSelection(t *testing.T) {
	d := fakeDesk(t, 1, 3)
	d.screen = &terminal{}
	d.resize(181, 54)
	d.t = 5
	d.cur.said = []said{{d.cur.when, strings.Repeat("一二三四五", 30)}}
	d.View()
	x, y := find(t, d, "一二三", d.sky.rows)
	d.handle(tea.MouseClickMsg{X: x + 8, Y: y, Button: tea.MouseLeft})
	d.View()
	for _, end := range [][2]int{{x + 5, y + 2}, {x + 11, y}, {x + 1, y}} {
		d.handle(settled(d, tea.MouseMotionMsg{X: end[0], Y: end[1], Button: tea.MouseLeft}))
		d.View()
		got := slices.Clone(d.canvas.cells)
		d.dirty = true
		d.View()
		if !d.picked.on || !slices.Equal(got, d.canvas.cells) {
			t.Fatalf("selection differs from full repaint at %v", end)
		}
	}
}

func TestSearchDataChanges(t *testing.T) {
	d := fakeDesk(t, 1, 7)
	c := d.convos[0]
	c.name = strings.Repeat("x", 22) + "panda"
	d.resize(72, 28)
	d.search("panda")
	showsQuote := func() bool {
		return slices.ContainsFunc(d.listEntries(), func(e entry) bool { return e.quote })
	}
	if !showsQuote() {
		t.Fatal("clipped match needs a quote")
	}
	d.resize(60, 28) // 單欄，名稱有更大的空間
	if showsQuote() {
		t.Fatal("quote left behind after resize")
	}
}

func TestSearchWhileTyping(t *testing.T) {
	d := fakeDesk(t, 3, 1)
	a, b, c := d.convos[0], d.convos[1], d.convos[2]
	a.name, b.name, c.name = "Panda", "pancake", "other"
	d.mode = finding
	check := func(query string, want ...*convo) {
		t.Helper()
		d.field.SetValue(query)
		d.typed()
		if !slices.Equal(d.found, want) {
			t.Fatalf("%q found %v, want %v", query, d.found, want)
		}
	}
	check("pan", a, b)
	check("pand", a)
	c.answer(reply{text: "PANDA", state: replyDone})
	d.updateHits([]*convo{c})
	check("panda", a, c)
	check("pan", a, b, c)
	check("cake", b)
}

func TestPaletteBoundary(t *testing.T) {
	for _, basic := range []bool{false, true} {
		p := &palette{basic: basic, colors: map[rgb]uint8{}}
		for i := 1; i < 256; i++ {
			x, y := uint8(i-1), uint8(i)
			a, b := cell{ch: ' ', bg: rgb{x, x, x}}, cell{ch: ' ', bg: rgb{y, y, y}}
			if sameCell(&a, &b, p) != (p.code(a.bg) == p.code(b.bg)) {
				t.Fatalf("lost palette change at %d, basic=%v", i, basic)
			}
		}
	}
}

func TestTrueColorKeepsSmallDifferences(t *testing.T) {
	a := cell{ch: ' ', bg: rgb{40, 80, 120}}
	b := cell{ch: ' ', bg: rgb{41, 81, 121}}
	if sameCell(&a, &b, nil) {
		t.Fatal("truecolor background was rounded away")
	}
	a = cell{ch: 'A', fg: rgb{200, 210, 220}, bg: rgb{40, 80, 120}}
	b = cell{ch: 'A', fg: rgb{201, 211, 221}, bg: rgb{40, 80, 120}}
	if sameCell(&a, &b, nil) {
		t.Fatal("truecolor foreground was rounded away")
	}
}

func TestTerminalReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "output")
	f, err := os.Create(path)
	must(t, err)
	defer f.Close()
	s := terminal{File: f}
	c := newCanvas(6, 1)
	c.direct = true
	draw := func(text string) {
		c.fill(0, 0, c.w, nightColor)
		c.put(0, 0, c.w, text, whiteColor, false)
		c.encode(0)
		s.paint(c)
		must(t, s.err)
	}
	send := func(ctrl string) {
		_, err := s.Write([]byte(ctrl))
		must(t, err)
	}
	draw("繁體")
	send(ansi.SetModeAltScreenSaveCursor)
	first := readFile(t, path)
	draw("繁體")
	if first != readFile(t, path) || !strings.Contains(ansi.Strip(first), "繁體") {
		t.Fatal("unchanged frame repainted or missing")
	}
	draw("abc")
	send(ansi.ResetModeAltScreenSaveCursor)
	before := readFile(t, path)
	draw("返回")
	if readFile(t, path) != before {
		t.Fatal("paint outside alternate screen")
	}
	send(ansi.SetModeAltScreenSaveCursor)
	send(ansi.EraseEntireScreen)
	if text := ansi.Strip(readFile(t, path)); !strings.Contains(text, "abc") || strings.Count(text, "返回") != 2 {
		t.Fatalf("missing wide-cell repaint: %q", text)
	}
}
