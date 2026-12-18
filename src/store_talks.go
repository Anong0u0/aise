package src

import (
	"bufio"
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"hash/maphash"
	"io"
	"iter"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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
	size       int64
	seed       maphash.Seed
	hash       uint64
	complete   bool
	rows       map[string]*historyRows
}
type historyRows struct {
	pending [][2]int64
	lines   int
	said    []said
}

type storedReply struct {
	mark string
	last time.Time
	sig  [2]int64
	id   identity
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
		if rows := h.rows[s.ID]; rows != nil {
			if len(rows.pending) != 0 {
				t.prepare([]Session{s})
			}
			return rows.said
		}
	}
	return nil
}

func (t *talks) prepare(sessions []Session) {
	type task struct {
		f     *os.File
		id    string
		r     *historyRows
		spans [][2]int64
	}
	files := make(map[*historyFile]*os.File)
	var work []task
	for i := range sessions {
		s := &sessions[i]
		h := t.byDir[s.DataDir]
		if h == nil || s.Talk != nil {
			continue
		}
		r := h.rows[s.ID]
		if r == nil || len(r.pending) == 0 {
			continue
		}
		f, ok := files[h]
		if !ok {
			f, _ = os.Open(h.path)
			if f != nil {
				defer f.Close()
			}
			files[h] = f
		}
		if f != nil {
			work = append(work, task{f, s.ID, r, r.pending})
			r.pending = nil // 同一份歷史可能從不只一個帳號看到，只交給一個 worker
		}
	}
	parallel(len(work), func(i int) {
		j := work[i]
		buf := tailBuffers.Get().(*tailBuffer)
		defer tailBuffers.Put(buf)
		dir := filepath.Dir(j.f.Name())
		out := slices.Grow(j.r.said, j.r.lines)
		j.r.lines = 0
		for k, span := range j.spans {
			start, size := span[0], span[1]
			data := buf.data[:]
			if size > int64(len(data)) {
				data = make([]byte, size)
			}
			if _, err := j.f.ReadAt(data[:size], start); err != nil {
				j.r.pending = j.spans[k:]
				break
			}
			for line := range bytes.Lines(data[:size]) {
				if id, msg := parseHistory(dir, line, buf.scratch[:]); id == j.id && msg.text != "" {
					out = append(out, msg)
				}
			}
		}
		j.r.said = out
	})
}

// refresh 先分出每段對話的位置。平常只看有名字的，不必解碼或保留整份歷史。
func (t *talks) refresh() {
	var wg sync.WaitGroup
	for _, h := range t.history {
		wg.Go(h.refresh)
	}
	wg.Wait()
}

func (h *historyFile) refresh() {
	f, err := os.Open(h.path)
	if err != nil {
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return
	}
	sig, id := signature(f, st)
	mark := stamp(sig, id)
	if mark == h.mark && id != (identity{}) {
		return
	}
	var sum maphash.Hash
	var at int64
	// 沒有檔案版本時，同長度也核對內容。從結尾續讀則還需要前一行已經寫完。
	if h.mark != "" && (st.Size() == h.size || h.complete && st.Size() > h.size) {
		sum.SetSeed(h.seed)
		if n, err := io.CopyN(&sum, f, h.size); err == nil && n == h.size && sum.Sum64() == h.hash {
			if n == st.Size() {
				h.mark = mark
				return
			}
			at = n
		} else {
			sum.Reset()
			if _, err := f.Seek(0, io.SeekStart); err != nil {
				return
			}
		}
	}
	if at == 0 {
		h.rows = make(map[string]*historyRows)
	}
	stream := io.TeeReader(io.LimitReader(f, st.Size()-at), &sum)
	r := bufio.NewReaderSize(stream, 64<<10)
	for at < st.Size() {
		line, err := r.ReadSlice('\n')
		if err == bufio.ErrBufferFull {
			first := bytes.Clone(line)
			line, err = r.ReadBytes('\n')
			line = append(first, line...)
		}
		if err != nil && (err != io.EOF || len(line) == 0) {
			h.mark = ""
			return
		}
		n := int64(len(line))
		if id := historyID(line); len(id) != 0 {
			rows := h.rows[string(id)]
			if rows == nil {
				rows = &historyRows{}
				h.rows[string(id)] = rows
			}
			// 同一段對話常連續寫入好幾行，記成一次能讀完的一塊。
			rows.lines++
			k := len(rows.pending) - 1
			if k >= 0 && rows.pending[k][0]+rows.pending[k][1] == at && rows.pending[k][1]+n <= int64(len(tailBuffer{}.data)) {
				rows.pending[k][1] += n
			} else {
				rows.pending = append(rows.pending, [2]int64{at, n})
			}
		}
		at += n
		h.complete = line[len(line)-1] == '\n'
	}
	h.mark, h.size, h.seed, h.hash = mark, at, sum.Seed(), sum.Sum64()
}

