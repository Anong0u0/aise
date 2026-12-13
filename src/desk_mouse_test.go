package src

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// click 在某一格按下再放開
func click(d *desk, x, y int) tea.Cmd {
	screen(d)
	at := tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}
	d.handle(tea.MouseClickMsg(at))
	return d.handle(tea.MouseReleaseMsg(at))
}

// find 是畫面上某段字在第幾格、第幾列；從第 from 列往下找
func find(t *testing.T, d *desk, text string, from int) (int, int) {
	t.Helper()
	for y, l := range strings.Split(screen(d), "\n") {
		if before, _, ok := strings.Cut(l, text); ok && y >= from {
			return cells(before), y
		}
	}
	t.Fatalf("畫面上沒有 %q：\n%s", text, screen(d))
	return 0, 0
}

func clickOn(t *testing.T, d *desk, text string, from int) tea.Cmd {
	t.Helper()
	x, y := find(t, d, text, from)
	return click(d, x, y)
}

func roll(d *desk, x, y, n int) {
	b := tea.MouseWheelDown
	if n < 0 {
		b, n = tea.MouseWheelUp, -n
	}
	for range n {
		screen(d)
		d.handle(tea.MouseWheelMsg{X: x, Y: y, Button: b})
	}
}
