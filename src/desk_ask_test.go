package src

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestQuestionMultiLang(t *testing.T) {
	cases := []struct {
		name  string
		reply string
		want  string
	}{
		{"en question", "I fixed v2.3.0 and tests pass. Want me to push it?", "Want me to push it?"},
		{"en confirm", "Summary is ready. Please confirm before I proceed.", "Please confirm before I proceed."},
		{"en pick", "Two options above. Pick an option.", "Pick an option."},
		{"en reply with", "Ready to run. Reply with 1 or 2.", "Reply with 1 or 2."},
		{"codex plan", "<proposed_plan>\n# 改法\n- 先改後端\n</proposed_plan>", "計畫等你同意"},
		{"en greet ignored", "Hi! How can I help you today?", ""},
		{"en greet work on", "What would you like to work on?", ""},
		{"en greet do in", "What would you like me to do in `demo`?", ""},
		{"en closing ignored", "Done! Anything else I can help with?", ""},
		{"en offer ignored", "Done. Let me know if anything breaks.", ""},
		{"en feel free ignored", "Feel free to let me know which option you prefer anytime.", ""},
		{"en code qmark ignored", "Updated ternary `a ? b : c` and https://example.com?q=1.", ""},
		{"en real how question", "The build failed on CI. How would you like to handle this?", "How would you like to handle this?"},
		{"en real do with", "What would you like me to do with the old files?", "What would you like me to do with the old files?"},
		{"en real do about", "What do you want to do about the migration?", "What do you want to do about the migration?"},
		{"en real do if", "What would you like me to do if auth fails?", "What would you like me to do if auth fails?"},
		{"en real shall we do", "What shall we do with the failed tests?", "What shall we do with the failed tests?"},
		{"en real what question", "What are we naming the new service?", "What are we naming the new service?"},
		{"en real reproduce question", "There are 3 errors left. How can I reproduce the timeout?", "How can I reproduce the timeout?"},
		{"en straight quote ignored", "The button now says \"Delete this file?\"", ""},
		{"en straight quote then question", "The button says \"Delete?\" now. Should I ship it?", "Should I ship it?"},
		{"en url trailing qmark", "Did you check https://example.com?", "Did you check https://example.com?"},
		{"en url paren qmark", "Did you check (https://example.com)?", "Did you check (https://example.com)?"},
		{"en confirm before greet", "Please confirm whether to deploy. Anything else I can help with?", "Please confirm whether to deploy."},
		{"en reply noun not cue", "I updated the reply with the new format. Done.", ""},
		{"en confirm before tag", "Please confirm before I proceed. (v2)", "Please confirm before I proceed."},
		{"en wait", "Both plans are above. Waiting for your decision.", "Waiting for your decision."},
		{"en wait for output ignored", "The proxy is waiting for your server to start.", ""},
		{"en function call ignored", "Your call to fetch now retries three times.", ""},
		{"en your call", "Your call: merge now or wait for CI.", "Your call: merge now or wait for CI."},
		{"en up to you", "It's up to you whether to ship today.", "It's up to you whether to ship today."},
		{"en if needed ignored", "Please reply if you need another version.", ""},

		{"zh-tw cue", "整理好了，請你確認後我再動工。", "整理好了，請你確認後我再動工。"},
		{"zh-cn cue", "整理好了，请你确认后我再动工。", "整理好了，请你确认后我再动工。"},
		{"zh-cn decide", "方案 A 和 B 都有取舍，由你决定。", "方案 A 和 B 都有取舍，由你决定。"},
		{"zh-cn please confirm", "请确认是否继续部署。", "请确认是否继续部署。"},
		{"zh-tw please choose", "請選擇方案 A 或 B。", "請選擇方案 A 或 B。"},
		{"zh need you", "這一步需要你授權。", "這一步需要你授權。"},
		{"zh wait for yours", "等待您的确认。", "等待您的确认。"},
		{"zh you first", "請你先確認方案。", "請你先確認方案。"},
		{"zh three things", "有需要你確認的三件事。", "有需要你確認的三件事。"},
		{"zh if any ignored", "如有問題請回覆。", ""},
		{"zh apply ignored", "會員申請核准後會寄通知信。", ""},
		{"zh invite ignored", "使用者邀請回覆功能已完成。", ""},
		{"zh not needed ignored", "這一步不需要你確認。", ""},
		{"zh code return ignored", "已改成返回我们定义的错误类型。", ""},
		{"zh real api question", "這個 API 要處理什麼？", "這個 API 要處理什麼？"},
		{"zh real button question", "你希望這個按鈕點擊後做什麼？", "你希望這個按鈕點擊後做什麼？"},
		{"zh url then question", "已部署到 https://example.com。要現在驗證嗎？", "要現在驗證嗎？"},
		{"zh-tw greet ignored", "今天想處理什麼？", ""},
		{"zh-cn greet ignored", "今天想处理什么？", ""},
		{"zh-tw offer ignored", "做完了，有需要再跟我說。", ""},
		{"zh quote qmark ignored", "這是引用的「為什麼？」本身不是在問你。", ""},

		{"jp period question", "この方針で進めてよろしいでしょうか。", "この方針で進めてよろしいでしょうか。"},
		{"jp url then question", "デプロイ先は https://example.com。これでよろしいでしょうか。", "これでよろしいでしょうか。"},
		{"jp choice period", "案Aと案Bのどちらにしますか。", "案Aと案Bのどちらにしますか。"},
		{"jp confirm", "変更案をまとめました。ご確認ください。", "ご確認ください。"},
		{"jp choose", "以下の3つからお選びください。", "以下の3つからお選びください。"},
		{"jp choose plain", "AかBを選んでください。", "AかBを選んでください。"},
		{"jp confirm plain", "方針を確認してください。", "方針を確認してください。"},
		{"jp if needed ignored", "必要があればご指示ください。", ""},
		{"jp anytime ignored", "いつでもご指示ください。", ""},
		{"jp wait", "修正完了です。次の指示をお待ちしています。", "次の指示をお待ちしています。"},
		{"jp closing ignored", "完了しました。他にお手伝いできることはありますか？", ""},
		{"jp offer ignored", "対応済みです。必要があればお知らせください。", ""},

		{"kr question", "이 방향으로 진행할까요?", "이 방향으로 진행할까요?"},
		{"kr confirm", "수정 내용을 정리했습니다. 확인해 주세요.", "확인해 주세요."},
		{"kr confirm before note", "확인해 주세요. 참고로 테스트는 통과했습니다.", "확인해 주세요."},
		{"kr choose", "아래 옵션 중 하나를 선택해 주세요.", "아래 옵션 중 하나를 선택해 주세요."},
		{"kr wait", "배포 준비가 끝났습니다. 답변을 기다리고 있습니다.", "답변을 기다리고 있습니다."},
		{"kr because ignored", "캐시를 쓰니까.", ""},
		{"kr statement ignored", "실행하면 오류가 나요.", ""},
		{"kr plain question", "이대로 배포해도 되나요.", "이대로 배포해도 되나요."},
		{"kr closing ignored", "완료했습니다. 더 도와드릴 것이 있을까요?", ""},
		{"kr offer ignored", "반영했습니다. 필요하시면 말씀해 주세요.", ""},
	}
	for _, tc := range cases {
		if got := question(tc.reply); got != tc.want {
			t.Errorf("%s: question(%q) = %q, want %q", tc.name, tc.reply, got, tc.want)
		}
	}
}

