package src

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type agyTool struct {
	home    string
	db      sessionDB
	mark    string
	history map[string]agyInfo
	rules   *askRules
}

func (t *agyTool) name() string { return "agy" }

func (t *agyTool) resume(s Session) []string { return []string{"--conversation", s.ID} }

func (t *agyTool) remove(s Session) error {
	return runCLI("", "agy", "conversations", "clean", "--yes", s.ID)
}

func (t *agyTool) close() { t.db.close() }

func (t *agyTool) sessions(sel selection, refresh bool) ([]Session, error) {
	path := agyHistoryPath(t.home)
	if mark := fileMark(path); mark != t.mark {
		t.mark, t.history = mark, readAgyHistory(path)
		for i := range t.db.rows {
			t.db.rows[i].Talk = nil
		}
	}
	if sel.scope < browseSessions {
		for id, info := range t.history {
			if info.name != "" {
				sel.ids = append(sel.ids, id)
			}
		}
		slices.Sort(sel.ids)
		sel.ids = slices.Compact(sel.ids)
	}
	ss, err := t.loadSessions(sel)
	if err != nil {
		err = fmt.Errorf("%s: %w", shortPath(t.dbPath()), err)
	}
	if len(ss) == 0 {
		return nil, err
	}
	running := agyRunning(filepath.Join(t.home, ".gemini/antigravity-cli/presence"), sel.procs)
	for i := range ss {
		ss[i].Running = running[ss[i].ID]
	}
	return ss, err
}

func (t *agyTool) dbPath() string {
	return filepath.Join(t.home, ".gemini/antigravity-cli/conversation_summaries.db")
}

func (t *agyTool) loadSessions(sel selection) ([]Session, error) {
	if sel.scope == namedSessions && len(sel.ids) == 0 {
		return nil, nil
	}
	db := &t.db
	if err := db.beginRead(t.dbPath()); err != nil {
		if errors.Is(err, fs.ErrNotExist) && len(t.history) == 0 {
			err = nil // 沒用過 agy
		}
		return nil, err
	}
	defer db.endRead()
	rows, err := t.rowsLocked(sel)
	ss := slices.Clone(rows)
	if len(ss) == 0 {
		return nil, err
	}
	for i := range ss {
		s := &ss[i]
		info := t.history[s.ID]
		s.Name = info.name
		if s.Updated.IsZero() && info.renamed > 0 { // 第一句就 /rename 時，資料庫的兩個時間都是零
			s.Updated = time.UnixMilli(info.renamed)
		}
		if info.cwd != "" {
			s.Cwd = info.cwd
		}
	}
	if sel.scope != exportSessions {
		if t.rules != sel.rules {
			t.rules = sel.rules
			for i := range ss {
				ss[i].Talk = nil
				rows[i].Talk = nil
			}
		}
		if t.readTalks(ss) {
			for i := range ss {
				rows[i].Talk = ss[i].Talk
			}
		}
	}
	return ss, err
}

// agyTime：欄位型別是 datetime，driver 可能給 time.Time，也可能給原始字串
func agyTime(v any) time.Time {
	t, ok := v.(time.Time)
	if s, isStr := v.(string); isStr {
		var err error
		t, err = time.Parse("2006-01-02 15:04:05.999999999-07:00", s)
		ok = err == nil
	}
	if !ok || t.Year() < 2000 {
		return time.Time{}
	}
	return t
}

type agyInfo struct {
	cwd, name string
	renamed   int64
}

func agyHistoryPath(home string) string {
	return filepath.Join(home, ".gemini/antigravity-cli/history.jsonl")
}

// 資料庫只記最初的目錄，也沒有區分自動標題和 /rename。只認有對話 ID 的指令紀錄。
func readAgyHistory(path string) map[string]agyInfo {
	out := map[string]agyInfo{}
	b, _ := os.ReadFile(path)
	for line := range bytes.Lines(b) {
		var o struct {
			ConversationID, Workspace, Type, Display string
			Timestamp                                int64
		}
		if json.Unmarshal(line, &o) != nil || o.ConversationID == "" {
			continue
		}
		info := out[o.ConversationID]
		if o.Workspace != "" {
			info.cwd = o.Workspace
		}
		if name, ok := strings.CutPrefix(o.Display, "/rename "); ok && o.Type == "slash_command" && strings.TrimSpace(name) != "" {
			info.name, info.renamed = strings.TrimSpace(name), o.Timestamp
		}
		out[o.ConversationID] = info
	}
	return out
}

