package src

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// UserPromptSubmit 在交給模型前攔下命名句。agy 的 PreInvocation 收到時，這句已經進入對話。
func Hook(home, tool string, in io.Reader, stdout, stderr io.Writer) int {
	var p struct {
		SessionID          string `json:"session_id"`
		Prompt             string `json:"prompt"`
		TranscriptPath     string `json:"transcript_path"`
		HookEventName      string
		ConversationID     string
		RootConversationID string
		LastUserInput      string
		InvocationNum      int
		Transcript         string `json:"transcriptPath"`
	}
	if json.NewDecoder(in).Decode(&p) != nil {
		return 0
	}
	pre := tool == "agy" && p.HookEventName == "PreInvocation"
	if pre {
		if p.RootConversationID != "" && p.RootConversationID != p.ConversationID {
			return 0
		}
		p.SessionID, p.Prompt = p.ConversationID, p.LastUserInput
	}
	name, ok := namePrompt(p.Prompt)
	if !ok || pre && agyAnswered(p.Transcript) {
		return 0
	}
	h := NewHub(home)
	defer h.Close()
	msg := nameSession(h, Session{Tool: tool, ID: p.SessionID, Path: p.TranscriptPath}, name)
	if pre {
		result := map[string]any{"injectSteps": []any{map[string]any{"errorMessage": map[string]string{"userMessage": msg}}}}
		if p.InvocationNum == 0 { // 中途插話只回報命名，讓手上的工作繼續
			result["terminationBehavior"] = "terminate"
		}
		json.NewEncoder(stdout).Encode(result)
		return 0
	}
	if tool == "agy" {
		json.NewEncoder(stdout).Encode(map[string]string{"decision": "deny", "reason": msg})
		return 0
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

// namePrompt 認出 "aise" 和 "aise 名字"。名字不會換行：多行訊息是在討論 aise，放行
func namePrompt(prompt string) (name string, ok bool) {
	prompt = strings.TrimSpace(prompt)
	name, ok = strings.CutPrefix(prompt, "aise")
	if !ok || strings.Contains(prompt, "\n") || name != "" && name[0] != ' ' && name[0] != '\t' {
		return "", false
	}
	return strings.Join(strings.Fields(name), " "), true
}

// nameSession 存下名字，沒給名字就查現在的；回傳給 user 看的一句話
func nameSession(h *Hub, s Session, name string) string {
	if s.ID == "" {
		return tr("aise: hook 沒收到 session id，沒有存名字", "aise: the hook got no session id, so the name was not saved")
	}
	if name == "" {
		if h.err != nil {
			return fmt.Sprintf(tr("aise: 讀不到名字：%v", "aise: couldn't read the names: %v"), h.err)
		}
		if _, saved := h.names[s.Key()]; !saved && s.Tool == "agy" {
			s.Name = readAgyHistory(agyHistoryPath(h.home))[s.ID].name
		}
		id := "\nID  " + s.ID
		if cur := h.DisplayName(s); cur != "" {
			return tr("aise: 目前名字：", "aise: current name: ") + cur + id
		}
		return tr("aise: 還沒命名，用 aise <名字> 命名", "aise: no name yet. Name it with: aise <name>") + id
	}
	if err := h.Rename(s, name); err != nil {
		return fmt.Sprintf(tr("aise: 命名失敗：%v", "aise: couldn't save the name: %v"), err)
	}
	return tr("aise: 已命名：", "aise: named: ") + name
}
