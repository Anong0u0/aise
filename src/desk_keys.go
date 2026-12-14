package src

import (
	"fmt"
	"math"
	"os/exec"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

func (d *desk) Init() tea.Cmd { return tea.Batch(d.fetch(), nextMinute(), d.ask("")) }

type (
	frameMsg   struct{}
	minuteMsg  struct{}
	refreshMsg struct{}
	resumedMsg struct {
		key string
		err error
	}
	askedMsg struct {
		tool    string
		changed bool
		err     error
	}
	relocatedMsg struct{ key, was, at string }
	leaveMsg     struct {
		cmd  *exec.Cmd
		back func(error) tea.Msg
	}
	deletedMsg struct {
		s   Session
		err error
	}
)

func nextMinute() tea.Cmd {
	return tea.Tick(time.Until(time.Now().Truncate(time.Minute).Add(time.Minute)), func(time.Time) tea.Msg { return minuteMsg{} })
}

const restAfter = 2 * time.Minute // 這麼久沒按鍵，天空就停下來

// moving 是換段、開合這些有頭有尾的動畫；其餘時候只有天空在飄
func (d *desk) moving() bool {
	h, v := d.sun.at(d.t)
	return d.t < d.sweepUntil || d.t < 1.6 || d.t-d.movedAt < 1.7 || d.t-d.turnedAt < 1.2 || math.Abs(v) > .02 || math.Abs(h-d.sun.to) > .02
}

// schedule 排下一張畫面。打字時天空停著，輸入法的候選字才不會跟著游標閃
func (d *desk) schedule() tea.Cmd {
	if d.ticking || d.w == 0 {
		return nil
	}
	wait := time.Second / 30
	if !d.moving() {
		if d.blurred || d.mode.typing() || d.mode == binding || time.Since(d.touched) > restAfter {
			return nil
		}
		wait = time.Second / 18
	}
	d.ticking = true
	if time.Since(d.last) > wait { // 停過再動：從這一刻接著走
		d.last = time.Now()
	}
	return tea.Tick(wait, func(time.Time) tea.Msg { return frameMsg{} })
}

func (d *desk) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := d.handle(msg)
	return d, tea.Batch(cmd, d.refreshOnFocus(), d.schedule())
}

func (d *desk) handle(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case frameMsg:
		now := time.Now()
		d.t += min(.25, now.Sub(d.last).Seconds())
		d.last, d.ticking = now, false
	case minuteMsg:
		if d.setNow(time.Now()); d.showingNow() {
			d.shine()
		}
		return nextMinute()
	case tea.WindowSizeMsg:
		if d.w == msg.Width && d.h == msg.Height {
			return nil
		}
		first := d.w == 0
		d.resize(msg.Width, msg.Height)
		if !first { // 縮放途中的畫面可能讓 tmux 的捲動範圍停在舊高度，先還原再重畫
			return tea.Sequence(tea.Raw("\x1b[r"), tea.ClearScreen)
		}
	case refreshMsg:
		d.refreshTimer = false
	case tea.FocusMsg:
		if d.blurred {
			d.refreshPending = true
		}
		d.blurred, d.touched = false, time.Now()
	case tea.BlurMsg:
		d.blurred, d.sweepUntil = true, 0
	case repliesMsg:
		if msg.generation != d.generation {
			return nil
		}
		tops, view := d.tops, d.view
		d.answers(msg.convos, msg.stored)
		if cur := d.cur; d.searching() {
			if d.search(d.query); d.cur == cur {
				d.tops, d.view = tops, view
			}
		}
		return d.fetch()
	case relocatedMsg:
		if msg.at != "" && d.mode == placing && d.target.Key() == msg.key && d.field.Value() == msg.was { // 改過就不動
			d.field.SetValue(shortPath(msg.at))
			d.dirty = true
		}
	case leaveMsg:
		return tea.ExecProcess(msg.cmd, msg.back)
	case resumedMsg:
		d.leaving, d.blurred, d.focus, d.list = false, false, onList, listView{}
		d.reload(d.scope(), msg.key)
		d.startSweep()
		d.touched, d.note = d.last, tr("已回到清單", "Back to the list")
		if d.cur != nil && d.cur.s.Key() == msg.key {
			d.note += fmt.Sprintf(tr("，按 %s 可以命名這一段", ", press %s to name this session"), d.label("n"))
		}
		if msg.err != nil {
			d.note = fmt.Sprintf(tr("接續結束（%v）", "Session ended (%v)"), msg.err)
		}
		tool, _, _ := strings.Cut(msg.key, ":")
		return tea.Batch(d.fetch(), d.ask(tool))
	case askedMsg:
		return d.asked(msg)
	case deletedMsg:
		return d.deleted(msg)
	case addedMsg:
		return d.added(msg)
	case tea.PasteMsg:
		if d.mode.typing() {
			d.field.insert(msg.Content)
			return d.typed()
		}
	case tea.KeyPressMsg:
		d.touched, d.mouse.over = time.Now(), false
		key := msg.String()
		if d.todo == 0 && !d.mode.typing() && d.mode != binding {
			key = d.hub.conf.Keys.means(key)
		}
		return d.press(key, msg)
	case tea.MouseMotionMsg:
		if d.touched, d.dirty = time.Now(), true; d.mouse.held {
			d.dragged(msg.Mouse())
		}
	case tea.MouseClickMsg:
		d.touched = time.Now()
		return d.pressed(msg.Mouse())
	case tea.MouseReleaseMsg:
		return d.released(msg.Mouse())
	case tea.MouseWheelMsg:
		d.touched = time.Now()
		d.wheel(msg.Mouse())
	}
	return nil
}