func (t *agyTool) rowsLocked(sel selection) ([]Session, error) {
	db := &t.db
	if sel.scope != exportSessions && db.covers(sel) {
		return db.rows, nil
	}
	filter, args, prior := db.queryRange(sel, "conversation_id", "nesting_depth<=0")
	rows, err := db.conn.QueryContext(context.Background(), `SELECT conversation_id,title,preview,last_modified_time,last_user_input_time,workspace_uris,nesting_depth FROM conversation_summaries WHERE 1`+filter, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := prior
	var failed error
	for rows.Next() {
		var s Session
		var modified, input any
		var uris string
		var depth int
		if err := rows.Scan(&s.ID, &s.Title, &s.First, &modified, &input, &uris, &depth); err != nil {
			failed = err
			continue
		}
		s.Tool = "agy"
		if s.Title == "" {
			s.Title = s.First
		}
		var list []string
		if json.Unmarshal([]byte(uris), &list) == nil && len(list) > 0 {
			if u, err := url.Parse(list[0]); err == nil {
				s.Cwd = localPath(u.Path)
			}
		}
		s.Updated = agyTime(modified)
		if t := agyTime(input); t.After(s.Updated) {
			s.Updated = t
		}
		s.Auto = depth > 0

		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		failed = err
	}
	if sel.scope != exportSessions && failed == nil {
		db.rows, db.selection, db.loaded = out, sel, true
	}
	return out, failed
}

// readTalks 取自 agy 自己的搜尋索引：有說話順序，沒有時間
func (t *agyTool) readTalks(ss []Session) bool {
	at, ids := map[string]int{}, []string{}
	for i, s := range ss {
		if s.Talk != nil {
			continue
		}
		at[s.ID], ids = i, append(ids, s.ID)
		ss[i].Talk = &talk{reply: reply{state: replyUnread}}
	}
	if len(ids) == 0 {
		return false
	}
	list, _ := json.Marshal(ids)
	rows, err := t.db.conn.QueryContext(context.Background(), `SELECT conversation_id,user_body,user_step_byte_offsets,agent_body,agent_step_byte_offsets
 FROM conversations_fts WHERE chunk_index>=0 AND conversation_id IN (SELECT value FROM json_each(?)) ORDER BY conversation_id,chunk_index`, string(list))
	if err != nil {
		return false
	}
	defer rows.Close()
	lastID, asked, answered := "", -1, -1 // 步驟編號：你最後一句、它最後一次說話
	for rows.Next() {
		var id, user, agent string
		var userAt, agentAt []byte
		if rows.Scan(&id, &user, &userAt, &agent, &agentAt) != nil {
			continue
		}
		s := &ss[at[id]]
		if id != lastID {
			lastID, asked, answered, s.Talk.reply = id, -1, -1, reply{}
		}
		for step, text := range agySteps(user, userAt, false) {
			if text = tidySaid(text); isMessage(text) {
				s.Talk.said, asked = append(s.Talk.said, said{text: text}), step
			}
		}
		for step, text := range agySteps(agent, agentAt, true) {
			if text = strings.TrimSpace(plain(text)); text != "" {
				s.Talk.reply, answered = reply{text: text, at: s.Updated}, step
				break
			}
		}
		switch r := &s.Talk.reply; {
		case r.text == "":
		case answered < asked:
			r.state, r.ask = replyStale, ""
		default:
			r.state = replyDone
		}
	}
	for _, i := range at {
		if r := &ss[i].Talk.reply; r.state == replyDone {
			r.ask = t.rules.question(r.text)
		}
	}
	return rows.Err() == nil
}

// agySteps 依索引記的 [步驟, 位移] 把整段文字切回一步一步
func agySteps(body string, offsets []byte, backwards bool) iter.Seq2[int, string] {
	return func(yield func(int, string) bool) {
		var steps [][2]int
		if json.Unmarshal(offsets, &steps) != nil {
			return
		}
		order := slices.All(steps)
		if backwards {
			order = slices.Backward(steps)
		}
		for i, s := range order {
			end := len(body)
			if i+1 < len(steps) {
				end = steps[i+1][1]
			}
			if s[1] >= 0 && s[1] < end && end <= len(body) && !yield(s[0], body[s[1]:end]) {
				return
			}
		}
	}
}
