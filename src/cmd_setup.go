package src

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

//go:embed agy-plugins all:claude-plugin omp-extension pi-extension skills
var plugins embed.FS

// setupTools 替有裝的 claude、codex、agy、pi、omp 裝好命名用的 hook 和調整「在等你回」的 skill，每個帳號的資料夾都裝；裝過的不動
func setupTools(home string, out io.Writer) error {
	exe, err := exec.LookPath("aise")
	if err != nil {
		return errors.New(tr("找不到 aise 指令，先把它放進 PATH 裡的資料夾", "aise isn't on your PATH. Move it to a folder that is, then try again"))
	}
	// Windows 執行相對指令會先找目前資料夾，寫入絕對路徑避免不可信 repo 放同名檔劫持。
	bin := "aise"
	if runtime.GOOS == "windows" {
		if abs, err := filepath.Abs(exe); err == nil {
			bin = shortWinPath(abs)
		} else {
			bin = shortWinPath(exe)
		}
	}
	hub := NewHub(home)
	defer hub.Close()
	var failed error
	found := false
	report := func(tool, path string, changed bool, err error, done string) {
		found = true
		note := tr("已經裝過", "already installed")
		if err != nil {
			note, failed = err.Error(), errors.New(tr("有沒裝好的", "some items were not installed"))
		} else if changed {
			note = done
		}
		fmt.Fprintf(out, "%-7s %s  %s\n", tool, shortPath(path), note)
	}
	skill := func(dir string) {
		path := filepath.Join(dir, "skills", "aise-waiting")
		changed, err := writePlugin("skills/aise-waiting", path, bin)
		report("skill", path, changed, err, tr("裝好了，? 標不準時輸入 /aise-waiting 調整，codex 是 $aise-waiting，pi 和 omp 是 /skill:aise-waiting", "installed. If the ? marks are off, run /aise-waiting, $aise-waiting in codex, or /skill:aise-waiting in pi and omp"))
	}
	for _, dir := range hub.dirs["claude"] {
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		path := filepath.Join(dir, "skills", "aise") // 這裡的 plugin 會自動載入，不必改設定檔
		changed, err := writePlugin("claude-plugin", path, bin)
		report("claude", path, changed, err, tr("裝好了，重開 claude 後生效", "installed. Restart claude to turn it on"))
		skill(dir)
		if path, days := filepath.Join(dir, "settings.json"), claudeKeeps(dir); days <= 30 {
			fmt.Fprintf(out, tr("%-7s %s  claude 會刪掉 %d 天沒用的對話，有名字的也一樣。要留久一點就設 \"cleanupPeriodDays\": 365\n", "%-7s %s  claude deletes sessions unused for %d days, named ones too. To keep them longer, set \"cleanupPeriodDays\": 365\n"), "claude", shortPath(path), days)
		}
	}
	shared := false
	for _, dir := range hub.dirs["codex"] {
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		shared = true
		path, b, err := prepareCodexHook(dir, bin)
		if err == nil && b != nil {
			err = os.WriteFile(path, b, 0o600) // 直接寫，設定檔是連結的才不會變成另一份
		}
		report("codex", path, b != nil, err, tr("裝好了，下次開 codex 時會請你檢查，選信任才有作用", "installed. Codex asks you to review it the next time it starts; trust it to turn it on"))
	}
	if _, err := exec.LookPath("agy"); err == nil {
		shared = true
		dir := filepath.Join(home, ".gemini/config/plugins")
		changed, err := writePlugin("agy-plugins", dir, bin)
		report("agy", dir, changed, err, tr("裝好了，命名句可能送給模型，要保密請在 aise 按 n", "installed; names may reach the model, so press n in aise for private names"))
	}
	for _, name := range []string{"pi", "omp"} {
		if !isDir(filepath.Join(home, "."+name, "agent")) {
			continue
		}
		shared = true
		path := extensionPath(home, name)
		changed, err := writePlugin(name+"-extension", path, bin)
		report(name, path, changed, err, fmt.Sprintf(tr("裝好了，重開 %s 後生效", "installed. Restart %s to turn it on"), name))
	}
	if shared { // codex、agy、pi、omp 都讀這裡
		skill(filepath.Join(home, ".agents"))
	}
	if !found {
		return errors.New(tr("找不到 claude、codex、agy、pi 或 omp，什麼都沒裝", "no claude, codex, agy, pi or omp found; nothing installed"))
	}
	return failed
}

// extensionPath 是 pi、omp 放 aise 擴充的地方，那裡的會自動載入
func extensionPath(home, tool string) string {
	return filepath.Join(home, "."+tool, "agent/extensions/aise")
}