// press 做一個鍵的事，按鍵盤和點畫面都走這裡；k 只有打字時用
func (d *desk) press(key string, k tea.KeyPressMsg) tea.Cmd {
	d.note, d.dirty, d.picked = "", true, picked{}
	if d.quitting || d.leaving {
		return nil
	}
	if key == "ctrl+c" {
		return d.quit()
	}
	if todo := d.todo; todo != 0 {
		switch key {
		case "left", "h":
			d.askYes = true
		case "right", "l":
			d.askYes = false
		case "tab", "shift+tab":
			d.askYes = !d.askYes
		case "y", "Y":
			d.todo, d.askYes = 0, false
			return d.confirmed(todo)
		case "enter", "space":
			yes := d.askYes
			d.todo, d.askYes = 0, false
			if yes {
				return d.confirmed(todo)
			}
		case "n", "N", "esc":
			d.todo, d.askYes = 0, false
		}
		return nil
	}
	if key == toggleSky {
		d.toggleSkyNow()
		return nil
	}
	if key == cycleScope && d.searching() {
		d.list = listView{}
		d.findScoped, d.findScope = true, (d.scope()+1)%3
		d.expand()
		return d.fetch()
	}
	switch d.mode {
	case finding, naming, placing, filling:
		return d.typing(key, k)
	case binding:
		d.bind(key)
		return nil
	case atSettings:
		return d.settingPress(key)
	case atHints:
		return d.hintPress(key)
	case atHelp:
		switch key {
		case "enter", "left", "h", "right", "l", "space", "esc", "q", "?":
			d.turn(atList)
		default:
			scrolled(&d.scroll, key, d.rows())
		}
		return nil
	}
	if r, _ := utf8.DecodeRuneInString(k.Text); r >= 0x80 && unicode.IsLetter(r) { // 中文沒有拿來當按鍵，打了就是要找
		d.startFinding()
		return d.typing(key, k)
	}
	if name, ok := strings.CutPrefix(key, toFold); ok {
		d.pin()
		if d.fold(name); !d.charting() { // 作息圖開著時，回清單就是回作息圖，會看不到收起來的結果
			d.focusOn(onList)
		}
		return nil
	}
	if key == toTalk || key == toPast {
		if d.focusOn(onTalk); key == toPast {
			d.focusOn(onPast)
		}
		return nil
	}
	if d.focus != onList {
		switch key {
		case "left", "h":
			d.focusOn(d.focus - 1)
		case "right", "l":
			d.focusOn(min(onPast, d.focus+1))
		case "space", "esc", "q":
			d.focusOn(onList)
		case "enter":
			if !d.hasSelection() {
				return nil
			}
			return d.open()
		default:
			v := &d.tops[d.focus]
			if scrolled(&v.top, key, d.rows()) {
				v.set = true
				return nil
			}
			return d.command(key)
		}
		return nil
	}
	return d.command(key)
}

