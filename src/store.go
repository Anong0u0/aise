package src

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

type Session struct {
	key     string
	Tool    string
	ID      string
	Cwd     string
	rawCwd  string
	cwdKey  string
	Title   string // 工具自己取的標題(AI 標題或第一句)
	Name    string // 工具的 /rename 名稱
	First   string // 第一句 user 訊息
	Updated time.Time
	Auto    bool // 自動化 session(claude -p、codex exec 和子代理、agy 子對話)
	Running bool
	Path    string
	DataDir string    // 這段對話所屬帳號的資料夾，決定讀哪份 history.jsonl
	Env     string    // 不在平常用的資料夾：開它的指令前要設的環境變數，見 homeEnv
	Rev     int64     // 大的比較新：claude 是對話檔的大小，複製出來的檔案時間不準；codex 是更新時間
	Copies  []Session // 別的資料夾裡的同一段
	Talk    *talk     // 內容；nil 是還要另外讀(claude、codex)
}

func (s Session) Key() string {
	if s.key != "" {
		return s.key
	}
	return s.Tool + ":" + s.ID
}

type Hub struct {
	home     string
	conf     config
	askRule  *askRules
	index    *replyIndex
	dirs     map[string][]string // claude、codex 放對話的資料夾
	tools    []tool
	names    map[string]string
	ignored  map[string]string // key → 忽略的日期
	hidden   []Session         // 讀到但忽略的，設定裡可以還原
	Sessions []Session
	scope    loadScope
	paths    *projectPaths
	err      error       // 自己存的檔案有讀不懂的
	unread   []toolError // 上次讀的時候，有對話讀不到的工具
}

type toolError struct {
	tool string
	err  error
}

func NewHub(home string) *Hub {
	cfg, _ := readConfig(home) // 寫壞的在 main 就擋下了
	return newHub(home, cfg)
}

func newHub(home string, cfg config) *Hub {
	h := &Hub{home: home, conf: cfg}
	h.dirs = map[string][]string{
		"claude": dataHomes(home, "claude", claudeEnv, "projects", h.conf.Folders["claude"]),
		"codex":  dataHomes(home, "codex", codexEnv, "sessions", h.conf.Folders["codex"]),
	}
	h.tools = append([]tool{&claudeTool{home: home, dirs: h.dirs["claude"]}, newCodexTool(home, h.dirs["codex"]), &agyTool{home: home}}, acpTools(home)...)
	_, err := readMap[acpSpec](addedPath(home))
	h.err = errors.Join(h.readSaved(), err)
	return h
}

func (h *Hub) ignoredPath() string { return filepath.Join(h.home, ".local/share/aise/ignored.json") }

func (h *Hub) namesPath() string { return filepath.Join(h.home, ".local/share/aise/names.json") }

func (h *Hub) viewPath() string { return filepath.Join(h.home, ".local/share/aise/view.json") }

// readSaved 讀名字和忽略清單。讀不懂的留著原本的，不當成空的
func (h *Hub) readSaved() error {
	names, err := readMap[string](h.namesPath())
	if err == nil {
		h.names = names
	}
	ignored, err2 := readMap[string](h.ignoredPath())
	if err2 == nil {
		h.ignored = ignored
	}
	return errors.Join(err, err2)
}

func readMap[V any](path string) (map[string]V, error) {
	m := map[string]V{}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &m)
	}
	if err != nil {
		return nil, errors.New(path + ": " + err.Error())
	}
	return m, nil
}

func (h *Hub) DisplayName(s Session) string {
	if n, ok := h.names[s.Key()]; ok {
		return n
	}
	return s.Name
}

// update 在鎖內重讀 JSON 檔、改完寫回，hook 與清單同時改不會互相覆蓋。讀不懂就不寫，免得把原本的洗掉
func update[V any](path string, f func(map[string]V)) (map[string]V, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	if err := lockFile(lock); err != nil {
		return nil, err
	}
	m, err := readMap[V](path)
	if err != nil {
		return nil, err
	}
	f(m)
	b, _ := json.MarshalIndent(m, "", " ")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return nil, err
	}
	return m, replaceFile(tmp, path)
}

// replaceFile 把同一個資料夾裡寫好的檔案換上去。os.Rename 在 Windows 上，只要有別的程式開著舊檔(例如掃毒)就會失敗
func replaceFile(tmp, path string) error {
	dir, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Rename(filepath.Base(tmp), filepath.Base(path))
}

// writeCache 先寫好再換上去，讀的人不會看到寫一半的
func writeCache(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return replaceFile(f.Name(), path)
}

