package src

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf16"
)

// acpTool 是支援 ACP(Agent Client Protocol)的工具。有哪些對話問它的程式，內容直接讀它的對話檔：
// ACP 的 session/load 是準備接續，有的工具會順手往對話檔寫東西，看一眼就變成剛剛用過。
// 問一次要一兩秒，所以畫面只讀上次存的結果，ask 在背景問完再存。
// pi 不支援 ACP，有哪些對話改由 piSessions 翻檔案，其餘相同
type acpTool struct {
	home, cli string
	acpSpec
	known    bool
	mark     string
	rules    *askRules
	list     []Session
	snapshot atomic.Pointer[acpSnapshot]

	// 下面幾欄只有背景查詢會改
	project     acpProject
	verified    string
	checkedBin  string
	checkedIsAI bool
}

type acpSpec struct {
	Ask    []string `json:"ask,omitempty"`    // 用 ACP 開起來的指令；空的是不列這一家
	Resume []string `json:"resume,omitempty"` // 接續的參數，{id} 換成對話 id
	Files  string   `json:"files,omitempty"`  // 對話檔在哪個資料夾底下；空的就沒有內容可看
}

type acpKnownTool struct {
	cli string
	acpSpec
}

// acpKnown 有裝就自動列出。接續的參數 ACP 沒有規定，要一家一家查
var acpKnown = []acpKnownTool{
	{"omp", acpSpec{[]string{"omp", "acp"}, []string{"--resume={id}"}, "~/.omp/agent/sessions"}},
	{"pi", acpSpec{[]string{"pi"}, []string{"--session", "{id}"}, "~/.pi/agent/sessions"}},
	{"copilot", acpSpec{[]string{"copilot", "--acp"}, []string{"--resume={id}"}, "~/.copilot/session-state"}},
	{"opencode", acpSpec{[]string{"opencode", "acp"}, []string{"--session", "{id}"}, ""}},
	{"qwen", acpSpec{[]string{"qwen", "--acp"}, []string{"--resume", "{id}"}, "~/.qwen/projects"}},
	{"goose", acpSpec{[]string{"goose", "acp"}, []string{"session", "--resume", "--session-id", "{id}"}, ""}},
	{"grok", acpSpec{[]string{"grok", "agent", "stdio"}, []string{"--resume", "{id}"}, ""}},
	{"vibe", acpSpec{[]string{"vibe-acp"}, []string{"--resume", "{id}"}, ""}},
}

// addedPath 記著 aise add 加的和 aise remove 拿掉的工具
func addedPath(home string) string { return filepath.Join(home, ".local/share/aise/tools.json") }

