package src

import (
	"bytes"
	"crypto/sha256"
	"encoding/json/jsontext"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// 只記回覆位置與判定「沒有提問」時的規則雜湊，不另存對話內容。
type replyIndex struct {
	mu      sync.Mutex
	path    string
	base    int
	pending [][32]byte
	rows    map[[32]byte]string // 值直接取自檔案內容，要顯示的對話才解碼
}

type replyLocation struct {
	identity
	Sig           [2]int64
	Last          int64
	Start, Length int64
	At, NoAsk     int64
	State         replyState
}

func openReplyIndex(home string) *replyIndex {
	x := &replyIndex{path: filepath.Join(home, ".cache/aise/replies1.bin")}
	c := loadCache(x.path)
	x.base = c.base
	x.rows = make(map[[32]byte]string, len(c.b)/96)
	for len(c.b) >= 32 && !c.bad {
		var key [32]byte
		copy(key[:], c.b)
		c.b = c.b[32:]
		x.rows[key] = c.text()
	}
	return x
}

func (x *replyIndex) save() {
	x.mu.Lock()
	defer x.mu.Unlock()
	if len(x.pending) == 0 {
		return
	}
	pending := x.pending
	x.pending = nil
	if len(pending)*96 <= x.base/8 {
		delta := newCacheData(len(pending) * 96)
		for _, key := range pending {
			delta.b = append(delta.b, key[:]...)
			delta.addText(x.rows[key])
		}
		if delta.extend(x.path, x.base) {
			return
		}
	}
	c := newCacheData(len(x.rows) * 96)
	for key, row := range x.rows {
		c.b = append(c.b, key[:]...)
		c.addText(row)
	}
	x.base = c.save(x.path)
}

func (loc replyLocation) encode() string {
	var buf [128]byte
	c := cacheData{b: buf[:0]}
	c.addStamp(loc.identity, loc.Sig)
	c.add(loc.Last, loc.Start, loc.Length, loc.At, loc.NoAsk, int64(loc.State))
	return string(c.b)
}

func decodeLocation(row string) replyLocation {
	if row == "" {
		return replyLocation{}
	}
	c := cacheReader{b: row}
	id, sig := c.stamp()
	r := replyLocation{id, sig, c.num(), c.num(), c.num(), c.num(), c.num(), replyState(c.num())}
	if c.bad {
		return replyLocation{}
	}
	return r
}

// 只為能從單一 JSON 欄位重建的回覆做索引。多段文字等其他格式繼續從檔尾解析。
func (loc *replyLocation) remember(pos int64, line []byte, r reply) {
	if loc == nil {
		return
	}
	loc.Length = 0
	const field = `"text":"`
	i := bytes.Index(line, []byte(field))
	if i < 0 || time.Unix(0, r.at.UnixNano()).UTC() != r.at {
		return
	}
	i += len(field) - 1
	n := quotedSize(line[i:])
	var scratch [4096]byte
	raw, err := jsontext.AppendUnquote(scratch[:0], line[i:i+n])
	if err != nil || strings.TrimSpace(plain(string(raw))) != r.text {
		return
	}
	loc.Start, loc.Length = pos+int64(i), int64(n)
	loc.At, loc.State = r.at.UnixNano(), r.state
}

func (loc replyLocation) read(f *os.File) reply {
	buf := tailBuffers.Get().(*tailBuffer)
	defer tailBuffers.Put(buf)
	b := buf.data[:]
	if loc.Length > int64(len(b)) {
		b = make([]byte, loc.Length)
	}
	if _, err := f.ReadAt(b[:loc.Length], loc.Start); err != nil {
		return reply{}
	}
	raw, err := jsontext.AppendUnquote(buf.scratch[:0], b[:loc.Length])
	if err != nil {
		return reply{}
	}
	return reply{text: strings.TrimSpace(plain(string(raw))), at: time.Unix(0, loc.At).UTC(), state: loc.State}
}

func (j replyJob) indexed(f *os.File, sig [2]int64, id identity) reply {
	size := sig[1]
	x := j.index
	t, ok := j.by.(tool)
	if x == nil || !ok || j.rules == nil {
		r := j.scan(f, size, nil)
		if r.state == replyDone {
			r.ask = j.rules.question(r.text)
		}
		return r
	}
	key := sha256.Sum256([]byte(t.name() + "\x00" + j.path))
	x.mu.Lock()
	row := x.rows[key]
	x.mu.Unlock()
	saved := decodeLocation(row)
	var r reply
	entry := saved
	if saved.Sig == sig && saved.identity == id && saved.Last == j.last.UnixNano() && saved.Start >= 0 && saved.Length > 0 && saved.Length <= size-saved.Start {
		r = saved.read(f)
		if r.text != "" && (r.state != replyDone || saved.NoAsk != 0 && saved.NoAsk == j.rules.key) {
			return r
		}
	}
	if r.text == "" {
		entry = replyLocation{identity: id, Sig: sig, Last: j.last.UnixNano()}
		r = j.scan(f, size, &entry)
	}
	if r.state == replyDone {
		entry.NoAsk = 0
		if r.ask = j.rules.question(r.text); r.ask == "" {
			entry.NoAsk = j.rules.key
		}
	}
	if entry.Length > 0 && entry != saved {
		row = entry.encode()
		x.mu.Lock()
		x.rows[key] = row
		x.pending = append(x.pending, key)
		x.mu.Unlock()
	}
	return r
}