func TestAskCustomRules(t *testing.T) {
	rules := compileAskRules(askConfig{
		Add:    []string{`說\s*go\b`, `由你裁定`, `[unclosed`, `(?<!bad)lookbehind`},
		Ignore: []string{"純屬範例", "</proposed_plan>"},
	})
	if len(rules.bad) != 2 {
		t.Fatalf("bad = %v, want 2 invalid regexes", rules.bad)
	}
	if got := rules.question("準備好了，要做就說 go。"); got != "準備好了，要做就說 go。" {
		t.Errorf("custom add missed: %q", got)
	}
	if got := rules.question("這題由你裁定。"); got != "這題由你裁定。" {
		t.Errorf("custom add 2 missed: %q", got)
	}
	if got := rules.question("要做就說 go。\n一。\n二。\n三。\n四。"); got != "要做就說 go。" {
		t.Errorf("自訂規則沒看到前面幾行：%q", got)
	}
	if got := rules.question("請你確認。\n一。\n二。\n三。"); got != "" {
		t.Errorf("內建規則不該看到前面幾行：%q", got)
	}
	if got := rules.question("這句純屬範例，要不要繼續？"); got != "" {
		t.Errorf("custom ignore failed: %q", got)
	}
	if got := rules.question("<proposed_plan>\n- 改後端\n</proposed_plan>"); got != "" {
		t.Errorf("自訂排除計畫無效：%q", got)
	}
	if got := rules.question("Please confirm before I proceed."); got != "Please confirm before I proceed." {
		t.Errorf("built-in lost after custom rules: %q", got)
	}
}

func TestAsks(t *testing.T) {
	e := newEnv(t)
	at := time.Date(2026, 3, 1, 12, 0, 0, 0, time.Local)
	add := func(id, end string, day int) {
		p := e.claude(id, "cli")
		writeJSONL(t, p,
			m{"type": "user", "entrypoint": "cli", "cwd": e.cwd, "message": m{"content": "x"}},
			m{"type": "assistant", "timestamp": "2026-01-01T00:00:00Z", "message": m{"role": "assistant", "content": []any{m{"type": "text", "text": end}}}})
		when := at.AddDate(0, 0, day)
		must(t, os.Chtimes(p, when, when))
	}
	add("old", "舊的那批等你拍板。", 0)
	for i := range askShown - 9 {
		add(fmt.Sprint("r", i), "做完了。", 1+i%5)
	}
	for i := range 3 {
		add(fmt.Sprint("a", i), "這項等你拍板。\n補充一。\n補充二。\n補充三。", 6+i)
		add(fmt.Sprint("b", i), "這批等你收貨。", 6+i%2) // 只有兩天
		add(fmt.Sprint("c", i), "範例：要繼續嗎？", 6+i)
	}
	run := func(file string) string {
		t.Helper()
		var out strings.Builder
		must(t, asks(e.home, file, &out))
		return out.String()
	}
	list := run("")
	if strings.Contains(list, "舊的那批") || strings.Count(list, " ? 範例：要繼續嗎？") != 3 || !strings.Contains(list, "   這項等你拍板。\n   補充一。") {
		t.Errorf("列出的結尾不對：\n%s", list)
	}
	var waiting []string
	for _, block := range strings.Split(list, "\n\n") {
		if strings.Contains(block, "等你") {
			waiting = append(waiting, strings.Fields(block)[0])
		}
	}
	rules := filepath.Join(e.home, "rules.json")
	try := func(add, ignore []string) string {
		t.Helper()
		writeJSONL(t, rules, m{"waiting": waiting, "add": add, "ignore": ignore})
		return run(rules)
	}
	contains := func(got string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("少了 %q：\n%s", w, got)
			}
		}
	}
	contains(try([]string{"等你收貨", "做完"}, nil),
		"2 天標對  add 等你收貨\n  不到 3 天", "0 天標對  add 做完", fmt.Sprintf("標錯 %d 段，原本 3\n", askShown-6), "漏標 3 段，原本 6\n")
	contains(try([]string{"等你(拍板|收貨)"}, []string{"^範例"}),
		"3 天標對  add", "3 天標對  ignore ^範例", "標錯 0 段，原本 3\n", "漏標 0 段，原本 6\n", "更早的對話有 1 段標法變了", "2026-03-01 ? 舊的那批等你拍板。")
	waiting = append(waiting, "x")
	writeJSONL(t, rules, m{"waiting": waiting})
	if err := asks(e.home, rules, &strings.Builder{}); err == nil {
		t.Error("編號打錯沒有提醒")
	}
}

func TestAskDays(t *testing.T) {
	d := fakeDesk(t, 2, 1)
	d.resize(181, 53)
	recent, old := d.convos[0], d.convos[1]
	recent.when = d.now.Add(-5 * 24 * time.Hour)
	recent.answer(reply{text: "要部署嗎？", at: recent.when, state: replyDone, ask: "要部署嗎？"})
	old.when = d.now.Add(-20 * 24 * time.Hour)
	old.answer(reply{text: "舊的要繼續嗎？", at: old.when, state: replyDone, ask: "舊的要繼續嗎？"})
	d.regroup()
	d.settle(old)

	if d.askOf(recent) == "" || d.askOf(old) != "" {
		t.Fatalf("預設 14 天：recent=%q old=%q", d.askOf(recent), d.askOf(old))
	}
	if s := screen(d); !strings.Contains(s, "1 段在等你回") {
		t.Errorf("預設頂欄計數不對：\n%s", s[:800])
	}
	// 透過設定頁循環：14 → 30 → 不限 → 7 → 14
	choose := func(name string) {
		t.Helper()
		list, _, _ := d.widths()
		click(d, list+5, openSetting(t, d, name).y)
	}
	choose("在等你回")
	if d.hub.conf.Ask.days() != 30 || d.askOf(old) == "" {
		t.Fatalf("30 天：days=%d old=%q", d.hub.conf.Ask.days(), d.askOf(old))
	}
	press(d, "esc")
	if s := screen(d); !strings.Contains(s, "2 段在等你回") {
		t.Errorf("30 天頂欄計數不對")
	}
	choose("在等你回")
	if d.hub.conf.Ask.days() != 0 || d.askOf(old) == "" {
		t.Fatalf("不限：days=%d", d.hub.conf.Ask.days())
	}
	choose("在等你回")
	if d.hub.conf.Ask.days() != 7 || d.askOf(recent) == "" || d.askOf(old) != "" {
		t.Fatalf("7 天：days=%d recent=%q old=%q", d.hub.conf.Ask.days(), d.askOf(recent), d.askOf(old))
	}
	choose("在等你回")
	if d.hub.conf.Ask.days() != 14 || d.hub.conf.Ask.Days != nil {
		t.Fatalf("回預設：days=%d ptr=%v", d.hub.conf.Ask.days(), d.hub.conf.Ask.Days)
	}
	// 有本機自訂規則時，切換天數不能洗掉 Add/Ignore
	d.hub.conf.Ask.Add = []string{`說\s*go\b`}
	choose("在等你回")
	saved := strings.Join(strings.Fields(readFile(t, configPath(d.hub.home))), "")
	if !strings.Contains(saved, `"days":30`) || !strings.Contains(saved, `"add"`) {
		t.Errorf("存檔內容遺失自訂規則：%s", saved)
	}
}