// claudeKeeps 是 claude 把沒用的對話留幾天，沒設就是 30
func claudeKeeps(dir string) int {
	set := struct{ CleanupPeriodDays int }{30}
	if b, err := os.ReadFile(filepath.Join(dir, "settings.json")); err == nil {
		json.Unmarshal(b, &set)
	}
	return set.CleanupPeriodDays
}

// writePlugin 把內嵌的 src 放到 dir，裡面的 aise 指令換成 bin；內容一樣的檔案不動
func writePlugin(src, dir, bin string) (changed bool, err error) {
	quote := func(s string) string {
		b, _ := json.Marshal(s)
		return string(b)
	}
	fill := strings.NewReplacer(
		`"aise hook claude"`, quote(hookCommand("claude", bin)),
		`"aise hook agy"`, quote(hookCommand("agy", bin)),
		`"command": "aise"`, `"command": `+quote(bin),
		`['aise',`, `[`+quote(bin)+`,`,
		`spawnSync("aise",`, `spawnSync(`+quote(bin)+`,`)
	err = fs.WalkDir(plugins, src, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		raw, err := plugins.ReadFile(p)
		if err != nil {
			return err
		}
		b := []byte(fill.Replace(string(raw)))
		path := filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(p, src)))
		if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, b) {
			return nil
		}
		changed = true
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.WriteFile(path, b, 0o644)
	})
	return changed, err
}

type hookConfig struct {
	Hooks struct {
		UserPromptSubmit []struct{ Hooks []hookEntry }
	}
}

type hookEntry struct{ Type, Command string }

var simpleHookPath = pattern(`^[\pL\pN_./:\\~-]+$`)

// Windows 上 Claude Code 走 Git Bash，Codex 走 PowerShell。雙引號內兩者都還會展開 $ 和反引號。
func hookCommand(tool, bin string) string {
	if runtime.GOOS != "windows" {
		return joinArgs([]string{bin, "hook", tool})
	}
	if tool == "claude" {
		bin = filepath.ToSlash(bin)
	}
	if simpleHookPath().MatchString(bin) {
		return bin + " hook " + tool
	}
	switch tool {
	case "claude":
		bin = strings.NewReplacer("$", "\\$", "`", "\\`").Replace(bin)
	case "codex":
		bin = strings.NewReplacer("$", "`$", "`", "``").Replace(bin)
		return `& "` + bin + `" hook codex`
	}
	return `"` + bin + `" hook ` + tool
}

// ours 是執行 aise hook codex 的那一項
func (h hookEntry) ours() bool {
	args := splitArgs(h.Command)
	if len(args) > 0 && args[0] == "&" {
		args = args[1:]
	}
	return h.Type == "command" && len(args) == 3 && args[1] == "hook" && args[2] == "codex" &&
		strings.TrimSuffix(strings.ToLower(filepath.Base(args[0])), ".exe") == "aise"
}

func (c hookConfig) installed() bool { return c.command() != "" }

// command 是裝好的那一項的指令，沒裝是空的
func (c hookConfig) command() string {
	for _, group := range c.Hooks.UserPromptSubmit {
		for _, h := range group.Hooks {
			if h.ours() {
				return h.Command
			}
		}
	}
	return ""
}

// prepareCodexHook 已經用 config.toml 設 hook 時就沿用，以免同時讀兩個檔。傳回 nil 表示不用寫。
func prepareCodexHook(dir, bin string) (string, []byte, error) {
	path := filepath.Join(dir, "hooks.json")
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		b, err = []byte("{}\n"), nil
	}
	var cfg hookConfig
	if err == nil {
		err = json.Unmarshal(b, &cfg)
	}
	if err != nil || cfg.installed() {
		return path, nil, err
	}
	decode, add := json.Unmarshal, addJSONHook
	config := filepath.Join(dir, "config.toml")
	raw, err := os.ReadFile(config)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return config, nil, err
	}
	var events struct{ Hooks map[string]any }
	if err := toml.Unmarshal(raw, &events); err != nil {
		return config, nil, err
	}
	delete(events.Hooks, "state") // 信任紀錄也會寫在這裡，實際的指令可能全在 hooks.json
	if len(events.Hooks) != 0 {
		var other hookConfig
		if err := toml.Unmarshal(raw, &other); err != nil || other.installed() {
			return config, nil, err
		}
		path, b, decode, add = config, raw, toml.Unmarshal, addTOMLHook
	}
	b, err = add(b, hookCommand("codex", bin))
	var check hookConfig
	if err == nil {
		err = decode(b, &check)
	}
	if err == nil && !check.installed() {
		err = errors.New(tr("找不到新增的 hook，沒有改", "new hook not found, left unchanged"))
	}
	return path, b, err
}

func inlineTOMLHook(command string) string {
	return fmt.Sprintf(`{ hooks = [{ type = "command", command = %q, timeout = 5 }] }`, command)
}

