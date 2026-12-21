package src

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// entry 是清單的一列：組名、一段對話，或空列
type entry struct {
	group    *group
	count    string
	windowed bool // 這組太大，只開了一個窗口
	c        *convo
	quote    bool // 那段的第二行：搜尋對上的那一句
}

// listView 是清單捲到哪。用鍵盤或滾輪換段時留在中間；拖捲軸或點選就停在原地，再換段才回來
type listView struct {
	loose  bool
	top    int
	around string // 依專案時，大專案的窗口繞著哪一段開
}

// pin 讓清單停在現在的位置，點下去那一列才不會跑掉
func (d *desk) pin() {
	if !d.list.loose && d.cur != nil {
		d.list.loose, d.list.around = true, d.cur.s.Key()
	}
}

// rows 是每一欄放得下幾列；清單上面多一個搜尋框，少 findRows 列
func (d *desk) rows() int { return d.h - d.sky.rows - 5 }

const findRows = 2

func (d *desk) listRows() int { return max(1, d.rows()-findRows) }

func (d *desk) listTop() int { return d.sky.rows + findRows + 3 }

func isWindowed(e entry) bool { return e.windowed }

type listLayout struct {
	rows, width int
	around      string
	current     *convo
}

type listedRow struct {
	entry
	line
}

func (d *desk) listEntries() []entry {
	width, _, _ := d.widths()
	key := listLayout{rows: d.listRows(), width: width}
	if d.byProj && !d.searching() && len(d.found)+len(d.groups) > key.rows {
		if d.list.loose {
			key.around = d.list.around
		} else {
			key.current = d.cur
		}
	}
	if d.layout == nil || key != d.layoutKey {
		if d.layout == nil || key.width != d.layoutKey.width || key.rows != d.layoutKey.rows {
			clear(d.visible)
			d.visible = slices.Grow(d.visible[:0], key.rows)[:key.rows]
		}
		d.layout, d.layoutKey = d.entries(), key
	}
	return d.layout
}

// entries 排出清單。依專案時大專案只開一個窗口，游標走到哪就捲到哪，其他專案才看得到。
// 要不要空列照全部展開來算，所以捲動、收起一組的時候排法不會變
func (d *desk) entries() []entry {
	if d.searching() {
		return d.results()
	}
	rows, all := d.listRows(), len(d.found)
	need := func(size, most int, folds bool) int { // 一組最多列 most 段，總共幾列
		sum := len(d.groups)
		for _, g := range d.groups {
			if !folds || !g.folded {
				sum += min(len(g.convos), most) * size
			}
		}
		return sum
	}
	window := func(folds bool) int { // 依專案時一組最多列幾段
		least := max(5, rows/3)
		if !d.byProj || all <= least || need(1, all, folds) <= rows {
			return all
		}
		if need(1, least, folds) > rows {
			return least
		}
		return sort.Search(all, func(i int) bool { return need(1, i+1, folds) > rows })
	}
	size, gaps := 1, false // 每段空一列、每組空一列、都不空，放得下哪種就用哪種
	if need(2, all, false) <= rows {
		size = 2
	} else {
		n := need(1, window(false), false)
		gaps = n+len(d.groups)-1 <= rows || n > rows && !d.byProj
	}
	most := window(true)
	around := d.cur
	if d.list.loose {
		around = nil
		if i := slices.IndexFunc(d.found, func(c *convo) bool { return c.s.Key() == d.list.around }); i >= 0 {
			around = d.found[i]
		}
	}
	out := make([]entry, 0, need(size, most, true)+len(d.groups))
	for i, g := range d.groups {
		if i > 0 && gaps {
			out = append(out, entry{})
		}
		head, shown := entry{group: g, count: strconv.Itoa(len(g.convos))}, g.convos
		if g.folded {
			shown = nil
		} else if head.windowed = len(shown) > most; head.windowed {
			from := max(0, min(slices.Index(shown, around)-most/2, len(shown)-most))
			shown = shown[from : from+most]
		}
		out = append(out, head)
		if g.folded && size == 2 {
			out = append(out, entry{})
		}
		for _, c := range shown {
			if out = append(out, entry{c: c}); size == 2 {
				out = append(out, entry{})
			}
		}
	}
	return out
}

// results 排出搜尋結果：那一列看不出為什麼找到的，下面多一行寫對上的那句
func (d *desk) results() []entry {
	out := slices.Grow(d.layout[:0], 2*(len(d.found)+len(d.groups)))
	name, proj := d.entryRoom()
	for i, g := range d.groups {
		if i > 0 {
			out = append(out, entry{})
		}
		out = append(out, entry{group: g, count: strconv.Itoa(len(g.convos))})
		for _, c := range g.convos {
			if out = append(out, entry{c: c}); d.needsQuote(c, name, proj) {
				out = append(out, entry{c: c, quote: true})
			}
		}
	}
	return out
}