func TestFooterHints(t *testing.T) {
	d := fakeDesk(t, 10, 3)
	d.resize(181, 54)
	openHints := func() {
		t.Helper()
		if d.mode == atHints {
			return
		}
		list, _, _ := d.widths()
		click(d, list+5, openSetting(t, d, "自己排…").y)
		if d.mode != atHints {
			t.Fatalf("點自己排未進編輯頁：mode=%d", d.mode)
		}
	}
	choosePreset := func(label string) {
		t.Helper()
		if d.mode == atHints {
			press(d, "esc")
		}
		x, y := find(t, d, " "+label+" ", openSetting(t, d, "底列提示").y)
		click(d, x+1, y)
	}
	chooseItem := func(name string) {
		t.Helper()
		openHints()
		ls, _ := d.hintLines(d.w)
		at := slices.IndexFunc(ls, func(l line) bool { return len(l) > 0 && strings.Contains(l[0].text, name) })
		if at < 0 {
			t.Fatalf("底列提示編輯頁找不到 %q", name)
		}
		d.scroll, d.follow, d.dirty = max(0, at-2), false, true
		screen(d)
		list, _, _ := d.widths()
		i := slices.IndexFunc(d.strips, func(s strip) bool { return s.x > list && len(s.l) > 0 && strings.Contains(s.l[0].text, name) })
		if i < 0 {
			t.Fatalf("畫面上找不到底列提示項目 %q", name)
		}
		click(d, list+8, d.strips[i].y)
	}
	footer := func() string {
		ls := strings.Split(screen(d), "\n")
		return strings.TrimSpace(ls[d.h-1])
	}
	backToList := func() {
		for d.mode != atList {
			press(d, "esc")
		}
	}

	openHints()
	if s := screen(d); !strings.Contains(s, "預覽") || !strings.Contains(s, "顯示中") {
		t.Fatalf("底列提示編輯頁缺少預覽／分區：\n%s", s)
	}
	if press(d, "esc"); d.mode != atSettings || d.sheet != 0 || d.settingAt(d.pick).value != "自己排…" {
		t.Fatalf("Esc 未回外觀分頁自己排：mode=%d sheet=%d pick=%v", d.mode, d.sheet, d.settingAt(d.pick))
	}

	choosePreset("全部顯示")
	if d.hub.conf.Hints == nil || !slices.Equal(*d.hub.conf.Hints, allHintIDs()) {
		t.Fatalf("全部顯示檔位 = %v", d.hub.conf.Hints)
	}
	if openHints(); !strings.Contains(screen(d), "[ ] 跳組") || !strings.Contains(screen(d), "拖到這裡就不顯示") {
		t.Errorf("編輯頁預覽未更新：\n%s", screen(d))
	}
	d.saveHints([]string{"resume", "find", "name", "timeline", "settings", "help", "quit"})
	// 顯示 7 項（0..6），未顯示從 7 開始：7=move、8=read、9=fold；停在 8(read) 連按兩次 Enter 應依序開 read、fold，不可倒退開 move
	d.hintPick = 8
	press(d, "enter")
	if got := d.activeHintIDs(); got[len(got)-1] != "read" || d.hintPick != 9 {
		t.Fatalf("未顯示開啟 read 後游標錯誤：active=%v pick=%d", got, d.hintPick)
	}
	press(d, "enter")
	if got := d.activeHintIDs(); got[len(got)-1] != "fold" || d.hintPick != 10 {
		t.Fatalf("未顯示連按開啟 fold 後游標錯誤：active=%v pick=%d", got, d.hintPick)
	}
	// 停在顯示中最後一項（fold）連按兩次 Enter 應先關 fold 再關 read，不可跨進未顯示區
	d.hintPick = len(d.activeHintIDs()) - 1
	press(d, "enter")
	if got := d.activeHintIDs(); slices.Contains(got, "fold") || d.hintPick != len(got)-1 {
		t.Fatalf("關閉最後顯示項後游標不應跨入未顯示區：active=%v pick=%d", got, d.hintPick)
	}
	press(d, "enter")
	if got := d.activeHintIDs(); slices.Contains(got, "read") || d.hintPick != len(got)-1 {
		t.Fatalf("連關顯示中末尾項失敗：active=%v pick=%d", got, d.hintPick)
	}

	// 自己排過再換成檔位，這次開著時切回「自訂」找得回剛才的排法
	mine := []string{"find", "name"}
	d.saveHints(mine)
	choosePreset("預設")
	if d.hub.conf.Hints != nil {
		t.Fatalf("換成預設檔位後 hints = %v", *d.hub.conf.Hints)
	}
	if choosePreset("自訂"); d.hub.conf.Hints == nil || !slices.Equal(*d.hub.conf.Hints, mine) {
		t.Fatalf("切回自訂沒找回剛才的排法：%v", d.hub.conf.Hints)
	}
	if s := d.settingAt(d.pick); s.name != "底列提示" || s.options[s.picked] != "自訂" {
		t.Fatalf("自訂時底列提示選中 %v", s)
	}
	press(d, "left")
	if d.hintPreset() != 2 {
		t.Fatalf("自訂按 ← 應換成全部隱藏，得 %d", d.hintPreset())
	}

	// 預覽在預設檔位折行時不可把鍵名與說明拆兩行、折行首不可有空白，且標題不誤稱「省略最後 N 項」
	choosePreset("預設")
	openHints()
	for _, size := range [][2]int{{181, 45}, {100, 30}, {64, 28}} {
		d.resize(size[0], size[1])
		_, talk, _ := d.widths()
		rightW := d.w - 2*pad
		if talk > 0 {
			list, _, _ := d.widths()
			rightW = d.w - list - 1 - 2*pad
		}
		ls, _ := d.hintLines(rightW)
		if strings.Contains(ls[0][0].text, "省略最後") {
			t.Errorf("%v 預設檔位預覽標題誤寫「省略最後」：%q", size, ls[0][0].text)
		}
		for i := 1; i < len(ls) && ls[i] != nil; i++ {
			if len(ls[i]) > 0 && strings.HasPrefix(ls[i][0].text, " ") {
				t.Errorf("%v 預覽第 %d 行開頭多出空白：%#v", size, i, ls[i])
			}
			for _, r := range ls[i] {
				if r.bold && r.text != "" {
					idx := slices.Index(ls[i], r)
					if idx == len(ls[i])-1 {
						t.Errorf("%v 預覽第 %d 行把鍵名 %q 與說明拆開：%#v", size, i, r.text, ls[i])
					}
				}
			}
		}
	}
	d.resize(181, 54)

	choosePreset("全部隱藏")
	if got := footer(); !strings.Contains(got, "Esc 返回") {
		t.Errorf("全部隱藏時設定頁自己的提示也不見：%q", got)
	}
	backToList()
	if got := footer(); got != "" {
		t.Fatalf("全部隱藏後底列還有字：%q", got)
	}
	d.note, d.dirty = "已複製", true
	if got := footer(); !strings.Contains(got, "已複製") {
		t.Errorf("全部隱藏後短暫訊息沒顯示：%q", got)
	}
	if press(d, "?"); d.mode != atHelp {
		t.Error("全部隱藏後 ? 不能開說明")
	}
	press(d, "esc")

	chooseItem("命名")
	chooseItem("找")
	chooseItem("離開")
	if d.hub.conf.Hints == nil || !slices.Equal(*d.hub.conf.Hints, []string{"name", "find", "quit"}) {
		t.Fatalf("hints = %v", d.hub.conf.Hints)
	}
	// 把第 3 項「離開」用 ← 移到第 2 位，再用 Shift+↑ 移到第 1 位，游標要跟著走
	d.hintPick = 2
	press(d, "left")
	if !slices.Equal(*d.hub.conf.Hints, []string{"name", "quit", "find"}) || d.hintPick != 1 {
		t.Fatalf("← 上移失敗：hints=%v pick=%d", *d.hub.conf.Hints, d.hintPick)
	}
	press(d, "shift+up")
	if !slices.Equal(*d.hub.conf.Hints, []string{"quit", "name", "find"}) || d.hintPick != 0 {
		t.Fatalf("Shift+↑ 上移失敗：hints=%v pick=%d", *d.hub.conf.Hints, d.hintPick)
	}
	press(d, "right")
	if !slices.Equal(*d.hub.conf.Hints, []string{"name", "quit", "find"}) || d.hintPick != 1 {
		t.Fatalf("→ 下移失敗：hints=%v pick=%d", *d.hub.conf.Hints, d.hintPick)
	}
	press(d, "right")
	if !slices.Equal(*d.hub.conf.Hints, []string{"name", "find", "quit"}) || d.hintPick != 2 {
		t.Fatalf("再按 → 下移失敗：hints=%v pick=%d", *d.hub.conf.Hints, d.hintPick)
	}
	backToList()
	got := footer()
	iName, iFind, iQuit := strings.Index(got, "n 命名"), strings.Index(got, "/ 找"), strings.Index(got, "q 離開")
	if iName < 0 || iFind < 0 || iQuit < 0 || !(iName < iFind && iFind < iQuit) {
		t.Errorf("底列順序不對：%q", got)
	}
	if strings.Contains(got, "Enter 接續") {
		t.Errorf("沒開的項目也出現了：%q", got)
	}

	chooseItem("找")
	backToList()
	if got := footer(); strings.Contains(got, "/ 找") || !strings.Contains(got, "n 命名") || !strings.Contains(got, "q 離開") {
		t.Errorf("關掉「找」後底列：%q", got)
	}

	openHints()
	for _, w := range []int{40, 60, 100, 181} {
		d.resize(w, 30)
		for y, l := range d.draw() {
			if aw := ansi.StringWidth(l); aw != w {
				t.Fatalf("編輯頁寬 %d 第 %d 列寬 %d", w, y, aw)
			}
		}
	}
	backToList()
	for _, w := range []int{40, 60, 100, 181} {
		d.resize(w, 30)
		for y, l := range d.draw() {
			if aw := ansi.StringWidth(l); aw != w {
				t.Fatalf("寬 %d 第 %d 列寬 %d", w, y, aw)
			}
		}
	}
	d.resize(181, 54)

	// 自己排過，窄視窗放不下時一樣照重要性省略，留著排在最後的 Enter
	all := append(allHintIDs()[1:], "resume")
	d.hub.conf.Hints = &all
	d.resize(80, 30)
	press(d, "/", "名字", "enter")
	if got := footer(); !strings.Contains(got, "? 全部按鍵  Enter 接續") {
		t.Errorf("窄視窗自己排的底列少了 ? 或 Enter：%q", got)
	}
	press(d, "esc")
	d.hub.conf.Keys = keymap{"help": "F"}
	d.resize(181, 54)
	choosePreset("全部隱藏")
	if openHints(); !strings.Contains(screen(d), "F 仍可用") {
		t.Errorf("改過 ? 綁定後，全部隱藏預覽仍寫死 ?：\n%s", screen(d))
	}
	d.hub.conf.Keys = nil

	choosePreset("預設")
	if d.hub.conf.Hints != nil {
		t.Errorf("還原預設後 hints 還在：%v", d.hub.conf.Hints)
	}
	backToList()
	if got := footer(); !strings.Contains(got, "Enter 接續") || !strings.Contains(got, "? 全部按鍵") {
		t.Errorf("還原預設後底列：%q", got)
	}
}