// 行內陣列不能再宣告成 [[hooks.UserPromptSubmit]]，只在原陣列裡插入一項。
func addTOMLHook(b []byte, command string) ([]byte, error) {
	item := inlineTOMLHook(command)
	var p unstable.Parser
	p.KeepComments = true
	p.Reset(b)
	var table []string
	for p.NextExpression() {
		n := p.Expression()
		switch n.Kind {
		case unstable.Table, unstable.ArrayTable:
			table = tomlKey(n)
		case unstable.KeyValue:
			key := append(table, tomlKey(n)...)
			if slices.Equal(key, []string{"hooks", "UserPromptSubmit"}) {
				return appendInline(b, n, item), nil
			}
			if slices.Equal(key, []string{"hooks"}) && n.Value().Kind == unstable.InlineTable {
				for field := n.Value().Child(); field != nil; field = field.Next() {
					if field.Kind == unstable.KeyValue && slices.Equal(tomlKey(field), []string{"UserPromptSubmit"}) {
						return appendInline(b, field, item), nil
					}
				}
				return appendInline(b, n, "UserPromptSubmit = ["+item+"]"), nil
			}
		}
	}
	if err := p.Error(); err != nil {
		return nil, err
	}
	return fmt.Appendf(b, "\n[[hooks.UserPromptSubmit]]\n[[hooks.UserPromptSubmit.hooks]]\ntype = \"command\"\ncommand = %q\ntimeout = 5\n", command), nil
}

func tomlKey(n *unstable.Node) []string {
	var key []string
	for it := n.Key(); it.Next(); {
		key = append(key, string(it.Node().Data))
	}
	return key
}

func appendInline(b []byte, field *unstable.Node, item string) []byte {
	end := field.Raw.Offset + field.Raw.Length - 1
	// 最後一項和右括號之間可以有逗號和註解。
	last, nonempty := end, false
	for c := field.Value().Child(); c != nil; c = c.Next() {
		if c.Kind == unstable.Comment {
			last = min(last, c.Raw.Offset)
		} else {
			last, nonempty = end, true
		}
	}
	if nonempty && !bytes.HasSuffix(bytes.TrimSpace(b[:last]), []byte(",")) {
		item = ", " + item
	}
	return slices.Concat(b[:end], []byte(item), b[end:])
}

func addJSONHook(b []byte, command string) ([]byte, error) {
	indent := "  "
	if m := indentRe().FindSubmatch(b); m != nil {
		indent = string(m[1])
	}
	return insertJSON(b, []string{"hooks", "UserPromptSubmit"}, indent, "", map[string]any{
		"hooks": []any{map[string]any{"type": "command", "command": command, "timeout": 5}}})
}

var indentRe = pattern(`^\{\r?\n([ \t]+)"`)

// insertJSON 在 b 裡 keys 指的那個陣列最後加一項，其餘的字原封不動，使用者排好的格式和順序才不會變。缺的那幾層會補上
func insertJSON(b []byte, keys []string, indent, prefix string, item any) ([]byte, error) {
	inner := prefix + indent
	if len(keys) == 0 {
		if b[0] != '[' {
			return nil, errors.New(tr("格式和預期的不同，沒有改", "unexpected format, left unchanged"))
		}
		raw, err := json.MarshalIndent(item, inner, indent)
		return appendJSON(b, string(raw), prefix, inner), err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errors.New(tr("格式和預期的不同，沒有改", "unexpected format, left unchanged"))
	}
	for dec.More() {
		var old json.RawMessage
		key, err := dec.Token()
		if err == nil {
			err = dec.Decode(&old)
		}
		if err != nil {
			return nil, err
		}
		if key == keys[0] {
			end := int(dec.InputOffset())
			changed, err := insertJSON(old, keys[1:], indent, inner, item)
			return slices.Concat(b[:end-len(old)], changed, b[end:]), err
		}
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	item = []any{item}
	for _, k := range slices.Backward(keys[1:]) {
		item = map[string]any{k: item}
	}
	raw, err := json.MarshalIndent(item, inner, indent)
	return appendJSON(b, fmt.Sprintf("%q: %s", keys[0], raw), prefix, inner), err
}

// appendJSON 把 text 加在物件或陣列 b 的結尾括號前
func appendJSON(b []byte, text, prefix, inner string) []byte {
	trimmed := bytes.TrimRight(b, " \t\r\n")
	end := len(trimmed) - 1
	head := strings.TrimRight(string(trimmed[:end]), " \t\r\n")
	if len(strings.TrimSpace(head)) > 1 {
		head += ","
	}
	return slices.Concat([]byte(head+"\n"+inner+text+"\n"+prefix), trimmed[end:], b[len(trimmed):])
}
