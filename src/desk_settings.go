package src

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// action 是可以換按鍵的動作。key 是預設的鍵，程式裡一律用它代表這個動作
type action struct{ name, key, zh, en string }

var actions = []action{
	{"find", "/", "找", "Find"},
	{"chart", "tab", "作息圖", "Timeline"},
	{"only", "v", "作息圖只看選中那段", "Timeline of this session only"},
	{"project", "p", "依專案、依時間", "By project, by time"},
	{"tool", "t", "換一家工具", "Switch tool"},
	{"unnamed", "u", "列出未命名的", "List unnamed sessions"},
	{"auto", "a", "列出自動化的", "List automated sessions"},
	{"reload", "r", "重讀", "Reload"},
	{"previous", "[", "上一組", "Previous group"},
	{"next", "]", "下一組", "Next group"},
	{"name", "n", "命名", "Name"},
	{"copyID", "i", "查看並複製 ID", "Show and copy session ID"},
	{"unname", "d", "拿掉名字", "Remove the name"},
	{"delete", "D", "永久刪除", "Delete for good"},
	{"ignore", "I", "忽略", "Ignore"},
	{"settings", ",", "設定", "Settings"},
	{"help", "?", "全部按鍵", "All keys"},
	{"quit", "q", "離開", "Quit"},
}

type keymap map[string]string

func (k keymap) of(a action) string { return cmp.Or(k[a.name], a.key) }

// means 是按下 pressed 等於按哪個預設的鍵。預設的鍵換掉之後，原本那個就沒作用
func (k keymap) means(pressed string) string {
	for _, a := range actions {
		if k.of(a) == pressed {
			return a.key
		}
	}
	if slices.ContainsFunc(actions, func(a action) bool { return a.key == pressed }) {
		return ""
	}
	return pressed
}

// set 把 a 換成 key；那個鍵原本是別的動作就對調，回傳是跟誰
func (k keymap) set(a action, key string) (keymap, *action) {
	out, old := keymap{}, k.of(a)
	var other *action
	for i, b := range actions {
		to := k.of(b)
		if b.name == a.name {
			to = key
		} else if to == key {
			to, other = old, &actions[i]
		}
		if to != b.key {
			out[b.name] = to
		}
	}
	return out, other
}

func keyName(key string) string {
	if len(key) <= 1 {
		return key
	}
	switch key {
	case "tab":
		return "Tab"
	case "space":
		return tr("空白", "Space")
	case "backspace":
		return "Backspace"
	case "delete":
		return "Delete"
	case "insert":
		return "Insert"
	}
	mods := ""
	for _, m := range [][2]string{{"ctrl+", "Ctrl+"}, {"alt+", "Alt+"}, {"shift+", "Shift+"}} {
		if rest, ok := strings.CutPrefix(key, m[0]); ok && rest != "" {
			mods, key = mods+m[1], rest
		}
	}
	if mods != "" && key != "tab" {
		return mods + strings.ToUpper(key)
	}
	if mods != "" {
		return mods + "Tab"
	}
	if len(key) > 1 && key[0] == 'f' {
		return strings.ToUpper(key)
	}
	return key
}

// label 是預設鍵 key 現在要寫成什麼；兩個鍵用空白隔開。不能改的照寫
func (d *desk) label(key string) string {
	if len(key) == 1 && len(d.hub.conf.Keys) == 0 {
		return key
	}
	words := strings.Fields(key)
	for i, w := range words {
		at := slices.IndexFunc(actions, func(a action) bool { return a.key == w || keyName(a.key) == w })
		if at < 0 {
			return key
		}
		words[i] = keyName(d.hub.conf.Keys.of(actions[at]))
	}
	return strings.Join(words, " ")
}

// setting 是設定的一項；有 options 時直接橫向全列，picked 是目前選中第幾個，choose(i) 切到第 i 個
type setting struct {
	name, value, note string
	options           []string
	picked            int
	choose            func(int) tea.Cmd
	do                func() tea.Cmd
}

type settingGroup struct {
	name  string
	items []setting
}

// form 是設定裡打字、等按鍵的小視窗
type form struct {
	title, note string
	done        func(text string) tea.Cmd
	action      action
}

const (
	settingKey = "set "  // 點某一項等於按「set 第幾項」
	hintKey    = "hint " // 底列提示編輯頁的點擊鍵
)

func (d *desk) openSettings() {
	if d.hub.scope < browseSessions && len(d.hub.ignored) != 0 {
		d.useWorkers(true)
		d.hub.load(browseSessions, false)
	}
	d.turn(atSettings)
	d.pick, d.follow = 0, true
}

