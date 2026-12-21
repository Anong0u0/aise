package src

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

func (d *desk) paintAsk(f *frame) {
	ask := map[rune]struct {
		title, what, yes string
		color            rgb
	}{
		'D': {tr("永久刪除這段對話？", "Delete this session for good?"), tr("整段對話紀錄會刪掉，救不回來。", "The whole transcript is deleted and can't be recovered."), tr("永久刪除", "Delete"), hex("ff8a80")},
		'I': {tr("忽略這段對話？", "Ignore this session?"), fmt.Sprintf(tr("之後不再列出，要還原可以到設定（%s）。對話紀錄還在。", "It won't be listed again. You can restore it in settings (%s). The transcript is kept."), d.label(",")), tr("忽略", "Ignore"), askColor},
		'd': {tr("拿掉這段的名字？", "Remove this session's name?"), tr("名字不會留底，要用得重打。", "The name isn't kept. You would have to type it again."), tr("拿掉名字", "Remove"), askColor},
		'e': {tr("這段還開著，再開一個？", "This session is already open. Open it again?"), tr("同一段對話會同時開在兩個地方。", "The same session would be open in two places."), tr("再開一個", "Open again"), askColor},
	}[d.todo]
	w := min(d.w-4, 60)
	n := w - 2 - 2*pad
	s := d.target
	ls := []line{nil, {{text: ask.title, color: ask.color, bold: true}}, nil}
	ls = append(ls, d.describe(s, d.hub.DisplayName(s), n)...)
	ls = append(ls, nil)
	ls = append(ls, wrap(line{{text: ask.what, ink: inkBody}}, n)...)
	yesBtn := line{{text: " ", key: "y"}, {text: "y", ink: inkMain, bold: true, key: "y"}, {text: " " + ask.yes + " ", ink: inkBody, key: "y"}}
	noBtn := line{{text: tr(" N 取消 ", " N Cancel "), ink: inkDim, key: "n"}}
	if d.askYes {
		yesBtn = line{{text: " y " + ask.yes + " ", ink: inkHit, color: ask.color, bold: true, key: "y"}}
	} else {
		noBtn = line{{text: tr(" N 取消 ", " N Cancel "), ink: inkHit, bold: true, key: "n"}}
	}
	ls = append(ls, nil, slices.Concat(yesBtn, line{{text: "    "}}, noBtn), line{{text: tr(" ←→ 切換   Enter 確定", " ←→ switch   Enter confirm"), ink: inkFaint}}, nil)
	d.paintBox(f, w, ask.color, ls)
}

// describe 是小視窗裡寫的「哪一段」；沒有 name 就寫標題
func (d *desk) describe(s Session, name string, n int) []line {
	name = cmp.Or(oneLine(name), oneLine(clip(s.Title, 200)), tr("沒有名稱", "Untitled"))
	return append(cut(wrap(line{{text: name, ink: inkMain, bold: true}}, n), 2, n),
		line{{text: s.Tool, color: lookOf(s.Tool).ink, bold: true}, {text: "  " + shorten(shortPath(s.Cwd), n-cells(s.Tool)-2), ink: inkDim}})
}

func (d *desk) boxed() bool {
	return d.todo != 0 || d.mode == naming || d.mode == placing || d.mode == filling || d.mode == binding
}

// paintForm 是要打字或按鍵的小視窗：命名、換資料夾、設定
func (d *desk) paintForm(f *frame) {
	w := min(d.w-4, 76)
	n := w - 2 - 2*pad
	title, note, yes := d.form.title, d.form.note, tr("存", "save")
	var which []line
	switch d.mode {
	case naming:
		title, note = tr("命名這段對話", "Name this session"), ""
		which = append(d.describe(d.target, "", n), nil)
	case placing:
		title, note, yes = tr("資料夾不在了，要在哪裡接續？", "The folder is gone. Resume where?"), "", tr("接續", "resume")
		which = append(d.describe(d.target, d.hub.DisplayName(d.target), n), nil)
	}
	ls := append([]line{nil, {{text: title, ink: inkTitle, bold: true}}, nil}, which...)
	if note != "" {
		ls = append(append(ls, wrap(line{{text: note, ink: inkBody}}, n)...), nil)
	}
	cancel := run{text: tr("Esc 取消", "Esc cancel"), ink: inkDim, key: "esc"}
	if d.mode == binding {
		ls = append(ls, line{cancel}, nil)
	} else {
		d.room = n
		typed, _ := d.field.view(n)
		enter := run{text: "Enter " + yes, ink: inkMain, key: "enter"}
		if d.mode == placing && !isDir(d.place()) {
			enter = run{text: tr("沒有這個資料夾", "No such folder"), ink: inkAsk}
		}
		ls = append(ls, line{{text: padRight(typed, n), ink: inkMain, bold: true, key: onField}}, nil, line{enter, {text: "     "}, cancel}, nil)
	}
	d.paintBox(f, w, f.accent, ls)
}

