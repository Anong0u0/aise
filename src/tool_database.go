package src

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// data_version 只能在同一條連線上比較；同名資料庫被替換也必須重新開啟。
type sessionDB struct {
	db        *sql.DB
	conn      *sql.Conn
	file      os.FileInfo
	version   int64
	rows      []Session
	loaded    bool
	selection selection
}

func (s *sessionDB) close() {
	if s.conn != nil {
		s.conn.Close()
		s.db.Close()
	}
	*s = sessionDB{}
}

// beginRead 的錯誤不含路徑，由呼叫的人加
func (s *sessionDB) beginRead(path string) error {
	st, err := os.Stat(path)
	if err != nil {
		s.close()
		return errors.Unwrap(err)
	}
	if s.conn == nil || !os.SameFile(st, s.file) {
		s.close()
		// 每批順讀一次後就沿用 rows。每條連線只留 384 KiB 頁面，不重複快取整批資料；短暫寫入鎖則等待再讀。
		uri := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(path), "/"), RawQuery: "mode=ro&_pragma=cache_size(-384)&_pragma=busy_timeout(2000)"}
		db, err := sql.Open("sqlite", uri.String())
		if err != nil {
			return err
		}
		conn, err := db.Conn(context.Background())
		if err != nil {
			db.Close()
			return err
		}
		s.db, s.conn, s.file = db, conn, st
	}
	// data_version 和補查的差集必須屬於同一個快照，否則外部寫入可能讓一筆 session 出現兩次。
	if _, err := s.conn.ExecContext(context.Background(), "BEGIN"); err != nil {
		s.close()
		return err
	}
	var version int64
	if err := s.conn.QueryRowContext(context.Background(), "PRAGMA data_version").Scan(&version); err != nil {
		s.close()
		return err
	}
	if version != s.version {
		s.loaded = false
		s.version = version
	}
	return nil
}

func (s *sessionDB) endRead() {
	if _, err := s.conn.ExecContext(context.Background(), "ROLLBACK"); err != nil {
		s.close()
	}
}

type selection struct {
	scope loadScope
	ids   []string
	rules *askRules
	procs *processList
	paths *projectPaths
}

// 只保留差集查詢需要的範圍，避免資料列連帶留住上一輪的目錄和程序快取。
func (s *sessionDB) cacheRows(rows []Session, sel selection) {
	s.rows, s.loaded = rows, true
	s.selection = selection{scope: sel.scope, ids: sel.ids}
}

func (s *sessionDB) covers(want selection) bool {
	return s.loaded && (s.selection.scope == browseSessions || s.selection.scope >= want.scope && slices.Equal(s.selection.ids, want.ids))
}

// 擴大範圍時沿用上一批記錄，只向 SQLite 取差集。
func (s *sessionDB) queryRange(want selection, column, human string) (string, []any, []Session) {
	where, args := want.condition(column, human)
	if s.loaded && s.selection.scope < want.scope && want.scope != exportSessions && (want.scope == browseSessions || slices.Equal(s.selection.ids, want.ids)) {
		previous, values := s.selection.condition(column, human)
		return " AND (" + where + ") AND NOT (" + previous + ")", append(args, values...), s.rows
	}
	return " AND (" + where + ")", args, nil
}

func namedIDs(names map[string]string, tool string) []string {
	ids := []string{}
	for k, v := range names {
		if id, ok := strings.CutPrefix(k, tool+":"); ok && v != "" {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

func (sel selection) condition(column, human string) (string, []any) {
	if sel.scope >= browseSessions {
		return "1", nil
	}
	var named string
	var args []any
	switch len(sel.ids) {
	case 0:
		named = "0"
	case 1:
		named = column + "=?"
		args = []any{sel.ids[0]}
	default:
		b, _ := json.Marshal(sel.ids)
		named = column + " IN (SELECT value FROM json_each(?))"
		args = []any{string(b)}
	}
	if sel.scope == manualSessions {
		if len(sel.ids) == 0 {
			return human, nil
		}
		return human + " OR " + named, args
	}
	return named, args
}