// scrolled 照按鍵捲 top，不是捲動的鍵就回 false。捲過頭的畫的時候會收回來
func scrolled(top *int, key string, rows int) bool {
	page := max(1, rows-2)
	switch key {
	case "up", "k":
		*top--
	case "down", "j":
		*top++
	case "pgup":
		*top -= page
	case "pgdown":
		*top += page
	case "home", "g":
		*top = 0
	case "end", "G":
		*top = math.MaxInt / 2
	default:
		return false
	}
	return true
}

func (d *desk) command(key string) tea.Cmd {
	if slices.Contains([]string{"t", "u", "a", "p", "esc"}, key) { // 清單重排，回到選中的那段
		d.list = listView{}
	}
	switch key {
	case "q":
		return d.quit()
	case "esc":
		switch {
		case d.query != "":
			d.swap(func() { d.search("") })
			return d.fetch()
		case d.chartShown():
			d.toggleChart()
		case d.peeking():
			d.tops = [3]offset{}
		default:
			return d.quit()
		}
	case "?":
		d.turn(atHelp)
	case ",":
		d.openSettings()
	case "/":
		d.startFinding()
	case "tab":
		if d.cur != nil {
			d.toggleChart()
		}
	case "v":
		if d.chartShown() {
			d.alone = !d.alone
			d.remember()
		}
	case "t":
		d.only = d.nextTool()
		d.remember()
		d.gather("")
		return d.fetch()
	case "u":
		if d.searching() {
			next := namedSessions
			if d.scope() == namedSessions {
				next = manualSessions
			}
			d.findScoped, d.findScope = true, next
			d.expand()
			return d.fetch()
		}
		d.unnamed = !d.unnamed
		d.remember()
		d.expand()
		return d.fetch()
	case "a":
		if d.searching() {
			next := browseSessions
			if d.scope() == browseSessions {
				next = manualSessions
			}
			d.findScoped, d.findScope = true, next
			d.expand()
			return d.fetch()
		}
		if !d.unnamed {
			d.note = fmt.Sprintf(tr("先按 %s 列出未命名的，再按 %s 列出自動化的", "Press %s to list unnamed sessions first, then %s for automated ones"), d.label("u"), d.label("a"))
			return nil
		}
		d.auto = !d.auto
		d.remember()
		d.expand()
		return d.fetch()
	case "p":
		switch {
		case d.searching():
			d.note = tr("搜尋結果照對上的地方排，清掉搜尋再換", "Results are grouped by where they match. Clear the search first")
		case !d.chartShown():
			d.byProj = !d.byProj
			d.remember()
			d.regroup()
		}
	case "r":
		d.note = tr("已重讀", "Reloaded")
		return d.refresh(true)
	default:
		return d.act(key)
	}
	return nil
}

// 搜尋無結果時，作息圖仍列出全部對話，切進對話欄也保留圖上的選取。
func (d *desk) hasSelection() bool {
	return d.cur != nil && (len(d.found) > 0 || d.charting())
}

