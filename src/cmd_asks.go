package src

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
)

const (
	askShown = 300 // 列出最新幾段。很久沒出現的說法加了也用不到
	askLeast = 3   // 一條規則至少要在幾天標對。同一批工作的結尾常常一個樣，所以算天數，不算段數
)

// asks 給補「在等你回」規則的 AI 用。不給檔案就列出最近的對話怎麼結尾，讓它看完記下哪幾段在等人；
// 給了就套用檔案裡的規則，和它記的比對，列出標錯和漏標的。更早的對話它沒看過，標法變了的也列出來，看規則用在別的對話準不準
func asks(home, file string, out io.Writer) error {
	hub := NewHub(home)
	defer hub.Close()
	if hub.err != nil {
		return hub.err
	}
	hub.load(exportSessions, true) // 畫面靠背景查詢補上新對話，這裡沒有
	d := newDesk(hub)
	d.only = ""
	d.unnamed = true
	d.expand()
	if note := hub.unreadNote(""); note != "" {
		fmt.Fprintln(os.Stderr, "aise:", note)
	}
	batch := d.pending
	d.pending = nil
	jobs, stored := d.jobs(batch)
	d.answers(batch, readReplies(jobs, stored))
	convos := slices.DeleteFunc(slices.Clone(d.convos), func(c *convo) bool {
		return c.s.Auto || c.s.Running || c.reply.state != replyDone // 開著的可能就是正在討論規則的那段
	})
	shown := convos[:min(askShown, len(convos))]
	show := func(c *convo, ask string, end bool) {
		fmt.Fprintf(out, "\n%s %s", askID(c), askDay(c))
		if ask != "" {
			fmt.Fprint(out, " ? ", ask)
		}
		fmt.Fprintln(out)
		if end {
			for _, l := range closing(c.reply.text, askLines) {
				fmt.Fprintln(out, "  ", strings.TrimSpace(l))
			}
		}
	}
	if file == "" {
		fmt.Fprintln(out, tr("每段先列編號和日期，「?」後面是現在標出來的那句，沒有「?」的是沒標；接著是結尾", "Each session starts with its ID and day. \"?\" is followed by the sentence marked now; the rest are not marked. The ending follows"))
		for _, c := range shown {
			show(c, c.reply.ask, true)
		}
		return nil
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var more struct{ Add, Ignore, Waiting []string }
	if err := json.Unmarshal(b, &more); err != nil {
		return err
	}
	if bad := compileAskRules(askConfig{Add: more.Add, Ignore: more.Ignore}).bad; len(bad) > 0 {
		return errors.New(tr("語法錯誤：", "invalid: ") + strings.Join(bad, "  "))
	}
	waiting := map[*convo]bool{}
	for _, id := range more.Waiting {
		i := slices.IndexFunc(convos, func(c *convo) bool { return askID(c) == id })
		if i < 0 {
			return errors.New(tr("沒有這個編號：", "no such ID: ") + id)
		}
		waiting[convos[i]] = true
	}
	now := hub.conf.Ask
	with := func(add, ignore []string) []string {
		rules := compileAskRules(askConfig{Add: slices.Concat(now.Add, add), Ignore: slices.Concat(now.Ignore, ignore)})
		asks := make([]string, len(convos))
		parallel(len(convos), func(i int) { asks[i] = rules.question(convos[i].reply.text) })
		return asks
	}
	next := with(more.Add, more.Ignore)
	days := func(kind, rule string, right func(i int, c *convo) bool) {
		seen := map[string]bool{}
		for i, c := range shown {
			if right(i, c) {
				seen[askDay(c)] = true
			}
		}
		fmt.Fprintf(out, tr("%d 天標對  %s %s\n", "right on %d days  %s %s\n"), len(seen), kind, rule)
		if len(seen) < askLeast {
			fmt.Fprintf(out, tr("  不到 %d 天，和同類的合成一條，不然就拿掉\n", "  fewer than %d: merge it with a rule of the same kind, or drop it\n"), askLeast)
		}
	}
	for _, rule := range more.Add {
		alone, re := with([]string{rule}, more.Ignore), compileAskRules(askConfig{Add: []string{rule}}).add
		days("add", rule, func(i int, c *convo) bool {
			return waiting[c] && matchAny(re, alone[i], strings.TrimSpace(emphasis.Replace(alone[i])))
		})
	}
	for i, rule := range more.Ignore {
		without := with(more.Add, slices.Delete(slices.Clone(more.Ignore), i, i+1))
		days("ignore", rule, func(i int, c *convo) bool { return !waiting[c] && next[i] == "" && without[i] != "" })
	}
	var wrong, missed, older []int
	wasWrong, wasMissed := 0, 0
	for i, c := range convos {
		switch was := c.reply.ask != ""; {
		case i >= len(shown):
			if was != (next[i] != "") {
				older = append(older, i)
			}
			continue
		case was && !waiting[c]:
			wasWrong++
		case !was && waiting[c]:
			wasMissed++
		}
		if marked := next[i] != ""; marked && !waiting[c] {
			wrong = append(wrong, i)
		} else if !marked && waiting[c] {
			missed = append(missed, i)
		}
	}
	fmt.Fprintf(out, tr("\n== 標錯 %d 段，原本 %d\n", "\n== %d wrongly marked, was %d\n"), len(wrong), wasWrong)
	for _, i := range wrong {
		show(convos[i], next[i], false)
	}
	fmt.Fprintf(out, tr("\n== 漏標 %d 段，原本 %d\n", "\n== %d missed, was %d\n"), len(missed), wasMissed)
	for _, i := range missed {
		show(convos[i], "", true)
	}
	if len(older) > 0 {
		fmt.Fprintf(out, tr("\n== 更早的對話有 %d 段標法變了，看對不對。沒有「?」的是標記拿掉了\n", "\n== %d earlier sessions change; check them. Those without \"?\" lose their mark\n"), len(older))
		for _, i := range older {
			show(convos[i], next[i], true)
		}
	}
	return nil
}

func askDay(c *convo) string { return c.when.Local().Format("2006-01-02") }

// 只取尾巴：codex 的編號開頭是時間，同時開的會一樣
func askID(c *convo) string { return c.s.ID[max(0, len(c.s.ID)-8):] }