// paintBox 把天空以下壓暗，中間開一個小視窗
func (d *desk) paintBox(f *frame, w int, edge rgb, ls []line) {
	room := d.h - d.sky.rows
	if len(ls)+2 > room {
		ls = slices.DeleteFunc(ls, func(l line) bool { return l == nil })
	}
	for y := d.sky.rows; y < d.h; y++ {
		for x, c := range d.canvas.row(y) {
			c.fg, c.bg = mix(c.fg, nightColor, .62), mix(c.bg, nightColor, .62)
			d.canvas.row(y)[x] = c
		}
	}
	d.beats = d.beats[:0] // 壓暗之後不再一明一暗
	x, y := (d.w-w)/2, d.sky.rows+max(0, (room-len(ls)-2)/2)
	b := brush{bg: hex("1b1a21"), alpha: 1}
	d.spot(spot{x0: x, y0: y, x1: x + w, y1: y + len(ls) + 2})
	rule := strings.Repeat("─", w-2)
	for i := range min(room, len(ls)+2) {
		row := d.canvas.row(y + i)
		if row[x].ch == 0 { // 邊框壓到半個寬字時，剩下那半格補成空白
			row[x-1].ch = ' '
		}
		if row[x+w].ch == 0 {
			row[x+w].ch = ' '
		}
		d.canvas.fill(y+i, x, x+w, b.bg)
		switch i {
		case 0:
			d.canvas.put(y, x, x+w, "╭"+rule+"╮", edge, false)
		case len(ls) + 1:
			d.canvas.put(y+i, x, x+w, "╰"+rule+"╯", edge, false)
		default:
			d.pane(f, y+i, x+1, w-2, ls[i-1], b)
			d.canvas.put(y+i, x, x+w, "│", edge, false)
			d.canvas.put(y+i, x+w-1, x+w, "│", edge, false)
		}
	}
}

type hint struct {
	id, key, what string
	rank          int // 越大越先省略
}

// hintItem 是設定頁裡可開關的底列提示，順序即預設順序
type hintItem struct{ id, key, zh, en string }

var hintItems = []hintItem{
	{"resume", "Enter", "接續", "Resume"},
	{"move", "↑↓", "換一段", "Move"},
	{"read", "→", "看內容", "Read"},
	{"fold", "←", "收起", "Fold"},
	{"timeline", "Tab", "作息圖", "Timeline"},
	{"only", "v", "作息圖只看這段", "Timeline of this session"},
	{"find", "/", "找", "Find"},
	{"name", "n", "命名", "Name"},
	{"copyID", "i", "複製 ID", "Copy ID"},
	{"unnamed", "u", "含未命名", "Unnamed"},
	{"auto", "a", "含自動化", "Automated"},
	{"project", "p", "依專案、依時間", "By project, by time"},
	{"group", "[ ]", "跳組", "Next group"},
	{"settings", ",", "設定", "Settings"},
	{"help", "?", "全部按鍵", "All keys"},
	{"quit", "q", "離開", "Quit"},
}

func hintByID(id string) (hintItem, bool) {
	for _, h := range hintItems {
		if h.id == id {
			return h, true
		}
	}
	return hintItem{}, false
}

func allHintIDs() []string {
	out := make([]string, len(hintItems))
	for i, h := range hintItems {
		out[i] = h.id
	}
	return out
}

// pressOf 是畫面上寫的鍵名按下去是哪個鍵；寫兩個鍵的(↑↓)點不了
func pressOf(label string) string {
	if len(label) == 1 {
		return label
	}
	return map[string]string{"Enter": "enter", "Esc": "esc", "Tab": "tab", "→": "right", "←": "left", tr("空白", "Space"): "space", "PgUp": "pgup", "PgDn": "pgdown"}[label]
}

