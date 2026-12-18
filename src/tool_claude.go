package src

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// identity 認得出檔案被換掉：大小和修改時間相同也算換過
type identity struct {
	Dev    uint64
	Inode  uint64
	Change int64
}

type claudeEntry struct {
	identity
	HeadLines int
	Sig       [2]int64 // mtime ns, size
	Cwd       string
	Entry     string
	First     string
	Custom    string
	AI        string
	Summary   string
	Off       int64 // 標題和搬家紀錄掃到哪
}

// auto 是程式開的：claude -p，或 TypeScript、Python 的 Agent SDK
func (e *claudeEntry) auto() bool {
	return e.Entry == "sdk-cli" || e.Entry == "sdk-ts" || e.Entry == "sdk-py"
}

// claudeTool 掃 claude 的對話檔，掃過的記在快取
type claudeTool struct {
	home      string
	dirs      []string
	files     []string // 照 dirs 的順序
	cache     map[string]*claudeEntry
	cacheSize int
	projects  []claudeProject
	roots     []claudeProject
	live      map[string]claudeProcess
	scope     loadScope
	ids       []string
	rows      []Session
	failed    error // 上次重讀時有讀不到的
}

func (t *claudeTool) name() string { return "claude" }

func (t *claudeTool) resume(s Session) []string { return []string{"--resume", s.ID} }

func (t *claudeTool) close() {}

func (t *claudeTool) rename(s Session, name string) error {
	if s.Path == "" {
		return nil
	}
	// 新 session 的第一句送出時 transcript 還沒建立：名字已存進 names.json，只是 claude 內建選單看不到
	if err := appendCustomTitle(s.Path, s.ID, name); !os.IsNotExist(err) {
		return err
	}
	return nil
}

func appendCustomTitle(path, sid, name string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	// 欄位順序和 claude /rename 寫的一樣(type 在最前面)，readMark 靠這個格式找
	b, _ := json.Marshal(struct {
		Type        string `json:"type"`
		CustomTitle string `json:"customTitle"`
		SessionID   string `json:"sessionId"`
	}{"custom-title", name, sid})
	_, err = f.Write(append(b, '\n'))
	return err
}

const claudeEnv = "CLAUDE_CONFIG_DIR"

// claudeDir 是對話檔所在的資料夾：<資料夾>/projects/<專案>/<id>.jsonl
func claudeDir(path string) string { return filepath.Dir(filepath.Dir(filepath.Dir(path))) }

var uuidRe = pattern(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// remove 刪 transcript 和同 id 的資料夾(subagent 紀錄、檔案備份、環境)：claude 沒有刪除的指令
func (t *claudeTool) remove(s Session) error {
	if !uuidRe().MatchString(s.ID) { // id 會拼進要遞迴刪除的路徑
		return fmt.Errorf(tr("id 格式不對：%q", "bad id: %q"), s.ID)
	}
	if filepath.Base(s.Path) != s.ID+".jsonl" {
		return fmt.Errorf(tr("transcript 路徑不對：%q", "unexpected transcript path: %q"), s.Path)
	}
	dir := claudeDir(s.Path)
	for _, p := range []string{s.Path, strings.TrimSuffix(s.Path, ".jsonl"),
		filepath.Join(dir, "file-history", s.ID), filepath.Join(dir, "session-env", s.ID)} {
		if err := os.RemoveAll(p); err != nil {
			return err
		}
	}
	return nil
}

type claudeLine struct {
	Type          string     `json:"type"`
	Cwd           string     `json:"cwd"`
	Entrypoint    string     `json:"entrypoint"`
	IsMeta        bool       `json:"isMeta"`
	ToolUseResult toolResult `json:"toolUseResult"`
	Message       struct {
		Content claudeText `json:"content"`
	} `json:"message"`
}

// 不另複製整段 JSON。工具結果只看欄位是否出現，值是 null 也算。
type toolResult struct{ present bool }

func (r *toolResult) UnmarshalJSON([]byte) error {
	r.present = true
	return nil
}

type claudeText string

func (s *claudeText) UnmarshalJSON(raw []byte) error {
	*s = claudeText(userText(raw))
	return nil
}

func userText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	if raw[0] != '[' {
		var text string
		if json.Unmarshal(raw, &text) == nil {
			return strings.TrimSpace(text)
		}
		return ""
	}
	var parts []struct{ Type, Text string }
	if json.Unmarshal(raw, &parts) == nil {
		for _, p := range parts {
			if p.Type == "text" {
				return strings.TrimSpace(p.Text)
			}
		}
	}
	return ""
}