// 常見的兩種 JSONL 欄位順序。其他順序、貼上的內容和跳脫過的 ID 交給完整 JSON 解碼。
func codexHistory(line []byte) (id, ts, text []byte) {
	rest, ok := bytes.CutPrefix(line, []byte(`{"session_id":"`))
	if !ok || !bytes.HasSuffix(rest, []byte(`"}`)) {
		return nil, nil, nil
	}
	id, rest, ok = bytes.Cut(rest[:len(rest)-1], []byte(`","ts":`))
	if !ok || !simpleID(id) {
		return nil, nil, nil
	}
	ts, text, ok = bytes.Cut(rest, []byte(`,"text":`))
	if !ok || len(text) < 2 || text[0] != '"' || len(ts) == 0 || len(ts) > 19 {
		return nil, nil, nil
	}
	for _, c := range ts {
		if c < '0' || c > '9' {
			return nil, nil, nil
		}
	}
	return id, ts, text
}

func simpleID(id []byte) bool {
	for _, c := range id {
		if c < ' ' || c >= 0x7f || c == '"' || c == '\\' {
			return false
		}
	}
	return len(id) != 0
}

// 從雙引號開始找到整個 JSON 字串的長度，內容仍交給解碼器驗證。
func quotedSize(b []byte) int {
	for at := 1; at < len(b); {
		i := bytes.IndexByte(b[at:], '"')
		if i < 0 {
			break
		}
		i += at
		k := i
		for k > 0 && b[k-1] == '\\' {
			k--
		}
		if (i-k)%2 == 0 {
			return i + 1
		}
		at = i + 1
	}
	return 0
}

func historyID(line []byte) []byte {
	line = bytes.Trim(line, " \t\r\n")
	// text 裡未跳脫的引號可能是後面還有其他欄位，包含重複的 ID。
	if id, _, text := codexHistory(line); id != nil && quotedSize(text) == len(text) {
		return id
	}
	const suffix = `,"sessionId":"`
	if rest, ok := bytes.CutSuffix(line, []byte(`"}`)); ok {
		if i := bytes.LastIndexByte(rest, '"'); i >= len(suffix)-1 && bytes.HasSuffix(rest[:i+1], []byte(suffix)) && simpleID(rest[i+1:]) {
			return rest[i+1:]
		}
	}
	var row struct {
		SessionID string
		ID        string `json:"session_id"`
	}
	if json.Unmarshal(line, &row) != nil {
		return nil
	}
	if row.SessionID != "" {
		return []byte(row.SessionID)
	}
	return []byte(row.ID)
}

