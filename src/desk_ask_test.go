package src

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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
		{"en url trailing qmark", "Did you check https://example.com?", "Did you check https://example.com?"},
		{"en url paren qmark", "Did you check (https://example.com)?", "Did you check (https://example.com)?"},
		{"en confirm before greet", "Please confirm whether to deploy. Anything else I can help with?", "Please confirm whether to deploy."},
		{"en reply noun not cue", "I updated the reply with the new format. Done.", ""},
		{"en confirm before tag", "Please confirm before I proceed. (v2)", "Please confirm before I proceed."},

		{"zh-tw cue", "整理好了，請你確認後我再動工。", "整理好了，請你確認後我再動工。"},
		{"zh-cn cue", "整理好了，请你确认后我再动工。", "整理好了，请你确认后我再动工。"},
		{"zh-cn decide", "方案 A 和 B 都有取舍，由你决定。", "方案 A 和 B 都有取舍，由你决定。"},
		{"zh-cn send", "把日志发给我，我立刻查。", "把日志发给我，我立刻查。"},
		{"zh real api question", "這個 API 要處理什麼？", "這個 API 要處理什麼？"},
		{"zh real button question", "你希望這個按鈕點擊後做什麼？", "你希望這個按鈕點擊後做什麼？"},
		{"zh url then question", "已部署到 https://example.com。要現在驗證嗎？", "要現在驗證嗎？"},
		{"zh tell with 對話", "請告訴我這段對話要怎麼處理。", "請告訴我這段對話要怎麼處理。"},
		{"zh-cn tell with 话", "请告诉我这段话的意思。", "请告诉我这段话的意思。"},
		{"zh tell with if", "跟我說 if 分支要怎麼改。", "跟我說 if 分支要怎麼改。"},
		{"zh-tw greet ignored", "今天想處理什麼？", ""},
		{"zh-cn greet ignored", "今天想处理什么？", ""},
		{"zh-tw offer ignored", "做完了，有需要再跟我說。", ""},
		{"zh-cn offer ignored", "做完了，要的话再跟我说。", ""},
		{"zh-cn always ignored", "做完了，随时告诉我。", ""},
		{"zh paste offer ignored", "有需要的話可以把錯誤訊息貼給我。", ""},
		{"zh later send ignored", "之後有報錯再發給我，我立刻修。", ""},
		{"zh past said ignored 1", "剛剛你說要改這行，我就一起改了。", ""},
		{"zh past said ignored 2", "你說不要動測試，我就沒改。", ""},
		{"zh quote qmark ignored", "這是引用的「為什麼？」本身不是在問你。", ""},

		{"jp period question", "この方針で進めてよろしいでしょうか。", "この方針で進めてよろしいでしょうか。"},
		{"jp url then question", "デプロイ先は https://example.com。これでよろしいでしょうか。", "これでよろしいでしょうか。"},
		{"jp if confirm", "if の条件を教えてください。", "if の条件を教えてください。"},
		{"jp choice period", "案Aと案Bのどちらにしますか。", "案Aと案Bのどちらにしますか。"},
		{"jp confirm", "変更案をまとめました。ご確認ください。", "ご確認ください。"},
		{"jp choose", "以下の3つからお選びください。", "以下の3つからお選びください。"},
		{"jp wait", "修正完了です。次の指示をお待ちしています。", "次の指示をお待ちしています。"},
		{"jp closing ignored", "完了しました。他にお手伝いできることはありますか？", ""},
		{"jp offer ignored", "対応済みです。必要があればお知らせください。", ""},

		{"kr question", "이 방향으로 진행할까요?", "이 방향으로 진행할까요?"},
		{"kr confirm", "수정 내용을 정리했습니다. 확인해 주세요.", "확인해 주세요."},
		{"kr confirm before note", "확인해 주세요. 참고로 테스트는 통과했습니다.", "확인해 주세요."},
		{"kr spaced juseyo 1", "어떤 옵션으로 할지 알려 주세요.", "어떤 옵션으로 할지 알려 주세요."},
		{"kr spaced juseyo 2", "오류 로그를 붙여넣어 주세요.", "오류 로그를 붙여넣어 주세요."},
		{"kr if confirm", "if 조건을 알려주세요.", "if 조건을 알려주세요."},
		{"kr choose", "아래 옵션 중 하나를 선택해 주세요.", "아래 옵션 중 하나를 선택해 주세요."},
		{"kr wait", "배포 준비가 끝났습니다. 답변을 기다리고 있습니다.", "답변을 기다리고 있습니다."},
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
	// 內建規則仍生效（疊加，不是覆寫）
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

	// 預設 14 天：只算 recent，不算 old
	if d.askOf(recent) == "" || d.askOf(old) != "" {
		t.Fatalf("預設 14 天：recent=%q old=%q", d.askOf(recent), d.askOf(old))
	}
	if s := screen(d); !strings.Contains(s, "1 段在等你回") {
		t.Errorf("預設頂欄計數不對：\n%s", s[:800])
	}
	// 透過設定頁循環：14 → 30 → 不限 → 7 → 14
	choose := func(name string) {
		t.Helper()
		if d.mode != atSettings {
			press(d, ",")
		}
		screen(d)
		list, _, _ := d.widths()
		i := slices.IndexFunc(d.strips, func(s strip) bool { return s.x > list && len(s.l) > 1 && strings.TrimSpace(s.l[0].text) == name })
		if i < 0 {
			t.Fatalf("設定頁找不到 %q", name)
		}
		click(d, list+5, d.strips[i].y)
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
		if d.mode != atSettings {
			press(d, ",")
		}
		screen(d)
		list, _, _ := d.widths()
		i := slices.IndexFunc(d.strips, func(s strip) bool {
			return s.x > list && len(s.l) > 1 && strings.TrimSpace(s.l[0].text) == "底列提示"
		})
		if i < 0 {
			t.Fatal("設定頁沒有「底列提示」")
		}
		click(d, list+5, d.strips[i].y)
		if d.mode != atHints {
			t.Fatalf("點底列提示未進獨立編輯頁：mode=%d", d.mode)
		}
	}
	choosePreset := func(label string) {
		t.Helper()
		openHints()
		clickOn(t, d, label, d.sky.rows)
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

	// 1. 進編輯頁看得到即時預覽與檔位；Esc 回設定頁且游標留在「底列提示」
	openHints()
	if s := screen(d); !strings.Contains(s, "預覽") || !strings.Contains(s, "精簡") || !strings.Contains(s, "顯示中") {
		t.Fatalf("底列提示編輯頁缺少預覽／檔位／分區：\n%s", s)
	}
	if press(d, "esc"); d.mode != atSettings || d.settingAt(d.pick).name != "底列提示" {
		t.Fatalf("Esc 未回設定頁底列提示項：mode=%d pick=%v", d.mode, d.settingAt(d.pick))
	}

	// 2. 精簡檔位：一鍵套用並即時更新預覽；在「未顯示」區連按 Enter 依序開啟不倒退不跨區，在「顯示中」末尾連按 Enter 關閉不跨區
	choosePreset("精簡")
	if d.hub.conf.Hints == nil || !slices.Equal(*d.hub.conf.Hints, minimalHintIDs) {
		t.Fatalf("精簡檔位 = %v", d.hub.conf.Hints)
	}
	if s := screen(d); !strings.Contains(s, "Enter 接續") || !strings.Contains(s, "q 離開") {
		t.Errorf("編輯頁預覽未更新：\n%s", s)
	}
	// 精簡有 7 項（1..7），未顯示從 8 開始：8=move、9=read、10=fold；停在 9(read) 連按兩次 Enter 應依序開 read、fold，不可倒退開 move
	d.hintPick = 9
	press(d, "enter")
	if got := d.activeHintIDs(); got[len(got)-1] != "read" || d.hintPick != 10 {
		t.Fatalf("未顯示開啟 read 後游標錯誤：active=%v pick=%d", got, d.hintPick)
	}
	press(d, "enter")
	if got := d.activeHintIDs(); got[len(got)-1] != "fold" || d.hintPick != 11 {
		t.Fatalf("未顯示連按開啟 fold 後游標錯誤：active=%v pick=%d", got, d.hintPick)
	}
	// 停在顯示中最後一項（9=fold）連按兩次 Enter 應先關 fold 再關 read，不可跨進未顯示區
	d.hintPick = len(d.activeHintIDs())
	press(d, "enter")
	if got := d.activeHintIDs(); slices.Contains(got, "fold") || d.hintPick != len(got) {
		t.Fatalf("關閉最後顯示項後游標不應跨入未顯示區：active=%v pick=%d", got, d.hintPick)
	}
	press(d, "enter")
	if got := d.activeHintIDs(); slices.Contains(got, "read") || d.hintPick != len(got) {
		t.Fatalf("連關顯示中末尾項失敗：active=%v pick=%d", got, d.hintPick)
	}

	// 預覽在預設檔位折行時不可把鍵名與說明拆兩行、折行首不可有空白，且標題不誤稱「省略最後 N 項」
	choosePreset("預設")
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
					// 鍵名後應緊接說明 run，不會孤零零落在行尾
					idx := slices.Index(ls[i], r)
					if idx == len(ls[i])-1 {
						t.Errorf("%v 預覽第 %d 行把鍵名 %q 與說明拆開：%#v", size, i, r.text, ls[i])
					}
				}
			}
		}
	}
	d.resize(181, 54)

	// 3. 全部隱藏：底列為空，預覽與設定都看得到提示，d.note 與 ? 照常可用
	choosePreset("全部隱藏")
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

	// 4. 從全部隱藏依序開啟：命名 → 找 → 離開，再用 ← / → / Shift+↑ 直接調順序
	chooseItem("命名")
	chooseItem("找")
	chooseItem("離開")
	if d.hub.conf.Hints == nil || !slices.Equal(*d.hub.conf.Hints, []string{"name", "find", "quit"}) {
		t.Fatalf("hints = %v", d.hub.conf.Hints)
	}
	// 把第 3 項「離開」用 ← 移到第 2 位，再用 Shift+↑ 移到第 1 位，游標要跟著走
	d.hintPick = 3
	press(d, "left")
	if !slices.Equal(*d.hub.conf.Hints, []string{"name", "quit", "find"}) || d.hintPick != 2 {
		t.Fatalf("← 上移失敗：hints=%v pick=%d", *d.hub.conf.Hints, d.hintPick)
	}
	press(d, "shift+up")
	if !slices.Equal(*d.hub.conf.Hints, []string{"quit", "name", "find"}) || d.hintPick != 1 {
		t.Fatalf("Shift+↑ 上移失敗：hints=%v pick=%d", *d.hub.conf.Hints, d.hintPick)
	}
	// 再用 → 移回第 2 位，最後點行尾 ↓ 移回第 3 位
	press(d, "right")
	if !slices.Equal(*d.hub.conf.Hints, []string{"name", "quit", "find"}) || d.hintPick != 2 {
		t.Fatalf("→ 下移失敗：hints=%v pick=%d", *d.hub.conf.Hints, d.hintPick)
	}
	press(d, "right")
	if !slices.Equal(*d.hub.conf.Hints, []string{"name", "find", "quit"}) || d.hintPick != 3 {
		t.Fatalf("再按 → 下移失敗：hints=%v pick=%d", *d.hub.conf.Hints, d.hintPick)
	}
	// 點第 2 項的 ↑ 按鈕把「找」移到第 1 位
	screen(d)
	xUp, yUp := find(t, d, "↑", d.sky.rows)
	click(d, xUp, yUp)
	if !slices.Equal(*d.hub.conf.Hints, []string{"find", "name", "quit"}) {
		t.Fatalf("點 ↑ 調序失敗：hints=%v", *d.hub.conf.Hints)
	}
	d.hintPick = 1
	press(d, "right")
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

	// 各寬度在清單與底列提示編輯頁皆不爆版；窄窗自訂檔位退回單值時不得重複印出兩次「自訂」
	openHints()
	for _, w := range []int{40, 60, 100, 181} {
		d.resize(w, 30)
		for y, l := range d.draw() {
			if aw := ansi.StringWidth(l); aw != w {
				t.Fatalf("編輯頁寬 %d 第 %d 列寬 %d", w, y, aw)
			}
		}
	}
	if ls, _ := d.hintLines(24); true {
		var row string
		for _, r := range ls[slices.IndexFunc(ls, func(l line) bool { return len(l) > 0 && strings.HasPrefix(l[0].text, "檔位") })] {
			row += r.text
		}
		if strings.Count(row, "自訂") != 1 {
			t.Errorf("窄窗自訂檔位重複印出備註：%q", row)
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

	// 窄視窗搜尋時，自訂提示省略應先省使用者選的項目，保留 Esc 清掉搜尋
	all := defaultHintIDs()
	d.hub.conf.Hints = &all
	d.resize(80, 30)
	press(d, "/", "名字", "enter")
	if got := footer(); !strings.Contains(got, "Esc 清掉搜尋") {
		t.Errorf("窄視窗搜尋時 Esc 清掉搜尋被砍掉：%q", got)
	}
	press(d, "esc")
	// 改過 ? 按鍵後，全部隱藏預覽說明也要跟著顯示新鍵名
	d.hub.conf.Keys = keymap{"help": "F"}
	d.resize(181, 54)
	choosePreset("全部隱藏")
	if s := screen(d); !strings.Contains(s, "F 仍可用") {
		t.Errorf("改過 ? 綁定後，全部隱藏預覽仍寫死 ?：\n%s", s)
	}
	d.hub.conf.Keys = nil

	// 點「預設」還原
	choosePreset("預設")
	if d.hub.conf.Hints != nil {
		t.Errorf("還原預設後 hints 還在：%v", d.hub.conf.Hints)
	}
	backToList()
	if got := footer(); !strings.Contains(got, "Enter 接續") || !strings.Contains(got, "? 全部按鍵") {
		t.Errorf("還原預設後底列：%q", got)
	}
}

// 設定頁枚舉項直接全列：滑鼠點哪個就選哪個、←→ 左右切換不誤退出、非選項列 ← 仍退出、自訂天數照顯示、極窄不爆版
func TestSettingsInlineOptions(t *testing.T) {
	d := fakeDesk(t, 4, 1)
	d.resize(181, 54)
	press(d, ",")
	s := screen(d)
	for _, want := range []string{"中文", "English", "大字", "一般字", "選中對話", "現在", "7 天", "14 天", "30 天", "不限"} {
		if !strings.Contains(s, want) {
			t.Errorf("設定頁沒全列出選項 %q：\n%s", want, s)
		}
	}

	clickOn(t, d, "不限", d.sky.rows)
	if d.hub.conf.Ask.days() != 0 {
		t.Fatalf("點「不限」後 days = %d", d.hub.conf.Ask.days())
	}
	clickOn(t, d, "7 天", d.sky.rows)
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

	clickOn(t, d, "現在", d.sky.rows)
	if !d.skyNow() {
		t.Error("點「現在」沒切換頂欄時間")
	}
	clickOn(t, d, "選中對話", d.sky.rows)
	if d.skyNow() {
		t.Error("點「選中對話」沒切回頂欄時間")
	}

	// 非選項列（欄寬）按 ← 仍照舊離開設定頁
	d.pick = 6
	if press(d, "left"); d.mode != atList {
		t.Errorf("非選項列按 ← 沒離開設定頁：mode=%d", d.mode)
	}

	// config 手改非預設天數（21 天）時，設定頁也要列出來並標為選中
	custom := 21
	d.hub.conf.Ask.Days = &custom
	press(d, ",")
	if s := screen(d); !strings.Contains(s, "21 天") {
		t.Errorf("自訂天數 21 天沒顯示在設定頁：\n%s", s)
	}
	d.hub.conf.Ask.Days = nil

	// 點選項右側空白不能誤觸發切換
	x, y := find(t, d, "English", d.sky.rows)
	click(d, x+cells("English")+3, y)
	if english {
		t.Error("點 English 右側空白誤切換語言")
	}

	// 極窄視窗（40/64/68/100/181）不爆版，且沒有黏在選項後的孤立省略號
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
		if w == 100 {
			if s := screen(d); !strings.Contains(s, "7 天") || !strings.Contains(s, "不限") {
				t.Errorf("100 寬應能橫向全列天數選項：\n%s", s)
			}
		}
	}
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
}

