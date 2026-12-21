package src

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type codexTool struct {
	stores []*codexStore
	procs  func() []codexProc // 測試會換掉
}

type codexStore struct {
	path, real string // real 是解開連結的位置
	homes      []codexHome
	db         sessionDB
}

// codexHome 是一個 CODEX_HOME：對話檔在裡面，資料庫可能和別的共用。env 是讓 codex 用它的環境變數
type codexHome struct{ dir, real, db, env string }

const codexEnv = "CODEX_HOME"

// newCodexTool：幾個帳號共用一個資料庫的只讀一次
func newCodexTool(home string, dirs []string) *codexTool {
	var homes []codexHome
	var paths []string
	for _, dir := range dirs {
		db := codexDB(home, dir)
		homes, paths = append(homes, codexHome{dir, realPath(dir), realPath(db), homeEnv(home, "codex", codexEnv, dirs, dir)}), append(paths, db)
	}
	t := &codexTool{}
	for _, path := range distinct(paths) {
		t.stores = append(t.stores, &codexStore{path: path, real: realPath(path), homes: homes})
	}
	return t
}

// owner 是對話檔所在的資料夾。資料夾有包含的(帳號放在 ~/.codex 裡)取最裡面的，都不在的算第一個用這個資料庫的
func (t *codexStore) owner(rollout string) codexHome {
	best := t.homes[slices.IndexFunc(t.homes, func(h codexHome) bool { return h.db == t.real })]
	rollout = pathKey(plainDir(rollout))
	long := 0
	for _, h := range t.homes {
		for _, dir := range []string{h.dir, h.real} {
			if rest, ok := strings.CutPrefix(rollout, pathKey(dir)); ok && rest != "" && os.IsPathSeparator(rest[0]) && len(dir) > long {
				best, long = h, len(dir)
			}
		}
	}
	return best
}

var sqliteHomeRe = pattern(`(?m)^sqlite_home\s*=\s*("[^"\n]*"|'[^'\n]*')`)

// codexDB 是 dir 的對話在哪個資料庫，和 codex 同樣的順序：config.toml 的 sqlite_home、CODEX_SQLITE_HOME、dir 自己
func codexDB(home, dir string) string {
	at := cmp.Or(os.Getenv("CODEX_SQLITE_HOME"), dir)
	b, _ := os.ReadFile(filepath.Join(dir, "config.toml"))
	if m := sqliteHomeRe().FindSubmatch(b); m != nil {
		at = strings.Trim(string(m[1]), "'")
		if s, err := strconv.Unquote(at); err == nil {
			at = s
		}
		if at = untilde(home, at); !filepath.IsAbs(at) {
			at = filepath.Join(dir, at)
		}
	}
	db := filepath.Join(at, "state_5.sqlite")
	for _, name := range []string{"state_[0-9].sqlite", "state_[0-9][0-9].sqlite"} { // codex 換格式時數字會加一，取最大的
		if found, _ := filepath.Glob(filepath.Join(at, name)); len(found) > 0 {
			db = found[len(found)-1]
		}
	}
	return db
}

func (t *codexTool) name() string { return "codex" }

// resume 帶上目錄：不帶的話，資料夾搬走後 codex 仍在原本的目錄跑指令和 hook，全部失敗。
// 子程序已切到 s.Cwd，傳 "." 避免 Windows .cmd 參數展開路徑裡的特殊字元。
func (t *codexTool) resume(s Session) []string {
	if s.Cwd == "" {
		return []string{"resume", s.ID}
	}
	return []string{"resume", s.ID, "-C", "."}
}

// 沒有終端時 codex 要 --force 才肯刪
func (t *codexTool) remove(s Session) error { return runCLI(s.Env, "codex", "delete", "--force", s.ID) }

func (t *codexTool) close() {
	for _, st := range t.stores {
		st.db.close()
	}
}

func (t *codexTool) sessions(sel selection, refresh bool) ([]Session, error) {
	var out []Session
	var partial []*codexStore
	var failed error
	for _, st := range t.stores {
		rows, err := st.rows(sel)
		if err != nil && failed == nil {
			failed = fmt.Errorf("%s: %w", shortPath(st.path), err)
		}
		if len(st.homes) == 1 {
			// 匯出不快取，只有一般清單需要複製，避免執行狀態寫回資料列。
			out = rows
			if sel.scope != exportSessions {
				out = slices.Clone(rows)
			}
			home := st.homes[0]
			for i := range out {
				out[i].DataDir, out[i].Env, out[i].Running = home.dir, home.env, false
			}
		} else {
			out = slices.Grow(out, len(rows))
			for _, s := range rows {
				home := st.owner(s.Path)
				if home.db != st.real { // 複製來的資料列，原檔刪掉不會更新這份資料庫的快取
					if _, err := os.Stat(s.Path); err != nil {
						continue
					}
				}
				s.DataDir, s.Env = home.dir, home.env
				out = append(out, s)
			}
		}
		if sel.scope < browseSessions && st.db.conn != nil && st.db.selection.scope < browseSessions {
			partial = append(partial, st)
		}
	}
	if len(out) > 0 {
		procs := t.procs
		if procs == nil {
			procs = func() []codexProc { return codexProcs(sel.procs) }
		}
		markCodexRunning(sel.paths, out, procs(), partial...)
	}
	return out, failed
}

