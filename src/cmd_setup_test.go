package src

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestSetup(t *testing.T) {
	e := newEnv(t)
	t.Chdir(e.home) // Windows 會先找目前的資料夾
	aiseExe := e.fakeCLI("aise", "log")
	e.fakeCLI("agy", "log")
	hookBin := "aise"
	if runtime.GOOS == "windows" {
		var err error
		hookBin, err = filepath.Abs(aiseExe)
		must(t, err)
		hookBin = shortWinPath(hookBin)
	}
	hookCmd := func(tool string) string { return hookCommand(tool, hookBin) }
	at := func(p string) string { return filepath.Join(e.home, p) }
	write := func(p, s string) {
		must(t, os.MkdirAll(filepath.Dir(at(p)), 0o755))
		must(t, os.WriteFile(at(p), []byte(s), 0o644))
	}
	const settings = "{\"model\": \"opus\"}\n"
	write(".claude/settings.json", settings)
	must(t, os.MkdirAll(at(".claude-work/projects"), 0o755)) // 還沒有設定檔的帳號
	write(".codex/config.toml", "model = \"x\"\n\n[[hooks.Stop]]\n[[hooks.Stop.hooks]]\ntype = \"command\"\ncommand = \"mine\"\n")
	must(t, os.MkdirAll(at(".codex-work/sessions"), 0o755))
	write(".codex-work/config.toml", "model = \"x\"\n")
	const before = "{\n    \"hooks\": {\n        \"Stop\": [],\n        \"UserPromptSubmit\": [\n            {\"hooks\": [{\"type\": \"command\", \"command\": \"mine\"}]}\n        ]\n    },\n    \"env\": {\"A\": \"1\"}\n}\n"
	must(t, os.MkdirAll(at(".codex-json/sessions"), 0o755))
	write(".codex-json/hooks.json", before)

	var out1 strings.Builder
	must(t, setupTools(e.home, &out1))
	if !strings.Contains(out1.String(), "plugins") || !strings.Contains(out1.String(), "裝好了") || strings.Contains(out1.String(), "UserPromptSubmit") {
		t.Errorf("首次 agy 輸出不符：%s", out1.String())
	}
	commands := func(p string) string {
		var c struct {
			Hooks struct {
				UserPromptSubmit []struct {
					Hooks []struct{ Type, Command string }
				}
			}
		}
		must(t, json.Unmarshal([]byte(readFile(t, at(p))), &c))
		var out []string
		for _, g := range c.Hooks.UserPromptSubmit {
			for _, h := range g.Hooks {
				out = append(out, h.Type+":"+h.Command)
			}
		}
		return strings.Join(out, ",")
	}
	for p, want := range map[string]string{
		".claude/skills/aise/hooks/hooks.json":      "command:" + hookCmd("claude"),
		".claude-work/skills/aise/hooks/hooks.json": "command:" + hookCmd("claude"),
		".codex-json/hooks.json":                    "command:mine,command:" + hookCmd("codex"),
		".codex-work/hooks.json":                    "command:" + hookCmd("codex"),
	} {
		if got := commands(p); got != want {
			t.Errorf("%s：%s", p, got)
		}
	}
	head, rest, _ := strings.Cut(before, "\n        ]")
	if got := readFile(t, at(".codex-json/hooks.json")); !strings.HasPrefix(got, head+",\n            {\n") || !strings.HasSuffix(got, "\n        ]"+rest) {
		t.Errorf("動到原本的內容：\n%s", got)
	}
	if got := readFile(t, at(".claude/settings.json")); got != settings {
		t.Errorf("不該動 claude 的設定檔：%s", got)
	}
	binJSON, err := json.Marshal(hookBin)
	must(t, err)
	if js := readFile(t, at(".claude/skills/aise/hooks/register.js")); !strings.Contains(js, "run(["+string(binJSON)+", 'hook', 'claude']") {
		t.Errorf("mod 沒有呼叫 %s：\n%s", binJSON, js)
	}
	var tomlCfg hookConfig
	must(t, toml.Unmarshal([]byte(readFile(t, at(".codex/config.toml"))), &tomlCfg))
	if !tomlCfg.installed() || !strings.HasPrefix(readFile(t, at(".codex/config.toml")), "model") {
		t.Errorf("config.toml：\n%s", readFile(t, at(".codex/config.toml")))
	}
	if _, err := os.Stat(at(".codex/hooks.json")); err == nil {
		t.Error("codex 兩種設定檔都寫了")
	}
	if runtime.GOOS != "windows" {
		for _, p := range []string{".codex-work/hooks.json"} {
			st, err := os.Stat(at(p))
			must(t, err)
			if st.Mode().Perm() != 0o600 {
				t.Errorf("%s 權限 = %o，應為 600", p, st.Mode().Perm())
			}
		}
	}
	files := []string{".codex/config.toml", ".codex-json/hooks.json", ".codex-work/hooks.json"}
	for _, dir := range []string{".claude", ".claude-work"} {
		for _, p := range []string{".claude-plugin/plugin.json", "hooks/hooks.json", "hooks/register.js"} {
			files = append(files, dir+"/skills/aise/"+p)
		}
	}
	for _, dir := range []string{".claude", ".claude-work", ".agents"} {
		files = append(files, dir+"/skills/aise-waiting/SKILL.md", dir+"/skills/aise-waiting/agents/openai.yaml")
	}
	for plugin, event := range map[string]string{"aise": "UserPromptSubmit", "aise-preinvocation": "PreInvocation"} {
		dir := ".gemini/config/plugins/" + plugin + "/"
		raw := readFile(t, at(dir+"hooks.json"))
		if !json.Valid([]byte(raw)) || !strings.Contains(raw, event) {
			t.Fatalf("%s: %s", plugin, raw)
		}
		if runtime.GOOS == "windows" {
			wantVal := hookBin
			if plugin == "aise-preinvocation" {
				wantVal = hookCmd("agy")
			}
			wantJSON, _ := json.Marshal(wantVal)
			if !strings.Contains(raw, string(wantJSON)) {
				t.Fatalf("%s 未寫入絕對路徑：%s", plugin, raw)
			}
		}
		files = append(files, dir+"plugin.json", dir+"hooks.json")
	}
	var first []string
	for _, p := range files {
		first = append(first, readFile(t, at(p)))
	}
	var out2 strings.Builder
	must(t, setupTools(e.home, &out2))
	if !strings.Contains(out2.String(), "已經裝過") || strings.Contains(out2.String(), "裝好了") {
		t.Errorf("重裝應標示已經裝過：%s", out2.String())
	}
	for i, p := range files {
		if readFile(t, at(p)) != first[i] {
			t.Errorf("再裝一次動到 %s", p)
		}
	}

	write(".codex-json/hooks.json", `{"hooks": []}`)
	if err := setupTools(e.home, &strings.Builder{}); err == nil || readFile(t, at(".codex-json/hooks.json")) != `{"hooks": []}` {
		t.Errorf("格式不對的設定檔應該不動：%v", err)
	}

	empty := newEnv(t)
	empty.fakeCLI("aise", "log")
	if err := setupTools(empty.home, &strings.Builder{}); err == nil {
		t.Error("找不到任何工具時不該靜默成功")
	}
}