func TestDefaultHints(t *testing.T) {
	line := func(d *desk) string { return strings.TrimSpace(strings.Split(screen(d), "\n")[d.h-1]) }
	for _, tc := range []struct {
		w       int
		unnamed bool
		keys    []string
		footer  string
	}{
		{178, false, nil, "Enter 接續    Tab 作息圖    n 命名    i 複製 ID    u 含未命名    p 依專案    [ ] 跳組    , 設定    ? 全部按鍵    q 離開"},
		{178, true, nil, "Enter 接續    Tab 作息圖    n 命名    i 複製 ID    u 只看命名    a 含自動化    p 依專案    [ ] 跳組    , 設定    ? 全部按鍵    q 離開"},
		{178, false, []string{"left"}, "Enter 展開    Tab 作息圖    n 命名    i 複製 ID    u 含未命名    p 依專案    [ ] 跳組    , 設定    ? 全部按鍵    q 離開"},
		{178, false, []string{"tab"}, "Enter 接續    空白 看內容    Tab 回清單    v 只看這段    / 找    u 含未命名    , 設定    ? 全部按鍵    q 離開"},
		{178, false, []string{"/", "名字", "enter"}, "Enter 接續    Tab 作息圖    n 命名    i 複製 ID    u 只看命名    a 含自動化    [ ] 跳組    , 設定    ? 全部按鍵    Esc 清掉搜尋"},
		{178, false, []string{"/", "找不到", "enter"}, "Tab 作息圖    u 只看命名    a 含自動化    , 設定    ? 全部按鍵    Esc 清掉搜尋"},
		{80, false, nil, "Enter 接續   Tab 作息圖   n 命名   u 含未命名   , 設定   ? 全部按鍵   q 離開"},
		{80, true, nil, "Enter 接續  Tab 作息圖  n 命名  u 只看命名  a 含自動化  , 設定  ? 全部按鍵"},
		{80, false, []string{"/", "名字", "enter"}, "Enter 接續  Tab 作息圖  n 命名  u 只看命名  a 含自動化  , 設定  ? 全部按鍵"},
		{60, false, nil, "Enter 接續   → 看內容   u 含未命名   , 設定   ? 全部按鍵"},
		{40, false, nil, "Enter 接續    → 看內容    ? 全部按鍵"},
		{40, false, []string{"tab"}, "Enter 接續   Tab 回清單   ? 全部按鍵"},
		{40, false, []string{"/", "名字"}, "↑↓ 換一段    Enter 不再打字"},
	} {
		d := fakeDesk(t, 10, 3)
		d.unnamed = tc.unnamed
		d.resize(tc.w, 45)
		press(d, tc.keys...)
		if got := line(d); got != tc.footer {
			t.Errorf("寬 %d %v：\n%s\n應為\n%s", tc.w, tc.keys, got, tc.footer)
		}
	}

	// 從預設改一次順序，任何畫面原本看得到的都不能不見
	for _, w := range []int{178, 120, 80, 60, 40} {
		for _, keys := range [][]string{nil, {"tab"}, {"/", "名字", "enter"}} {
			d := fakeDesk(t, 10, 3)
			d.resize(w, 45)
			press(d, keys...)
			before, _, _ := d.fitHints(d.hints(), nil)
			ids := d.activeHintIDs()
			ids[0], ids[1] = ids[1], ids[0]
			d.saveHints(ids)
			after, _, _ := d.fitHints(d.hints(), d.hub.conf.Hints)
			for _, h := range before {
				if !slices.ContainsFunc(after, func(a hint) bool { return a.key == h.key }) {
					t.Errorf("寬 %d %v：改過順序後少了「%s %s」", w, keys, h.key, h.what)
				}
			}
		}
	}

	// 沒有對話時，不列按了沒反應的鍵
	d := fakeDesk(t, 0, 3)
	d.saveHints(allHintIDs())
	d.resize(178, 45)
	if got := line(d); got != "/ 找    u 只看命名    a 含自動化    p 依專案    , 設定    ? 全部按鍵    q 離開" {
		t.Errorf("沒有對話時的底列：%s", got)
	}
}