func validToolName(cli string) bool {
	if cli == "" || cli == "." || cli == ".." || strings.TrimSpace(cli) != cli || strings.ContainsAny(cli, "/\\:\x00") {
		return false
	}
	for _, r := range cli {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func acpTools(home string) []tool {
	added, _ := readMap[acpSpec](addedPath(home))
	var out []tool
	add := func(cli string, spec acpSpec, known bool) {
		if len(spec.Ask) > 0 && validToolName(cli) {
			out = append(out, &acpTool{home: home, cli: cli, acpSpec: spec, known: known})
		}
	}
	for _, k := range acpKnown {
		spec, ok := added[k.cli]
		if !ok {
			spec = k.acpSpec
		}
		add(k.cli, spec, !ok)
		delete(added, k.cli)
	}
	for _, cli := range sortedKeys(added) {
		add(cli, added[cli], false)
	}
	return out
}

func (t *acpTool) name() string { return t.cli }

func (t *acpTool) resume(s Session) []string {
	out := slices.Clone(t.Resume)
	for i := range out {
		out[i] = strings.ReplaceAll(out[i], "{id}", s.ID)
	}
	return out
}

func (t *acpTool) close() {}

type acpSession struct {
	ID      string
	Cwd     string
	Title   string
	Name    string `json:",omitempty"` // 在工具裡取的名字，目前只有 pi 有
	Updated time.Time
	Path    string
	Mark    string // 對話檔讀到哪個版本
	Said    []acpSaid
	Reply   acpSaid
	State   replyState
}

type acpSaid struct {
	At   time.Time
	Text string
}

func (t *acpTool) savedPath() string {
	return filepath.Join(t.home, ".cache/aise/acp-"+t.cli+".json")
}

// count 是快取裡的對話數；只看命名時 sessions 不會展開 t.list，設定頁與工具切換用它判斷是否顯示
func (t *acpTool) count() int {
	_, rows := t.saved()
	return len(rows)
}

func (t *acpTool) sessions(sel selection, refresh bool) ([]Session, error) {
	if sel.scope == namedSessions && len(sel.ids) == 0 && t.cli != "pi" { // pi 的名字可能只寫在對話檔
		return nil, nil
	}
	var failed error
	if sel.scope == exportSessions {
		failed = t.update(sel.ids)
	}
	if mark, rows := t.saved(); mark == "" || mark != t.mark || t.rules != sel.rules {
		t.mark, t.rules = mark, sel.rules
		t.list = make([]Session, 0, len(rows))
		for _, a := range rows {
			s := Session{Tool: t.cli, ID: a.ID, Cwd: a.Cwd, Title: a.Title, Name: a.Name, Updated: a.Updated, Path: a.Path,
				Talk: &talk{reply: reply{text: a.Reply.Text, at: a.Reply.At, state: a.State}}}
			if len(a.Said) > 0 {
				s.Talk.said = make([]said, len(a.Said))
				for i, line := range a.Said {
					s.Talk.said[i] = said{line.At.Local(), line.Text}
				}
				s.First = a.Said[0].Text
			}
			if a.State == replyDone {
				s.Talk.reply.ask = sel.rules.question(a.Reply.Text)
			}
			t.list = append(t.list, s)
		}
	}
	return t.list, failed
}

// update 給沒有背景查詢的 aise list、aise asks 用。pi 翻檔案很快，每次都更新；別家要啟動它的程式，
// 上次問過以後又命名、而且命名的對話不在清單裡的時候才問
func (t *acpTool) update(named []string) error {
	if t.cli != "pi" {
		_, rows := t.saved()
		missing := slices.ContainsFunc(named, func(id string) bool {
			return !slices.ContainsFunc(rows, func(a acpSession) bool { return a.ID == id })
		})
		names, err := os.Stat((&Hub{home: t.home}).namesPath())
		asked, _ := os.Stat(t.savedPath())
		if !missing || err != nil || asked != nil && !asked.ModTime().Before(names.ModTime()) {
			return nil
		}
	}
	changed, err := t.ask()
	if err == errNoTool || err == errNoList {
		return nil
	}
	if err == nil && !changed && t.cli != "pi" { // 對話已經刪掉的，記下問過了
		now := time.Now()
		os.Chtimes(t.savedPath(), now, now)
	}
	return err
}

// 清單和背景查詢共用同一份唯讀資料。存檔未變就不重解整份訊息。
type acpSnapshot struct {
	mark string
	rows []acpSession
}

func (t *acpTool) saved() (string, []acpSession) {
	path := t.savedPath()
	sig, id, ok := pathVersion(path)
	if !ok {
		t.snapshot.Store(nil)
		return "-", nil
	}
	mark := stamp(sig, id)
	if old := t.snapshot.Load(); old != nil && old.mark == mark {
		return mark, old.rows
	}
	var rows []acpSession
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &rows) != nil || id == (identity{}) {
		t.snapshot.Store(nil)
		return "", rows
	}
	t.snapshot.Store(&acpSnapshot{mark, rows})
	return mark, rows
}

var errNoTool = errors.New("not installed")

// looksLikeACP 探測內建同名指令前先確認 --help 提過對應 ACP 參數，避免 pressly/goose 等非 AI CLI 報錯或卡住
func looksLikeACP(ask []string) bool {
	if len(ask) < 2 {
		return true
	}
	help := helpOf(ask[0])
	switch ask[1] {
	case "--acp", "acp":
		return acpArgs(help) != nil
	default:
		return strings.Contains(help, ask[1])
	}
}

// ask 問一次有哪些對話，重讀變過的內容，存起來；changed 是和上次不一樣
func (t *acpTool) ask() (changed bool, err error) {
	exe, err := exec.LookPath(t.Ask[0])
	if err != nil {
		return os.Remove(t.savedPath()) == nil, errNoTool
	}
	if t.known {
		binMark := exe + "\x00" + fileMark(exe)
		if t.checkedBin != binMark {
			t.checkedBin = binMark
			t.checkedIsAI = t.count() > 0 || looksLikeACP(t.Ask)
		}
		if !t.checkedIsAI {
			return os.Remove(t.savedPath()) == nil, errNoTool
		}
	}
	list, err := t.fetch()
	if err != nil {
		return false, err
	}
	t.readFiles(list)
	return t.save(list)
}

func sameACP(a, b acpSession) bool {
	return a.ID == b.ID && a.Cwd == b.Cwd && a.Title == b.Title && a.Name == b.Name && a.Updated == b.Updated &&
		a.Path == b.Path && a.Mark == b.Mark && a.Reply == b.Reply && a.State == b.State &&
		(a.Said == nil) == (b.Said == nil) && slices.Equal(a.Said, b.Said)
}

func (t *acpTool) save(list []acpSession) (changed bool, err error) {
	path := t.savedPath()
	// 首次仍逐位元比對，確認檔案是目前的格式後，才直接比較內容。
	snap := t.snapshot.Load()
	if snap != nil && snap.mark == t.verified && (snap.rows == nil) == (list == nil) &&
		slices.EqualFunc(list, snap.rows, sameACP) && fileMark(path) == snap.mark {
		return false, nil
	}
	b, err := json.Marshal(list)
	if err != nil {
		return false, err
	}
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, b) {
		if snap != nil && fileMark(path) == snap.mark {
			t.verified = snap.mark
		}
		return false, nil
	}
	return true, writeCache(path, b)
}