func compactHistory(line, scratch []byte) (string, string, time.Time) {
	line = bytes.Trim(line, " \t\r\n")
	id, ts, text := codexHistory(line)
	claude := id == nil
	if claude {
		rest, ok := bytes.CutPrefix(line, []byte(`{"display":`))
		if !ok || !bytes.HasSuffix(rest, []byte(`"}`)) {
			return "", "", time.Time{}
		}
		text, rest, _ = bytes.Cut(rest[:len(rest)-2], []byte(`,"pastedContents":{},"timestamp":`))
		ts, rest, _ = bytes.Cut(rest, []byte(`,"project":`))
		var project []byte
		project, id, _ = bytes.Cut(rest, []byte(`,"sessionId":"`))
		if !simpleID(id) || !jsontext.Value(project).IsValid() {
			return "", "", time.Time{}
		}
	}
	n, err := strconv.ParseInt(string(ts), 10, 64)
	if err != nil || ts[0] < '1' || ts[0] > '9' {
		return "", "", time.Time{}
	}
	msg, err := jsontext.AppendUnquote(scratch[:0], text)
	if err != nil {
		return "", "", time.Time{}
	}
	at := time.Unix(n, 0)
	if claude {
		at = time.UnixMilli(n)
	}
	return string(id), string(msg), at
}

// 斜線指令和「aise 名字」不算你說過的話
var commandRe = pattern(`^/[\pL\pN_:-]+(\s.*)?$|^aise(\s|$)`)

func isMessage(text string) bool {
	return text != "" && !((text[0] == '/' || strings.HasPrefix(text, "aise")) && commandRe().MatchString(text))
}

func parseHistory(dir string, l, scratch []byte) (string, said) {
	if id, text, at := compactHistory(l, scratch); id != "" {
		return historySaid(id, text, at)
	}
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
		return "", said{}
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
	return historySaid(id, text, at)
}

func historySaid(id, text string, at time.Time) (string, said) {
	if strings.Contains(text, "[Pasted text #") {
		text = pasteRe().ReplaceAllString(text, tr("（貼上的內容）", "(pasted text)"))
	}
	text = tidySaid(text)
	if id != "" && isMessage(text) {
		return id, said{at, text}
	}
	return "", said{}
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
	return oneLine(linkLabels(strings.ReplaceAll(s, "```", " ")))
}

type tailBuffer struct {
	data    [32 << 10]byte
	scratch [4096]byte
	breaks  []int
	spill   []byte
}

var tailBuffers = sync.Pool{New: func() any { return new(tailBuffer) }}

// linesBackward 從檔尾往前一行一行給。傳出的切片只在該次迭代有效。
func linesBackward(f io.ReaderAt, size int64) iter.Seq[[]byte] {
	return func(yield func([]byte) bool) {
		for _, line := range matchingLines(f, size, nil) {
			if !yield(line) {
				return
			}
		}
	}
}

// 工具輸出一行可以有好幾 MB。先找標記，只有命中且跨區塊的行才需要拼起來。
func matchingLines(f io.ReaderAt, size int64, marker []byte) iter.Seq2[int64, []byte] {
	return func(yield func(int64, []byte) bool) {
		block := tailBuffers.Get().(*tailBuffer)
		defer tailBuffers.Put(block)
		stop, matched := size, false
		overlap := int64(max(0, len(marker)-1))
		for end := size; end > 0; {
			// 和下一塊重疊幾個字元，讓跨界的標記也找得到。
			start := max(0, end-int64(len(block.data))+overlap)
			buf := block.data[:min(size, end+overlap)-start]
			if n, _ := f.ReadAt(buf, start); n < len(buf) {
				return
			}
			body := buf[:end-start]
			end = start
			if !matched && !bytes.Contains(buf, marker) {
				if i := bytes.IndexByte(body, '\n'); i >= 0 {
					stop = start + int64(i)
				}
				continue
			}
			block.breaks = block.breaks[:0]
			for i := 0; i < len(body); {
				next := bytes.IndexByte(body[i:], '\n')
				if next < 0 {
					break
				}
				i += next + 1
				block.breaks = append(block.breaks, i)
			}
			for i := len(block.breaks) - 1; i >= -1; i-- {
				from := 0
				if i >= 0 {
					from = block.breaks[i]
				}
				matched = matched || bytes.Contains(buf[from:], marker)
				if i < 0 && start > 0 {
					break
				}
				pos := start + int64(from)
				if matched && stop > 0 {
					var line []byte
					if stop-pos <= int64(len(buf)-from) {
						line = buf[from : stop-start]
					} else {
						n := stop - pos
						if n <= 64<<10 && int64(cap(block.spill)) < n {
							block.spill = make([]byte, 64<<10)
						}
						if int64(cap(block.spill)) >= n {
							line = block.spill[:n]
						} else {
							line = make([]byte, n)
						}
						if got, _ := f.ReadAt(line, pos); got < len(line) {
							return
						}
					}
					if !yield(pos, line) {
						return
					}
				}
				if i < 0 {
					break
				}
				matched, stop, buf = false, pos-1, buf[:from-1]
			}
		}
	}
}