func (d *desk) settings() []settingGroup {
	conf := &d.hub.conf
	widths := tr("自動", "Automatic")
	titleNote, widthNote := "", tr("在畫面上拖分隔線就能改", "drag a divider to change them")
	if conf.Title != "small" && d.h < 36 {
		titleNote = tr("視窗高一點才放得下", "needs a taller window")
	}
	if d.wide != [3]int{} {
		widths, widthNote = tr("自己拖的", "Custom"), tr("按 Enter 還原", "press Enter to reset")
	}
	askDays := conf.Ask.days()
	dayVals := []int{7, 14, 30, 0}
	dayOpts := []string{tr("7 天", "7d"), tr("14 天", "14d"), tr("30 天", "30d"), tr("不限", "All")}
	dayPick := slices.Index(dayVals, askDays)
	if dayPick < 0 {
		dayPick = len(dayVals)
		dayVals = append(dayVals, askDays)
		dayOpts = append(dayOpts, fmt.Sprintf(tr("%d 天", "%dd"), askDays))
	}
	askNote := ""
	if r := d.hub.askRule; r != nil && len(r.bad) > 0 {
		askNote = fmt.Sprintf(tr("自訂規則有 %d 條語法錯誤", "%d invalid custom rule(s)"), len(r.bad))
	} else if len(conf.Ask.Add) > 0 || len(conf.Ask.Ignore) > 0 {
		askNote = fmt.Sprintf(tr("自訂規則 +%d / -%d", "custom +%d / -%d"), len(conf.Ask.Add), len(conf.Ask.Ignore))
	}
	hintsVal := tr("預設", "Default")
	switch d.hintPreset() {
	case 1:
		hintsVal = fmt.Sprintf(tr("精簡（%d 項）", "Minimal (%d)"), len(minimalHintIDs))
	case 2:
		hintsVal = tr("全部隱藏", "Hidden")
	case -1:
		hintsVal = fmt.Sprintf(tr("自訂（%d 項）", "Custom (%d)"), len(d.activeHintIDs()))
	}
	hintsNote := tr("按 Enter 調整順序與開關", "press Enter to customize")
	boolPick := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	lookItems := []setting{
		{
			name:    tr("語言", "Language"),
			options: []string{"中文", "English"},
			picked:  boolPick(english),
			choose: func(i int) tea.Cmd {
				if (i == 1) == english {
					return nil
				}
				return d.switchLanguage()
			},
		},
		{
			name:    tr("標題", "Title"),
			note:    titleNote,
			options: []string{tr("大字", "Large"), tr("一般字", "Plain")},
			picked:  boolPick(conf.Title == "small"),
			choose: func(i int) tea.Cmd {
				next := ""
				if i == 1 {
					next = "small"
				}
				if conf.Title == next {
					return nil
				}
				conf.Title = next
				d.save("title", conf.Title)
				d.resize(d.w, d.h)
				return nil
			},
		},
		{
			name:    tr("頂欄時間", "Time in the header"),
			options: []string{tr("選中對話", "This session"), tr("現在", "Now")},
			picked:  boolPick(d.skyNow()),
			choose: func(i int) tea.Cmd {
				next := ""
				if i == 1 {
					next = "now"
				}
				if conf.Sky == next {
					return nil
				}
				conf.Sky = next
				d.atNow = false
				d.save("sky", conf.Sky)
				d.shine()
				return nil
			},
		},
		{
			name:    tr("焦點效果", "Focus light"),
			options: []string{tr("關", "Off"), tr("柔光", "Soft"), tr("光束", "Beam")},
			picked:  int(d.focusMode()),
			choose: func(i int) tea.Cmd {
				next := []string{"off", "", "beam"}[i]
				if conf.Focus == next || next == "" && conf.Focus == "soft" {
					return nil
				}
				conf.Focus = next
				d.save("focus", conf.Focus)
				d.dirty = true
				return nil
			},
		},
		{
			name:    tr("在等你回", "Waiting for you"),
			note:    askNote,
			options: dayOpts,
			picked:  dayPick,
			choose: func(i int) tea.Cmd {
				next := dayVals[i]
				if next == askDays && (next != defaultAskDays || conf.Ask.Days == nil) {
					return nil
				}
				if next == defaultAskDays {
					conf.Ask.Days = nil
				} else {
					v := next
					conf.Ask.Days = &v
				}
				d.save("ask", conf.Ask)
				d.refreshStatus()
				return nil
			},
		},
		{name: tr("底列提示", "Footer hints"), value: hintsVal, note: hintsNote, do: func() tea.Cmd {
			d.mode, d.hintPick, d.scroll, d.follow, d.dirty = atHints, 0, 0, true, true
			return nil
		}},
	}
	lookItems = append(lookItems, setting{name: tr("欄寬", "Column widths"), value: widths, note: widthNote, do: func() tea.Cmd {
		d.wide = [3]int{}
		d.relay()
		d.remember()
		return nil
	}})
	look := settingGroup{tr("外觀", "Appearance"), lookItems}

	toolVals := d.toolChoices()
	if d.only != "" && !slices.Contains(toolVals, d.only) {
		toolVals = append(toolVals, d.only)
	}
	toolOpts := make([]string, len(toolVals))
	for i, name := range toolVals {
		if name == "" {
			toolOpts[i] = tr("全部", "All")
		} else {
			toolOpts[i] = name
		}
	}
	view := settingGroup{tr("清單與檢視", "List & view"), []setting{
		{
			name:    tr("檢視畫面", "View"),
			note:    fmt.Sprintf(tr("按 %s 切換", "press %s to switch"), d.label("tab")),
			options: []string{tr("清單", "List"), tr("作息圖", "Timeline")},
			picked:  boolPick(d.inChart),
			choose: func(i int) tea.Cmd {
				next := i == 1
				if d.inChart == next {
					return nil
				}
				d.inChart = next
				d.focus = onList
				d.remember()
				d.view = chartView{top: d.view.top}
				d.dirty = true
				return nil
			},
		},
		{
			name:    tr("清單分組", "Group list by"),
			note:    fmt.Sprintf(tr("按 %s 切換", "press %s to switch"), d.label("p")),
			options: []string{tr("依時間", "Time"), tr("依專案", "Project")},
			picked:  boolPick(d.byProj),
			choose: func(i int) tea.Cmd {
				next := i == 1
				if d.byProj == next {
					return nil
				}
				d.byProj = next
				d.list = listView{}
				d.remember()
				d.regroup()
				return nil
			},
		},
		{
			name:    tr("清單範圍", "List scope"),
			note:    fmt.Sprintf(tr("按 %s / %s 切換", "press %s / %s"), d.label("u"), d.label("a")),
			options: []string{tr("只看命名", "Named"), tr("含未命名", "+ Unnamed"), tr("含自動化", "+ Auto")},
			picked:  int(d.listScope()),
			choose: func(i int) tea.Cmd {
				unnamed, auto := i >= 1, i == 2
				if d.unnamed == unnamed && d.auto == auto {
					return nil
				}
				d.unnamed, d.auto = unnamed, auto
				d.list = listView{}
				d.remember()
				d.expand()
				return d.fetch()
			},
		},
		{
			name:    tr("只看工具", "Tool filter"),
			note:    fmt.Sprintf(tr("按 %s 切換", "press %s to switch"), d.label("t")),
			options: toolOpts,
			picked:  max(0, slices.Index(toolVals, d.only)),
			choose: func(i int) tea.Cmd {
				next := toolVals[i]
				if d.only == next {
					return nil
				}
				d.only = next
				d.list = listView{}
				d.remember()
				d.gather("")
				return d.fetch()
			},
		},
		{
			name:    tr("作息圖顯示", "Timeline shows"),
			note:    fmt.Sprintf(tr("在作息圖按 %s 切換", "press %s in timeline"), d.label("v")),
			options: []string{tr("全部對話", "All sessions"), tr("只看選中這段", "Selected only")},
			picked:  boolPick(d.alone),
			choose: func(i int) tea.Cmd {
				next := i == 1
				if d.alone == next {
					return nil
				}
				d.alone = next
				d.remember()
				d.dirty = true
				return nil
			},
		},
	}}

	launch := settingGroup{name: tr("接續時用什麼開", "Command used to resume")}
	tools := settingGroup{name: tr("其他工具", "Other tools")}
	for _, t := range d.hub.tools {
		name := t.name()
		a, added := t.(*acpTool)
		n := 0
		if added {
			if n = a.count(); n == 0 {
				continue
			}
		}
		argv, note := conf.Resume[name], ""
		if len(argv) == 0 {
			argv, note = []string{name}, tr("預設", "default")
		}
		launch.items = append(launch.items, setting{name: name, value: joinArgs(argv), note: note, do: func() tea.Cmd { return d.askLaunch(name, argv) }})
		if added {
			tools.items = append(tools.items, setting{
				name:    name,
				note:    plural(n, "段", "session"),
				options: []string{tr("列出", "Listed"), tr("不列出", "Hidden")},
				picked:  0,
				choose: func(i int) tea.Cmd {
					if i == 0 {
						return nil
					}
					if err := removeTool(d.hub.home, name); err != nil {
						d.note = err.Error()
						return nil
					}
					if d.only == name {
						d.only = ""
						d.remember()
					}
					cmd := d.retool(fmt.Sprintf(tr("不再列出 %s，對話都還在", "%s is no longer listed. Its sessions are kept"), name))
					d.pickTool(name)
					return cmd
				},
			})
		}
	}
	for _, name := range hiddenTools(d.hub.home) {
		tools.items = append(tools.items, setting{
			name:    name,
			options: []string{tr("列出", "Listed"), tr("不列出", "Hidden")},
			picked:  1,
			choose: func(i int) tea.Cmd {
				if i == 1 {
					return nil
				}
				if _, err := update(addedPath(d.hub.home), func(m map[string]acpSpec) { delete(m, name) }); err != nil {
					d.note = err.Error()
					return nil
				}
				cmd := d.retool(fmt.Sprintf(tr("%s 會再列出來", "%s will be listed again"), name))
				d.pickTool(name)
				return cmd
			},
		})
	}
	tools.items = append(tools.items, setting{name: tr("加入工具…", "Add a tool…"), do: func() tea.Cmd {
		d.mode = filling
		d.form = form{title: tr("要加哪個工具？", "Which tool?"), note: tr("打它的指令。要支援 ACP 才列得出對話", "Type its command. It has to support ACP"), done: d.addTool}
		d.field.SetValue("")
		return nil
	}})

	ignored := settingGroup{name: tr("忽略的對話", "Ignored sessions")}
	for _, key := range sortedKeys(d.hub.ignored) {
		name, note := key, tr("對話已經不在了", "the session is gone")
		if i := slices.IndexFunc(d.hub.hidden, func(s Session) bool { return s.Key() == key }); i >= 0 {
			s := d.hub.hidden[i]
			name, note = cmp.Or(oneLine(d.hub.DisplayName(s)), oneLine(clip(s.Title, 200)), tr("沒有名稱", "Untitled")), s.Tool+"  "+d.hub.ignored[key]
		}
		ignored.items = append(ignored.items, setting{name: name, value: tr("還原", "Restore"), note: note, do: func() tea.Cmd {
			if err := d.hub.Unignore(key); err != nil {
				d.note = err.Error()
				return nil
			}
			d.reload(d.scope(), "")
			d.note = tr("已還原：", "Restored: ") + name
			return d.fetch()
		}})
	}

	keys := settingGroup{name: tr("按鍵", "Keys")}
	for _, a := range actions {
		note := ""
		if conf.Keys.of(a) != a.key {
			note = tr("原本是 ", "was ") + keyName(a.key)
		}
		keys.items = append(keys.items, setting{name: tr(a.zh, a.en), value: keyName(conf.Keys.of(a)), note: note, do: func() tea.Cmd {
			d.mode = binding
			d.form = form{title: fmt.Sprintf(tr("「%s」要用哪個鍵？", "Which key for “%s”?"), tr(a.zh, a.en)), note: tr("直接按下那個鍵。撞到別的動作就對調", "Press the key. If another action has it, the two swap"), action: a}
			return nil
		}})
	}
	if len(conf.Keys) > 0 {
		keys.items = append(keys.items, setting{name: tr("全部還原預設", "Reset all keys"), do: func() tea.Cmd {
			conf.Keys = nil
			d.save("keys", nil)
			return nil
		}})
	}
	out := []settingGroup{look, view, keys, launch, tools}
	if len(ignored.items) > 0 {
		out = append(out, ignored)
	}
	return out
}