func (d *desk) hints() []hint {
	list := tr("回清單", "list")
	if d.charting() {
		list = tr("回作息圖", "timeline")
	}
	switch {
	case d.mode == finding:
		out := []hint{{"", "↑↓", tr("換一段", "move"), 0}, {"", "Enter", tr("不再打字", "stop typing"), 0}, {"", "Esc", tr("清掉搜尋", "clear search"), 1}}
		if !d.hasSelection() {
			out = out[1:]
		}
		return out
	case d.mode == atHelp:
		return []hint{{"", "↑↓", tr("捲動", "scroll"), 1}, {"", "Esc", tr("返回", "back"), 0}}
	case d.mode == atSettings:
		tabs := hint{"", d.label("[ ]"), tr("換分頁", "tabs"), 1}
		if s := d.settingAt(d.pick); s != nil && len(s.options) > 0 {
			return []hint{tabs, {"", "↑↓", tr("選一項", "move"), 1}, {"", "←→", tr("切換", "switch"), 0}, {"", "Esc", tr("返回", "back"), 0}}
		}
		return []hint{tabs, {"", "↑↓", tr("選一項", "move"), 1}, {"", "Enter", tr("改", "change"), 0}, {"", "Esc", tr("返回", "back"), 0}}
	case d.mode == atHints:
		n := len(d.activeHintIDs())
		switch {
		case d.hintPick < n:
			return []hint{{"", "↑↓", tr("選一項", "move"), 2}, {"", "←→", tr("調順序", "reorder"), 0}, {"", "Enter", tr("關閉", "hide"), 1}, {"", "Esc", tr("回設定", "settings"), 0}}
		default:
			return []hint{{"", "↑↓", tr("選一項", "move"), 1}, {"", "Enter", tr("開啟", "show"), 0}, {"", "Esc", tr("回設定", "settings"), 0}}
		}
	case d.focus == onTalk:
		out := []hint{{"", "Enter", tr("接續", "resume"), 1}, {"", "↑↓", tr("捲動", "scroll"), 0}, {"", "←", list, 0}}
		if _, _, past := d.widths(); past > 0 {
			out = append(out, hint{"", "→", tr("更早說過的", "earlier"), 1})
		}
		return out
	case d.focus == onPast:
		return []hint{{"", "Enter", tr("接續", "resume"), 1}, {"", "↑↓", tr("捲動", "scroll"), 0}, {"", "←", tr("回中間", "back"), 0}, {"", "Esc", list, 1}}
	}
	return d.deskHints(d.chartShown(), d.searching())
}

// deskHints 是清單、搜尋結果和作息圖的底列，三邊同一個順序。
// 預設不列的只有方向鍵，和搜尋框裡已經寫著的 /；窄到只放得下清單時還是列 →，不按就看不到內容
func (d *desk) deskHints(chart, search bool) []hint {
	either := func(on bool, yes, no string) string {
		if on {
			return yes
		}
		return no
	}
	_, talk, _ := d.widths()
	some, folded, all := d.hasSelection(), !chart && d.foldedHere() != nil, d.hub.conf.Hints != nil
	move := hint{"move", "↑↓", tr("換一段", "move"), 10}
	read := hint{"read", "→", either(folded, tr("展開", "unfold"), tr("看內容", "read")), 10}
	tab := hint{"timeline", "Tab", tr("作息圖", "timeline"), 4}
	only := hint{"only", "v", either(d.alone, tr("看全部對話", "all sessions"), tr("只看這段", "this one only")), 7}
	find := hint{"find", "/", either(search, tr("改搜尋", "edit search"), tr("找", "find")), 10}
	esc := hint{"", "Esc", tr("清掉搜尋", "clear search"), 8}
	narrow := talk == 0 && !folded
	if narrow {
		read.rank = 1
	}
	if chart {
		move.key, move.what = "↑↓←→", tr("往那個方向走", "move")
		read = hint{"read", tr("空白", "Space"), tr("看內容", "read"), 5}
		tab = hint{"timeline", "Tab", tr("回清單", "list"), 1}
		find = hint{"find", "/", tr("找", "find"), 4}
		esc.rank = 0
		if d.alone {
			only.rank = 1
		}
	}
	var out []hint
	add := func(show bool, h hint) {
		if show {
			out = append(out, h)
		}
	}
	add(some, hint{"resume", "Enter", either(folded, tr("展開", "unfold"), tr("接續", "resume")), 0})
	add(some && all, move)
	add(some && (all || chart || narrow), read)
	add(some && !chart && !search && !folded && all, hint{"fold", "←", tr("收起", "fold"), 10})
	add(d.cur != nil, tab)
	add(chart, only)
	add(all || chart, find)
	add(!chart && some, hint{"name", "n", tr("命名", "name"), 5})
	add(!chart && some, hint{"copyID", "i", tr("複製 ID", "copy ID"), 8})
	add(true, hint{"unnamed", "u", either(d.scope() == namedSessions, tr("含未命名", "+ unnamed"), tr("只看命名", "named only")), 2})
	add(search || d.unnamed, hint{"auto", "a", either(d.scope() == browseSessions, tr("不含自動化", "no automated"), tr("含自動化", "+ automated")), 2})
	add(!chart && !search, hint{"project", "p", either(d.byProj, tr("依時間", "by time"), tr("依專案", "by project")), 7})
	add(!chart && some, hint{"group", "[ ]", tr("跳組", "next group"), 9})
	add(true, hint{"settings", ",", tr("設定", "settings"), 3})
	add(true, hint{"help", "?", tr("全部按鍵", "all keys"), 0})
	add(chart || !search, hint{"quit", "q", tr("離開", "quit"), 6})
	add(search, esc)
	return out
}

