package src

import (
	"bufio"
	"encoding/binary"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// 大量小欄位用變長整數和帶長度的字串，版本放在檔名。快取損毀就從來源重建。
type cacheReader struct {
	b    string
	base int
	bad  bool
}

const cacheHeader = 8 // 長度、CRC32

func loadCache(path string) cacheReader {
	f, err := os.Open(path)
	if err != nil {
		return cacheReader{bad: true}
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() < cacheHeader {
		return cacheReader{bad: true}
	}
	// 第一塊是完整快照，後面只補變動的項目。讀取開始時的大小就是這次的範圍。
	r := bufio.NewReader(f)
	var s strings.Builder
	s.Grow(int(st.Size()) - cacheHeader)
	sum := crc32.NewIEEE()
	out := io.MultiWriter(&s, sum)
	buf := make([]byte, min(st.Size(), 32<<10))
	var head [cacheHeader]byte
	var base int
	part := io.LimitedReader{R: r}
	for left := st.Size(); left > 0; {
		if _, err := io.ReadFull(r, head[:]); err != nil {
			return cacheReader{bad: true}
		}
		n := int64(binary.LittleEndian.Uint32(head[:]))
		if n > left-cacheHeader {
			return cacheReader{bad: true}
		}
		part.N = n
		sum.Reset()
		if got, err := io.CopyBuffer(out, &part, buf); err != nil || got != n || binary.LittleEndian.Uint32(head[4:]) != sum.Sum32() {
			return cacheReader{bad: true}
		}
		if base == 0 {
			base = int(n) + cacheHeader
		}
		left -= n + cacheHeader
	}
	return cacheReader{b: s.String(), base: base}
}

func (c *cacheReader) num() int64 {
	v, n := binary.Varint([]byte(c.b[:min(len(c.b), binary.MaxVarintLen64)]))
	if n <= 0 {
		c.bad = true
		return 0
	}
	c.b = c.b[n:]
	return v
}

func (c *cacheReader) text() string {
	n := c.num()
	if n < 0 || n > int64(len(c.b)) {
		c.bad = true
		return ""
	}
	s := c.b[:n]
	c.b = c.b[n:]
	return s
}

func (c *cacheReader) stamp() (identity, [2]int64) {
	return identity{uint64(c.num()), uint64(c.num()), c.num()}, [2]int64{c.num(), c.num()}
}

type cacheData struct{ b []byte }

func newCacheData(size int) cacheData {
	return cacheData{b: make([]byte, cacheHeader, cacheHeader+size)}
}

func (c *cacheData) add(nums ...int64) {
	for _, n := range nums {
		c.b = binary.AppendVarint(c.b, n)
	}
}

func (c *cacheData) addText(s string) {
	c.add(int64(len(s)))
	c.b = append(c.b, s...)
}

func (c *cacheData) addStamp(id identity, sig [2]int64) {
	c.add(int64(id.Dev), int64(id.Inode), id.Change, sig[0], sig[1])
}

func (c *cacheData) block() []byte {
	binary.LittleEndian.PutUint32(c.b, uint32(len(c.b)-cacheHeader))
	binary.LittleEndian.PutUint32(c.b[4:], crc32.ChecksumIEEE(c.b[cacheHeader:]))
	return c.b
}

func (c *cacheData) save(path string) int {
	if writeCache(path, c.block()) != nil {
		return 0
	}
	return len(c.b)
}

// 小幅更新一次 append，避免每加一句話就重寫所有對話。累積超過快照的 1/8 就換新快照。
func (c *cacheData) extend(path string, base int) bool {
	if len(c.b) > base/8 {
		return false
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size()+int64(len(c.b)) > int64(base+base/8) {
		return false
	}
	_, err = f.Write(c.block())
	return err == nil
}

func (t *claudeTool) cachePath() string { return filepath.Join(t.home, ".cache/aise/claude3.bin") }

func (t *claudeTool) readCache() map[string]*claudeEntry {
	c := loadCache(t.cachePath())
	t.cacheSize = c.base
	old := make(map[string]*claudeEntry, len(c.b)/640)
	t.projects, t.files = nil, nil
	for !c.bad && len(c.b) > 0 {
		d := claudeProject{dir: c.text()}
		if d.dir == "" { // 補上的單一檔案，不動專案的檔名清單
			path := c.text()
			old[path] = c.claudeEntry()
			continue
		}
		d.id, d.sig = c.stamp()
		for path := c.text(); path != "" && !c.bad; path = c.text() {
			d.files = append(d.files, path)
			old[path] = c.claudeEntry()
		}
		t.projects = append(t.projects, d)
	}
	if c.bad {
		t.projects, t.cacheSize = nil, 0
		return nil
	}
	return old
}

func (c *cacheReader) claudeEntry() *claudeEntry {
	id, sig := c.stamp()
	return &claudeEntry{identity: id, Sig: sig, HeadLines: int(c.num()), Off: c.num(), Cwd: c.text(), Entry: c.text(), First: c.text(), Custom: c.text(), AI: c.text(), Summary: c.text()}
}

func (c *cacheData) addClaude(path string, e *claudeEntry) {
	c.addText(path)
	c.addStamp(e.identity, e.Sig)
	c.add(int64(e.HeadLines), e.Off)
	c.addText(e.Cwd)
	c.addText(e.Entry)
	c.addText(e.First)
	c.addText(e.Custom)
	c.addText(e.AI)
	c.addText(e.Summary)
}

func (t *claudeTool) extendCache(entries []*claudeEntry) bool {
	delta := newCacheData(1024)
	for i, p := range t.files {
		e := entries[i]
		if e == t.cache[p] {
			continue
		}
		if e == nil || t.cache[p] == nil || len(delta.b) > t.cacheSize/8 {
			return false
		}
		t.cache[p] = e
		delta.addText("")
		delta.addClaude(p, e)
	}
	return delta.extend(t.cachePath(), t.cacheSize)
}

func (t *claudeTool) saveCache() {
	c := newCacheData(len(t.cache) * 768)
	for _, d := range t.projects {
		c.addText(d.dir)
		id := d.id
		for _, p := range d.files {
			if t.cache[p] == nil {
				id = identity{}
				break
			}
		}
		c.addStamp(id, d.sig)
		for _, p := range d.files {
			e := t.cache[p]
			if e == nil {
				continue
			}
			c.addClaude(p, e)
		}
		c.addText("")
	}
	t.cacheSize = c.save(t.cachePath())
}