func (d *desk) pickTool(name string) {
	want := tr("其他工具", "Other tools")
	idx := 0
	for _, g := range d.settings() {
		if g.name == want {
			for j, s := range g.items {
				if s.name == name {
					d.pick = idx + j
					return
				}
			}
		}
		idx += len(g.items)
	}
}

func (d *desk) settingAt(idx int) *setting {
	if idx < 0 {
		return nil
	}
	for _, g := range d.settings() {
		if idx < len(g.items) {
			s := g.items[idx]
			return &s
		}
		idx -= len(g.items)
	}
	return nil
}

// settingLines 排好設定頁，at 是選中的在第幾列
func (d *desk) settingLines(w int) (out []line, at int) {
	const gap = 2
	n, i := min(32, w/2), 0
	room := w - n - gap
	groups := d.settings()
	total := 0
	for _, g := range groups {
		total += len(g.items)
	}
	d.pick = max(0, min(total-1, d.pick))
	for _, g := range groups {
		if out != nil {
			out = append(out, nil)
		}
		out = append(out, line{{text: g.name, ink: inkTitle, bold: true}})
		for _, s := range g.items {
			if i == d.pick {
				at = len(out)
			}
			key := settingKey + strconv.Itoa(i)
			row := optionRow(s.name, n, gap, room, key, s.options, s.picked, func(j int) string {
				return fmt.Sprintf("%s%d:%d", settingKey, i, j)
			}, s.value, s.note)
			out = append(out, row)
			i++
		}
	}
	return out, at
}