// 焦點效果：預設柔光、設定頁依「關 / 柔光 / 光束」切換存檔、光束跨分隔線無跳階、呼吸點底色同步
func TestFocusLight(t *testing.T) {
	d := fakeDesk(t, 20, 5)
	d.resize(181, 54)
	if d.focusMode() != focusSoft {
		t.Fatalf("預設焦點效果 = %v，應為柔光", d.focusMode())
	}

	press(d, ",")
	s := screen(d)
	iOff, iSoft, iBeam := strings.Index(s, "關"), strings.Index(s, "[柔光]"), strings.Index(s, "光束")
	if iOff < 0 || iSoft < 0 || iBeam < 0 || !(iOff < iSoft && iSoft < iBeam) {
		t.Fatalf("焦點效果選項順序不對：\n%s", s)
	}
	clickOn(t, d, "光束", d.sky.rows)
	if d.focusMode() != focusBeam || !strings.Contains(readFile(t, configPath(d.hub.home)), `"beam"`) {
		t.Fatalf("切到光束失敗：mode=%v", d.focusMode())
	}
	clickOn(t, d, "關", d.sky.rows)
	if d.focusMode() != focusOff || !strings.Contains(readFile(t, configPath(d.hub.home)), `"off"`) {
		t.Fatalf("切到關失敗：mode=%v", d.focusMode())
	}
	clickOn(t, d, "柔光", d.sky.rows)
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

// 設定頁「清單與檢視」：持久檢視／篩選狀態皆可在設定頁直接切換、寫入 view.json，且說明鍵名跟隨改鍵更新
func TestSettingsViewToggles(t *testing.T) {
	e := newEnv(t)
	e.claude("n1", "cli")
	must(t, e.hub.SetName("claude:n1", "甲"))
	e.claude("u1", "cli")
	e.claude("a1", "sdk-cli")
	d := newDesk(e.hub)
	d.resize(181, 54)

	press(d, ",")
	s := screen(d)
	for _, want := range []string{"清單與檢視", "檢視畫面", "清單分組", "清單範圍", "只看工具", "作息圖顯示"} {
		if !strings.Contains(s, want) {
			t.Fatalf("設定頁少了 %q：\n%s", want, s)
		}
	}

	// 1. 清單範圍：只看命名 → 含未命名 → 含自動化 → 只看命名
	clickOn(t, d, "含未命名", d.sky.rows)
	if !d.unnamed || d.auto || len(d.found) != 2 {
		t.Fatalf("點含未命名後：unnamed=%v auto=%v found=%d", d.unnamed, d.auto, len(d.found))
	}
	clickOn(t, d, "含自動化", d.sky.rows)
	if !d.unnamed || !d.auto || len(d.found) != 3 {
		t.Fatalf("點含自動化後：unnamed=%v auto=%v found=%d", d.unnamed, d.auto, len(d.found))
	}

	// 2. 清單分組：依專案
	clickOn(t, d, "依專案", d.sky.rows)
	if !d.byProj {
		t.Error("點依專案沒有切換")
	}

	// 3. 只看工具：claude → codex → 全部
	clickOn(t, d, "codex", d.sky.rows)
	if d.only != "codex" || len(d.found) != 0 {
		t.Fatalf("點 codex 後：only=%q found=%d", d.only, len(d.found))
	}
	clickOn(t, d, "全部", d.sky.rows)
	if d.only != "" || len(d.found) != 3 {
		t.Fatalf("點全部後：only=%q found=%d", d.only, len(d.found))
	}

	// 4. 作息圖顯示：只看選中這段
	clickOn(t, d, "只看選中這段", d.sky.rows)
	if !d.alone {
		t.Error("點只看選中這段沒有切換")
	}

	// 5. 檢視畫面：從中間欄進設定切到作息圖，離開設定頁後應重設焦點並直接進入作息圖
	press(d, "esc", "right", ",")
	if d.focus != onTalk {
		t.Fatalf("測試前提：應在中間欄，拿到 focus=%d", d.focus)
	}
	clickOn(t, d, "作息圖", d.sky.rows)
	if !d.inChart || d.focus != onList {
		t.Fatalf("點作息圖沒有切換或未重設焦點：inChart=%v focus=%d", d.inChart, d.focus)
	}
	press(d, "esc")
	if !d.chartShown() {
		t.Error("離開設定頁後沒有進入作息圖")
	}

	// 重開 desk，全部狀態應從 view.json 還原
	again := newDesk(e.hub)
	if !again.unnamed || !again.auto || !again.byProj || !again.alone || !again.inChart || again.only != "" {
		t.Fatalf("重開後 view.json 未還原：unnamed=%v auto=%v byProj=%v alone=%v inChart=%v only=%q",
			again.unnamed, again.auto, again.byProj, again.alone, again.inChart, again.only)
	}

	// 改鍵後，設定頁「清單與檢視」的按鍵提示要跟著變
	d.hub.conf.Keys = keymap{"project": "P", "unnamed": "U", "auto": "A", "tool": "T", "only": "V"}
	press(d, ",")
	s = screen(d)
	for _, want := range []string{"按 P 切換", "按 U / A 切換", "按 T 切換", "按 V 切換"} {
		if !strings.Contains(s, want) {
			t.Errorf("改鍵後說明未同步更新 %q：\n%s", want, s)
		}
	}
	d.hub.conf.Keys = nil

	// 極窄至寬視窗不爆版
	for _, w := range []int{40, 64, 68, 100, 181} {
		d.resize(w, 30)
		d.t = 9
		for y, l := range d.draw() {
			if aw := ansi.StringWidth(l); aw != w {
				t.Fatalf("清單與檢視設定頁寬 %d 第 %d 列寬 %d", w, y, aw)
			}
		}
	}
}
