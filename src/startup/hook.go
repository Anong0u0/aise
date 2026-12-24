// Package startup 只依賴標準庫，讓一般訊息可以在載入資料庫和畫面套件前放行。
package startup

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
)

type Naming struct {
	SessionID, SessionName, TranscriptPath, Transcript, Name string
	Pre, Initial                                             bool
}

// CLI 一次只處理一個事件。設定有錯時讓 main 照常報錯，不先消耗 stdin。
var Pending *Naming
var Language string

func IsHookTool(name string) bool {
	return name == "claude" || name == "codex" || name == "agy" || name == "pi" || name == "omp"
}

func init() {
	if len(os.Args) != 3 || os.Args[1] != "hook" || !IsHookTool(os.Args[2]) {
		return
	}
	home, err := os.UserHomeDir()
	var cfg Config[map[string]string, Ask]
	if err != nil || ReadConfig(home, &cfg) != nil {
		return
	}
	Language = cfg.Lang
	Pending = ReadHook(os.Args[2], os.Stdin)
	if Pending == nil {
		os.Exit(0)
	}
}

type event struct {
	SessionID          string `json:"session_id"`
	SessionName        string `json:"session_name"` // 在工具裡取的名字，只有 pi 的擴充會給
	Prompt             string `json:"prompt"`
	TranscriptPath     string `json:"transcript_path"`
	HookEventName      string
	ConversationID     string
	RootConversationID string
	LastUserInput      string
	InvocationNum      int
	Transcript         string `json:"transcriptPath"`
}

func ReadHook(cli string, in io.Reader) *Naming {
	p := readHook(in)
	if p == nil {
		return nil
	}
	pre := cli == "agy" && p.HookEventName == "PreInvocation"
	if pre {
		if p.RootConversationID != "" && p.RootConversationID != p.ConversationID {
			return nil
		}
		p.SessionID, p.Prompt = p.ConversationID, p.LastUserInput
	}
	name, ok := namePrompt(p.Prompt)
	if !ok {
		return nil
	}
	return &Naming{p.SessionID, p.SessionName, p.TranscriptPath, p.Transcript, name, pre, p.InvocationNum == 0}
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

// 一次只讀一個事件，不能等對方關閉 stdin。只找物件邊界，可能是命名時仍由 JSON 解碼器驗證。
var hookBuffers = sync.Pool{New: func() any { b := make([]byte, 0, 4096); return &b }}

func readHook(in io.Reader) *event {
	buf := hookBuffers.Get().(*[]byte)
	defer hookBuffers.Put(buf)
	b := (*buf)[:0]
	depth, quoted := 0, 0
	possible := false
	for {
		if len(b) == cap(b) {
			b = slices.Grow(b, 2*cap(b))
			*buf = b[:0]
		}
		start := len(b)
		n, err := in.Read(b[start:cap(b)])
		b = b[:start+n]
		for i := start; i < len(b); i++ {
			if quoted != 0 {
				j := bytes.IndexByte(b[i:], '"')
				if j < 0 {
					break
				}
				i += j
				escaped := false
				for k := i - 1; k >= 0 && b[k] == '\\'; k-- {
					escaped = !escaped
				}
				if !escaped {
					if !possible && i-quoted >= 4 && (i+1 == len(b) || b[i+1] != ':') {
						// 只有字串開頭能命名。前四個位元組有跳脫時交給 JSON 解碼器。
						possible = mayName(b[quoted:i])
					}
					quoted = 0
				}
				continue
			}
			switch b[i] {
			case ' ', '\n', '\r', '\t':
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					if !possible {
						return nil
					}
					var p event
					if json.Unmarshal(b[:i+1], &p) != nil {
						return nil
					}
					return &p
				}
			case '"':
				quoted = i + 1
			}
			if depth <= 0 && b[i] > ' ' {
				return nil
			}
		}
		if err != nil {
			return nil
		}
		if quoted == 0 || len(b) < 4096 {
			// 短讀或在欄位之間中斷，由標準解碼器區分語法錯誤和還沒傳完。
			var p event
			if json.NewDecoder(io.MultiReader(bytes.NewReader(b), in)).Decode(&p) != nil {
				return nil
			}
			return &p
		}
	}
}

func mayName(v []byte) bool {
	if v[0] <= ' ' || v[0] >= 0x80 {
		v = bytes.TrimSpace(v)
	}
	if len(v) < 4 {
		return false
	}
	for i := range 4 {
		if v[i] != "aise"[i] {
			return v[i] == '\\'
		}
	}
	return true
}