func (e *claudeEntry) needsHead() bool {
	return e.HeadLines < 400 && (e.Cwd == "" || e.Entry == "" || e.First == "")
}

// 大型工具輸出常出現在開頭。只排除不可能提供缺少欄位的行，可能有 Unicode
// escape 的資料交回 JSON decoder；巢狀同名欄位也交給 decoder 確認。
func couldHaveKey(line []byte, key string) bool {
	for _, initial := range []byte{key[0], key[0] - 'a' + 'A'} {
		prefix := [2]byte{'"', initial}
		for rest := line; len(rest) > 0; {
			i := bytes.Index(rest, prefix[:])
			if i < 0 {
				break
			}
			rest = rest[i+1:]
			if len(rest) > len(key) && rest[len(key)] == '"' && bytes.EqualFold(rest[:len(key)], []byte(key)) {
				return true
			}
		}
	}
	return false
}
func (e *claudeEntry) readHead(line []byte) {
	if len(line) > 1024 && !bytes.Contains(line, []byte(`\u`)) &&
		(e.Cwd != "" || !couldHaveKey(line, "cwd")) && (e.Entry != "" || !couldHaveKey(line, "entrypoint")) &&
		(e.First != "" || !bytes.Contains(line, []byte(`"user"`))) {
		return
	}
	var o claudeLine
	if json.Unmarshal(line, &o) != nil {
		return
	}
	if e.Cwd == "" {
		e.Cwd = o.Cwd
	}
	if e.Entry == "" {
		e.Entry = o.Entrypoint
	}
	if e.First == "" && o.Type == "user" && !o.IsMeta && !o.ToolUseResult.present {
		if text := string(o.Message.Content); text != "" && !strings.HasPrefix(text, "<") {
			e.First = clip(text, 300)
		}
	}
}

func clip(s string, n int) string {
	for i := range s {
		if n == 0 {
			return strings.Clone(s[:i])
		}
		n--
	}
	return s
}

// readMark 讀中途才寫的標題和搬家紀錄（在 claude 裡打 /cd），後面的蓋過前面的
func (e *claudeEntry) readMark(line []byte) {
	if !bytes.HasPrefix(line, []byte(`{"type":"`)) {
		return
	}
	rest := line[len(`{"type":"`):]
	if !bytes.HasPrefix(rest, []byte(`custom-title"`)) && !bytes.HasPrefix(rest, []byte(`ai-title"`)) && !bytes.HasPrefix(rest, []byte(`summary"`)) &&
		!bytes.HasPrefix(rest, []byte(`relocated"`)) {
		return
	}
	var o struct{ Type, CustomTitle, AiTitle, Summary, RelocatedCwd string }
	if json.Unmarshal(line, &o) != nil {
		return
	}
	switch o.Type {
	case "custom-title":
		e.Custom = o.CustomTitle
	case "ai-title":
		e.AI = o.AiTitle
	case "summary":
		e.Summary = o.Summary
	case "relocated":
		e.Cwd = o.RelocatedCwd
	}
}

func signature(f *os.File, st os.FileInfo) ([2]int64, identity) {
	return [2]int64{st.ModTime().UnixNano(), st.Size()}, fileID(f, st)
}