// 列的是哪些對話要看得出來，不然會以為沒列的不存在
func TestScopeShown(t *testing.T) {
	d := fakeDesk(t, 100, 3)
	d.resize(80, 30)
	for _, tc := range []struct {
		keys []string
		want string
	}{
		{[]string{"tab"}, "作息圖  含未命名  100 段"},
		{[]string{"tab", "/", "名字", "enter"}, "搜尋結果  含未命名  1/100 "},
	} {
		if press(d, tc.keys...); !strings.Contains(screen(d), tc.want) {
			t.Errorf("%v 沒寫「%s」：\n%s", tc.keys, tc.want, screen(d))
		}
	}
}

func TestBackToListNote(t *testing.T) {
	e := newEnv(t)
	e.claude("one", "cli")
	d := newDesk(e.hub)
	press(d, "u")
	for _, name := range []string{"", "有名字"} {
		must(t, e.hub.SetName("claude:one", name))
		d.Update(resumedMsg{key: "claude:one"})
		if d.cur == nil || strings.Contains(d.note, "可以命名這一段") != (name == "") {
			t.Errorf("名字=%q，回來後寫 %q", name, d.note)
		}
	}
}

// 底列提示用拖的排：拖到哪一列就排到哪裡，跨過「未顯示」是開關
func TestHintDrag(t *testing.T) {
	for _, size := range []struct {
		w, h int
		up   string // 先往上拖到第一位的那項
	}{{181, 54, "help"}, {100, 30, "help"}, {80, 24, "name"}} { // 100 寬時預覽會在兩列和三列之間變，80×24 放不下整頁
		d := fakeDesk(t, 10, 3)
		d.resize(size.w, size.h)
		press(d, ",")
		d.pick = d.arrangeAt()
		press(d, "enter")
		rowOf := func(id string) (x, y int) {
			t.Helper()
			screen(d)
			key := hintKey + strconv.Itoa(slices.Index(append(d.activeHintIDs(), d.hiddenHintIDs()...), id))
			i := slices.IndexFunc(d.mouse.spots, func(s spot) bool { return s.key == key })
			if i < 0 {
				t.Fatalf("%v 畫面上沒有 %s", size, id)
			}
			return d.mouse.spots[i].x0 + 4, d.mouse.spots[i].y0
		}
		x, y := 0, 0
		move := func(to int) {
			x, y = x^1, to
			d.handle(tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft})
			screen(d)
		}
		grab := func(id string) {
			t.Helper()
			x, y = rowOf(id)
			d.handle(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		}
		drop := func(id string, active, hidden []string) {
			t.Helper()
			if cmd := d.handle(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}); cmd != nil || d.picked.on {
				t.Fatalf("%v 拖 %s 變成選字", size, id)
			}
			conf, err := readConfig(d.hub.home)
			must(t, err)
			if got := d.activeHintIDs(); !slices.Equal(got, active) || !slices.Equal(d.hiddenHintIDs(), hidden) || !slices.Equal(*conf.Hints, active) {
				t.Fatalf("%v 拖 %s 後：\n顯示 %v\n應為 %v\n未顯示 %v，應為 %v\n存檔 %v", size, id, got, active, d.hiddenHintIDs(), hidden, *conf.Hints)
			}
			if ids := append(active, hidden...); ids[d.hintPick] != id {
				t.Fatalf("%v 拖 %s 後選中 %s", size, id, ids[d.hintPick])
			}
		}

		// 一列一列往上拖，預覽重新折行也不讓底下的列往回跳
		ids := allHintIDs()
		d.saveHints(ids)
		grab(size.up)
		for _, top := rowOf(ids[0]); y > top; {
			move(y - 1)
			_, now := rowOf(d.activeHintIDs()[0])
			if now < top {
				t.Fatalf("%v 拖曳途中第一項從第 %d 列跳回第 %d 列", size, top, now)
			}
			top = now
		}
		ids = slices.Insert(slices.DeleteFunc(ids, func(id string) bool { return id == size.up }), 0, size.up)
		drop(size.up, ids, nil)

		// 拖出去又拖回原位，不算點一下
		grab("move")
		move(y + 2)
		_, back := rowOf(d.activeHintIDs()[slices.Index(ids, "move")])
		move(back)
		drop("move", ids, nil)

		// 一口氣拖到底，捲到「未顯示」就關閉；再拖回來排在「跳組」的位置
		grab("read")
		for range 20 {
			move(d.h - 1)
		}
		ids = slices.DeleteFunc(ids, func(id string) bool { return id == "read" })
		drop("read", ids, []string{"read"})
		grab("read")
		_, to := rowOf("group")
		move(to)
		shown := slices.Insert(slices.Clone(ids), slices.Index(ids, "group"), "read")
		drop("read", shown, nil)

		// 從「未顯示」拖到最後一項下面，就排在最後
		d.saveHints(ids)
		grab("read")
		_, last := rowOf(ids[len(ids)-1])
		move(last + 1)
		drop("read", append(ids, "read"), nil)

		// 一項都沒顯示也拖得上去；途中拖回「未顯示」再上去也一樣
		d.saveHints([]string{})
		d.scroll = 0
		grab("find")
		_, top := rowOf(allHintIDs()[0])
		for _, to := range []int{top - 2, y, top - 2} {
			move(to)
		}
		drop("find", []string{"find"}, slices.DeleteFunc(allHintIDs(), func(id string) bool { return id == "find" }))
	}
}