func TestHookConfig(t *testing.T) {
	e := newEnv(t)
	t.Chdir(e.home)
	aiseExe := e.fakeCLI("aise", "log")
	hookBin := "aise"
	if runtime.GOOS == "windows" {
		var err error
		hookBin, err = filepath.Abs(aiseExe)
		must(t, err)
		hookBin = shortWinPath(hookBin)
	}
	hookCmd := func(tool string) string { return hookCommand(tool, hookBin) }
	dir := filepath.Join(e.home, ".codex")
	must(t, os.MkdirAll(dir, 0o755))
	path := filepath.Join(dir, "config.toml")
	install := func() {
		t.Helper()
		must(t, setupTools(e.home, &strings.Builder{}))
	}
	const stop = "[[hooks.Stop]]\n[[hooks.Stop.hooks]]\ntype = \"command\"\ncommand = \"mine\"\n"
	for _, before := range []string{
		"[hooks]\nUserPromptSubmit = [{hooks = [{type='command', command='existing'}]}] # keep\n" + stop,
		"[hooks]\nUserPromptSubmit = [\n # keep\n]\n",
		"hooks = { UserPromptSubmit = [] } # keep\n",
		"hooks.UserPromptSubmit = [] # keep\n",
		"[hooks]\nUserPromptSubmit = [{hooks = [{type='command', command='existing'}]}, # keep\n]\n",
		"# command = 'aise hook codex' # keep\n" + stop,
	} {
		must(t, os.WriteFile(path, []byte(before), 0o644))
		install()
		after := readFile(t, path)
		var cfg struct {
			Hooks struct {
				UserPromptSubmit []struct{ Hooks []struct{ Command string } }
			}
		}
		if err := toml.Unmarshal([]byte(after), &cfg); err != nil {
			t.Errorf("安裝後 TOML 讀不回來：%v\n%s", err, after)
			continue
		}
		var got []string
		for _, group := range cfg.Hooks.UserPromptSubmit {
			for _, h := range group.Hooks {
				got = append(got, h.Command)
			}
		}
		want := hookCmd("codex")
		if strings.Contains(before, "existing") {
			want = "existing," + want
		}
		if strings.Join(got, ",") != want || !strings.Contains(after, "# keep") || strings.Contains(before, stop) && !strings.Contains(after, stop) {
			t.Errorf("安裝後指令 %q，應為 %s，原設定應保留：\n%s", got, want, after)
		}
		install()
		if readFile(t, path) != after {
			t.Error("重複安裝修改了設定")
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "hooks.json")); !os.IsNotExist(err) {
		t.Error("已有 TOML hook 不應另建 hooks.json")
	}
	for _, before := range []string{
		"[[hooks.UserPromptSubmit]]\n[[hooks.UserPromptSubmit.hooks]]\ntype='command'\ncommand='/opt/bin/aise hook codex'\n",
		"[hooks]\nUserPromptSubmit = [",
	} {
		must(t, os.WriteFile(path, []byte(before), 0o644))
		err := setupTools(e.home, &strings.Builder{})
		if (err != nil) != strings.HasSuffix(before, "[") || readFile(t, path) != before {
			t.Errorf("已有 hook 或錯誤設定不應重寫：%s，%v", before, err)
		}
	}
	const state = "[hooks.state]\n"
	must(t, os.WriteFile(path, []byte(state), 0o644))
	jsonPath := filepath.Join(dir, "hooks.json")
	writeJSONL(t, jsonPath, "  {}")
	install()
	if b := readFile(t, jsonPath); readFile(t, path) != state || !json.Valid([]byte(b)) || !strings.Contains(b, "hook codex") {
		t.Fatalf("只有信任紀錄時應安裝到 hooks.json，開頭有空白也要能加：%q", b)
	}
	must(t, os.WriteFile(path, []byte(stop), 0o644))
	install()
	if readFile(t, path) != stop {
		t.Error("hooks.json 已裝過，不應再加到 TOML")
	}
}

func TestSetupRetention(t *testing.T) {
	for settings, want := range map[string]string{
		`{"model": "opus"}`:          "30 天",
		`{"cleanupPeriodDays": 7}`:   "7 天",
		`{"cleanupPeriodDays": 365}`: "",
	} {
		e := newEnv(t)
		e.fakeCLI("aise", "log")
		dir := filepath.Join(e.home, ".claude")
		must(t, os.MkdirAll(dir, 0o755))
		must(t, os.WriteFile(filepath.Join(dir, "settings.json"), []byte(settings), 0o644))
		var out strings.Builder
		must(t, setupTools(e.home, &out))
		if got := out.String(); strings.Contains(got, "cleanupPeriodDays") != (want != "") || !strings.Contains(got, want) {
			t.Errorf("%s：\n%s", settings, got)
		}
	}
}