// act 是要先選中一段對話才能做的事
func (d *desk) act(key string) tea.Cmd {
	if !d.hasSelection() {
		return nil
	}
	s := d.cur.s
	if d.deleting[s.Key()] && slices.Contains([]string{"enter", "n", "d", "D", "I"}, key) {
		d.note = tr("這段正在刪除", "This session is being deleted")
		return nil
	}
	if g := d.foldedHere(); g != nil && !d.chartShown() && slices.Contains([]string{"enter", "space", "right", "l"}, key) {
		d.list = listView{}
		d.fold(g.name)
		return nil
	}
	switch key {
	case "enter":
		return d.open()
	case "i":
		d.note = tr("已複製 ID  ", "Copied ID  ") + oneLine(s.ID)
		return copyText(s.ID)
	case "n":
		d.mode, d.target = naming, s
		d.field.SetValue(d.hub.DisplayName(s))
		return nil
	case "d":
		if d.hub.DisplayName(s) == "" {
			d.note = tr("這段沒有名字", "This session has no name")
			return nil
		}
		d.target, d.todo, d.askYes = s, 'd', false
		return nil
	case "D":
		if _, ok := d.hub.tool(s.Tool).(remover); !ok {
			d.note = fmt.Sprintf(tr("%s 沒有提供刪除，按 %s 可以不再列出", "%s can't delete sessions. Press %s to stop listing it"), s.Tool, d.label("I"))
			return nil
		}
		if s.Running {
			d.note = tr("還開著，先關掉再刪", "Still open. Close it before deleting")
			return nil
		}
		d.target, d.todo, d.askYes = s, 'D', false
		return nil
	case "I":
		d.target, d.todo, d.askYes = s, 'I', false
		return nil
	case "space":
		d.focusOn(onTalk)
		return nil
	}
	if d.chartShown() {
		move := map[string]string{"up": "up", "k": "up", "down": "down", "j": "down", "left": "left", "h": "left", "right": "right", "l": "right",
			"pgup": "pgup", "pgdown": "pgdown", "home": "home", "g": "home", "end": "end", "G": "end"}[key]
		if move != "" {
			d.walk(move)
		}
		return nil
	}
	order := d.steps()
	if len(order) == 0 {
		return nil
	}
	i, last := slices.Index(order, d.cur), len(order)-1
	page := max(5, d.h/4)
	switch key {
	case "left", "h":
		for _, g := range d.groups {
			if !d.searching() && !g.folded && slices.Contains(g.convos, d.cur) {
				d.list = listView{}
				d.fold(g.name)
			}
		}
		return nil
	case "right", "l":
		if d.focusOn(onTalk); d.searching() {
			d.focusOn(max(onTalk, d.columnOf(d.matched(d.cur).tag))) // 直接到對上的那一欄
		}
		return nil
	case "up", "k":
		i--
	case "down", "j":
		i++
	case "pgup":
		i -= page
	case "pgdown":
		i += page
	case "home", "g":
		i = 0
	case "end", "G":
		i = last
	case "[", "]":
		at, before, after := 0, 0, i // 每組的第一段：目前這段之前最近的、之後最近的
		for _, g := range d.groups {
			if at < i {
				before = at
			} else if at > i && after == i {
				after = at
			}
			if at++; !g.folded {
				at += len(g.convos) - 1
			}
		}
		if i = after; key == "[" {
			i = before
		}
	default:
		return nil
	}
	d.list = listView{}
	d.choose(order[max(0, min(last, i))])
	return nil
}

// toolChoices 是可選的工具清單（空字串代表全部）；一段都沒有的 ACP 工具不算
func (d *desk) toolChoices() []string {
	names := []string{""}
	for _, t := range d.hub.tools {
		if a, ok := t.(*acpTool); !ok || a.count() > 0 {
			names = append(names, t.name())
		}
	}
	return names
}

func (d *desk) nextTool() string {
	names := d.toolChoices()
	return names[(slices.Index(names, d.only)+1)%len(names)]
}

// toggleChart 換清單和作息圖。找東西時只是換個方式看結果，不記下來
func (d *desk) toggleChart() {
	d.swap(func() {
		shown := d.chartShown()
		if d.focus = onList; d.searching() {
			d.chartFound = !shown
		} else {
			d.inChart = !shown
			d.remember()
		}
	})
	d.view = chartView{top: d.view.top}
}

func (d *desk) startFinding() {
	d.swap(func() {
		d.mode, d.focus, d.chartFound = finding, onList, false
		d.field.SetValue(d.query)
	})
}

// stopFinding 不再打字，結果留著
func (d *desk) stopFinding() { d.swap(func() { d.mode = atList }) }

// typing 是打字找、命名、填資料夾、填設定。找的時候上下鍵、翻頁鍵結束打字，直接換一段
func (d *desk) typing(key string, k tea.KeyPressMsg) tea.Cmd {
	switch key {
	case "esc":
		switch d.mode {
		case finding:
			d.swap(func() {
				d.search("")
				d.mode = atList
			})
			return d.fetch()
		case filling:
			d.mode = atSettings
		default:
			d.mode = atList
		}
	case "enter":
		switch d.mode {
		case naming:
			return d.named()
		case placing:
			return d.placed()
		case filling:
			return d.filled()
		}
		d.stopFinding()
	case "up", "down", "pgup", "pgdown":
		if d.mode == finding {
			d.stopFinding()
			return d.act(key)
		}
	default:
		if d.field.edit(k) {
			return d.typed()
		}
	}
	return nil
}

// typed 是打字框的字變了。找的時候停在最上面那筆，最可能的就在那裡
func (d *desk) typed() tea.Cmd {
	if d.dirty = true; d.mode != finding {
		return nil
	}
	d.list = listView{}
	d.search(d.field.Value())
	if order := d.order(); d.searching() && len(order) > 0 {
		d.choose(order[0])
	}
	return d.fetch()
}
