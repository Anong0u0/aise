package src

import (
	"slices"
	"strings"
	"testing"
)

// 好幾個詞對在不同地方，算最後面的那個；顯示的是清單上看不到的那個詞
func TestSearchRank(t *testing.T) {
	d := fakeDesk(t, 1, 1)
	d.resize(181, 53)
	c := d.cur
	c.name, c.title, c.said = "帆船計畫", "", []said{{c.when, "先看桅杆"}, {c.when, "帆船好了嗎"}}
	c.answer(reply{text: "沒關係\n**船錨**已經放下", state: replyDone})
	for q, want := range map[string]struct {
		rank int
		text string
	}{"帆船": {hitName, ""}, "帆船 桅杆": {hitSaid, "先看桅杆"}, "船錨 計畫": {hitReply, "**船錨**已經放下"}, "專案": {hitPlace, ""}, "沒有": {noHit, ""}} {
		if d.search(q); c.rank != want.rank || d.matched(c).text != want.text {
			t.Errorf("%s：第 %d 組，%q", q, c.rank, d.matched(c).text)
		}
	}
	// 標題只是第一句話時，算你說過的，要捲到那一句；/rename 取的名字也找得到
	c.said = []said{{c.when, "先看桅杆"}, {c.when, "好了嗎"}}
	c.s.Title, c.s.First, c.title, c.s.Name = "先看桅杆", "先看桅杆", "先看桅杆", "燈塔"
	if d.search("桅杆"); c.rank != hitSaid || d.matched(c).tag != 1 {
		t.Errorf("對在第一句：第 %d 組，第 %d 句", c.rank, d.matched(c).tag)
	}
	if d.search("燈塔"); c.rank != hitName || d.matched(c).text != "燈塔" {
		t.Errorf("/rename 的名字：第 %d 組，%q", c.rank, d.matched(c).text)
	}
	if got := near("一二三四五六七八九十一二三四五六a目標", [][]rune{[]rune("目標")}, 20); !strings.HasSuffix(got, "目標") {
		t.Errorf("在句尾的被截掉 %q", got)
	}
	if got := near("一二三四五六七八九十目標在這裡一二三四五六", [][]rune{[]rune("目標")}, 20); got != "…九十目標在這裡一二…" {
		t.Errorf("取出來 %q", got)
	}
}

// 三欄各自捲，離開再回來還在原地；窄到只有一欄時整個換過去
func TestFocus(t *testing.T) {
	d := fakeDesk(t, 40, 5)
	c := d.cur
	c.reply.text = strings.Repeat("一行\n\n", 99) + "結尾"
	c.said = slices.Repeat([]said{{c.when, "說過的"}}, 99)
	for _, w := range []int{181, 100, 60} {
		d.resize(w, 41)
		press(d, "right", "down", "down", "pgdown")
		rows := d.rows()
		if screen(d); d.focus != onTalk || d.tops[onTalk].top != rows || d.cur != c {
			t.Errorf("寬 %d：在第 %d 欄，捲到 %d", w, d.focus, d.tops[onTalk].top)
		}
		press(d, "right", "end", "left")
		if w == 181 && (d.focus != onTalk || d.tops[onTalk].top != rows) {
			t.Error("去右邊再回來，中間捲到別的地方")
		}
		if press(d, "end"); !strings.Contains(screen(d), map[bool]string{true: "結尾", false: "說過的"}[w == 181]) {
			t.Errorf("寬 %d：捲到底看不到結尾", w)
		}
		if press(d, "esc"); d.focus != onList || !strings.Contains(screen(d), "名字 name") {
			t.Errorf("寬 %d：Esc 沒有回清單", w)
		}
		d.settle(c)
	}
	d.resize(181, 41) // 右邊欄隨著視窗變窄不見了，就退到中間
	press(d, "right", "right")
	if d.resize(120, 30); d.focus != onTalk {
		t.Errorf("縮窄以後在第 %d 欄", d.focus)
	}
}