// 搜尋時每按一個字都要看哪些段落需要第二列。欄寬相同就沿用截好的文字。
type listLabels struct {
	name, proj   int
	title, place string
}

func (c *convo) clipped(name, proj int) (string, string) {
	name -= cells(autoPrefix(c, name))
	if c.labels.name != name || c.labels.proj != proj {
		c.labels = listLabels{name, proj, trim(c.name, name), trim(c.proj, proj)}
	}
	return c.labels.title, c.labels.place
}

func (d *desk) needsQuote(c *convo, name, proj int) bool {
	title, place := c.clipped(name, proj)
	for i := range d.terms {
		if t := &d.terms[i]; !t.contains(title) && !t.contains(place) {
			return true
		}
	}
	return false
}

func (d *desk) entryRoom() (name, proj int) {
	list, _, _ := d.widths()
	width := list - 2*pad
	if name = width - 12; width >= 44 && (!d.byProj || d.searching()) {
		proj = 13
		name -= proj + 2
	}
	return name, proj
}

func autoPrefix(c *convo, room int) string {
	if !c.s.Auto || c.named {
		return ""
	}
	tag := tr("自動 ", "auto ")
	if room <= cells(tag)+4 {
		return ""
	}
	return tag
}

// unseen 是搜尋的詞裡，清單那一列看不到的
func (d *desk) unseen(c *convo) []searchTerm {
	title, place := c.clipped(d.entryRoom())
	var out []searchTerm
	for i := range d.terms {
		if t := &d.terms[i]; !t.contains(title) && !t.contains(place) {
			out = append(out, *t)
		}
	}
	return out
}

// quoteLine 是搜尋對上的那一句，從對上的字前面一點開始
func (d *desk) quoteLine(c *convo) line {
	list, _, _ := d.widths()
	m := d.matched(c)
	text := m.text
	if m.tag < 0 {
		text = strings.TrimLeft(emphasis.Replace(text), "#>|- ")
	}
	return line{{text: "     ", mute: true}, {text: near(oneLine(text), d.hits, list-2*pad-5), ink: inkFaint}}
}

// near 取 n 格，讓第一個對上的字看得到，前面留一點上下文
func near(text string, hits [][]rune, n int) string {
	if cells(text) <= n {
		return text
	}
	rs := []rune(text)
	first := len(rs)
	for _, h := range hits {
		for i := 0; i+len(h) <= first; i++ {
			if slices.EqualFunc(rs[i:i+len(h)], h, func(a, b rune) bool { return unicode.ToLower(a) == b }) {
				first = i
			}
		}
	}
	if first == len(rs) {
		return trim(text, n)
	}
	from := first
	for used := 0; from > 0 && used+width(rs[from-1]) <= n/4; from-- {
		used += width(rs[from-1])
	}
	used := 0
	for i := from; i < len(rs) && used < n; i++ {
		used += width(rs[i])
	}
	for from > 0 && used+width(rs[from-1]) < n { // 後面不夠長就多留前面
		used += width(rs[from-1])
		from--
	}
	if from == 0 {
		return trim(text, n)
	}
	return "…" + trim(string(rs[from:]), n-1)
}

func (d *desk) entryLine(f *frame, e entry) line {
	width := f.list - 2*pad
	if e.c == nil {
		if e.group == nil {
			return nil
		}
		mark := "▾ "
		if e.group.folded {
			mark = "▸ "
		}
		if d.searching() {
			mark = ""
		}
		name := trim(e.group.name, width-cells(e.count)-cells(mark)-6)
		return line{{text: mark, ink: inkDim, mute: true}, {text: name + " ", ink: inkTitle, bold: true}, {text: strings.Repeat("─", max(0, width-2-cells(mark+name+e.count))), ink: inkRule}, {text: " " + e.count, ink: inkDim}}
	}
	c := e.c
	if e.quote {
		return d.quoteLine(c)
	}
	name, proj := d.entryRoom()
	mark := func(on bool, s string, ink ink) run {
		if !on {
			s = " "
		}
		return run{text: s, ink: ink, bold: true, mute: true}
	}
	day := dayOf(c.when)
	at := d.dayName(day)
	if b := d.today - day; b <= 0 || b == 1 && !d.byProj && !d.searching() {
		at = c.when.Format("15:04")
	}
	look := lookOf(c.s.Tool)
	l := make(line, 0, 9)
	l = append(l, mark(c.s.Running, "●", inkAlive), mark(d.askOf(c) != "", "?", inkAsk), run{text: " ", mute: true}, run{text: look.letter, ink: inkTool, color: look.ink, bold: true, mute: true}, run{text: " ", mute: true})
	if tag := autoPrefix(c, name); tag != "" {
		l = append(l, run{text: tag, ink: inkFaint, mute: true})
		name -= cells(tag)
	}
	l = append(l, run{text: padRight(c.name, name), ink: inkName})
	if proj > 0 {
		l = append(l, run{text: "  " + padRight(c.proj, proj), ink: inkFaint})
	}
	return append(l, run{text: padLeft(at, 7), ink: inkDim})
}

