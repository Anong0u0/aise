package src

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Anong0u0/aise/src/startup"
)

// UserPromptSubmit 在交給模型前攔下命名句。agy 的 PreInvocation 收到時，這句已經進入對話。
func Hook(home, cli string, in io.Reader, stdout, stderr io.Writer) int {
	return applyNaming(home, cli, startup.ReadHook(cli, in), stdout, stderr)
}

func applyNaming(home, cli string, p *startup.Naming, stdout, stderr io.Writer) int {
	if p == nil || p.Pre && agyAnswered(p.Transcript) {
		return 0
	}
	h := &Hub{home: home, tools: []tool{&claudeTool{}}}
	if p.Name == "" {
		h.names, h.err = readMap[string](h.namesPath())
	}
	msg, saved := nameSession(h, Session{Tool: cli, ID: p.SessionID, Name: p.SessionName, Path: p.TranscriptPath}, p.Name)
	if p.Pre {
		result := map[string]any{"injectSteps": []any{map[string]any{"errorMessage": map[string]string{"userMessage": msg}}}}
		if p.Initial { // 中途插話只回報命名，讓手上的工作繼續
			result["terminationBehavior"] = "terminate"
		}
		json.NewEncoder(stdout).Encode(result)
		return 0
	}
	if cli == "agy" {
		json.NewEncoder(stdout).Encode(map[string]string{"decision": "deny", "reason": msg})
		return 0
	}
	if cli == "pi" && saved { // 擴充拿去改 pi 自己的名稱
		fmt.Fprint(stdout, p.Name)
	}
	fmt.Fprintln(stderr, msg)
	return 2
}

// 背景工作收尾會帶著上一句再進來，invocationNum 也可能歸零。
func agyAnswered(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return false
	}
	for l := range linesBackward(f, st.Size()) {
		var step struct{ Type, Source, Error string }
		if json.Unmarshal(l, &step) != nil {
			continue
		}
		if step.Type == "USER_INPUT" && step.Source == "USER_EXPLICIT" {
			return false
		}
		if step.Type == "ERROR_MESSAGE" && strings.HasPrefix(step.Error, "aise:") {
			return true
		}
	}
	return false
}

// nameSession 存下名字，沒給名字就查現在的；msg 是給 user 看的一句話
func nameSession(h *Hub, s Session, name string) (msg string, saved bool) {
	if s.ID == "" {
		return tr("aise: hook 沒收到 session id，沒有存名字", "aise: the hook got no session id, so the name was not saved"), false
	}
	if name == "" {
		if h.err != nil {
			return fmt.Sprintf(tr("aise: 讀不到名字：%v", "aise: couldn't read the names: %v"), h.err), false
		}
		if _, saved := h.names[s.Key()]; !saved && s.Tool == "agy" {
			s.Name = readAgyHistory(agyHistoryPath(h.home))[s.ID].name
		}
		id := "\nID  " + s.ID
		if cur := h.DisplayName(s); cur != "" {
			return tr("aise: 目前名字：", "aise: current name: ") + cur + id, false
		}
		return tr("aise: 還沒命名，用 aise <名字> 命名", "aise: no name yet. Name it with: aise <name>") + id, false
	}
	if err := h.Rename(s, name); err != nil {
		return fmt.Sprintf(tr("aise: 命名失敗：%v", "aise: couldn't save the name: %v"), err), false
	}
	return tr("aise: 已命名：", "aise: named: ") + name, true
}