var errNoList = errors.New("no session list")

// 背景讀取時可能還在切換語言，顯示錯誤時才決定用哪一種。
type acpError struct{ zh, en string }

func (e acpError) Error() string { return tr(e.zh, e.en) }

// fetch 用 ACP 問有哪些對話：標準輸入輸出上，一行一個 JSON-RPC
func (t *acpTool) fetch() ([]acpSession, error) {
	if t.cli == "pi" && t.known {
		return piSessions(untilde(t.home, t.Files)), nil
	}
	const patience = 30 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	cmd := exec.CommandContext(ctx, t.Ask[0], t.Ask[1:]...)
	if err := prepareCmd(cmd); err != nil {
		return nil, err
	}
	cmd.Dir, cmd.WaitDelay = t.home, time.Second
	cmd.Env = append(os.Environ(), "COPILOT_AUTO_UPDATE=false") // copilot 一打開就會自己下載新版
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() { // 輸入關掉它就會自己結束，不肯的才殺
		in.Close()
		defer time.AfterFunc(2*time.Second, cancel).Stop()
		cmd.Wait()
	}()
	out, id := bufio.NewReader(stdout), 0
	call := func(method string, params, result any) error {
		id++
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		in.Write(append(b, '\n')) // 寫不進去就是它結束了，下面讀的時候會知道
		for {
			l, err := out.ReadBytes('\n')
			var m struct {
				ID     json.RawMessage
				Method string
				Result json.RawMessage
				Error  *struct{ Message string }
			}
			switch {
			case json.Unmarshal(l, &m) == nil && m.Method == "" && string(m.ID) == strconv.Itoa(id):
				if m.Error != nil {
					return errors.New(m.Error.Message)
				}
				return json.Unmarshal(m.Result, result)
			case ctx.Err() != nil:
				return acpError{fmt.Sprintf("%.0f 秒沒有回應", patience.Seconds()), fmt.Sprintf("no response in %.0f seconds", patience.Seconds())}
			case err != nil:
				return acpError{"沒有回答就結束了", "it exited without answering"}
			}
		}
	}
	var hello struct {
		AgentCapabilities struct {
			SessionCapabilities struct{ List *struct{} }
		}
	}
	if err := call("initialize", map[string]any{"protocolVersion": 1, "clientCapabilities": struct{}{},
		"clientInfo": map[string]string{"name": "aise", "version": "1"}}, &hello); err != nil {
		return nil, err
	}
	if hello.AgentCapabilities.SessionCapabilities.List == nil {
		return nil, errNoList
	}
	type listParams struct {
		Cwd    string         `json:"cwd,omitempty"`
		Cursor string         `json:"cursor,omitempty"`
		Meta   map[string]int `json:"_meta,omitempty"`
	}
	asks := []listParams{{}}
	switch t.cli {
	case "qwen": // 一次只列一個資料夾的對話
		if folders := qwenFolders(untilde(t.home, t.Files)); len(folders) > 0 {
			asks = nil
			for _, dir := range folders {
				asks = append(asks, listParams{Cwd: dir})
			}
		}
	case "grok": // 不說要幾段，就只給最新的 100 段
		asks[0].Meta = map[string]int{"x.ai/limit": 1000}
	}
	var list []acpSession
	seen := map[string]bool{}
	for len(asks) > 0 {
		var page struct {
			Sessions []struct {
				SessionID, Cwd, Title string
				UpdatedAt             time.Time
				Meta                  struct {
					Child *struct{} `json:"opencode/child-session"` // opencode 的子代理也列成一段
				} `json:"_meta"`
			}
			NextCursor string
		}
		if err := call("session/list", asks[0], &page); err != nil {
			return nil, err
		}
		for _, s := range page.Sessions {
			if s.Meta.Child == nil && !seen[s.SessionID] {
				seen[s.SessionID] = true
				list = append(list, acpSession{ID: s.SessionID, Cwd: cmp.Or(asks[0].Cwd, s.Cwd), Title: s.Title, Updated: s.UpdatedAt})
			}
		}
		if asks[0].Cursor = page.NextCursor; page.NextCursor == "" {
			asks = asks[1:]
		}
	}
	return list, nil
}