// heading 是清單的欄名：依什麼排、只看哪些、第幾段
func (d *desk) heading(width int) line {
	name, key := tr("依時間", "By time"), "p"
	if d.byProj {
		name = tr("依專案", "By project")
	}
	if d.searching() {
		name, key = tr("搜尋結果", "Results"), ""
	}
	out := line{{text: name, ink: inkTitle, bold: true, key: key}}
	if d.only != "" {
		out = append(out, run{text: "  "}, run{text: d.only, ink: inkTool, color: lookOf(d.only).ink, bold: true, key: "t"})
	}
	if d.searching() || d.unnamed {
		out = append(out, run{text: "  "}, d.scopeLabel())
	}
	at := fmt.Sprintf("  %d/%d ", slices.Index(d.order(), d.cur)+1, len(d.found))
	for len(out) > 1 && out.cells()+cells(at) > width {
		out = out[:len(out)-2]
	}
	return append(out, run{text: at, ink: inkDim})
}

func (d *desk) scopeLabel() run {
	label := run{text: tr("含未命名", "+ unnamed"), ink: inkDim, key: "u"}
	switch d.scope() {
	case namedSessions:
		label.text = tr("只看命名", "named only")
	case browseSessions:
		label.text, label.key = tr("含自動化", "+ automated"), "a"
	}
	if d.searching() {
		label.key = cycleScope
	}
	return label
}

func (d *desk) paintList(f *frame) {
	w := f.list - 2*pad
	head, last := d.heading(w), tr("   最後", "   last")
	if head.cells()+cells(last) > w { // 寧可少了欄名，也要看得到現在列的是哪些
		last = ""
	}
	d.paintHead(f, findRows, 0, f.list, .8, append(head, run{text: strings.Repeat("─", max(0, w-head.cells()-cells(last))), ink: inkRule}, run{text: last, ink: inkFaint}), false)
	d.paintFind(f)

	all, rows, base := d.listEntries(), d.listRows(), d.listTop()
	folded := d.foldedHere()
	here := func(e entry) bool {
		return e.c != nil && e.c == d.cur || e.group != nil && e.group == folded
	}
	if !d.list.loose {
		d.list.top = slices.IndexFunc(all, here) - rows/2
	}
	top := max(0, min(d.list.top, len(all)-rows))
	d.list.top = top
	es := all[top:min(len(all), top+rows)]
	for i := top; top > 0 && es[0].group == nil; i-- { // 組名捲掉時釘在第一列
		if all[i].group != nil {
			es = slices.Clone(es)
			if es[0] = all[i]; len(es) > 1 && es[1].quote {
				es[1] = entry{}
			}
		}
	}
	windowed := slices.ContainsFunc(all, isWindowed)
	if windowed {
		es = slices.Clone(es)
		countSeen(es)
	}
	var nothing []line
	if len(all) == 0 {
		nothing = d.nothing(f.list - 2*pad)
	}
	deferFade := d.focusActive(f)
	for y := range rows {
		var e entry
		var l line
		switch {
		case len(all) == 0 && y < len(nothing):
			l = nothing[y]
		case y < len(es):
			e = es[y]
			saved := &d.visible[y]
			if saved.entry != e {
				*saved = listedRow{e, d.entryLine(f, e)}
			}
			l = saved.line
		}
		on := here(e)
		bg, glow := f.shade(y+3+findRows, .8), 0.
		if since, ok := d.trail[e.c]; ok { // 剛離開的那幾列餘光慢慢淡掉
			k := max(0, 1-(d.t-since)/.38)
			glow = k * k * .7
		}
		if on {
			if glow = .55 + .45*ease((d.t-d.movedAt)/.16); d.focus != onList {
				glow *= .5
			}
		}
		if glow > 0 {
			bg = mix(bg, f.accent, round2(.24*glow))
		}
		row := base + y
		if e.group != nil && !d.searching() {
			s := spot{x0: 0, y0: row, x1: f.list, y1: row + 1, key: toFold + e.group.key}
			if d.spot(s); d.lit(s) {
				bg = mix(bg, f.accent, .11)
			}
		} else if e.c != nil {
			s := spot{x0: 0, y0: row, x1: f.list, y1: row + 1, c: e.c}
			both := s
			if e.quote {
				both.y0--
			} else if y+1 < len(es) && es[y+1].quote {
				both.y1++
			}
			if d.spot(s); d.lit(both) {
				bg = mix(bg, f.accent, .11)
			}
		}
		arrive := 1.
		if d.t < .48 {
			arrive = d.arrive(y)
		}
		alpha := arrive
		if deferFade {
			alpha = 1
		}
		d.pane(f, row, 0, f.list, l, brush{bg: bg, alpha: alpha, on: on, find: e.c != nil})
		if e.c != nil && !e.quote && e.c.s.Running && arrive == 1 {
			d.beats = append(d.beats, beat{row, pad, bg})
		}
	}
	if !windowed { // 大專案收成窗口時，位置不準
		d.paintScroll(f, f.list-1, &scrollbar{y: base, rows: rows, all: len(all), top: top, to: func(top int) {
			d.pin()
			d.list.top = top
		}})
	}
}

