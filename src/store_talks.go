package src

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

func (r reply) opening() string {
	for l := range strings.SplitSeq(r.text, "\n") {
		if l = oneLine(strings.TrimLeft(emphasis.Replace(l), "# ")); l != "" {
			return l
		}
	}
	return ""
}

// said 是你說過的一句。只記得順序的(agy)，at 是零
type said struct {
	at   time.Time
	text string
}

type replyState uint8

const (
	replyNone    replyState = iota // 還沒回
	replyDone                      // 回了你最後一句
	replyPartial                   // 做到一半，還沒給最後答覆
	replyStale                     // 這是你上一句的回覆
	replyUnread                    // 讀不到
)

type reply struct {
	text  string
	at    time.Time
	state replyState
	ask   string // 它最後在問你的那句
}

// talks 是每段對話的內容：你說過的話和它最後的回覆
type talks struct {
	history map[string]*historyFile // 幾個帳號連到同一份歷史時只讀一次
	byDir   map[string]*historyFile
	replies map[string]storedReply
}

type talk struct {
	said  []said
	reply reply
}

type historyFile struct {
	path, mark string
	said       map[string][]said // 對話 id → 舊到新
}

type storedReply struct {
	mark string
	last time.Time
	reply
}

func newTalks(dirs map[string][]string) *talks {
	t := &talks{history: map[string]*historyFile{}, byDir: map[string]*historyFile{}, replies: map[string]storedReply{}}
	for _, dirs := range dirs {
		for _, dir := range dirs {
			p := filepath.Join(dir, "history.jsonl")
			key := realPath(p)
			if t.history[key] == nil {
				t.history[key] = &historyFile{path: p}
			}
			t.byDir[dir] = t.history[key]
		}
	}
	return t
}

func (t *talks) said(s Session) []said {
	if s.Talk != nil {
		return s.Talk.said
	}
	if h := t.byDir[s.DataDir]; h != nil {
		return h.said[s.ID]
	}
	return nil
}

// refresh 重讀有變過的歷史檔
func (t *talks) refresh() {
	var wg sync.WaitGroup
	for _, h := range t.history {
		wg.Go(h.refresh)
	}
	wg.Wait()
}

func (h *historyFile) refresh() {
	mark := fileMark(h.path)
	if mark == h.mark {
		return
	}
	raw, err := os.ReadFile(h.path)
	if err != nil {
		return
	}
	parts := make([]map[string][]said, min(8, runtime.NumCPU()))
	var wg sync.WaitGroup
	for i, chunk := range splitLines(raw, len(parts)) {
		wg.Go(func() { parts[i] = parseHistory(filepath.Dir(h.path), chunk) })
	}
	wg.Wait()
	h.mark, h.said = mark, map[string][]said{}
	for _, part := range parts {
		for id, ss := range part {
			h.said[id] = append(h.said[id], ss...)
		}
	}
}

// splitLines 把檔案切成差不多大的幾塊，都切在換行上
func splitLines(raw []byte, n int) [][]byte {
	var out [][]byte
	for size := len(raw)/n + 1; len(raw) > 0; {
		end := len(raw)
		if size < end {
			if i := bytes.IndexByte(raw[size:], '\n'); i >= 0 {
				end = size + i + 1
			}
		}
		out, raw = append(out, raw[:end]), raw[end:]
	}
	return out
}

// 斜線指令和「aise 名字」不算你說過的話
var commandRe = pattern(`^/[\pL\pN_:-]+(\s.*)?$|^aise(\s|$)`)

func parseHistory(dir string, raw []byte) map[string][]said {
	out := map[string][]said{}
	for l := range bytes.Lines(raw) {
		var row struct { // 前三個是 claude，後三個是 codex
			SessionID      string
			Display        string
			Timestamp      int64
			ID             string `json:"session_id"`
			Text           string
			Ts             int64
			PastedContents map[string]struct {
				Content     *string
				ContentHash string
			}
		}
		if json.Unmarshal(l, &row) != nil {
			continue
		}
		id, text, at := row.SessionID, row.Display, time.UnixMilli(row.Timestamp)
		if id == "" {
			id, text, at = row.ID, row.Text, time.Unix(row.Ts, 0)
		}
		for n, p := range row.PastedContents {
			body := ""
			if p.Content != nil {
				body = *p.Content
			} else if b, err := os.ReadFile(filepath.Join(dir, "paste-cache", p.ContentHash+".txt")); err == nil {
				body = string(b)
			}
			text = replacePaste(text, n, body)
		}
		text = tidySaid(pasteRe().ReplaceAllString(text, tr("（貼上的內容）", "(pasted text)")))
		if id != "" && text != "" && !commandRe().MatchString(text) {
			out[id] = append(out[id], said{at, text})
		}
	}
	return out
}

var pasteRe = pattern(`\[Pasted text #\d+(?: \+\d+ lines)?\]`)

