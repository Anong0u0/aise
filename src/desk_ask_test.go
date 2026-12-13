package src

import (
	"testing"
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
