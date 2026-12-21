package src

import (
	"cmp"
	"fmt"
	"math"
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
	{"foldAll", "-", "收起所有群組", "Fold all groups"},
	{"unfoldAll", "+", "展開所有群組", "Unfold all groups"},
	{"invertFolds", "*", "反轉每組的開合狀態", "Toggle each group"},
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

// 新增的預設鍵可能已經有人用，載入時也照設定頁的規則對調。
func (k keymap) resolve() keymap {
	var keys keymap
	for _, a := range actions {
		if key := k[a.name]; key != "" {
			keys, _ = keys.set(a, key)
		}
	}
	return keys
}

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

// setting 是設定的一項。有 options 時 picked 是選中第幾個，choose(i) 切到第 i 個；沒有就顯示 value，按 Enter 做 do
type setting struct {
	name, value, note string // note 是接在值後面的短字，只在看不出效果時寫
	head              string // 寫在這項上面的小標題
	options           []string
	picked            int
	choose            func(int) tea.Cmd
	do                func() tea.Cmd
	under             func(w int) line // 寫在這項底下的一列
}

// settingGroup 是設定頁的一個分頁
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
	settingKey = "set "  // 點某一項等於按「set 第幾項」，點分頁是「set tab:第幾頁」
	hintKey    = "hint " // 底列提示編輯頁的點擊鍵
	toolSheet  = 3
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
	boolPick := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}

	title := ""
	if d.h < 36 {
		title = tr("視窗要 36 列高才有大字", "Large needs 36+ rows")
	}
	preset := d.hintPreset()
	hintOpts := []string{tr("預設", "Default"), tr("全部顯示", "All"), tr("全部隱藏", "Hidden")}
	if preset < 0 || d.keptHints != nil {
		hintOpts = append(hintOpts, tr("自訂", "Custom"))
	}
	hintPick := preset
	if preset < 0 {
		hintPick = 3
	}
	width := setting{name: tr("欄寬", "Column widths"), value: tr("自動", "Automatic"), note: tr("拖分隔線就能改", "drag a divider")}
	if d.wide != [3]int{} {
		width.value, width.note = tr("自己拖的", "Custom"), tr("Enter 還原自動", "Enter resets")
		width.do = func() tea.Cmd {
			d.wide = [3]int{}
			d.relay()
			d.remember()
			return nil
		}
	}
	look := settingGroup{name: tr("外觀", "Appearance"), items: []setting{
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
			note:    title,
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
			name:    tr("頂欄時間", "Header time"),
			options: []string{tr("跟著選中對話", "Selected"), tr("現在", "Now")},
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
			name:    tr("底列提示", "Footer hints"),
			options: hintOpts,
			picked:  hintPick,
			under:   d.hintSample,
			choose: func(i int) tea.Cmd {
				if i == hintPick {
					return nil
				}
				if preset < 0 { // 換成檔位前記著自己排的，這次開著時還能切回來
					d.keptHints = slices.Clone(*conf.Hints)
				}
				if i == 3 {
					d.saveHints(d.keptHints)
				} else {
					d.applyHintPreset(i)
				}
				return nil
			},
		},
		{value: tr("自己排…", "Arrange…"), do: func() tea.Cmd {
			d.mode, d.hintPick, d.scroll, d.follow, d.dirty = atHints, 0, 0, true, true
			return nil
		}},
		width,
	}}

	askDays := conf.Ask.days()
	dayVals := []int{7, 14, 30, 0}
	dayOpts := []string{tr("7 天內", "Last 7 days"), tr("14 天內", "Last 14 days"), tr("30 天內", "Last 30 days"), tr("不限", "Any time")}
	dayPick := slices.Index(dayVals, askDays)
	if dayPick < 0 {
		dayPick = len(dayVals)
		dayVals = append(dayVals, askDays)
		dayOpts = append(dayOpts, fmt.Sprintf(tr("%d 天內", "Last %d days"), askDays))
	}
	askNote := ""
	if r := d.hub.askRule; r != nil && len(r.bad) > 0 {
		askNote = tr(fmt.Sprintf("設定檔的自訂規則有 %d 條寫錯", len(r.bad)), fmt.Sprintf("%s in the config file can't be read", plural(len(r.bad), "", "custom rule")))
	}
	view := "" // 設定頁開著時左邊一律是清單
	if d.inChart {
		view = tr("關掉設定後顯示作息圖", "shown after you close settings")
	}
	toolVals := d.toolChoices()
	if d.only != "" && !slices.Contains(toolVals, d.only) {
		toolVals = append(toolVals, d.only)
	}
	toolOpts := make([]string, len(toolVals))
	for i, name := range toolVals {
		toolOpts[i] = cmp.Or(name, tr("全部", "All"))
	}
	list := settingGroup{name: tr("清單", "List"), items: []setting{
		{
			name:    tr("畫面", "View"),
			note:    view,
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
			name:    tr("分組", "Group by"),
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
			name:    tr("範圍", "Show"),
			options: []string{tr("只看命名", "Named"), tr("含未命名", "+ Unnamed"), tr("含自動化", "+ Automated")},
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
			name:    tr("工具", "Tool"),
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
			name:    tr("作息圖", "Timeline"),
			note:    tr("作息圖裡才看得到", "only in the timeline"),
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
	}}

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

	tools := settingGroup{name: tr("工具", "Tools")}
	var others []setting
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
		tools.items = append(tools.items, setting{name: name, value: joinArgs(argv), note: note, do: func() tea.Cmd { return d.askLaunch(name, argv) }})
		if added {
			others = append(others, setting{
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
		others = append(others, setting{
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
	others = append(others, setting{name: tr("加入工具…", "Add a tool…"), do: func() tea.Cmd {
		d.mode = filling
		d.form = form{title: tr("要加哪個工具？", "Which tool?"), note: tr("打它的指令。要支援 ACP 才列得出對話", "Type its command. It has to support ACP"), done: d.addTool}
		d.field.SetValue("")
		return nil
	}})
	if len(tools.items) > 0 {
		tools.items[0].head = tr("接續指令", "Resume command")
	}
	others[0].head = tr("其他工具", "Other tools")
	tools.items = append(tools.items, others...)

	out := []settingGroup{look, list, keys, tools}
	ignored := settingGroup{name: tr("忽略", "Ignored")}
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
	if len(ignored.items) > 0 {
		out = append(out, ignored)
	}
	return out
}

func (d *desk) sheetAt() settingGroup {
	gs := d.settings()
	d.sheet = max(0, min(len(gs)-1, d.sheet))
	return gs[d.sheet]
}

func (d *desk) openSheet(i int) {
	n := len(d.settings())
	d.sheet, d.pick, d.scroll, d.follow = (i%n+n)%n, 0, 0, true
}

// pickTool 選到「其他工具」裡的 name，它上面也有同名的接續指令
func (d *desk) pickTool(name string) {
	d.sheet = toolSheet
	for j, s := range d.settings()[toolSheet].items {
		if s.name == name && len(s.options) > 0 {
			d.pick = j
			return
		}
	}
}

// arrangeAt 是「自己排…」在外觀分頁的第幾項
func (d *desk) arrangeAt() int {
	return slices.IndexFunc(d.settings()[0].items, func(s setting) bool { return s.value == tr("自己排…", "Arrange…") })
}

func (d *desk) settingAt(idx int) *setting {
	g := d.sheetAt()
	if idx < 0 || idx >= len(g.items) {
		return nil
	}
	return &g.items[idx]
}

func (d *desk) settingCount() int { return len(d.sheetAt().items) }

// sheetLine 是設定頁的標題列，每個分頁一格
func (d *desk) sheetLine(w int) line {
	gs := d.settings()
	n := len(gs)
	tab := func(i int) run {
		r := run{text: " " + gs[i].name + " ", ink: inkDim, key: settingKey + "tab:" + strconv.Itoa(i)}
		if i == d.sheet {
			r.ink, r.bold, r.chip = inkMain, true, true
		}
		return r
	}
	var tabs line
	for i := range gs {
		tabs = append(tabs, tab(i), run{text: " "})
	}
	out := append(line{{text: tr("設定", "Settings"), ink: inkTitle, bold: true}, {text: "  "}}, tabs...)
	if out.cells() > w { // 放不下先拿掉「設定」，還放不下才只留目前這頁
		out = tabs
	}
	if out.cells() > w {
		prev, next := settingKey+"tab:"+strconv.Itoa((d.sheet+n-1)%n), settingKey+"tab:"+strconv.Itoa((d.sheet+1)%n)
		out = line{{text: "‹", ink: inkDim, key: prev}, {text: " "}, tab(d.sheet), {text: " "}, {text: "›", ink: inkDim, key: next}, {text: fmt.Sprintf("  %d/%d ", d.sheet+1, n), ink: inkFaint}}
	}
	return append(out, run{text: strings.Repeat("─", max(0, w-out.cells())), ink: inkRule})
}

// settingLines 排好目前這個分頁，選中的那項從 at 列到 end 列。
// 有選項的段落（小標題之間算一段），項目之間空一列，換列的選項和附註才看得出屬於哪一項；
// 按鍵、接續指令這種對照表不空；rows 放不下就都不空
func (d *desk) settingLines(w, rows int) (out []line, at, end int) {
	g := d.sheetAt()
	d.pick = max(0, min(len(g.items)-1, d.pick))
	labelW, valueW := 0, 0
	for _, s := range g.items {
		labelW, valueW = max(labelW, cells(s.name)), max(valueW, s.width())
	}
	labelW = min(labelW+4, max(w/2, w-valueW)) // 值那邊用不完的空間才讓給名稱
	pad := func(l line) line { return append(line{{text: strings.Repeat(" ", labelW)}}, l...) }
	type block struct {
		lines []line
		row   int
	}
	blocks := make([]block, len(g.items))
	part, choices := make([]int, len(g.items)), []bool{false}
	n := 0
	for i, s := range g.items {
		b := &blocks[i]
		if s.head != "" && i > 0 {
			choices = append(choices, false)
		}
		part[i] = len(choices) - 1
		choices[part[i]] = choices[part[i]] || len(s.options) > 0
		if s.head != "" {
			if i > 0 {
				b.lines = append(b.lines, nil)
			}
			b.lines = append(b.lines, line{{text: s.head, ink: inkTitle, bold: true}})
		}
		b.row = len(b.lines)
		rows, spill := settingRow(s, i, labelW, w-labelW)
		b.lines = append(b.lines, rows...)
		if spill {
			for _, l := range wrap(line{{text: s.note, ink: inkFaint}}, w-labelW) {
				b.lines = append(b.lines, pad(l))
			}
		}
		if s.under != nil {
			if u := s.under(w - labelW); len(u) > 0 {
				b.lines = append(b.lines, pad(u))
			}
		}
		n += len(b.lines)
	}
	gap := func(i int) bool { return i > 0 && g.items[i].name != "" && g.items[i].head == "" && choices[part[i]] }
	gaps := 0
	for i := range g.items {
		if gap(i) {
			gaps++
		}
	}
	airy := n+gaps <= rows
	for i, b := range blocks {
		if airy && gap(i) {
			out = append(out, nil)
		}
		if i == d.pick {
			at, end = len(out)+b.row, len(out)+len(b.lines)-1
		}
		out = append(out, b.lines...)
	}
	return out, at, end
}

// settingRow 是一項的那幾列：選項全列出來，● 是選中的，放不下就換列。
// note 接在後面放不下時 spill，改寫在下一列，不截成看不懂的半句
func settingRow(s setting, i, labelW, room int) (rows []line, spill bool) {
	rowKey := settingKey + strconv.Itoa(i)
	cur, used := line{{text: padRight(trim(s.name, labelW-2), labelW), ink: inkMain, key: rowKey}}, 0
	if len(s.options) == 0 {
		v := trim(s.value, room)
		cur, used = append(cur, run{text: v, ink: inkMain, bold: true, key: rowKey}), cells(v)
	}
	for j, o := range s.options {
		mark, ink := "○ ", inkDim
		if j == s.picked {
			mark, ink = "● ", inkMain
		}
		r := run{text: mark + trim(o, room-2), ink: ink, bold: j == s.picked, key: fmt.Sprintf("%s%d:%d", settingKey, i, j)}
		if used > 0 && used+2+cells(r.text) > room {
			rows, cur, used = append(rows, cur), line{{text: strings.Repeat(" ", labelW)}}, 0
		}
		if used > 0 {
			cur, used = append(cur, run{text: "  "}), used+2
		}
		cur, used = append(cur, r), used+cells(r.text)
	}
	if s.note != "" && cells(s.note) <= room-used-3 {
		cur = append(cur, run{text: "   " + s.note, ink: inkFaint, key: rowKey})
	} else if s.note != "" {
		spill = true
	}
	return append(rows, cur), spill
}

// hintSample 是清單底列現在的樣子。設定頁的底列換成設定用的提示，所以寫在選項底下給人對照
func (d *desk) hintSample(w int) line {
	hs, _, _ := d.fitHints(d.deskHints(false, false), d.hub.conf.Hints)
	var out line
	for _, h := range hs {
		key, gap := d.label(h.key), ""
		if len(out) > 0 {
			gap = "   "
		}
		if out.cells()+cells(gap+key)+1+cells(h.what) > w-2 {
			return append(out, run{text: " …", ink: inkFaint})
		}
		out = append(out, run{text: gap}, run{text: key, ink: inkDim, bold: true}, run{text: " " + h.what, ink: inkFaint})
	}
	return out
}

func (s setting) optionsWidth() int {
	n := 2 * (len(s.options) - 1)
	for _, o := range s.options {
		n += cells(o) + 2
	}
	return n
}

// width 是名稱以外，選項或值連同附註全寫出來要幾格
func (s setting) width() int {
	n := cells(s.value)
	if len(s.options) > 0 {
		n = s.optionsWidth()
	}
	if s.note != "" {
		n += 3 + cells(s.note)
	}
	return n
}

func (d *desk) activeHintIDs() []string {
	if d.hub.conf.Hints == nil { // 作息圖和窄視窗才列的也算，不然改一次順序就不見了
		return slices.DeleteFunc(allHintIDs(), func(id string) bool { return id == "move" || id == "fold" })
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

// hintPreset 是底列提示用哪個檔位：0 預設、1 全部顯示、2 全部隱藏、-1 自己排的
func (d *desk) hintPreset() int {
	if d.hub.conf.Hints == nil {
		return 0
	}
	cur := *d.hub.conf.Hints
	if len(cur) == 0 {
		return 2
	}
	if slices.Equal(cur, allHintIDs()) {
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
		d.saveHints(allHintIDs())
	case 2:
		d.saveHints([]string{})
	}
}

func (d *desk) saveHints(ids []string) {
	v := slices.Clone(ids)
	d.hub.conf.Hints = &v
	d.save("hints", v)
}

func (d *desk) hintRowCount() int { return len(hintItems) }

func (d *desk) hintLines(w int) (out []line, at int) {
	active, hidden := d.activeHintIDs(), d.hiddenHintIDs()
	d.hintPick = max(0, min(len(active)+len(hidden)-1, d.hintPick))

	// 一個提示一個提示地折行，鍵名和說明才不會拆開
	prevHead := tr("清單預覽", "List preview")
	var prevLines []line
	if d.hub.conf.Hints != nil && len(*d.hub.conf.Hints) == 0 {
		prevLines = wrap(line{{text: fmt.Sprintf(tr("（全部隱藏；已複製等訊息與 %s 仍可用）", "(hidden; notices and %s still work)"), d.label("?")), ink: inkFaint}}, w)
	} else {
		hs, hGap, dropped := d.fitHints(d.deskHints(false, false), d.hub.conf.Hints)
		if dropped > 0 {
			prevHead = fmt.Sprintf(tr("清單預覽（目前視窗放不下，會省略 %d 項）", "List preview (%d omitted at this width)"), dropped)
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
	if d.mouse.drag == nil {
		d.hintRoom = 0
	}
	d.hintRoom = max(d.hintRoom, len(prevLines))
	out = append(out, line{{text: prevHead, ink: inkTitle, bold: true}})
	out = append(out, prevLines...)
	out = append(out, make([]line, d.hintRoom-len(prevLines))...)

	keyW := 8
	nameW := max(6, w-6-keyW-2)

	out = append(out, nil, line{{text: tr("顯示中（依序）", "Shown (in order)"), ink: inkTitle, bold: true}, {text: tr("   拖曳或 ←→ 調順序  Enter 關閉", "   drag or ←→ to reorder  Enter hide"), ink: inkFaint}})
	if len(active) == 0 {
		out = append(out, line{{text: tr("  （目前沒有顯示任何提示）", "  (none shown)"), ink: inkFaint}})
	}
	for i, id := range active {
		h, _ := hintByID(id)
		if i == d.hintPick {
			at = len(out)
		}
		rk := hintKey + strconv.Itoa(i)
		out = append(out, line{
			{text: "↕ " + padRight(fmt.Sprintf("#%d", i+1), 4) + padRight(trim(tr(h.zh, h.en), nameW), nameW) + "  ", ink: inkBody, key: rk},
			{text: padRight(trim(d.label(h.key), keyW), keyW), ink: inkDim, key: rk},
		})
	}

	out = append(out, nil, line{{text: tr("未顯示", "Hidden"), ink: inkTitle, bold: true}, {text: tr("   拖上去或 Enter 開啟", "   drag up or Enter to show"), ink: inkFaint}})
	if len(hidden) == 0 {
		out = append(out, line{{text: padRight(tr("  （拖到這裡就不顯示）", "  (drop here to hide)"), w), ink: inkFaint, key: hintKey + strconv.Itoa(len(active))}})
	}
	for j, id := range hidden {
		h, _ := hintByID(id)
		if len(active)+j == d.hintPick {
			at = len(out)
		}
		rk := hintKey + strconv.Itoa(len(active)+j)
		out = append(out, line{
			{text: "↕ " + padRight("—", 4) + padRight(trim(tr(h.zh, h.en), nameW), nameW) + "  ", ink: inkFaint, key: rk},
			{text: padRight(trim(d.label(h.key), keyW), keyW), ink: inkFaint, key: rk},
		})
	}
	return out, at
}

// hintDrag 是拖第 row 項：拖到哪一列就排到哪裡，跨過「未顯示」就是開關
func (d *desk) hintDrag(row string) func(x, y int) {
	from, _ := strconv.Atoi(row)
	ids := append(d.activeHintIDs(), d.hiddenHintIDs()...)
	if from >= len(ids) { // 「拖到這裡」那一列
		return func(_, _ int) {}
	}
	id := ids[from]
	return func(_, y int) {
		d.follow = false
		if top := d.sky.rows + 3; y <= top { // 拖到上下緣，沒列出的跟著捲出來
			d.scroll--
		} else if y >= top+d.rows()-1 {
			d.scroll++
		}
		to, off := from, math.MaxInt // 移得快會跳過幾列，停在空白處就算最近的那一列；off 是在它下面幾列
		for _, s := range d.mouse.spots {
			if row, ok := strings.CutPrefix(s.key, hintKey); ok && max(y-s.y0, s.y0-y) < max(off, -off) {
				off = y - s.y0
				to, _ = strconv.Atoi(row)
			}
		}
		active := d.activeHintIDs()
		n, at := len(active), slices.Index(active, id)
		if at < 0 && (to == n-1 && off > 0 || n == 0 && to == 0 && off < -1) { // 最後一項下面，或一項都沒顯示時「未顯示」的上面
			to, n = n, n+1
		}
		if to == at || to >= n && at < 0 {
			return
		}
		if at >= 0 {
			active = slices.Delete(active, at, at+1)
		}
		if to < n {
			active = slices.Insert(active, to, id)
		}
		d.saveHints(active)
		d.hintPick = slices.Index(append(active, d.hiddenHintIDs()...), id)
	}
}

func (d *desk) hintPress(key string) tea.Cmd {
	d.follow = true
	active, hidden := d.activeHintIDs(), d.hiddenHintIDs()
	moveActive := func(idx, delta int) {
		to := idx + delta
		if idx < 0 || idx >= len(active) || to < 0 || to >= len(active) {
			return
		}
		active[idx], active[to] = active[to], active[idx]
		d.saveHints(active)
		d.hintPick = to
	}
	if rest, ok := strings.CutPrefix(key, hintKey); ok {
		d.follow = false
		d.hintPick, _ = strconv.Atoi(rest)
		key = "enter"
	} else if at := d.hintPick; scrolled(&at, key, d.rows()) {
		d.hintPick = max(0, min(len(active)+len(hidden)-1, at))
		return nil
	}
	switch key {
	case "esc", "q", ",":
		d.mode, d.scroll, d.follow, d.dirty = atSettings, 0, true, true
		d.sheet, d.pick = 0, d.arrangeAt()
		return nil
	}
	if idx := d.hintPick; idx < len(active) {
		switch key {
		case "left", "h", "shift+up", "[":
			moveActive(idx, -1)
		case "right", "l", "shift+down", "]":
			moveActive(idx, 1)
		case "enter", "space":
			active = slices.Delete(active, idx, idx+1)
			d.saveHints(active)
			if len(active) > 0 && d.hintPick >= len(active) {
				d.hintPick = len(active) - 1
			}
		}
		return nil
	}
	if j := d.hintPick - len(active); j < len(hidden) && (key == "enter" || key == "space") {
		d.saveHints(append(active, hidden[j]))
		if j < len(hidden)-1 {
			d.hintPick++ // 留在下一筆未顯示項，連按不會倒退或跨區
		}
	}
	return nil
}

func (d *desk) settingPress(key string) tea.Cmd {
	d.follow = true
	switch key {
	case "]", "tab":
		d.openSheet(d.sheet + 1)
		return nil
	case "[", "shift+tab":
		d.openSheet(d.sheet - 1)
		return nil
	case "esc", "q", ",":
		d.turn(atList)
		return nil
	}
	if rest, ok := strings.CutPrefix(key, settingKey); ok {
		if tab, ok := strings.CutPrefix(rest, "tab:"); ok {
			i, _ := strconv.Atoi(tab)
			d.openSheet(i)
			return nil
		}
		row, opt, hasOpt := strings.Cut(rest, ":")
		d.pick, _ = strconv.Atoi(row)
		d.follow = false
		if hasOpt {
			j, _ := strconv.Atoi(opt)
			if s := d.settingAt(d.pick); s != nil && j >= 0 && j < len(s.options) {
				return s.choose(j)
			}
			return nil
		}
		key = "enter"
	} else if at := d.pick; scrolled(&at, key, d.rows()) {
		d.pick = max(0, min(d.settingCount()-1, at))
		return nil
	}
	s := d.settingAt(d.pick)
	if s == nil {
		return nil
	}
	if len(s.options) > 0 {
		switch key {
		case "left", "h":
			return s.choose(max(0, s.picked-1))
		case "right", "l":
			return s.choose(min(len(s.options)-1, s.picked+1))
		case "enter", "space":
			return s.choose((s.picked + 1) % len(s.options))
		}
		return nil
	}
	if (key == "enter" || key == "space") && s.do != nil {
		return s.do()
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