// speaker 的回覆要從對話檔尾找。spoken 讀一行紀錄，是它說的話才有字；final 是最後答覆，不是做到一半的說明
type speaker interface {
	spoken(l []byte) (text string, at time.Time, final bool)
}

// lastReply 從對話檔尾找它最後的回覆；last 是你最後一句的時間，比這早的就是舊的
func lastReply(by speaker, path string, last time.Time) reply {
	return (replyJob{by: by, path: path, last: last}).read().reply
}

func (j replyJob) read() storedReply {
	out := storedReply{mark: j.path, last: j.last, reply: reply{state: replyUnread}}
	f, err := os.Open(j.path)
	if err != nil {
		return out
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return out
	}
	out.sig, out.id = signature(f, st)
	out.reply = j.indexed(f, out.sig, out.id)
	return out
}
func (j replyJob) scan(f io.ReaderAt, size int64, loc *replyLocation) reply {
	var marker []byte
	switch j.by.(type) {
	case *codexTool, *claudeTool:
		marker = []byte(`"assistant"`)
	}
	var partial reply
	for pos, l := range matchingLines(f, size, marker) {
		text, at, final := j.by.spoken(l)
		if text == "" {
			continue
		}
		fresh := !at.Before(j.last.Add(-time.Second))
		switch {
		case !fresh && partial.text != "": // 已經回到你最後一句之前
			return partial
		case final:
			r := reply{text: text, at: at, state: replyStale}
			if fresh {
				r.state = replyDone
			}
			loc.remember(pos, l, r)
			return r
		case fresh && partial.text == "":
			partial = reply{text: text, at: at, state: replyPartial}
			loc.remember(pos, l, partial)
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

func readRecord(l []byte) (record, bool) {
	if !bytes.Contains(l, []byte(`"assistant"`)) {
		return record{}, false
	}
	var r record
	return r, json.Unmarshal(l, &r) == nil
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
	by    speaker
	path  string
	last  time.Time
	rules *askRules
	index *replyIndex
}

func (r storedReply) fresh(path string, last time.Time) bool {
	if r.mark != path || !r.last.Equal(last) || r.state == replyUnread {
		return false
	}
	sig, id, ok := pathVersion(path)
	return ok && sig == r.sig && id == r.id
}

func readReplies(jobs []replyJob, out []storedReply) []storedReply {
	parallel(len(jobs), func(i int) { out[i] = jobs[i].read() })
	return out
}

func parallel(n int, work func(int)) {
	if n < 2 {
		if n == 1 {
			work(0)
		}
		return
	}
	var wg sync.WaitGroup
	var next atomic.Int64
	for range min(n, 8, runtime.GOMAXPROCS(0)) {
		wg.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				work(i)
			}
		})
	}
	wg.Wait()
}

func fileMark(path string) string {
	sig, id, ok := pathVersion(path)
	if !ok {
		return "-"
	}
	return stamp(sig, id)
}
func stamp(sig [2]int64, id identity) string {
	return fmt.Sprintf("%d:%d:%d:%d:%d", sig[1], sig[0], id.Dev, id.Inode, id.Change)
}