// 設定頁分頁、選項直接全列：滑鼠點哪個就選哪個、←→ 只換值、非選項列 ← 不離開、[ ] 換分頁、自訂天數照顯示、極窄不爆版
func TestSettingsInlineOptions(t *testing.T) {
	d := fakeDesk(t, 4, 1)
	d.resize(181, 54)
	press(d, ",")
	s := screen(d)
	for _, want := range []string{"外觀", "清單", "按鍵", "工具", "中文", "English", "大字", "一般字", "跟著選中對話", "現在", "拖分隔線就能改"} {
		if !strings.Contains(s, want) {
			t.Errorf("外觀分頁沒列出 %q：\n%s", want, s)
		}
	}
	// 設定頁的底列是設定用的提示，所以底列提示底下列出清單底列現在的樣子；看得到效果的項目不另寫說明
	if l := openSetting(t, d, "底列提示"); !strings.Contains(screen(d), "Enter 接續") || strings.Contains(s, "大字寫在天空上") || strings.Contains(s, "視窗要 36 列高") {
		t.Errorf("底列提示沒附上底列的樣子，或多了說明（y=%d）：\n%s", l.y, s)
	}
	if press(d, "right", "right"); strings.Contains(screen(d), "Enter 接續") {
		t.Errorf("全部隱藏時不該再列出底列的樣子：\n%s", screen(d))
	}
	press(d, "left", "left")
	for _, w := range []int{181, 80, 40} { // 窄的時候放不下就換一列寫，不截成半句
		if d.resize(w, 30); !strings.Contains(screen(d), "視窗要 36 列高才有大字") {
			t.Errorf("寬 %d 的矮視窗沒說明為何沒有大字：\n%s", w, screen(d))
		}
	}
	d.resize(181, 54)
	if press(d, "]"); d.sheet != 1 || !strings.Contains(screen(d), "依專案") {
		t.Fatalf("按 ] 沒換到清單分頁：sheet=%d", d.sheet)
	}
	if press(d, "[", "["); d.sheet != 3 {
		t.Fatalf("從外觀按 [ 應繞到最後一頁：sheet=%d", d.sheet)
	}
	if clickOn(t, d, "外觀", d.sky.rows); d.sheet != 0 || d.mode != atSettings {
		t.Fatalf("點分頁沒換頁：sheet=%d mode=%d", d.sheet, d.mode)
	}
	openSetting(t, d, "在等你回")
	s = screen(d)
	for _, want := range []string{"7 天內", "14 天內", "30 天內", "不限"} {
		if !strings.Contains(s, want) {
			t.Errorf("清單分頁沒全列出天數 %q：\n%s", want, s)
		}
	}

	clickOn(t, d, "不限", d.sky.rows)
	if d.hub.conf.Ask.days() != 0 {
		t.Fatalf("點「不限」後 days = %d", d.hub.conf.Ask.days())
	}
	clickOn(t, d, "7 天內", d.sky.rows)
	if d.hub.conf.Ask.days() != 7 {
		t.Fatalf("點「7 天」後 days = %d", d.hub.conf.Ask.days())
	}

	if press(d, "left"); d.mode != atSettings || d.hub.conf.Ask.days() != 7 {
		t.Fatalf("選項列最左按 ←：mode=%d days=%d", d.mode, d.hub.conf.Ask.days())
	}
	if press(d, "right"); d.hub.conf.Ask.days() != 14 {
		t.Fatalf("按 → 沒到 14 天：days=%d", d.hub.conf.Ask.days())
	}
	if press(d, "right"); d.hub.conf.Ask.days() != 30 {
		t.Fatalf("再按 → 沒到 30 天：days=%d", d.hub.conf.Ask.days())
	}
	if press(d, "left"); d.hub.conf.Ask.days() != 14 {
		t.Fatalf("按 ← 沒回 14 天：days=%d", d.hub.conf.Ask.days())
	}

	openSetting(t, d, "頂欄時間")
	clickOption(t, d, "現在")
	if !d.skyNow() {
		t.Error("點「現在」沒切換頂欄時間")
	}
	clickOption(t, d, "跟著選中對話")
	if d.skyNow() {
		t.Error("點「選中對話」沒切回頂欄時間")
	}

	d.pick = 6
	if press(d, "left"); d.mode != atSettings || d.settingAt(d.pick).name != "欄寬" {
		t.Errorf("非選項列按 ← 離開了設定頁：mode=%d", d.mode)
	}

	// config 手改非預設天數（21 天）時，設定頁也要列出來並標為選中
	custom := 21
	d.hub.conf.Ask.Days = &custom
	openSetting(t, d, "在等你回")
	if s := screen(d); !strings.Contains(s, "21 天內") {
		t.Errorf("自訂天數 21 天沒顯示在設定頁：\n%s", s)
	}
	d.hub.conf.Ask.Days = nil

	openSetting(t, d, "語言")
	x, y := find(t, d, "English", d.sky.rows)
	click(d, x+cells("English")+3, y)
	if english {
		t.Error("點 English 右側空白誤切換語言")
	}

	for _, w := range []int{40, 64, 68, 100, 181} {
		d.resize(w, 30)
		d.t = 9
		for y, l := range d.draw() {
			if aw := ansi.StringWidth(l); aw != w {
				t.Fatalf("設定頁寬 %d 第 %d 列寬 %d", w, y, aw)
			}
		}
		if s := screen(d); strings.Contains(s, "一般字…") || strings.Contains(s, "一般字 …") {
			t.Errorf("寬 %d 出現多餘省略號：\n%s", w, s)
		}
	}
	d.resize(100, 30)
	if openSetting(t, d, "在等你回"); !strings.Contains(screen(d), "7 天內") || !strings.Contains(screen(d), "不限") {
		t.Errorf("100 寬應能橫向全列天數選項：\n%s", screen(d))
	}
	d.resize(64, 30)
	openSetting(t, d, "在等你回")
	for _, want := range []string{"○ 7 天內", "● 14 天內", "○ 30 天內", "○ 不限"} {
		if s := screen(d); !strings.Contains(s, want) {
			t.Errorf("64 寬沒列出 %q：\n%s", want, s)
		}
	}
	if clickOn(t, d, "30 天內", d.sky.rows); d.hub.conf.Ask.days() != 30 {
		t.Errorf("點換列後的「30 天內」沒換到：days=%d", d.hub.conf.Ask.days())
	}
	// 有選項的分頁項目之間空一列；按鍵這種對照表不空；放不下就不空
	blank := func(sheet, rows int) bool {
		d.sheet = sheet
		ls, _, _ := d.settingLines(100, rows)
		return slices.ContainsFunc(ls, func(l line) bool { return len(l) == 0 })
	}
	if !blank(0, 50) || blank(2, 50) || blank(0, 8) {
		t.Errorf("空行規則不對：外觀=%v 按鍵=%v 矮的外觀=%v", blank(0, 50), blank(2, 50), blank(0, 8))
	}
	d.sheet = 0
	for sheet := range d.settings() {
		for _, w := range []int{40, 64, 100, 181} {
			d.resize(w, 24)
			d.sheet = sheet
			for y, l := range d.draw() {
				if aw := ansi.StringWidth(l); aw != w {
					t.Fatalf("分頁 %d 寬 %d 第 %d 列寬 %d", sheet, w, y, aw)
				}
			}
		}
	}
	// 分頁放不下時先拿掉「設定」，還放不下才只留目前這頁和左右箭頭
	d.sheet = 1
	must(t, d.hub.Ignore("claude:gone"))
	d.resize(80, 24)
	if s := screen(d); !strings.Contains(s, "外觀   清單   按鍵   工具   忽略") || strings.Contains(s, "2/5") {
		t.Errorf("80 寬五個分頁放得下，不該收成箭頭：\n%s", s)
	}
	d.hub.askRule.bad, d.dirty = []string{"[unclosed"}, true
	if openSetting(t, d, "在等你回"); !strings.Contains(strings.ReplaceAll(screen(d), " ", ""), "寫錯") {
		t.Errorf("自訂規則寫錯的附註被截掉：\n%s", screen(d))
	}
	d.hub.askRule.bad = nil
	d.resize(40, 30)
	if s := screen(d); !strings.Contains(s, "外觀   清單   按鍵   工具   忽略") {
		t.Errorf("40 寬中文五個分頁放得下：\n%s", s)
	}
	english, d.dirty = true, true
	if s := screen(d); !strings.Contains(s, "‹  List  ›  2/5") {
		t.Errorf("40 寬英文五個分頁應收成箭頭：\n%s", s)
	}
	english, d.dirty = false, true
	// 設定頁開著時左邊一律是清單，選了作息圖要說關掉設定後才換
	d.resize(181, 54)
	if openSetting(t, d, "畫面"); strings.Contains(screen(d), "關掉設定後顯示作息圖") {
		t.Error("畫面是清單時不該有附註")
	}
	if d.inChart, d.dirty = true, true; !strings.Contains(screen(d), "關掉設定後顯示作息圖") || !strings.Contains(screen(d), "作息圖裡才看得到") {
		t.Errorf("選了作息圖卻沒說要關掉設定才看得到：\n%s", screen(d))
	}
	d.inChart, d.dirty = false, true
	// 其他工具切換「列出 / 不列出」時，游標應留在同一工具上（不因上方接續清單增減而跑偏）
	binDir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(binDir, "omp"), []byte("#!/bin/sh\n"), 0o755))
	t.Setenv("PATH", binDir)
	d.resize(181, 54)
	d.asking, d.talks = map[string]bool{}, newTalks(d.hub.dirs)
	acpPath := filepath.Join(d.hub.home, ".cache/aise/acp-omp.json")
	must(t, os.MkdirAll(filepath.Dir(acpPath), 0o755))
	must(t, os.WriteFile(acpPath, []byte(`[{"ID":"s1","Title":"omp session","Updated":"2026-12-13T15:00:00Z"}]`), 0o644))
	d.hub.tools = append(NewHub(d.hub.home).tools[:3:3], acpTools(d.hub.home)...)
	d.hub.load(browseSessions, true)
	d.pickTool("omp")
	if s := d.settingAt(d.pick); s == nil || s.name != "omp" || s.picked != 0 {
		t.Fatalf("定位 omp 失敗：%v", s)
	}
	press(d, "right")
	if s := d.settingAt(d.pick); s == nil || s.name != "omp" || s.picked != 1 {
		t.Fatalf("切到不列出後游標跑偏：%v", s)
	}
	press(d, "left")
	if s := d.settingAt(d.pick); d.mode != atSettings || s == nil || s.name != "omp" || s.picked != 0 {
		t.Fatalf("切回列出後游標跑偏：mode=%d s=%v", d.mode, s)
	}
	// 接續指令是對照表，有其他工具也不空行；其他工具那段有選項才空
	ls, _, _ := d.settingLines(100, 50)
	var names []string // 每列第一格的字，空行是 ""
	for _, l := range ls {
		if len(l) == 0 {
			names = append(names, "")
		} else {
			names = append(names, strings.TrimSpace(l[0].text))
		}
	}
	if got := strings.Join(names, "|"); !strings.Contains(got, "接續指令|claude") || strings.Contains(got, "claude||") {
		t.Errorf("接續指令中間不該空行：%s", got)
	}
	// 選中的項目換成好幾列時，換到第二列的值也要捲進畫面
	english, d.hub.conf.Ask.Days = true, nil
	d.resize(80, 20)
	openSetting(t, d, "Waiting for you")
	d.pick, d.follow = slices.IndexFunc(d.sheetAt().items, func(s setting) bool { return s.name == "Waiting for you" }), true
	if press(d, "right", "right"); d.hub.conf.Ask.days() != 0 || !strings.Contains(screen(d), "● Any time") {
		t.Errorf("選到第二列的值卻不在畫面上：days=%d\n%s", d.hub.conf.Ask.days(), screen(d))
	}
	english, d.dirty = false, true
}