func (d *desk) fitHints(hs []hint, custom *[]string) (fitted []hint, gap, dropped int) {
	if custom != nil && len(*custom) == 0 {
		return nil, 0, 0
	}
	if custom != nil {
		byID := map[string]hint{}
		var extra []hint
		for _, h := range hs {
			if h.id == "" {
				extra = append(extra, h)
			} else {
				byID[h.id] = h
			}
		}
		var picked []hint
		for _, id := range *custom {
			if h, ok := byID[id]; ok {
				picked = append(picked, h)
			}
		}
		hs = append(picked, extra...)
		if len(hs) == 0 {
			return nil, 0, 0
		}
	}
	width := func(h hint) int {
		return cells(d.label(h.key)) + 1 + cells(h.what)
	}
	used := 0
	for _, h := range hs {
		used += width(h)
	}
	gap = 4
	for used+gap*(len(hs)-1) > d.w-2*pad && len(hs) > 1 { // 放不下先收窄間隔，再照 rank 省略
		if gap > 2 {
			gap--
			continue
		}
		worst := 0
		for i, h := range hs {
			if h.rank >= hs[worst].rank {
				worst = i
			}
		}
		used -= width(hs[worst])
		hs = slices.Delete(hs, worst, worst+1)
		dropped++
		gap = 4
	}
	return hs, gap, dropped
}

func (d *desk) layoutHints(hs []hint, custom *[]string) (out line, dropped int) {
	hs, gap, dropped := d.fitHints(hs, custom)
	out = slices.Grow(d.canvas.hints[:0], 3*len(hs))
	for i, h := range hs {
		if i > 0 {
			out = append(out, run{text: strings.Repeat(" ", gap)})
		}
		key := pressOf(h.key)
		out = append(out, run{text: d.label(h.key), ink: inkMain, bold: true, key: key}, run{text: " " + h.what, ink: inkDim, key: key})
	}
	d.canvas.hints = out
	return out, dropped
}

func (d *desk) footer() line {
	switch {
	case d.quitting:
		return line{{text: tr("等刪除做完就離開", "Quitting once the delete is done"), ink: inkAsk, bold: true}}
	case d.boxed():
		return nil
	case d.note != "":
		return line{{text: d.note, ink: inkAsk, bold: true}}
	}
	custom := d.hub.conf.Hints
	if custom != nil && len(*custom) == 0 && !d.mode.paged() {
		return nil
	}
	var use *[]string
	if d.mode == atList && d.focus == onList {
		use = custom
	}
	out, _ := d.layoutHints(d.hints(), use)
	return out
}