const codexTitle = "coalesce(nullif(name, ''), title)"

// codexHuman 先濾掉一看就知道是程式開的；source 是 vscode 的還要再看 codexAuto
const codexHuman = `source NOT IN ('exec','mcp') AND source NOT LIKE '{"subagent"%'`

// codexAuto：編輯器、外掛、別的程式派的工，source 都寫 vscode，要看對話檔第一行的 originator 才分得出來。
// 認不出來的當成自己開的，寧可多列也不要藏掉
func codexAuto(source, path string) bool {
	switch {
	case source == "exec", source == "mcp", strings.HasPrefix(source, `{"subagent"`):
		return true
	case source != "vscode":
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 1024)
	n, _ := f.Read(head)
	return bytes.Contains(head[:n], []byte(`"originator":"Claude Code"`))
}

// used 是用這個資料庫的資料夾裡有對話檔
func (t *codexStore) used() bool {
	return slices.ContainsFunc(t.homes, func(h codexHome) bool { return h.db == t.real && isDir(filepath.Join(h.dir, "sessions")) })
}

func (t *codexStore) rows(sel selection) ([]Session, error) {
	if sel.scope == namedSessions && len(sel.ids) == 0 {
		return nil, nil
	}
	db := &t.db
	if err := db.beginRead(t.path); err != nil {
		if errors.Is(err, fs.ErrNotExist) && !t.used() {
			err = nil // 沒用過 codex
		}
		return nil, err
	}
	defer db.endRead()
	if sel.scope != exportSessions && db.covers(sel) {
		return db.rows, nil
	}
	title := codexTitle
	// 同一列的首句常與標題相同，SQLite 傳 NULL 就能共用已讀取的標題。
	first := "nullif(first_user_message," + title + ")"
	if sel.scope == exportSessions {
		// 80 個 UTF-8 字元最多 320 bytes；保留內嵌 NUL。
		title = "coalesce(substr(cast(" + title + " as blob),1,320),'')"
		first = "''"
	}
	filter, args, prior := db.queryRange(sel, "id", codexHuman)
	out := prior
	if sel.scope >= browseSessions {
		// Session 很大。全量查詢先用 archived 索引計數，免得擴容時反覆搬動整批。
		var n int
		if db.conn.QueryRowContext(context.Background(), "SELECT count(*) FROM threads WHERE archived=0").Scan(&n) == nil && n > cap(out) {
			out = make([]Session, len(prior), n)
			copy(out, prior)
		}
	}
	var s Session
	var message sql.NullString
	var source string
	var sec, ms int64
	columns := "id,cwd," + title + ",updated_at,coalesce(updated_at_ms,0)"
	values := []any{&s.ID, &s.Cwd, &s.Title, &sec, &ms, &message, &source, &s.Path}
	if sel.scope == exportSessions && len(t.homes) == 1 {
		// 單帳號匯出不用判斷檔案屬於誰。和掃進 string 一樣略過 NULL。
		filter += " AND source IS NOT NULL AND rollout_path IS NOT NULL"
		values = values[:5]
	} else {
		columns += "," + first + ",source,rollout_path"
	}
	query := "SELECT " + columns + " FROM threads WHERE archived=0" + filter
	rows, err := db.conn.QueryContext(context.Background(), query, args...)
	if err != nil { // codex 0.144 以前沒有 name 欄
		rows, err = db.conn.QueryContext(context.Background(), strings.ReplaceAll(query, codexTitle, "title"), args...)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var vscode []int
	var failed error
	for rows.Next() {
		if err := rows.Scan(values...); err != nil {
			failed = err
			continue
		}
		s.First = message.String
		if !message.Valid && sel.scope != exportSessions {
			s.First = s.Title
		}
		s.Tool, s.Cwd, s.key = "codex", plainDir(s.Cwd), "codex:"+s.ID
		s.Updated = codexTime(sec, ms)
		s.Rev = s.Updated.UnixMilli()
		s.Auto = false
		if sel.scope != exportSessions {
			if source == "vscode" {
				vscode = append(vscode, len(out))
			} else {
				s.Auto = codexAuto(source, s.Path)
			}
		}
		out = append(out, s)
	}
	parallel(len(vscode), func(i int) {
		s := &out[vscode[i]]
		s.Auto = codexAuto("vscode", s.Path)
	})
	if err := rows.Err(); err != nil {
		failed = err
	}
	if sel.scope != exportSessions && failed == nil {
		db.cacheRows(out, sel)
	}
	return out, failed
}

// plainDir 拿掉 codex 在 Windows 常寫的 \\?\ 開頭：帶著它和程序的目錄對不起來，.cmd 也不肯在那裡開
func plainDir(p string) string {
	if rest, ok := strings.CutPrefix(p, `\\?\UNC\`); ok {
		return `\\` + rest
	}
	return strings.TrimPrefix(p, `\\?\`)
}

func codexTime(sec, ms int64) time.Time {
	if ms > 0 {
		return time.UnixMilli(ms)
	}
	return time.Unix(sec, 0)
}

type codexProc struct {
	args  []string
	cwd   string
	start time.Time
}

func resumedID(args []string, exists func(string) bool) string {
	var id string
	for i, arg := range args {
		if arg == "resume" && i+1 < len(args) && exists(args[i+1]) {
			id = args[i+1]
		}
	}
	return id
}

// markCodexRunning 依開著的 codex 程序標出執行中的 thread。
// thread-writer-locks 不能用：codex 結束後 app-server daemon 仍會持有 thread 的鎖。
// 參數有 resume <id> 就是那個 thread；否則(新 session、resume 選單)取同目錄、程序啟動後最近更新的 thread。
func markCodexRunning(paths *projectPaths, ss []Session, procs []codexProc, partial ...*codexStore) {
	if len(procs) == 0 {
		return
	}
	paths.prepare(ss)
	ids := make(map[string]bool, len(ss))
	latest := map[string]*Session{}
	for i := range ss {
		s := &ss[i]
		ids[s.ID] = true
		key := paths.resolve(s.Cwd).key
		if prev := latest[key]; prev == nil || s.Updated.After(prev.Updated) {
			latest[key] = s
		}
	}
	// 只列已命名或手動對話時，真正執行中的那段可能在其他帳號且沒列出來。
	ctx := context.Background()
	exists := func(id string) bool {
		if ids[id] {
			return true
		}
		for _, st := range partial {
			var found string
			if st.db.conn.QueryRowContext(ctx, "SELECT id FROM threads WHERE id=? AND archived=0", id).Scan(&found) == nil {
				return true
			}
		}
		return false
	}
	active := map[string]bool{}
	starts := map[string]time.Time{}
	for _, p := range procs {
		if id := resumedID(p.args, exists); id != "" {
			active[id] = true
			continue
		}
		key := paths.resolve(plainDir(p.cwd)).key
		if prev, ok := starts[key]; !ok || p.start.Before(prev) {
			starts[key] = p.start
		}
	}
	for key, start := range starts {
		best := latest[key]
		if best == nil {
			continue
		}
		id, at := best.ID, best.Updated
		for _, st := range partial {
			for _, cwd := range st.matchingFolders(paths, key) {
				var candidate string
				var sec, ms int64
				err := st.db.conn.QueryRowContext(ctx, `SELECT id,updated_at,coalesce(updated_at_ms,0) FROM threads WHERE archived=0 AND cwd=?
       ORDER BY CASE WHEN updated_at_ms>0 THEN updated_at_ms ELSE updated_at*1000 END DESC LIMIT 1`, cwd).Scan(&candidate, &sec, &ms)
				if updated := codexTime(sec, ms); err == nil && updated.After(at) {
					id, at = candidate, updated
				}
			}
		}
		if !at.Before(start) {
			active[id] = true
		}
	}
	for i := range ss {
		ss[i].Running = active[ss[i].ID]
	}
}

// DISTINCT 只掃 (archived,cwd) 索引。核對完整路徑後再用原值查最新一筆，
// 免得 NOCASE 漏掉非 ASCII 名稱，或讓大小寫不同的另一個目錄搶走標記。
func (st *codexStore) matchingFolders(paths *projectPaths, key string) []string {
	rows, err := st.db.conn.QueryContext(context.Background(), "SELECT DISTINCT cwd FROM threads WHERE archived=0")
	if err != nil {
		return nil
	}
	defer rows.Close()
	var folders []string
	for rows.Next() {
		var raw string
		if rows.Scan(&raw) != nil {
			continue
		}
		dir := plainDir(raw)
		if (strings.Contains(dir, "~") || strings.EqualFold(projectName(dir), key)) && paths.resolve(dir).key == key {
			folders = append(folders, raw)
		}
	}
	return folders
}

func (t *codexTool) spoken(l []byte) (text string, at time.Time, final bool) {
	r, ok := readRecord(l)
	if m := r.Payload; !ok || r.Type != "response_item" || m.Type != "message" || m.Role != "assistant" {
		return
	}
	return joinText(r.Payload.Content), r.Timestamp, r.Payload.Phase == "" || r.Payload.Phase == "final_answer"
}