var (
	cwdRe      = pattern(`"cwd":\s*("(?:[^"\\]|\\.)*")`)
	qwenNameRe = pattern(`[^a-zA-Z0-9]`)
)

// qwenFolders 是用過 qwen 的資料夾。對話檔放在以資料夾命名的目錄，但開頭記的可能是 /cd 以前的資料夾，
// 或裡面的 worktree，所以連 .cwd.json 一起看，往上找到名字對得上的那一層
func qwenFolders(root string) []string {
	dashes := func(s string) string { return strings.Repeat("-", len(utf16.Encode([]rune(s)))) } // emoji 在 JavaScript 算兩個字
	files, _ := filepath.Glob(filepath.Join(root, "*", "chats", "*.jsonl"))
	folders := map[string]bool{}
	buf := make([]byte, 2048)
	for _, path := range files {
		project := filepath.Base(filepath.Dir(filepath.Dir(path)))
		for _, from := range []string{path, strings.TrimSuffix(path, ".jsonl") + ".cwd.json"} {
			head, _ := readHead(from, buf)
			var dir string
			if m := cwdRe().FindSubmatch(head); m == nil || json.Unmarshal(m[1], &dir) != nil {
				continue
			}
			for up := ""; dir != up; up, dir = dir, filepath.Dir(dir) {
				if strings.EqualFold(qwenNameRe().ReplaceAllStringFunc(dir, dashes), project) {
					folders[dir] = true
					break
				}
			}
		}
	}
	return sortedKeys(folders)
}

// readFiles 填上內容；對話檔沒變的沿用上次讀的
func (t *acpTool) readFiles(list []acpSession) {
	if t.Files == "" || len(list) == 0 {
		for i := range list {
			list[i].Path, list[i].State = "", replyUnread
		}
		return
	}
	var wg sync.WaitGroup
	var old map[string]*acpSession
	read := func() {
		_, prev := t.saved()
		old = make(map[string]*acpSession, len(prev))
		for i := range prev {
			old[prev[i].ID] = &prev[i]
		}
	}
	if len(list) > 1 && t.snapshot.Load() == nil {
		wg.Go(read)
	} else {
		read()
	}
	ids := make(map[string]bool, len(list))
	for _, a := range list {
		ids[a.ID] = true
	}
	var files map[string]string
	if t.cli != "pi" { // piSessions 已經填好
		files = transcripts(untilde(t.home, t.Files), ids, &t.project)
	}
	wg.Wait()
	parallel(len(list), func(i int) {
		a := &list[i]
		if a.Path == "" {
			a.Path = files[a.ID]
		}
		if a.Path == "" {
			a.State = replyUnread
			return
		}
		a.Mark = fileMark(a.Path)
		if o := old[a.ID]; o != nil && o.Path == a.Path && o.Mark == a.Mark {
			a.Said, a.Reply, a.State, a.Name = o.Said, o.Reply, o.State, o.Name
		} else {
			a.readFile(t.cli == "pi")
		}
		if t.cli == "pi" { // 檔案開頭只有開始的時間，改成最後說話的時間
			if n := len(a.Said); n > 0 && a.Said[n-1].At.After(a.Updated) {
				a.Updated = a.Said[n-1].At
			}
			if a.Reply.At.After(a.Updated) {
				a.Updated = a.Reply.At
			}
		}
		if a.Title == "" && len(a.Said) > 0 {
			a.Title = a.Said[0].Text
		}
	})
}