func (h *Hub) SetName(key, name string) error {
	m, err := update(h.namesPath(), func(m map[string]string) { m[key] = name })
	if err == nil {
		h.names = m
	}
	return err
}

func (h *Hub) Rename(s Session, name string) error {
	if name == "" && s.Name == "" { // 沒有內建名可蓋，直接拿掉這筆
		return h.Forget(s.Key())
	}
	if err := h.SetName(s.Key(), name); err != nil {
		return err
	}
	if t, ok := h.tool(s.Tool).(renamer); ok && name != "" {
		return t.rename(s, name)
	}
	return nil
}

func (h *Hub) Ignore(key string) error {
	m, err := update(h.ignoredPath(), func(m map[string]string) { m[key] = time.Now().Format(time.DateOnly) })
	if err == nil {
		h.ignored = m
	}
	return err
}

func (h *Hub) Unignore(key string) error {
	m, err := update(h.ignoredPath(), func(m map[string]string) { delete(m, key) })
	if err == nil {
		h.ignored = m
	}
	return err
}

func (h *Hub) Forget(key string) error {
	names, err := update(h.namesPath(), func(m map[string]string) { delete(m, key) })
	if err != nil {
		return err
	}
	h.names = names
	return h.Unignore(key)
}

// merge 把資料夾整個複製過的同一段併成一段，留比較新的那份，一樣新就用排前面的資料夾
func merge(all []Session) []Session {
	at := make(map[string]int, len(all))
	out := all[:0]
	for _, s := range all {
		s.key = s.Key()
		i, ok := at[s.key]
		if !ok {
			at[s.key] = len(out)
			out = append(out, s)
			continue
		}
		copies := out[i].Copies
		if out[i].Copies = nil; s.Rev > out[i].Rev {
			s, out[i] = out[i], s
		}
		if out[i].Copies = copies; s.Path != out[i].Path { // codex 複製的是資料庫，對話檔還是同一個
			out[i].Copies = append(copies, s)
		}
	}
	return out
}

// unreadNote 說哪幾家有對話讀不到、為什麼；only 是只看那一家，空的是每家都看
func (h *Hub) unreadNote(only string) string {
	var notes []string
	for _, u := range h.unread {
		if only == "" || u.tool == only {
			notes = append(notes, oneLine(fmt.Sprintf(tr("%s 有對話讀不到：%v", "Couldn't read some %s sessions: %v"), u.tool, u.err)))
		}
	}
	return strings.Join(notes, "  ")
}

type loadScope int

const (
	namedSessions loadScope = iota
	manualSessions
	browseSessions
	exportSessions
)

func (h *Hub) Close() {
	for _, t := range h.tools {
		t.close()
	}
}

func (h *Hub) Load() []Session {
	h.load(browseSessions, true)
	return h.Sessions
}

func (h *Hub) load(scope loadScope, refresh bool) {
	if refresh || h.paths == nil {
		h.paths = newProjectPaths()
	}
	if refresh {
		h.readSaved()
	}
	lists, errs := make([][]Session, len(h.tools)), make([]error, len(h.tools))
	procs := new(processList)
	var wg sync.WaitGroup
	for i, t := range h.tools {
		wg.Go(func() {
			lists[i], errs[i] = t.sessions(selection{scope: scope, ids: namedIDs(h.names, t.name()), rules: h.askRule, procs: procs, paths: h.paths}, refresh)
			h.paths.prepare(lists[i])
		})
	}
	wg.Wait()
	h.unread = nil
	for i, err := range errs {
		if err != nil {
			h.unread = append(h.unread, toolError{h.tools[i].name(), err})
		}
	}
	h.hidden = nil
	// 只改合併後的副本，工具快取保留原始路徑。
	all := merge(slices.Concat(lists...))
	for i := range all {
		s := &all[i]
		p := h.paths.resolve(s.Cwd)
		s.rawCwd, s.Cwd, s.cwdKey = s.Cwd, p.dir, p.key
	}
	out := slices.DeleteFunc(all, func(s Session) bool {
		_, ignored := h.ignored[s.Key()]
		if ignored {
			h.hidden = append(h.hidden, s)
		}
		return ignored || scope < browseSessions && (scope == namedSessions || s.Auto) && h.DisplayName(s) == ""
	})
	// 直接比較位置，避免每次比較複製兩筆 Session。時間相同的也要有固定順序。
	sort.Slice(out, func(i, j int) bool {
		a, b := &out[i], &out[j]
		if at := a.Updated.Compare(b.Updated); at != 0 {
			return at > 0
		}
		return a.key < b.key
	})
	h.Sessions = out
	h.scope = scope
}