func scanClaude(path string, old *claudeEntry, r *bufio.Reader) (*claudeEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	sig, id := signature(f, st)
	var e claudeEntry
	if old != nil && old.Inode == id.Inode && old.Dev == id.Dev && sig[1] > old.Sig[1] {
		e = *old
	}
	e.identity, e.Sig = id, sig
	if _, err := f.Seek(e.Off, io.SeekStart); err != nil {
		return nil, err
	}
	r.Reset(io.LimitReader(f, st.Size()-e.Off))
	// Off 只跨過完整行，開頭最多 400 行。超長工具輸出只在仍需要解析開頭時組合。
	offset := e.Off
	for {
		line, err := r.ReadSlice('\n')
		consumed := int64(len(line))
		split := err == bufio.ErrBufferFull
		head := e.needsHead()
		if split {
			var whole []byte
			if head {
				whole = append(whole, line...)
			}
			for err == bufio.ErrBufferFull {
				line, err = r.ReadSlice('\n')
				consumed += int64(len(line))
				if head {
					whole = append(whole, line...)
				}
			}
			line = whole
		}
		if head && len(line) > 0 {
			e.readHead(line)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if head {
			e.HeadLines++
		}
		if !split {
			e.readMark(line)
		}
		offset += consumed
		e.Off = offset
	}
	return &e, nil
}

func (t *claudeTool) glob(pattern string) []string {
	var out []string
	for _, dir := range t.dirs {
		found, _ := filepath.Glob(filepath.Join(dir, pattern))
		out = append(out, found...)
	}
	return out
}

// 目錄版本只能用來重用檔名清單。內容可能從硬連結改寫，檔案本身仍然逐個比對。
type claudeProject struct {
	dir   string
	id    identity
	sig   [2]int64
	files []string
	err   error
}

func (p *claudeProject) list(dir string, root bool) bool {
	sig, id, ok := pathVersion(dir)
	if ok && p.dir == dir && p.id == id && p.sig == sig && id != (identity{}) {
		return false
	}
	next := claudeProject{dir: dir}
	if ok {
		if entries, err := os.ReadDir(dir); err != nil {
			next.err = err
		} else {
			next.id, next.sig = id, sig
			for _, e := range entries {
				if root && (e.IsDir() || e.Type()&os.ModeSymlink != 0) || !root && strings.HasSuffix(e.Name(), ".jsonl") {
					next.files = append(next.files, filepath.Join(dir, e.Name()))
				}
			}
		}
	}
	if next.dir == p.dir && next.id == p.id && next.sig == p.sig && slices.Equal(p.files, next.files) {
		p.err = next.err
		return false
	}
	*p = next
	return true
}

func (t *claudeTool) listFiles() bool {
	if t.roots == nil {
		t.roots = make([]claudeProject, len(t.dirs))
	}
	var dirs []string
	for i, base := range t.dirs {
		root := &t.roots[i]
		root.list(filepath.Join(base, "projects"), true)
		if i == 0 {
			dirs = root.files
		} else {
			dirs = slices.Concat(dirs, root.files)
		}
	}
	var changed atomic.Bool
	if len(t.projects) != len(dirs) {
		t.projects = make([]claudeProject, len(dirs))
		changed.Store(true)
	}
	parallel(len(dirs), func(i int) {
		if t.projects[i].list(dirs[i], false) {
			changed.Store(true)
		}
	})
	if changed.Load() || t.files == nil {
		t.files = make([]string, 0, len(t.cache))
		for _, p := range t.projects {
			t.files = append(t.files, p.files...)
		}
	}
	return changed.Load()
}

var claudeReaders = sync.Pool{New: func() any { return bufio.NewReaderSize(nil, 1<<20) }}

func refreshClaude(path string, old *claudeEntry) (*claudeEntry, error) {
	sig, id, ok := pathVersion(path)
	if !ok {
		return nil, nil
	}
	if old != nil && old.Sig == sig && old.identity == id {
		return old, nil
	}
	r := claudeReaders.Get().(*bufio.Reader)
	e, err := scanClaude(path, old, r)
	r.Reset(nil)
	claudeReaders.Put(r)
	return e, err
}

func (t *claudeTool) refresh() {
	if t.cache == nil {
		t.cache = t.readCache()
	}
	listed := t.listFiles()
	entries := make([]*claudeEntry, len(t.files))
	var updated atomic.Bool
	var failed atomic.Pointer[error]
	parallel(len(t.files), func(i int) {
		p := t.files[i]
		old := t.cache[p]
		var err error
		if entries[i], err = refreshClaude(p, old); err != nil && !os.IsNotExist(err) {
			failed.Store(&err)
		}
		if entries[i] != old {
			updated.Store(true)
		}
	})
	t.failed = nil
	if err := failed.Load(); err != nil {
		t.failed = *err
	}
	for _, p := range slices.Concat(t.roots, t.projects) {
		if p.err != nil && !os.IsNotExist(p.err) {
			t.failed = p.err
		}
	}
	if !listed && !updated.Load() {
		return
	}
	t.rows = nil
	if !listed && t.cacheSize > 0 && t.extendCache(entries) {
		return
	}
	cache := make(map[string]*claudeEntry, len(t.files))
	for i, p := range t.files {
		if e := entries[i]; e != nil {
			cache[p] = e
		}
	}
	t.cache = cache
	t.saveCache()
}

type claudeProcess struct {
	Pid       int    `json:"pid"`
	SessionID string `json:"sessionId"`
	sig       [2]int64
	id        identity
}

func (t *claudeTool) running() map[string]bool {
	running := map[string]bool{}
	paths := t.glob("sessions/*.json")
	live := make(map[string]claudeProcess, len(paths))
	for _, f := range paths {
		sig, id, ok := pathVersion(f)
		if !ok {
			continue
		}
		o, ok := t.live[f]
		if !ok || o.sig != sig || o.id != id {
			o = claudeProcess{sig: sig, id: id}
			b, err := os.ReadFile(f)
			if err != nil || json.Unmarshal(b, &o) != nil {
				continue
			}
		}
		live[f] = o
		if pidAlive(o.Pid) {
			running[o.SessionID] = true
		}
	}
	t.live = live
	return running
}

func (t *claudeTool) sessions(sel selection, refresh bool) ([]Session, error) {
	if refresh || t.cache == nil {
		t.refresh()
	}
	if t.rows == nil || t.scope != sel.scope || !slices.Equal(t.ids, sel.ids) {
		t.rows, t.scope, t.ids = t.selectRows(sel), sel.scope, sel.ids
	}
	running := t.running()
	for i := range t.rows {
		t.rows[i].Running = running[t.rows[i].ID]
	}
	return t.rows, t.failed
}

func (t *claudeTool) selectRows(sel selection) []Session {
	n := len(t.files)
	if sel.scope == namedSessions {
		n = len(sel.ids)
	}
	out := make([]Session, 0, n)
	for _, p := range t.files {
		e := t.cache[p]
		if e == nil { // 掃到一半不見了
			continue
		}
		sid := strings.TrimSuffix(filepath.Base(p), ".jsonl")
		if _, named := slices.BinarySearch(sel.ids, sid); !named && e.Custom == "" && (sel.scope == namedSessions || sel.scope == manualSessions && e.auto() || e.First == "" && e.AI == "") {
			continue
		}
		title := e.AI
		if title == "" {
			title = e.Summary
		}
		if title == "" {
			title = e.First
		}
		dir := t.dirs[0]
		if len(t.dirs) > 1 {
			dir = claudeDir(p)
		}
		out = append(out, Session{Tool: "claude", ID: sid, Cwd: e.Cwd, Title: title, Name: e.Custom, First: e.First,
			Updated: time.Unix(0, e.Sig[0]), Auto: e.auto(), Path: p, Rev: e.Sig[1],
			DataDir: dir, Env: homeEnv(t.home, "claude", claudeEnv, t.dirs, dir)})
	}
	return out
}

func (t *claudeTool) spoken(l []byte) (text string, at time.Time, final bool) {
	r, ok := readRecord(l)
	if !ok || r.Type != "assistant" || r.IsSidechain || r.Message.Model == "<synthetic>" {
		return
	}
	return joinText(r.Message.Content), r.Timestamp, true
}