// replacePaste 把 [Pasted text #n] 換成貼上內容的第一行
func replacePaste(text, n, body string) string {
	first, count := "", 0
	for l := range strings.Lines(body) {
		if count++; first == "" {
			first = strings.Trim(strings.TrimRight(l, "\n"), " `\t\r")
		}
	}
	label := tr("（貼上的內容）", "(pasted text)")
	if first != "" {
		label = fmt.Sprintf(tr("「%s」（貼上 %d 行）", "“%s” (pasted, %d lines)"), trim(first, 60), count)
	}
	return pasteRe().ReplaceAllStringFunc(text, func(m string) string {
		if rest := strings.TrimPrefix(m, "[Pasted text #"+n); rest != m && (rest[0] == ' ' || rest[0] == ']') {
			return label
		}
		return m
	})
}

func tidySaid(s string) string {
	s = strings.ReplaceAll(s, "```", " ")
	return oneLine(anyLink().ReplaceAllString(s, "$1"))
}

// linesBackward 從檔尾往前一行一行給
func linesBackward(f io.ReaderAt, size int64) iter.Seq[[]byte] {
	return func(yield func([]byte) bool) {
		var rest []byte // 開頭還在前一塊的那一行
		for end, block := size, int64(64<<10); end > 0; {
			start := max(0, end-block)
			buf := make([]byte, end-start, end-start+int64(len(rest)))
			if n, _ := f.ReadAt(buf, start); int64(n) < end-start {
				return
			}
			buf = append(buf, rest...)
			for {
				i := bytes.LastIndexByte(buf, '\n')
				if i < 0 {
					break
				}
				if !yield(buf[i+1:]) {
					return
				}
				buf = buf[:i]
			}
			if rest, end = buf, start; int64(len(rest)) >= block { // 一行就超過一塊：加大，免得同一行反覆搬
				block *= 2
			}
		}
		if len(rest) > 0 {
			yield(rest)
		}
	}
}

// speaker 的回覆要從對話檔尾找。spoken 讀一行紀錄，是它說的話才有字；final 是最後答覆，不是做到一半的說明
type speaker interface {
	spoken(l []byte) (text string, at time.Time, final bool)
}

// lastReply 從對話檔尾找它最後的回覆；last 是你最後一句的時間，比這早的就是舊的
func lastReply(by speaker, path string, last time.Time) reply {
	f, err := os.Open(path)
	if err != nil {
		return reply{state: replyUnread}
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return reply{state: replyUnread}
	}
	var partial reply
	for l := range linesBackward(f, st.Size()) {
		text, at, final := by.spoken(l)
		if text == "" {
			continue
		}
		fresh := !at.Before(last.Add(-time.Second))
		switch {
		case final && fresh:
			return reply{text, at, replyDone, question(text)}
		case !fresh && partial.text != "": // 已經回到你最後一句之前
			return partial
		case final:
			return reply{text: text, at: at, state: replyStale}
		case fresh && partial.text == "":
			partial = reply{text: text, at: at, state: replyPartial}
		}
	}
	return partial
}

// record 是 claude、codex 對話檔的一行
type record struct {
	Type             string
	Timestamp        time.Time
	IsSidechain      bool
	Message, Payload struct {
		Type, Role, Phase, Model string
		Content                  []struct{ Type, Text string }
	}
}

func readRecord(l []byte) (r record, ok bool) {
	return r, bytes.Contains(l, []byte(`"assistant"`)) && json.Unmarshal(l, &r) == nil
}

func joinText(content []struct{ Type, Text string }) string {
	var parts []string
	for _, c := range content {
		if c.Type == "text" || c.Type == "output_text" {
			parts = append(parts, c.Text)
		}
	}
	return strings.TrimSpace(plain(strings.Join(parts, "\n")))
}

type replyJob struct {
	by   speaker
	path string
	last time.Time
}

// read 同時讀好幾段的回覆；檔案和你最後一句都沒變的沿用上次的。可以在背景跑
func (j replyJob) read(old storedReply) storedReply {
	mark := fileMark(j.path)
	if old.mark == mark && old.last.Equal(j.last) {
		return old
	}
	return storedReply{mark, j.last, lastReply(j.by, j.path, j.last)}
}

func readReplies(jobs []replyJob, old []storedReply) []storedReply {
	out := make([]storedReply, len(jobs))
	var wg sync.WaitGroup
	next := make(chan int)
	for range min(len(jobs), runtime.NumCPU()) {
		wg.Go(func() {
			for i := range next {
				out[i] = jobs[i].read(old[i])
			}
		})
	}
	for i := range jobs {
		next <- i
	}
	close(next)
	wg.Wait()
	return out
}

func fileMark(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return "-"
	}
	return fmt.Sprintf("%d:%d", st.Size(), st.ModTime().UnixNano())
}
