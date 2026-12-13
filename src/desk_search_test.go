package src

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// 搜尋：沒列出的也找得到，對在名稱的排前面，看不出原因的多寫一行，右邊直接捲到那句；清掉就回到原本的清單
func TestSearch(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	long := strings.Repeat("前面的話 ", 30)
	var rows []any
	for i, s := range []struct{ name, title, said string }{
		{"甲", "x", "別的"}, {"", "x", long + "這裡提到帆船" + long}, {"", "帆船怎麼修", "別的"}, {"乙", "x", "別的"}, {"帆船", "x", "別的"},
	} {
		id := fmt.Sprintf("aaaaaaaa-0000-4000-8000-%012d", i)
		at := now.Add(-time.Duration(i) * time.Minute)
		p := e.claude(id, "cli")
		writeJSONL(t, p, m{"type": "user", "entrypoint": "cli", "cwd": e.cwd, "message": m{"content": s.title}},
			m{"type": "assistant", "timestamp": at.UTC().Format(time.RFC3339), "message": m{"role": "assistant", "content": []any{m{"type": "text", "text": "好"}}}})
		must(t, os.Chtimes(p, at, at))
		rows = append(rows, m{"sessionId": id, "timestamp": at.Add(-time.Second).UnixMilli(), "display": s.said}, m{"sessionId": id, "timestamp": at.UnixMilli(), "display": "最後一句"})
		if s.name != "" {
			must(t, e.hub.SetName("claude:"+id, s.name))
		}
	}
	auto := e.claude("auto", "sdk-cli")
	writeJSONL(t, auto, m{"type": "user", "entrypoint": "sdk-cli", "cwd": e.cwd, "message": m{"content": "帆船"}})
	writeJSONL(t, filepath.Join(e.home, ".claude/history.jsonl"), rows...)
	d := newDesk(e.hub)
	d.resize(181, 53)
	last := func() (out string) {
		for _, c := range d.order() {
			out += c.s.ID[len(c.s.ID)-1:]
		}
		return out
	}
	press(d, "down")
	if last() != "034" || d.cur.name != "乙" {
		t.Fatalf("一開始 %s，停在 %s", last(), d.cur.name)
	}
	press(d, "帆") // 中文不用先按 /
	if press(d, "船"); last() != "421" || d.cur.name != "帆船" || d.mode != finding {
		t.Fatalf("找到 %s，停在 %q", last(), d.cur.name)
	}
	if s := screen(d); !strings.Contains(s, "搜尋結果  含未命名") || !strings.Contains(s, "名稱 ─") || !strings.Contains(s, "你說過的 ─") || strings.Count(s, "這裡提到帆船") != 1 {
		t.Errorf("分組、範圍標籤或對上的那一句沒寫出來：\n%s", s)
	}
	press(d, "down", "down")
	if s := screen(d); strings.Count(s, "這裡提到帆船") != 2 || d.mode != atList {
		t.Errorf("右邊沒有捲到那一句：\n%s", s)
	}
	if press(d, "right"); d.focus != onPast {
		t.Errorf("→ 進到第 %d 欄", d.focus)
	}
	press(d, "left", "left")
	if press(d, "esc"); last() != "034" || d.cur.name != "乙" {
		t.Errorf("清掉以後 %s，停在 %s", last(), d.cur.name)
	}

	// 在作息圖找，先看清單；Tab 看找到的作息圖；清掉就回作息圖
	press(d, "tab", "/", "帆船", "enter")
	if d.chartShown() {
		t.Error("找的時候還是作息圖")
	}
	if press(d, "tab", "home"); !d.chartShown() || d.cur.title != "x" || len(d.timeline()) != 3 {
		t.Errorf("找到的作息圖：停在 %q，%d 段", d.cur.title, len(d.timeline()))
	}
	if press(d, "esc"); !d.chartShown() || last() != "034" {
		t.Error("清掉以後沒有回到作息圖")
	}
	if press(d, "space"); d.chartShown() || d.focus != onTalk {
		t.Error("作息圖按空白沒有看內容")
	}
	if press(d, "left"); !d.chartShown() {
		t.Error("← 沒有回作息圖")
	}
	if press(d, "/", "帆船", "enter", "tab", "space"); !strings.Contains(screen(d), "← 回作息圖") {
		t.Error("找到的作息圖進到內容，提示寫錯回哪裡")
	}
}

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