// 找路徑時，檔名直接給出 id 就只檢查目錄增刪。其餘檔案還要看檔頭有沒有改過。
type acpProject struct {
	root  string
	ids   map[string]bool
	files map[string]string
	paths []acpPath
}

type acpPath struct {
	path string
	sig  [2]int64
	id   identity
}

func (p *acpProject) fresh(root string, ids map[string]bool) bool {
	if p.root != root || len(p.paths) == 0 || p.ids == nil || !maps.Equal(p.ids, ids) {
		return false
	}
	for _, a := range p.paths {
		if sig, id, ok := pathVersion(a.path); !ok || sig != a.sig || id != a.id {
			return false
		}
	}
	return true
}

func (p *acpProject) track(path string) {
	if p.ids == nil {
		return
	}
	sig, id, ok := pathVersion(path)
	if !ok || id == (identity{}) {
		p.ids = nil
		return
	}
	p.paths = append(p.paths, acpPath{path, sig, id})
}

type scanLimit struct {
	depth    int
	entries  int
	deadline time.Time
}

func (l *scanLimit) exhausted() bool {
	return l.entries <= 0 || !l.deadline.IsZero() && time.Now().After(l.deadline)
}

func skipScanDir(name string) bool {
	switch strings.ToLower(name) {
	case ".", "..", ".config", ".local", ".cache", ".claude", ".codex", ".gemini",
		".git", ".hg", ".svn", ".ssh", ".gnupg", ".npm", ".pnpm-store", ".yarn", ".bun",
		".cargo", ".rustup", ".go", ".nvm", ".pyenv", ".rbenv", ".sdkman", ".gradle", ".m2",
		".docker", ".kube", ".vscode", ".cursor", ".trash", "trash", "steam", "google",
		"mozilla", "firefox", "microsoft", "apple", "node_modules", "caches", "cache",
		"temp", "tmp", "crashreporter", "packages", "programs", "venv", ".venv", "__pycache__":
		return true
	}
	return false
}

// transcripts 在資料夾底下找每段的對話檔：檔名是 id 或「時間_id」，不然看檔案開頭寫的 id，再不然看所在的資料夾名
func transcripts(root string, ids map[string]bool, cache *acpProject) map[string]string {
	return transcriptsWithLimit(root, ids, cache, nil)
}

func transcriptsWithLimit(root string, ids map[string]bool, cache *acpProject, limit *scanLimit) map[string]string {
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	index := acpProject{root: root}
	if cache != nil {
		if cache.fresh(root, ids) {
			return cache.files
		}
		index.ids = ids
	}
	index.files = make(map[string]string, len(index.ids))
	var head []byte
	match := func(p, filename string) {
		name := strings.TrimSuffix(filename, ".jsonl")
		if _, after, ok := strings.Cut(name, "_"); ok && ids[after] {
			name = after
		}
		if ids[name] {
			index.files[name] = p
			return
		}
		index.track(p)
		if head == nil {
			head = make([]byte, 2048)
		}
		found, ok := headIDs(p, head)
		if !ok {
			index.ids = nil
		}
		for _, id := range append(found, filepath.Base(filepath.Dir(p))) {
			if ids[id] && index.files[id] == "" {
				index.files[id] = p
			}
		}
	}
	// 順序同 filepath.WalkDir，只替目錄和對話檔拼路徑。
	var walk func(string, fs.DirEntry, int)
	walk = func(p string, e fs.DirEntry, depth int) {
		if limit != nil {
			if len(index.files) > 0 || limit.exhausted() {
				return
			}
			limit.entries--
		}
		if strings.HasSuffix(e.Name(), ".jsonl") {
			match(p, e.Name())
		}
		if !e.IsDir() {
			return
		}
		if limit != nil && (depth >= limit.depth || depth > 0 && skipScanDir(e.Name())) {
			return
		}
		index.track(p)
		entries, err := os.ReadDir(p)
		if err != nil {
			index.ids = nil
		}
		for _, child := range entries {
			if limit != nil && (len(index.files) > 0 || limit.exhausted()) {
				return
			}
			if child.IsDir() || strings.HasSuffix(child.Name(), ".jsonl") {
				walk(filepath.Join(p, child.Name()), child, depth+1)
			}
		}
	}
	if st, err := os.Lstat(root); err == nil {
		walk(root, fs.FileInfoToDirEntry(st), 0)
	} else {
		index.ids = nil
	}
	if cache != nil {
		*cache = acpProject{}
		if index.ids != nil {
			*cache = index
		}
	}
	return index.files
}