// countSeen 在沒有捲軸時，把沒全部看到的組寫成看到第幾段到第幾段
func countSeen(es []entry) {
	for i, e := range es {
		if e.group == nil {
			continue
		}
		first, n := 0, 0
		for _, below := range es[i+1:] {
			if below.group != nil {
				break
			}
			if below.c != nil {
				if n == 0 {
					first = slices.Index(e.group.convos, below.c) + 1
				}
				n++
			}
		}
		if n > 0 && n < len(e.group.convos) {
			es[i].count = fmt.Sprintf("%d–%d / %d", first, first+n-1, len(e.group.convos))
		}
	}
}

func (d *desk) nothing(w int) []line {
	why := tr("還沒有命名的對話", "No named sessions yet")
	if d.searching() {
		why = tr("沒有符合的對話", "No matching sessions")
	} else if d.unnamed {
		why = tr("沒有對話", "No sessions")
	}
	if d.only != "" {
		why += fmt.Sprintf(tr("（只看 %s）", " (%s only)"), d.only)
	}
	out := []line{{{text: why, ink: inkBody}}}
	if note := d.hub.unreadNote(d.only); note != "" && len(d.convos) == 0 {
		if d.unnamed { // 不是沒有，是讀不到
			out = nil
		}
		out = append(out, wrap(line{{text: note, ink: inkAsk}}, w)...)
	}
	out = append(out, nil)
	add := func(key, what string) {
		out = append(out, line{{text: padRight(d.label(key), 6), ink: inkMain, bold: true, key: pressOf(key)}, {text: what, ink: inkDim, key: pressOf(key)}})
	}
	if d.searching() {
		if d.mode == finding && (d.scope() < browseSessions || d.only != "") {
			add("Enter", tr("不再打字，然後按下面的鍵", "stop typing first"))
		}
		if d.scope() == namedSessions {
			add("u", tr("連沒命名的一起找", "search unnamed sessions too"))
		}
		if d.scope() < browseSessions {
			add("a", tr("連自動化的一起找", "search automated sessions too"))
		}
	} else if !d.unnamed {
		add("u", tr("連沒命名的一起列出來", "list unnamed sessions too"))
	}
	if d.only != "" {
		add("t", tr("換一家工具", "switch tool"))
	}
	if d.searching() {
		add("Esc", tr("清掉搜尋", "clear search"))
	}
	return out
}

// paintFind 是清單上面的搜尋框，平常就看得到。上面空一列，不貼著天空
func (d *desk) paintFind(f *frame) {
	y, w := d.sky.rows+1, f.list-2*pad
	d.canvas.fill(y-1, 0, f.list, f.shade(0, 1))
	clear := tr("  Esc 清掉", "  Esc clear")
	l := line{{text: "/ ", ink: inkTitle, bold: true, key: "/"}}
	if d.room = w - 2 - cells(clear); d.mode == finding {
		typed, _ := d.field.view(d.room)
		l = append(l, run{text: padRight(typed, d.room), ink: inkMain, bold: true, key: onField}, run{text: clear, ink: inkDim, key: "esc"})
	} else if d.searching() {
		l = append(l, run{text: padRight(d.query, d.room), ink: inkMain, key: "/"}, run{text: clear, ink: inkDim, key: "esc"})
	} else {
		l[0].text = d.label("/") + " "
		l = append(l, run{text: padRight(tr("找名稱、你說過的、它回的", "find in names, your messages, replies"), w-l.cells()), ink: inkFaint, key: "/"})
	}
	d.canvas.fill(y, 0, f.list, f.shade(1, 1))
	d.canvas.fill(y, pad-1, f.list-pad+1, mix(f.shade(1, 1), whiteColor, .08))
	d.runs(f, y, pad, f.list-pad, l, brush{alpha: 1})
}

func (d *desk) searched() string { return fmt.Sprintf(tr("找「%s」", "Find “%s”"), d.query) }
