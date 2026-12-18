//go:build !windows

package src

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewCommandOnPath(t *testing.T) {
	home := t.TempDir()
	var dirs []string
	for _, name := range strings.Fields("a b c d e f g h") {
		dir := filepath.Join(home, name)
		must(t, os.Mkdir(dir, 0755))
		dirs = append(dirs, dir)
	}
	t.Setenv("PATH", strings.Join(dirs, string(os.PathListSeparator)))
	tools := []*acpTool{{}, {}, {}}
	for i, name := range []string{"missing", "link", "added"} {
		tools[i].Ask = []string{name}
	}
	target := filepath.Join(home, "tool")
	must(t, os.Symlink(target, filepath.Join(dirs[0], "link")))
	for range 2 {
		m := missingCommands(home, tools)
		if !m["missing"] || !m["added"] || m["link"] {
			t.Fatal("absence cache", m)
		}
	}
	must(t, os.WriteFile(target, nil, 0755))
	must(t, os.WriteFile(filepath.Join(dirs[3], "added"), nil, 0755))
	if m := missingCommands(home, tools); !m["missing"] || m["added"] || m["link"] {
		t.Fatal("tool added after first check", m)
	}
}
