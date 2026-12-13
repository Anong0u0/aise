package src

import (
	"fmt"
	"os/exec"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const refreshCooldown = 2 * time.Second

// 回焦只排一次。冷卻、輸入或拖曳結束後，仍在前景才重讀。
func (d *desk) refreshOnFocus() tea.Cmd {
	if !d.refreshPending || d.blurred || d.refreshTimer || d.leaving || d.quitting ||
		d.mode != atList || d.todo != 0 || d.mouse.held {
		return nil
	}
	if wait := refreshCooldown - time.Since(d.lastReload); wait > 0 {
		d.refreshTimer = true
		return tea.Tick(wait, func(time.Time) tea.Msg { return refreshMsg{} })
	}
	return d.refresh(false)
}

func (d *desk) refresh(manual bool) tea.Cmd {
	if manual {
		d.told = ""
	}
	d.reread()
	d.startSweep()
	// ACP 需要另開各工具的程序，快速切換時只讀它們的本機快取。
	if manual || time.Since(d.lastAsk) >= 30*time.Second {
		return tea.Batch(d.fetch(), d.ask(""))
	}
	return d.fetch()
}

// reread 保留同一段的閱讀位置。重建作息圖後，靠對話和日期找回原來的那一條。
func (d *desk) reread() {
	cur, tops, view := d.cur, d.tops, d.view
	d.reload(d.scope(), "")
	if cur == nil || d.cur == nil || cur.s.Key() != d.cur.s.Key() {
		d.list = listView{}
		return
	}
	d.tops = tops
	d.view.loose, d.view.column, d.view.held = view.loose, view.column, view.held
	if view.on != nil && view.on.c == cur {
		d.view.on = &bar{c: d.cur, day: view.on.day}
	}
}

// ask 在背景向 ACP 的工具問有沒有新的對話；only 是只問那一家，空的是每家都問
func (d *desk) ask(only string) tea.Cmd {
	if only == "" {
		d.lastAsk = time.Now()
	}
	var cmds []tea.Cmd
	for _, t := range d.hub.tools {
		if t, ok := t.(*acpTool); ok && (only == "" || t.cli == only) && !d.asking[t.cli] {
			d.asking[t.cli] = true
			cmds = append(cmds, func() tea.Msg {
				changed, err := t.ask()
				return askedMsg{t.cli, changed, err}
			})
		}
	}
	return tea.Batch(cmds...)
}

// asked 有新的才重排清單；正在看的那段留在原地
func (d *desk) asked(msg askedMsg) tea.Cmd {
	delete(d.asking, msg.tool)
	if msg.err != nil && msg.err != errNoTool && msg.err != errNoList {
		d.note, d.dirty = fmt.Sprintf(tr("%s 的對話沒有更新：%v", "Couldn't update %s sessions: %v"), msg.tool, msg.err), true
	}
	if !msg.changed {
		return nil
	}
	d.reread()
	return d.fetch()
}

func (d *desk) named() tea.Cmd {
	d.mode = atList
	if d.deleting[d.target.Key()] {
		d.note = tr("這段正在刪除", "This session is being deleted")
		return nil
	}
	name := strings.Join(strings.Fields(d.field.Value()), " ")
	if err := d.hub.Rename(d.target, name); err != nil {
		d.note = tr("命名失敗：", "Couldn't rename: ") + err.Error()
		return nil
	}
	d.reload(d.scope(), d.target.Key())
	if d.note = tr("已命名：", "Renamed: ") + name; name == "" {
		d.note = tr("已拿掉名字", "Name removed")
	}
	return d.fetch()
}

func (d *desk) confirmed(todo rune) tea.Cmd {
	s := d.target
	switch todo {
	case 'D':
		if d.deleting == nil {
			d.deleting = map[string]bool{}
		}
		d.deleting[s.Key()] = true
		d.note = tr("刪除中…", "Deleting…")
		return func() tea.Msg { return deletedMsg{s, d.hub.remove(s)} }
	case 'I':
		if err := d.hub.Ignore(s.Key()); err != nil {
			d.note = tr("忽略失敗：", "Couldn't ignore: ") + err.Error()
			return nil
		}
		d.reload(d.scope(), "")
		d.note = tr("已忽略，之後不再列出", "Ignored. It won't be listed again")
		return d.fetch()
	case 'd':
		name := d.hub.DisplayName(s)
		if err := d.hub.Rename(s, ""); err != nil {
			d.note = tr("拿掉名字失敗：", "Couldn't remove the name: ") + err.Error()
			return nil
		}
		d.gather("")
		d.note = tr("已拿掉名字：", "Name removed: ") + name
		return d.fetch()
	}
	return d.resume(s)
}

func (d *desk) deleted(msg deletedMsg) tea.Cmd {
	delete(d.deleting, msg.s.Key())
	if msg.err != nil {
		d.quitting, d.note, d.dirty = false, tr("刪除失敗：", "Couldn't delete: ")+msg.err.Error(), true
		return nil
	}
	err := d.hub.Forget(msg.s.Key())
	d.reload(d.scope(), "")
	if d.note = tr("已刪除", "Deleted"); err != nil {
		d.quitting = false
		d.note += tr("，清理名稱失敗：", ", but couldn't clear its name: ") + err.Error()
	}
	if d.target.Key() == msg.s.Key() {
		d.askYes = false
		if d.todo = 0; d.mode == naming {
			d.mode = atList
		}
	}
	if d.quitting && len(d.deleting) == 0 {
		return tea.Quit
	}
	return d.fetch()
}

// quit 等刪除做完才離開，免得只刪一半
func (d *desk) quit() tea.Cmd {
	if len(d.deleting) > 0 {
		d.quitting = true
		return nil
	}
	return tea.Quit
}

// open 接續選中的那段
func (d *desk) open() tea.Cmd {
	s := d.cur.s
	if d.deleting[s.Key()] {
		d.note = tr("這段正在刪除", "This session is being deleted")
		return nil
	}
	return d.start(s)
}

// start 開起來；還開著的先問
func (d *desk) start(s Session) tea.Cmd {
	if s.Running {
		d.target, d.todo, d.askYes = s, 'e', false
		return nil
	}
	return d.resume(s)
}

func (d *desk) resume(s Session) tea.Cmd {
	argv := d.hub.resumeArgv(s)
	cmd := exec.Command(argv[0], argv[1:]...)
	if err := prepareCmd(cmd); err != nil {
		d.note = fmt.Sprintf(tr("接續失敗：%v", "Couldn't resume: %v"), err)
		return nil
	}
	cmd.Env = withEnv(s.Env)
	if cmd.Dir = s.Cwd; s.Cwd == "" { // agy 早期沒有 workspace 的對話
		cmd.Dir = d.hub.home
	}
	return d.leave(cmd, func(err error) tea.Msg { return resumedMsg{s.Key(), err} })
}

// leave 把終端機交給 cmd。先關掉滑鼠回報，等路上的都收完再交，不然會變成打進對方輸入框的亂碼
func (d *desk) leave(cmd *exec.Cmd, back func(error) tea.Msg) tea.Cmd {
	d.leaving = true
	return tea.Tick(80*time.Millisecond, func(time.Time) tea.Msg { return leaveMsg{cmd, back} })
}