// 焦點效果：預設柔光、設定頁依「關 / 柔光 / 光束」切換存檔、光束跨分隔線無跳階、呼吸點底色同步
func TestFocusLight(t *testing.T) {
	d := fakeDesk(t, 20, 5)
	d.resize(181, 54)
	if d.focusMode() != focusSoft {
		t.Fatalf("預設焦點效果 = %v，應為柔光", d.focusMode())
	}

	openSetting(t, d, "焦點效果")
	if s := d.settingAt(3); s.name != "焦點效果" || !slices.Equal(s.options, []string{"關", "柔光", "光束"}) || s.picked != 1 {
		t.Fatalf("焦點效果選項不對：%v", s)
	}
	// 設定頁也打焦點光，換效果時當場看得到
	bgAt := func(focus string) rgb {
		d.hub.conf.Focus, d.dirty = focus, true
		d.draw()
		list, _, _ := d.widths()
		return d.canvas.row(d.sky.rows + 6)[list+10].bg
	}
	if off := bgAt("off"); bgAt("") == off || bgAt("beam") == off {
		t.Error("設定頁沒有焦點光")
	}
	d.hub.conf.Focus = ""
	clickOption(t, d, "光束")
	if d.focusMode() != focusBeam || !strings.Contains(readFile(t, configPath(d.hub.home)), `"beam"`) {
		t.Fatalf("切到光束失敗：mode=%v", d.focusMode())
	}
	clickOption(t, d, "關")
	if d.focusMode() != focusOff || !strings.Contains(readFile(t, configPath(d.hub.home)), `"off"`) {
		t.Fatalf("切到關失敗：mode=%v", d.focusMode())
	}
	clickOption(t, d, "柔光")
	if d.focusMode() != focusSoft || strings.Contains(readFile(t, configPath(d.hub.home)), `"focus"`) {
		t.Fatalf("切回預設柔光失敗：mode=%v config=%s", d.focusMode(), readFile(t, configPath(d.hub.home)))
	}
	press(d, "esc")

	// 柔光與光束：動畫幀與靜止幀的呼吸點前景色／底色完全一致（不跳色）
	for _, m := range []string{"", "beam"} {
		d.hub.conf.Focus = m
		d.focus, d.t, d.movedAt, d.turnedAt, d.dirty = onList, 9, 0, 0, true
		d.sun = sun{hour: 3, from: 3, to: 3, pull: 8.5}
		d.draw()
		if len(d.beats) == 0 {
			t.Fatal("測試資料應有執行中的呼吸點")
		}
		moved := make([]cell, len(d.beats))
		for i, b := range d.beats {
			moved[i] = d.canvas.row(b.y)[b.x]
			if b.bg != moved[i].bg {
				t.Errorf("focus=%q 呼吸點底色未同步：beat=%v cell=%v", m, b.bg, moved[i].bg)
			}
		}
		d.dirty = false
		d.draw() // 靜止幀只跑 paintBeats
		for i, b := range d.beats {
			if idle := d.canvas.row(b.y)[b.x]; idle.fg != moved[i].fg || idle.bg != moved[i].bg {
				t.Errorf("focus=%q 呼吸點動畫幀與靜止幀色差：moved=(fg=%v bg=%v) idle=(fg=%v bg=%v)", m, moved[i].fg, moved[i].bg, idle.fg, idle.bg)
			}
		}
	}

	// 淡入動畫與切段淡入期間：fg 以打光後 bg 混色，不出現「暗字配亮底」反白殘影
	lum := func(c rgb) int { return 299*int(c.r) + 587*int(c.g) + 114*int(c.b) }
	for _, m := range []string{"", "beam"} {
		d.hub.conf.Focus = m
		d.sun = sun{hour: 3, from: 3, to: 3, pull: 8.5}
		listW, talkW, _ := d.widths()
		x2 := listW + 1 + talkW
		cols := [3][2]int{{0, listW}, {listW + 1, x2}, {x2 + 1, d.w}}
		for _, fc := range []column{onList, onTalk, onPast} {
			d.focus = fc
			// t=0.05（arrive=0）：文字必須完全融進最終底色（fg == bg）
			d.t, d.dirty = 0.05, true
			d.draw()
			for i, col := range cols {
				y0 := d.sky.rows + 3
				if i == 0 {
					y0 = d.listTop()
				}
				for y := y0; y < d.h-2; y++ {
					row := d.canvas.row(y)
					for x := col[0]; x < col[1]; x++ {
						if c := row[x]; c.ch > ' ' && !(x == col[1]-1 && c.ch == '▐') && c.fg != c.bg {
							t.Fatalf("focus=%q col=%d t=0.05 (%d,%d) ch=%q 淡入起點 fg=%v != bg=%v", m, fc, x, y, c.ch, c.fg, c.bg)
						}
					}
				}
			}
			// t=0.25（淡入中）與切段 t=9/movedAt=9：不得出現 fg 暗於 bg 的反白殘影
			for _, tc := range [][2]float64{{0.25, 0}, {9, 9}} {
				d.t, d.movedAt, d.dirty = tc[0], tc[1], true
				d.draw()
				for i, col := range cols {
					y0 := d.sky.rows + 3
					if i == 0 {
						y0 = d.listTop()
					}
					for y := y0; y < d.h-2; y++ {
						row := d.canvas.row(y)
						for x := col[0]; x < col[1]; x++ {
							if c := row[x]; c.ch > ' ' && !(x == col[1]-1 && c.ch == '▐') && lum(c.fg)+100 < lum(c.bg) {
								t.Fatalf("focus=%q col=%d t=%.2f (%d,%d) ch=%q 亮度反轉 fg=%v bg=%v", m, fc, tc[0], x, y, c.ch, c.fg, c.bg)
							}
						}
					}
				}
			}
		}
	}

	// 光束在極遠角（02:15 月亮最左 → 焦點最右欄）跨分隔線無跳階（相鄰格 ΔRGB <= 5）
	d.hub.conf.Focus = "beam"
	d.hub.conf.Sky = "now"
	d.now = time.Date(2026, 12, 14, 2, 15, 0, 0, time.Local)
	d.sun = sun{hour: 2.25, from: 0, to: 2.25, pull: 8.5}
	d.focus, d.t, d.dirty = onPast, 9, true
	d.draw()
	list, talk, _ := d.widths()
	x2 := list + 1 + talk
	row := d.canvas.row(d.sky.rows + 4)
	abs := func(v int) int {
		if v < 0 {
			return -v
		}
		return v
	}
	for x := x2 - 12; x < x2+12; x++ {
		a, b := row[x].bg, row[x+1].bg
		jump := max(abs(int(a.r)-int(b.r)), max(abs(int(a.g)-int(b.g)), abs(int(a.b)-int(b.b))))
		if jump > 5 {
			t.Errorf("光束分隔線附近 x=%d 出現跳階 ΔRGB=%d（%v -> %v）", x, jump, a, b)
		}
	}
	for _, m := range []string{"off", "", "beam"} {
		d.hub.conf.Focus = m
		for _, w := range []int{40, 64, 100, 181} {
			d.resize(w, 30)
			d.t = 9
			for y, l := range d.draw() {
				if aw := ansi.StringWidth(l); aw != w {
					t.Fatalf("focus=%q 寬 %d 第 %d 列寬 %d", m, w, y, aw)
				}
			}
		}
	}
}

