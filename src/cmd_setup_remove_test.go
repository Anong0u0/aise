package src

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRemoveSetup(t *testing.T) {
	e := newEnv(t)
	t.Chdir(e.home)
	e.fakeCLI("aise", "log")
	e.fakeCLI("agy", "log")
	at := func(p string) string { return filepath.Join(e.home, p) }
	before := map[string]string{
		".claude/settings.json":   "{\"model\": \"opus\"}\n",
		".codex/config.toml":      "model = \"x\"\n\n[[hooks.Stop]]\n[[hooks.Stop.hooks]]\ntype = \"command\"\ncommand = \"mine\"\n",
		".codex-json/hooks.json":  "{\n    \"hooks\": {\n        \"Stop\": [],\n        \"UserPromptSubmit\": [\n            {\"hooks\": [{\"type\": \"command\", \"command\": \"mine\"}]}\n        ]\n    },\n    \"env\": {\"A\": \"1\"}\n}\n",
		".codex-work/config.toml": "model = \"x\"\n",
	}
	for _, dir := range []string{".claude", ".claude-work/projects", ".pi/agent", ".omp/agent", ".codex", ".codex-work/sessions", ".codex-json/sessions"} {
		must(t, os.MkdirAll(at(dir), 0o755))
	}
	for p, s := range before {
		must(t, os.WriteFile(at(p), []byte(s), 0o644))
	}
	must(t, setupTools(e.home, &strings.Builder{}))
	for _, tool := range []string{"pi", "omp"} {
		got := readFile(t, at("."+tool+"/agent/extensions/aise/index.ts"))
		if !strings.Contains(got, `["hook", "`+tool+`"]`) || strings.Contains(got, `spawnSync("aise", `) == (runtime.GOOS == "windows") { // Windows 寫絕對路徑
			t.Errorf("%s 擴充裡的指令：\n%s", tool, got)
		}
	}
	mine := at(".claude-work/skills/aise/SKILL.md")
	must(t, os.WriteFile(mine, []byte("mine"), 0o644))

	var out strings.Builder
	must(t, removeSetup(e.home, &out))
	if n := strings.Count(out.String(), "移除了"); n != 12 { // claude 2、codex 3、agy 2、pi 1、omp 1、skill 3
		t.Errorf("移除了 %d 項：\n%s", n, out.String())
	}
	before[".codex-work/hooks.json"] = "{}\n"
	for p, want := range before {
		if got := readFile(t, at(p)); got != want {
			t.Errorf("%s 沒有還原：\n%s", p, got)
		}
	}
	for _, p := range []string{".claude/skills/aise-waiting", ".agents/skills/aise-waiting", ".claude/skills/aise", ".claude-work/skills/aise/hooks", ".gemini/config/plugins/aise", ".gemini/config/plugins/aise-preinvocation", ".pi/agent/extensions/aise", ".omp/agent/extensions/aise"} {
		if _, err := os.Stat(at(p)); !os.IsNotExist(err) {
			t.Errorf("%s 還在", p)
		}
	}
	if readFile(t, mine) != "mine" {
		t.Error("刪到別人的檔案")
	}

	out.Reset()
	must(t, removeSetup(e.home, &out))
	if !strings.Contains(out.String(), "沒有裝過") {
		t.Errorf("再移除一次：%s", out.String())
	}
}

func TestRemoveCodexHook(t *testing.T) {
	const (
		ours   = "[[hooks.UserPromptSubmit.hooks]]\nname = \"aise-name\"\ntype = \"command\"\ncommand = \"/opt/bin/aise hook codex\"\n"
		first  = "[[hooks.UserPromptSubmit]]\n[[hooks.UserPromptSubmit.hooks]]\ntype = \"command\"\ncommand = \"first\"\n"
		last   = "[[hooks.UserPromptSubmit.hooks]] # keep\ntype = \"command\"\ncommand = \"last\"\n"
		state  = "[hooks.state]\n"
		inline = `{ hooks = [{ type = "command", command = "aise hook codex", timeout = 5 }] }`
		entry  = `{"type": "command", "command": "aise hook codex"}`
	)
	for _, tc := range []struct{ name, before, after string }{
		{"config.toml", first + "\n" + ours + "\n" + last, first + "\n" + last},
		{"config.toml", first + "\n[[hooks.UserPromptSubmit]]\n" + ours + "\n" + state, first + "\n" + state},
		{"config.toml", "[[hooks.UserPromptSubmit]]\n" + ours + last, "[[hooks.UserPromptSubmit]]\n" + last},
		{"config.toml", "[hooks]\nUserPromptSubmit = [{hooks = []}, " + inline + "] # keep\n", "[hooks]\nUserPromptSubmit = [{hooks = []}] # keep\n"},
		{"config.toml", "hooks = { UserPromptSubmit = [" + inline + "] } # keep\n", "hooks = { UserPromptSubmit = [] } # keep\n"},
		{"hooks.json", `{"hooks": {"UserPromptSubmit": [{"hooks": [` + entry + `, {"command": "a,b"}]}], "Stop": []}}`, `{"hooks": {"UserPromptSubmit": [{"hooks": [ {"command": "a,b"}]}], "Stop": []}}`},
		{"hooks.json", `{"hooks": {"UserPromptSubmit": [{"matcher": "", "hooks": [` + entry + `]}], "Stop": []}}`, `{"hooks": { "Stop": []}}`},
		{"hooks.json", `{"a": 1, "hooks": {"UserPromptSubmit": [{"hooks": [` + entry + `]}]}}`, `{"a": 1}`},
	} {
		path := filepath.Join(t.TempDir(), tc.name)
		must(t, os.WriteFile(path, []byte(tc.before), 0o644))
		if removed, err := removeCodexHook(path); !removed || err != nil || readFile(t, path) != tc.after {
			t.Errorf("移除 %v，%v：\n%s\n應為\n%s", removed, err, readFile(t, path), tc.after)
		}
	}

	path := filepath.Join(t.TempDir(), "config.toml")
	const custom = "hooks.UserPromptSubmit = [{hooks=[{type='command',command='aise hook codex'}]}]\n"
	must(t, os.WriteFile(path, []byte(custom), 0o644))
	if removed, err := removeCodexHook(path); removed || err == nil || readFile(t, path) != custom {
		t.Errorf("認不得的寫法應該不動並說明：%v，%v", removed, err)
	}
}