// optionRow 排一列設定：有 options 且放得下就橫向全列，否則退回單值加備註
func optionRow(name string, labelW, gap, room int, rowKey string, options []string, picked int, optKey func(int) string, fallback, note string) line {
	row := line{{text: padRight(name, labelW) + strings.Repeat(" ", gap), ink: inkBody, key: rowKey}}
	optGap, optNeed := 0, 0
	if len(options) > 0 {
		base := 0
		if picked >= 0 && picked < len(options) {
			base = 2
		}
		for _, opt := range options {
			base += cells(opt)
		}
		for _, g := range []int{2, 1} {
			if need := base + g*(len(options)-1); need <= room {
				optGap, optNeed = g, need
				break
			}
		}
	}
	appendNote := func(rest int, key string) {
		if rest <= 0 {
			return
		}
		text := strings.Repeat(" ", rest)
		if note != "" && rest > 4 {
			if t := trim(note, rest-3); t != "…" {
				text = padRight("   "+t, rest)
			}
		}
		row = append(row, run{text: text, ink: inkFaint, key: key})
	}
	if optGap > 0 {
		sep := strings.Repeat(" ", optGap)
		for j, opt := range options {
			if j > 0 {
				row = append(row, run{text: sep})
			}
			k := optKey(j)
			if j == picked {
				row = append(row, run{text: "[", ink: inkTitle, key: k}, run{text: opt, ink: inkMain, bold: true, key: k}, run{text: "]", ink: inkTitle, key: k})
			} else {
				row = append(row, run{text: opt, ink: inkFaint, key: k})
			}
		}
		appendNote(room-optNeed, "")
	} else {
		val := fallback
		if len(options) > 0 && picked >= 0 && picked < len(options) {
			val = options[picked]
		}
		if note == val {
			note = ""
		}
		val = trim(val, room)
		row = append(row, run{text: val, ink: inkMain, bold: true, key: rowKey})
		appendNote(room-cells(val), rowKey)
	}
	return row
}