// 設定頁「清單」分頁：檢視和篩選狀態都能在設定頁直接切換，並寫入 view.json
func TestSettingsViewToggles(t *testing.T) {
	e := newEnv(t)
	e.claude("n1", "cli")
	must(t, e.hub.SetName("claude:n1", "甲"))
	e.claude("u1", "cli")
	e.claude("a1", "sdk-cli")
	d := newDesk(e.hub)
	d.resize(181, 54)

	openSetting(t, d, "分組")
	s := screen(d)
	for _, want := range []string{"畫面", "分組", "範圍", "工具", "作息圖", "在等你回"} {
		if !strings.Contains(s, want) {
			t.Fatalf("設定頁少了 %q：\n%s", want, s)
		}
	}

	clickOption(t, d, "含未命名")
	if !d.unnamed || d.auto || len(d.found) != 2 {
		t.Fatalf("點含未命名後：unnamed=%v auto=%v found=%d", d.unnamed, d.auto, len(d.found))
	}
	clickOption(t, d, "含自動化")
	if !d.unnamed || !d.auto || len(d.found) != 3 {
		t.Fatalf("點含自動化後：unnamed=%v auto=%v found=%d", d.unnamed, d.auto, len(d.found))
	}

	clickOption(t, d, "依專案")
	if !d.byProj {
		t.Error("點依專案沒有切換")
	}

	clickOption(t, d, "codex")
	if d.only != "codex" || len(d.found) != 0 {
		t.Fatalf("點 codex 後：only=%q found=%d", d.only, len(d.found))
	}
	clickOption(t, d, "全部")
	if d.only != "" || len(d.found) != 3 {
		t.Fatalf("點全部後：only=%q found=%d", d.only, len(d.found))
	}

	clickOption(t, d, "只看選中這段")
	if !d.alone {
		t.Error("點只看選中這段沒有切換")
	}

	// 檢視畫面：從中間欄進設定切到作息圖，離開設定頁後應重設焦點並直接進入作息圖
	press(d, "esc", "right", ",")
	if d.focus != onTalk {
		t.Fatalf("測試前提：應在中間欄，拿到 focus=%d", d.focus)
	}
	clickOption(t, d, "作息圖")
	if !d.inChart || d.focus != onList {
		t.Fatalf("點作息圖沒有切換或未重設焦點：inChart=%v focus=%d", d.inChart, d.focus)
	}
	press(d, "esc")
	if !d.chartShown() {
		t.Error("離開設定頁後沒有進入作息圖")
	}

	// 重開 desk，全部狀態應從 view.json 還原；檔案裡是真正的 true/false
	if saved := strings.Join(strings.Fields(readFile(t, e.hub.viewPath())), ""); !strings.Contains(saved, `"byProject":true`) || !strings.Contains(saved, `"listWidth":0`) {
		t.Errorf("view.json 沒存成 JSON 型別：%s", saved)
	}
	again := newDesk(e.hub)
	if !again.unnamed || !again.auto || !again.byProj || !again.alone || !again.inChart || again.only != "" {
		t.Fatalf("重開後 view.json 未還原：unnamed=%v auto=%v byProj=%v alone=%v inChart=%v only=%q",
			again.unnamed, again.auto, again.byProj, again.alone, again.inChart, again.only)
	}

	for _, w := range []int{40, 64, 68, 100, 181} {
		d.resize(w, 30)
		d.t = 9
		for y, l := range d.draw() {
			if aw := ansi.StringWidth(l); aw != w {
				t.Fatalf("清單分頁寬 %d 第 %d 列寬 %d", w, y, aw)
			}
		}
	}
}

// openSetting 打開設定頁，換到有 name 這項的分頁，回傳畫著它的那一條
func openSetting(t *testing.T, d *desk, name string) strip {
	t.Helper()
	if d.mode != atSettings {
		press(d, ",")
	}
	list, talk, _ := d.widths()
	if talk == 0 {
		list = -1
	}
	for range d.settings() {
		screen(d)
		if i := slices.IndexFunc(d.strips, func(s strip) bool {
			return s.x > list && len(s.l) > 1 && (strings.TrimSpace(s.l[0].text) == name || s.l[0].key != "" && strings.TrimSpace(s.l[1].text) == name)
		}); i >= 0 {
			return d.strips[i]
		}
		press(d, "]")
	}
	t.Fatalf("設定頁找不到 %q", name)
	return strip{}
}

// clickOption 點設定頁的一個選項；選項前後各空一格，不會點到說明裡同樣的字
func clickOption(t *testing.T, d *desk, label string) {
	t.Helper()
	x, y := find(t, d, " "+label+" ", d.sky.rows)
	click(d, x+1, y)
}