func (d *desk) helpLines(w int) []line {
	const keyCol = 14
	bodyW := max(8, w-keyCol)
	indent := strings.Repeat(" ", keyCol)
	var out []line
	for _, part := range []struct {
		name string
		keys [][2]string
	}{
		{tr("選一段", "Pick a session"), [][2]string{{"↑ ↓ / j k", tr("換一段", "move")}, {"[ ]", tr("跳到上一組、下一組", "previous or next group")}, {"← →", tr("收起這一組、展開", "fold this group, unfold it")}, {"-", tr("收起所有群組", "fold all groups")}, {"+", tr("展開所有群組", "unfold all groups")}, {"*", tr("反轉每組的開合狀態", "toggle each group")}, {"PgUp PgDn", tr("一次多跳幾段", "jump several at once")}, {"g G", tr("第一段、最後一段", "first, last")}, {"/", fmt.Sprintf(tr("找：名稱、你說過的、它回的，搜中按 %s / %s 換範圍；直接打中文也行", "find in names, your messages, replies; %s / %s change scope"), d.label("u"), d.label("a"))}, {"Esc", tr("清掉搜尋、回上一層，在清單上是離開", "clear search or go back; on the list, quit")}}},
		{tr("看", "View"), [][2]string{{"→", tr("進到中間那欄，再按一次到右邊；↑ ↓ 捲動", "go to the middle column, again for the right one; ↑ ↓ scroll")}, {"←", tr("回上一欄", "back one column")}, {"Tab", tr("作息圖，再按一次回清單", "timeline, again for the list")}, {"v", tr("作息圖只看選中那段", "timeline of this session only")}, {"p", tr("依專案、依時間", "by project, by time")}, {"t", tr("換一家工具", "switch tool")}, {"u", tr("列出未命名的", "list unnamed sessions")}, {"a", fmt.Sprintf(tr("列出自動化的（先按 %s）", "list automated sessions (after %s)"), d.label("u"))}, {"r", tr("重讀", "reload")}, {",", tr("設定，按鍵也在裡面改", "settings, including keys")}}},
		{tr("做", "Do"), [][2]string{{"Enter", tr("接續這段對話", "resume this session")}, {"n", tr("命名", "name")}, {"i", tr("查看並複製 ID，也可以直接點 ID", "show and copy the session ID, or click it")}, {"d", tr("拿掉名字", "remove the name")}, {"D", tr("永久刪除", "delete for good")}, {"I", tr("忽略，之後不再列出", "ignore, never list again")}, {"q", tr("離開", "quit")}}},
		{tr("打字時", "While typing"), [][2]string{{"← →", tr("移動游標，加 Ctrl 一次一個詞", "move the cursor, with Ctrl by word")}, {"Home End", tr("最前面、最後面", "start, end")}, {"Ctrl+W", tr("刪掉前一個詞", "delete the previous word")}, {"Ctrl+U", tr("刪到最前面", "delete to the start")}, {"Ctrl+K", tr("刪到最後面", "delete to the end")}}},
		{tr("滑鼠", "Mouse"), [][2]string{{tr("點一下", "Click"), tr("選那一段，或進到那一欄", "pick a session, or go to that column")}, {tr("點兩下", "Double-click"), tr("接續那一段", "resume it")}, {tr("點組名", "Click a group"), tr("收起、展開", "fold, unfold")}, {tr("滾輪", "Wheel"), tr("捲滑鼠在的那一欄", "scroll the column under the pointer")}, {tr("拖曳文字", "Drag text"), tr("選起來，放開就複製", "select it; copied on release")}, {tr("拖分隔線", "Drag divider"), tr("改欄寬，點兩下還原", "resize columns, double-click to reset")}, {tr("點鍵名", "Click a key"), tr("等於按那個鍵，這一頁的也可以", "same as pressing it, on this page too")}, {tr("Shift+拖曳", "Shift+drag"), tr("用終端機自己的選取", "use the terminal's own selection")}}},
	} {
		if out != nil {
			out = append(out, nil)
		}
		out = append(out, line{{text: part.name, ink: inkTitle, bold: true}})
		for _, k := range part.keys {
			key := pressOf(k[0])
			label := padRight(d.label(k[0]), keyCol)
			for i, l := range wrap(line{{text: k[1], ink: inkBody, key: key}}, bodyW) {
				lead := run{text: indent, ink: inkMain, key: key}
				if i == 0 {
					lead = run{text: label, ink: inkMain, bold: true, key: key}
				}
				out = append(out, append(line{lead}, l...))
			}
		}
	}
	return out
}