func (d *desk) settingCount() int {
	n := 0
	for _, g := range d.settings() {
		n += len(g.items)
	}
	return n
}

func (d *desk) activeHintIDs() []string {
	if d.hub.conf.Hints == nil {
		return defaultHintIDs()
	}
	var out []string
	seen := map[string]bool{}
	for _, id := range *d.hub.conf.Hints {
		if _, ok := hintByID(id); ok && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func (d *desk) hiddenHintIDs() []string {
	active := d.activeHintIDs()
	var out []string
	for _, h := range hintItems {
		if !slices.Contains(active, h.id) {
			out = append(out, h.id)
		}
	}
	return out
}

func (d *desk) hintPreset() int {
	if d.hub.conf.Hints == nil {
		return 0
	}
	cur := *d.hub.conf.Hints
	if len(cur) == 0 {
		return 2
	}
	if slices.Equal(cur, minimalHintIDs) {
		return 1
	}
	return -1
}

func (d *desk) applyHintPreset(i int) {
	switch i {
	case 0:
		d.hub.conf.Hints = nil
		d.save("hints", nil)
	case 1:
		v := slices.Clone(minimalHintIDs)
		d.hub.conf.Hints = &v
		d.save("hints", v)
	case 2:
		v := []string{}
		d.hub.conf.Hints = &v
		d.save("hints", v)
	}
}

func (d *desk) saveHints(ids []string) {
	v := slices.Clone(ids)
	d.hub.conf.Hints = &v
	d.save("hints", v)
}

func (d *desk) hintRowCount() int { return 1 + len(hintItems) }

func (d *desk) hintLines(w int) (out []line, at int) {
	active, hidden := d.activeHintIDs(), d.hiddenHintIDs()
	total := 1 + len(active) + len(hidden)
	d.hintPick = max(0, min(total-1, d.hintPick))

	// 一個提示一個提示地折行，鍵名和說明才不會拆開
	prevHead := tr("預覽", "Preview")
	var prevLines []line
	if d.hub.conf.Hints != nil && len(*d.hub.conf.Hints) == 0 {
		prevLines = wrap(line{{text: fmt.Sprintf(tr("（全部隱藏；已複製等訊息與 %s 仍可用）", "(hidden; notices and %s still work)"), d.label("?")), ink: inkFaint}}, w)
	} else {
		hs, hGap, dropped := d.fitHints(d.listHints(), d.hub.conf.Hints)
		if dropped > 0 {
			if d.hub.conf.Hints == nil {
				prevHead = fmt.Sprintf(tr("預覽（目前視窗放不下，會省略 %d 項）", "Preview (%d omitted at this width)"), dropped)
			} else {
				prevHead = fmt.Sprintf(tr("預覽（目前視窗放不下，會省略最後 %d 項）", "Preview (last %d omitted at this width)"), dropped)
			}
		}
		var cur line
		used := 0
		for _, h := range hs {
			key := d.label(h.key)
			item := line{{text: key, ink: inkMain, bold: true}, {text: " " + h.what, ink: inkDim}}
			need := cells(key) + 1 + cells(h.what)
			if len(cur) > 0 && used+hGap+need > w {
				prevLines = append(prevLines, cur)
				cur, used = nil, 0
			}
			if need > w {
				prevLines = append(prevLines, wrap(item, w)...)
				continue
			}
			if len(cur) > 0 {
				cur = append(cur, run{text: strings.Repeat(" ", hGap)})
				used += hGap
			}
			cur = append(cur, item...)
			used += need
		}
		if len(cur) > 0 {
			prevLines = append(prevLines, cur)
		}
	}
	out = append(out, line{{text: prevHead, ink: inkTitle, bold: true}})
	out = append(out, prevLines...)

	out = append(out, nil)
	if d.hintPick == 0 {
		at = len(out)
	}
	presets := []string{tr("預設", "Default"), tr("精簡", "Minimal"), tr("全部隱藏", "Hide all")}
	preset := d.hintPreset()
	const gap = 2
	labelW := min(14, w/3)
	room := max(1, w-labelW-gap)
	customText := ""
	if preset < 0 {
		customText = fmt.Sprintf(tr("自訂（%d 項）", "Custom (%d)"), len(active))
	}
	pRow := optionRow(tr("檔位", "Preset"), labelW, gap, room, hintKey+"0", presets, preset, func(j int) string {
		return fmt.Sprintf("%sp:%d", hintKey, j)
	}, customText, customText)
	out = append(out, pRow)

	keyW := 8
	arrowW := 6
	if w < 30 {
		arrowW = 0
	}
	nameW := max(6, w-4-keyW-arrowW-2)
	rowIdx := 1

	out = append(out, nil, line{{text: tr("顯示中（依序）", "Shown (in order)"), ink: inkTitle, bold: true}, {text: tr("   ←→ 調順序  Enter 關閉", "   ←→ reorder  Enter hide"), ink: inkFaint}})
	if len(active) == 0 {
		out = append(out, line{{text: tr("  （目前沒有顯示任何提示）", "  (none shown)"), ink: inkFaint}})
	}
	for i, id := range active {
		h, _ := hintByID(id)
		if rowIdx == d.hintPick {
			at = len(out)
		}
		rk := hintKey + strconv.Itoa(rowIdx)
		row := line{
			{text: padRight(fmt.Sprintf("#%d", i+1), 4) + padRight(trim(tr(h.zh, h.en), nameW), nameW) + "  ", ink: inkBody, key: rk},
			{text: padRight(trim(d.label(h.key), keyW), keyW), ink: inkDim, key: rk},
		}
		if arrowW > 0 {
			up := run{text: "   ", ink: inkFaint}
			if i > 0 {
				up = run{text: " ↑ ", ink: inkMain, key: fmt.Sprintf("%su:%d", hintKey, i)}
			}
			dn := run{text: "   ", ink: inkFaint}
			if i < len(active)-1 {
				dn = run{text: " ↓ ", ink: inkMain, key: fmt.Sprintf("%sd:%d", hintKey, i)}
			}
			row = append(row, up, dn)
		}
		out = append(out, row)
		rowIdx++
	}

	if len(hidden) > 0 {
		out = append(out, nil, line{{text: tr("未顯示", "Hidden"), ink: inkTitle, bold: true}, {text: tr("   Enter 開啟", "   Enter show"), ink: inkFaint}})
		for _, id := range hidden {
			h, _ := hintByID(id)
			if rowIdx == d.hintPick {
				at = len(out)
			}
			rk := hintKey + strconv.Itoa(rowIdx)
			row := line{
				{text: padRight("—", 4) + padRight(trim(tr(h.zh, h.en), nameW), nameW) + "  ", ink: inkFaint, key: rk},
				{text: padRight(trim(d.label(h.key), keyW), keyW), ink: inkFaint, key: rk},
			}
			out = append(out, row)
			rowIdx++
		}
	}
	return out, at
}

func (d *desk) hintPress(key string) tea.Cmd {
	d.follow = true
	active, hidden := d.activeHintIDs(), d.hiddenHintIDs()
	total := 1 + len(active) + len(hidden)
	moveActive := func(idx, delta int) {
		to := idx + delta
		if idx < 0 || idx >= len(active) || to < 0 || to >= len(active) {
			return
		}
		active[idx], active[to] = active[to], active[idx]
		d.saveHints(active)
		d.hintPick = 1 + to
	}
	if rest, ok := strings.CutPrefix(key, hintKey); ok {
		d.follow = false
		if pStr, ok := strings.CutPrefix(rest, "p:"); ok {
			p, _ := strconv.Atoi(pStr)
			d.hintPick = 0
			d.applyHintPreset(p)
			return nil
		}
		if uStr, ok := strings.CutPrefix(rest, "u:"); ok {
			idx, _ := strconv.Atoi(uStr)
			moveActive(idx, -1)
			return nil
		}
		if dStr, ok := strings.CutPrefix(rest, "d:"); ok {
			idx, _ := strconv.Atoi(dStr)
			moveActive(idx, 1)
			return nil
		}
		d.hintPick, _ = strconv.Atoi(rest)
		key = "enter"
	} else if at := d.hintPick; scrolled(&at, key, d.rows()) {
		d.hintPick = max(0, min(total-1, at))
		return nil
	}
	switch key {
	case "esc", "q", ",":
		d.mode, d.scroll, d.follow, d.dirty = atSettings, 0, true, true
		return nil
	}
	switch {
	case d.hintPick == 0:
		p := d.hintPreset()
		switch key {
		case "left", "h":
			if p < 0 {
				d.applyHintPreset(0)
			} else {
				d.applyHintPreset(max(0, p-1))
			}
		case "right", "l":
			if p < 0 {
				d.applyHintPreset(1)
			} else {
				d.applyHintPreset(min(2, p+1))
			}
		case "enter", "space":
			d.applyHintPreset((p + 1) % 3)
		}
	case d.hintPick <= len(active):
		idx := d.hintPick - 1
		switch key {
		case "left", "h", "shift+up", "[":
			moveActive(idx, -1)
		case "right", "l", "shift+down", "]":
			moveActive(idx, 1)
		case "enter", "space":
			active = slices.Delete(active, idx, idx+1)
			d.saveHints(active)
			if len(active) > 0 && d.hintPick > len(active) {
				d.hintPick = len(active)
			}
		}
	default:
		j := d.hintPick - 1 - len(active)
		if j >= 0 && j < len(hidden) && (key == "enter" || key == "space") {
			active = append(active, hidden[j])
			d.saveHints(active)
			if j < len(hidden)-1 {
				d.hintPick++ // 留在下一筆未顯示項，連按不會倒退或跨區
			}
		}
	}
	return nil
}

func (d *desk) settingPress(key string) tea.Cmd {
	d.follow = true
	at := d.pick
	if rest, ok := strings.CutPrefix(key, settingKey); ok {
		if rowStr, optStr, hasOpt := strings.Cut(rest, ":"); hasOpt {
			rowIdx, _ := strconv.Atoi(rowStr)
			optIdx, _ := strconv.Atoi(optStr)
			d.pick, d.follow = rowIdx, false
			if s := d.settingAt(d.pick); s != nil && optIdx >= 0 && optIdx < len(s.options) {
				return s.choose(optIdx)
			}
			return nil
		}
		d.pick, _ = strconv.Atoi(rest)
		d.follow, key = false, "enter"
	} else if scrolled(&at, key, d.rows()) {
		if n := d.settingCount(); n > 0 {
			d.pick = max(0, min(n-1, at))
		}
		return nil
	}
	s := d.settingAt(d.pick)
	if s != nil && len(s.options) > 0 {
		switch key {
		case "left", "h":
			return s.choose(max(0, s.picked-1))
		case "right", "l":
			return s.choose(min(len(s.options)-1, s.picked+1))
		case "enter", "space":
			return s.choose((s.picked + 1) % len(s.options))
		case "esc", "q", ",":
			d.turn(atList)
		}
		return nil
	}
	switch key {
	case "enter", "space", "right", "l":
		if s != nil && s.do != nil {
			return s.do()
		}
	case "esc", "left", "h", "q", ",":
		d.turn(atList)
	}
	return nil
}

func (d *desk) save(name string, value any) {
	if err := saveConfig(d.hub.home, name, value); err != nil {
		d.note = tr("存不進設定檔：", "Couldn't save: ") + err.Error()
	}
}

func (d *desk) switchLanguage() tea.Cmd {
	english = !english
	d.hub.conf.Lang = tr("zh", "en")
	d.save("lang", d.hub.conf.Lang)
	d.hub.askRule = compileAskRules(d.hub.conf.Ask)
	clear(d.talks.replies)
	for _, h := range d.talks.history { // 「貼上幾行」寫在裡面
		h.mark = ""
	}
	note := d.note
	d.reload(d.scope(), "")
	d.relay()
	d.note = note
	return d.fetch()
}

func (d *desk) retool(note string) tea.Cmd {
	d.hub.tools = append(d.hub.tools[:3:3], acpTools(d.hub.home)...)
	d.reload(d.scope(), "")
	d.note = note
	return tea.Batch(d.fetch(), d.ask(""))
}

// hiddenTools 是認得、但選了不列出的
func hiddenTools(home string) []string {
	var out []string
	added, _ := readMap[acpSpec](addedPath(home))
	for _, k := range acpKnown {
		if spec, ok := added[k.cli]; ok && len(spec.Ask) == 0 {
			out = append(out, k.cli)
		}
	}
	return out
}

type addedMsg struct{ err error }

// addTool 交給 aise add 去試，它會問要不要加
func (d *desk) addTool(text string) tea.Cmd {
	args := splitArgs(text)
	if len(args) == 0 {
		return nil
	}
	self, err := os.Executable()
	if err != nil {
		d.note = err.Error()
		return nil
	}
	cmd := exec.Command(self, append([]string{"add"}, args...)...)
	cmd.Env = append(os.Environ(), fromSettings+"=1")
	return d.leave(cmd, func(err error) tea.Msg { return addedMsg{err} })
}

func (d *desk) added(msg addedMsg) tea.Cmd {
	d.leaving = false
	if msg.err != nil {
		d.note, d.dirty = tr("沒有加入工具", "No tool was added"), true
		return nil
	}
	return d.retool(tr("已加入工具", "Tool added"))
}

func (d *desk) askLaunch(tool string, argv []string) tea.Cmd {
	d.mode = filling
	d.form = form{title: fmt.Sprintf(tr("接續 %s 時用什麼開？", "Command used to resume %s"), tool), note: tr("後面會自己接上要接續哪一段。空的就是還原預設", "The session to resume is added at the end. Leave empty for the default"), done: func(text string) tea.Cmd {
		args := splitArgs(text)
		if len(args) > 0 {
			if _, err := exec.LookPath(args[0]); err != nil {
				d.note = fmt.Sprintf(tr("找不到 %s 這個指令，沒有改", "%s: command not found. Nothing changed"), args[0])
				return nil
			}
		}
		next := map[string][]string{}
		for name, old := range d.hub.conf.Resume {
			next[name] = old
		}
		if next[tool] = args; len(args) == 0 || len(args) == 1 && args[0] == tool {
			delete(next, tool)
		}
		d.hub.conf.Resume = next
		d.save("resume", next)
		return nil
	}}
	d.field.SetValue(joinArgs(argv))
	return nil
}

func (d *desk) filled() tea.Cmd {
	d.mode = atSettings
	return d.form.done(d.field.Value())
}

func (d *desk) bind(key string) {
	d.mode = atSettings
	switch {
	case key == "esc":
		return
	case strings.ContainsFunc(key, func(r rune) bool { return r >= 0x80 }) || slices.Contains(strings.Fields("enter up down left right pgup pgdown home end space h j k l g G"), key):
		d.note = fmt.Sprintf(tr("%s 不能拿來換", "%s can't be used"), keyName(key))
		return
	}
	a := d.form.action
	keys, other := d.hub.conf.Keys.set(a, key)
	d.hub.conf.Keys = keys
	d.save("keys", keys)
	if d.note == "" {
		if d.note = fmt.Sprintf(tr("「%s」改成 %s", "“%s” is now %s"), tr(a.zh, a.en), keyName(key)); other != nil {
			d.note += fmt.Sprintf(tr("，「%s」換成 %s", ", and “%s” is %s"), tr(other.zh, other.en), keyName(keys.of(*other)))
		}
	}
}

// joinArgs、splitArgs 是指令和參數寫成一行的樣子，空的或有空白的用引號包起來
func joinArgs(argv []string) string {
	var out []string
	for _, a := range argv {
		if a == "" || strings.ContainsAny(a, " \"") {
			a = `"` + strings.ReplaceAll(a, `"`, `\"`) + `"`
		}
		out = append(out, a)
	}
	return strings.Join(out, " ")
}

func splitArgs(s string) []string {
	var out []string
	var word strings.Builder
	quoted, any := false, false
	rs := []rune(s + " ")
	for i, r := range rs {
		switch {
		case r == '\\' && rs[i+1] == '"':
		case r == '"' && i > 0 && rs[i-1] == '\\':
			word.WriteRune(r)
		case r == '"':
			quoted, any = !quoted, true
		case r == ' ' && !quoted:
			if any {
				out = append(out, word.String())
				word.Reset()
			}
			any = false
		default:
			word.WriteRune(r)
			any = true
		}
	}
	if quoted { // 少打一個引號
		out = append(out, strings.TrimSuffix(word.String(), " "))
	}
	return out
}