var headIDRe = pattern(`"(?:id|sessionId)":\s*"([^"]+)"`)

// headIDs 是檔案開頭寫的 id：omp 從別段分出來的對話，檔名還是原本那段的
func headIDs(path string, buf []byte) (ids []string, ok bool) {
	head, ok := readHead(path, buf)
	for _, m := range headIDRe().FindAllSubmatch(head, -1) {
		ids = append(ids, string(m[1]))
	}
	return ids, ok
}

func readHead(path string, buf []byte) (head []byte, ok bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	n, err := io.ReadFull(f, buf)
	return buf[:n], err == nil || err == io.EOF || err == io.ErrUnexpectedEOF
}

func (a *acpSession) readFile(pi bool) {
	f, err := os.Open(a.Path)
	if err != nil {
		a.State = replyUnread
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		a.State = replyUnread
		return
	}
	for _, l := range matchingLines(f, st.Size(), []byte(`"user`)) {
		if !bytes.Contains(l, []byte(`"user"`)) && !bytes.Contains(l, []byte(`"user.message"`)) {
			continue
		}
		if line := readACPLine(l); line.user {
			if pi {
				line.text = piSaid(line.text)
			}
			if text := tidySaid(line.text); isMessage(text) {
				a.Said = append(a.Said, acpSaid{line.at, text})
			}
		}
	}
	slices.Reverse(a.Said)
	var last time.Time
	if n := len(a.Said); n > 0 {
		last = a.Said[n-1].At
	}
	r := (replyJob{by: acpSpeaker{}, last: last}).scan(f, st.Size(), nil)
	a.Reply, a.State = acpSaid{r.at, r.text}, r.state
	if pi {
		a.Name = piName(a.Path)
	}
}

type acpLine struct {
	user  bool
	text  string
	at    time.Time
	final bool
}

// readACPLine 讀對話檔的一行，是你或它說的話才有字。各家寫法不同，認得三種：
// message.role 加 content(omp、pi)、message.role 加 parts(qwen)、type 是 user.message 加 data.content(copilot)
func readACPLine(l []byte) acpLine {
	type part struct {
		Type, Text string
		Thought    bool
	}
	type message struct {
		Role, Phase string
		Content     json.RawMessage
		Parts       []part
	}
	var row struct {
		Type          string
		Timestamp     time.Time
		Message, Data message
	}
	if json.Unmarshal(l, &row) != nil {
		return acpLine{}
	}
	m, who := row.Message, cmp.Or(row.Message.Role, row.Type)
	if kind, ok := strings.CutSuffix(row.Type, ".message"); ok {
		m, who = row.Data, kind
	}
	if who != "user" && who != "assistant" && who != "model" {
		return acpLine{}
	}
	var text string
	if json.Unmarshal(m.Content, &text) != nil {
		json.Unmarshal(m.Content, &m.Parts)
	}
	for _, p := range m.Parts {
		if !p.Thought && (p.Type == "" || p.Type == "text") {
			text += p.Text + "\n"
		}
	}
	return acpLine{who == "user", strings.TrimSpace(text), row.Timestamp, m.Phase == "" || m.Phase == "final_answer"}
}

type acpSpeaker struct{}

func (acpSpeaker) spoken(l []byte) (string, time.Time, bool) {
	if !bytes.Contains(l, []byte(`"assistant`)) && !bytes.Contains(l, []byte(`"model"`)) {
		return "", time.Time{}, false
	}
	line := readACPLine(l)
	if line.user {
		return "", time.Time{}, false
	}
	return strings.TrimSpace(plain(line.text)), line.at, line.final
}
