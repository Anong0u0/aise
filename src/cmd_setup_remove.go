package src

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

// removeSetup 拿掉 setupTools 裝的，每個帳號的資料夾都找；別人的 hook 和設定不動
func removeSetup(home string, out io.Writer) error {
	hub := NewHub(home)
	defer hub.Close()
	var failed error
	found := false
	report := func(tool, path string, removed bool, err error) {
		if !removed && err == nil {
			return
		}
		found = true
		note := fmt.Sprintf(tr("移除了，重開 %s 後生效", "removed. Restart %s to turn it off"), tool)
		if tool == "skill" {
			note = tr("移除了", "removed")
		}
		if err != nil {
			note, failed = err.Error(), errors.New(tr("有沒移除的", "some items were not removed"))
		}
		fmt.Fprintf(out, "%-7s %s  %s\n", tool, shortPath(path), note)
	}
	for _, dir := range hub.dirs["claude"] {
		path := filepath.Join(dir, "skills", "aise")
		removed, err := removePlugin("claude-plugin", path)
		report("claude", path, removed, err)
	}
	for _, dir := range hub.dirs["codex"] {
		for _, name := range []string{"hooks.json", "config.toml"} {
			path := filepath.Join(dir, name)
			removed, err := removeCodexHook(path)
			report("codex", path, removed, err)
		}
	}
	for _, name := range []string{"aise", "aise-preinvocation"} {
		path := filepath.Join(home, ".gemini/config/plugins", name)
		removed, err := removePlugin("agy-plugins/"+name, path)
		report("agy", path, removed, err)
	}
	for _, name := range []string{"pi", "omp"} {
		path := extensionPath(home, name)
		removed, err := removePlugin(name+"-extension", path)
		report(name, path, removed, err)
	}
	for _, dir := range append(slices.Clone(hub.dirs["claude"]), filepath.Join(home, ".agents")) {
		path := filepath.Join(dir, "skills", "aise-waiting")
		removed, err := removePlugin("skills/aise-waiting", path)
		report("skill", path, removed, err)
	}
	if !found {
		fmt.Fprintln(out, tr("沒有裝過", "nothing to remove"))
	}
	return failed
}

// removePlugin 只刪 writePlugin 放的檔案，資料夾空了才跟著刪
func removePlugin(src, dir string) (removed bool, err error) {
	var dirs []string
	err = fs.WalkDir(plugins, src, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		path := filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(p, src)))
		if e.IsDir() {
			dirs = append(dirs, path)
			return nil
		}
		if err := os.Remove(path); err == nil {
			removed = true
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	})
	for _, d := range slices.Backward(dirs) {
		os.Remove(d)
	}
	return removed, err
}

func removeCodexHook(path string) (removed bool, err error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	decode, cut := json.Unmarshal, cutJSONHook
	if filepath.Ext(path) == ".toml" {
		decode, cut = toml.Unmarshal, cutTOMLHook
	}
	var cfg, left hookConfig
	if err == nil {
		err = decode(b, &cfg)
	}
	command := cfg.command()
	if err != nil || command == "" {
		return false, err
	}
	b = cut(b, command)
	if decode(b, &left) != nil || left.installed() {
		return false, errors.New(tr("沒有改，請自己刪掉執行 aise hook codex 的那一項", "left unchanged. Delete the entry that runs aise hook codex yourself"))
	}
	return true, os.WriteFile(path, b, 0o600) // 直接寫，設定檔是連結的才不會變成另一份
}

func cutJSONHook(b []byte, _ string) []byte {
	if b = cutJSON(b, []string{"hooks", "UserPromptSubmit", "", "hooks", ""}); b == nil {
		return []byte("{}\n")
	}
	return b
}

// cutJSON 拿掉 b 裡 keys 指到的 aise 那一項，其餘的字原封不動；空字串是陣列的每一項。拿掉後變空的那幾層也不留，整個空了是 nil
func cutJSON(b []byte, keys []string) []byte {
	if len(keys) == 0 {
		var h hookEntry
		if json.Unmarshal(b, &h) == nil && h.ours() {
			return nil
		}
		return b
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	open, err := dec.Token()
	object := open == json.Delim('{')
	if err != nil || object == (keys[0] == "") {
		return b
	}
	end := int(dec.InputOffset()) // 上一項的結尾
	out, kept, cut := slices.Clone(b[:end]), 0, false
	for dec.More() {
		var key any = ""
		if object {
			key, _ = dec.Token()
		}
		var old json.RawMessage
		if dec.Decode(&old) != nil {
			return b
		}
		from, to := end, int(dec.InputOffset())
		end = to
		changed := []byte(old)
		if key == keys[0] {
			changed = cutJSON(old, keys[1:])
		}
		if changed == nil {
			if len(keys) == 2 { // 這組 hook 只有 aise，整組拿掉
				return nil
			}
			cut = true
			continue
		}
		lead := b[from : to-len(old)] // 逗號、空白和名稱
		if kept == 0 && cut {
			lead = bytes.Replace(lead, []byte(","), nil, 1)
		}
		out, kept = append(append(out, lead...), changed...), kept+1
	}
	if cut && kept == 0 {
		return nil
	}
	return append(out, b[end:]...)
}

// cutTOMLHook 拿掉寫成 [[hooks.UserPromptSubmit.hooks]] 的那一段；行內的只認得 aise 自己寫的樣子
func cutTOMLHook(b []byte, command string) []byte {
	const event = "hooks.UserPromptSubmit"
	type section struct {
		from, to int
		key      string
		ours     bool
	}
	lineEnd := func(at uint32) int {
		if i := bytes.IndexByte(b[at:], '\n'); i >= 0 {
			return int(at) + i + 1
		}
		return len(b)
	}
	var sections []section
	var p unstable.Parser
	p.Reset(b)
	for p.NextExpression() {
		n := p.Expression()
		if n.Kind == unstable.Table || n.Kind == unstable.ArrayTable {
			at := n.Child().Raw.Offset
			sections = append(sections, section{from: bytes.LastIndexByte(b[:at], '\n') + 1, to: lineEnd(at), key: strings.Join(tomlKey(n), ".")})
		} else if n.Kind == unstable.KeyValue && len(sections) > 0 {
			s := &sections[len(sections)-1]
			s.to = lineEnd(n.Raw.Offset + n.Raw.Length)
			if s.key == event+".hooks" && slices.Equal(tomlKey(n), []string{"command"}) && (hookEntry{"command", string(n.Value().Data)}).ours() {
				s.ours = true
			}
		}
	}
	var out []byte
	last := 0
	for i, s := range sections {
		if !s.ours {
			continue
		}
		if i > 0 && sections[i-1].key == event && (i+1 == len(sections) || sections[i+1].key != event+".hooks") {
			s.from = sections[i-1].from // 這組 hook 只有 aise，整組拿掉
		}
		if bytes.HasSuffix(b[:s.from], []byte("\n\n")) {
			s.from--
		}
		out, last = append(out, b[last:s.from]...), s.to
	}
	if last > 0 {
		return append(out, b[last:]...)
	}
	item := inlineTOMLHook(command)
	for _, s := range []string{", " + item, item} {
		if before, after, ok := bytes.Cut(b, []byte(s)); ok {
			return slices.Concat(before, after)
		}
	}
	return b
}
