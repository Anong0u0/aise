package src

import (
	"slices"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

// input 是單行輸入框。不用 bubbles/textinput：它帶進的 atotto/clipboard
// 啟動時會在 PATH 找剪貼簿程式，WSL 的 PATH 含 /mnt/c 目錄時要約 100ms，每次開 aise 都要等。
type input struct {
	value []rune
	at    int // 游標在第幾個字前面
}

func (in *input) Value() string { return string(in.value) }

func (in *input) SetValue(s string) {
	*in = input{}
	in.insert(s)
}

func (in *input) insert(text string) {
	var rs []rune
	previousBreak := false
	for _, r := range text {
		lineBreak := r == '\r' || r == '\n' || r == ' ' || r == ' '
		if lineBreak && previousBreak {
			continue
		}
		previousBreak = lineBreak
		if lineBreak || unicode.IsControl(r) {
			r = ' '
		}
		rs = append(rs, r)
	}
	in.value = slices.Insert(in.value, in.at, rs...)
	in.at += len(rs)
}

// edit 照按鍵移動游標或改字，回傳字有沒有變
func (in *input) edit(k tea.KeyPressMsg) bool {
	if k.Text != "" {
		in.insert(k.Text)
		return true
	}
	switch k.String() {
	case "left", "ctrl+b":
		in.at = in.step(-1)
	case "right", "ctrl+f":
		in.at = in.step(1)
	case "ctrl+left", "alt+left", "alt+b":
		in.at = in.word(-1)
	case "ctrl+right", "alt+right", "alt+f":
		in.at = in.word(1)
	case "home", "ctrl+a":
		in.at = 0
	case "end", "ctrl+e":
		in.at = len(in.value)
	case "backspace":
		return in.cut(in.step(-1), in.at)
	case "delete", "ctrl+d":
		return in.cut(in.at, in.step(1))
	case "ctrl+backspace", "ctrl+h", "ctrl+w", "alt+backspace": // Windows Terminal 的 Ctrl+Backspace 送的是 ctrl+h
		return in.cut(in.word(-1), in.at)
	case "ctrl+delete", "alt+delete", "alt+d":
		return in.cut(in.at, in.word(1))
	case "ctrl+u":
		return in.cut(0, in.at)
	case "ctrl+k":
		return in.cut(in.at, len(in.value))
	}
	return false
}

func (in *input) cut(from, to int) bool {
	in.value, in.at = slices.Delete(in.value, from, to), from
	return from < to
}

// step 是往一邊走一個字的位置。❤️ 這種後面帶著零寬符號的算一個字
func (in *input) step(by int) int {
	at := in.at + by
	for at > 0 && at < len(in.value) && width(in.value[at]) == 0 {
		at += by
	}
	return max(0, min(len(in.value), at))
}

// word 是往一邊走一個詞的位置：先跳過空白和標點，再走完一串英數字，或一串中文
func (in *input) word(by int) int {
	at := in.at
	kind := func() int { // 再走一步會經過的字：0 空白標點、1 英數字、2 其他文字、-1 到頭了
		i := at + min(by, 0)
		switch {
		case i < 0 || i >= len(in.value):
			return -1
		case !unicode.IsLetter(in.value[i]) && !unicode.IsDigit(in.value[i]):
			return 0
		case in.value[i] < 0x80:
			return 1
		}
		return 2
	}
	for kind() == 0 {
		at += by
	}
	for k := kind(); k > 0 && kind() == k; {
		at += by
	}
	return at
}

// view 是 n 格裡看得到的字，和游標在第幾格。放不下時跟著游標捲，游標後面的字最多留三分之一
func (in *input) view(n int) (string, int) {
	before, after := in.before(n), string(in.value[in.at:])
	return before + trim(after, n-cells(before)), cells(before)
}

func (in *input) before(n int) string {
	return tail(string(in.value[:in.at]), n-min(cells(string(in.value[in.at:])), n/3))
}

// point 把游標移到看得到的第 x 格；點在寬字的右半邊算它後面
func (in *input) point(n, x int) {
	avail := n - min(cells(string(in.value[in.at:])), n/3)
	before := string(in.value[:in.at])
	shown := []rune(tail(before, avail))
	at := in.at - len(shown)
	if cells(before) > avail && len(shown) > 0 && shown[0] == '…' { // 前面截掉了，第一格是 …
		at, x = at+1, max(0, x-1)
	}
	for ; at < len(in.value) && 2*x >= width(in.value[at]); at++ {
		x -= width(in.value[at])
	}
	in.at = at
}
