package src

import (
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestProjectPaths(t *testing.T) {
	root := t.TempDir()
	mixed := filepath.Join(root, "MyApp")
	lower := filepath.Join(root, "myapp")
	must(t, os.Mkdir(mixed, 0755))
	ps := newProjectPaths()
	exact := ps.resolve(mixed)
	if exact.missing || exact.failed || filepath.Base(exact.dir) != "MyApp" || ps.resolve(mixed+sep+"."+sep+sep) != exact {
		t.Fatal(exact)
	}
	other := ps.resolve(lower)
	if isDir(lower) {
		if other != exact {
			t.Fatal("同一目錄", other, exact)
		}
	} else {
		if !other.missing || other.key == exact.key {
			t.Fatal("不存在的別名", other)
		}
		must(t, os.Mkdir(lower, 0755))
		if ps.resolve(lower) != other || !ps.resolve(lower+sep).missing {
			t.Fatal("同一批重讀了父目錄")
		}
		ps = newProjectPaths()
		if got := ps.resolve(lower); got.missing || got.key == exact.key {
			t.Fatal("不同目錄", got)
		}
	}
	a, b := ps.resolve(filepath.Join(root, "Gone")), ps.resolve(filepath.Join(root, "gone"))
	if !a.missing || !b.missing || filepath.Base(a.dir) != "Gone" || (a.key == b.key) != isDir(filepath.Join(root, "MYAPP")) {
		t.Fatal(a, b)
	}
}

func TestProjectLinkParent(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(root, "Alias")
	target := filepath.Join(root, "real", "child")
	must(t, os.MkdirAll(target, 0755))
	if err := os.Symlink(target, link); err != nil {
		t.Skip(err)
	}
	path := link + sep + ".."
	ps := newProjectPaths()
	if got := ps.resolve(path); !strings.HasSuffix(got.dir, sep+"Alias"+sep+"..") || got.key == ps.resolve(root).key || ps.resolve(link).key == ps.resolve(target).key {
		t.Fatal(got)
	}
}

func TestProjectMissingDrive(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("WSL paths")
	}
	ps := &projectPaths{wsl: true}
	const root = "/mnt/z"
	ps.paths.get(root, func(path string) projectPath { return projectPath{dir: path, key: path} })
	ps.parents.get(root, func(string) directory { return directory{rule: func() caseRule { return unknown }} })
	path := root + "/MiX/Äpp"
	if got := ps.resolve(path); !got.missing || got.dir != path || got.key != root+"/mix/Äpp" {
		t.Fatal(got)
	}
	if drivePath("/mnt/data/MiX") {
		t.Fatal("非磁碟掛載點")
	}
}

func (e *env) codexFolders(cwds ...string) {
	p := filepath.Join(e.home, ".codex/state_5.sqlite")
	execDB(e.t, p, "create table threads(id text primary key,cwd,title,name,first_user_message,source,archived,updated_at,updated_at_ms,rollout_path)")
	db, err := sql.Open("sqlite", p)
	must(e.t, err)
	defer db.Close()
	for i, cwd := range cwds {
		_, err := db.Exec("insert into threads values(?,?, 't',null,'','cli',0,?,0,'')", string(rune('a'+i)), cwd, 100+i)
		must(e.t, err)
	}
}

func TestCodexRunningFolderCase(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		e := newEnv(t)
		a, b := e.cwd, filepath.Join(e.home, "Proj")
		same := isDir(b)
		if reverse {
			a, b = b, a
		}
		e.codexFolders(a, b)
		must(t, e.hub.SetName("codex:a", "甲"))
		proc := codexProc{cwd: a}
		e.hub.tool("codex").(*codexTool).procs = func() []codexProc { return []codexProc{proc} }
		e.hub.load(namedSessions, true)
		if got := byID(e.hub.Sessions)["a"]; got.Running == same {
			t.Fatalf("隱藏較新的另一筆，same=%v %+v", same, got)
		}
		proc.args = []string{"codex", "resume", "a"}
		proc.cwd = b
		e.hub.load(namedSessions, true)
		if !byID(e.hub.Sessions)["a"].Running {
			t.Fatal("resume id")
		}
		proc.args = nil
		all := byID(e.hub.Load())
		if !all["b"].Running || all["a"].Running {
			t.Fatal(all)
		}
	}
}

func TestProjectFocusAndResume(t *testing.T) {
	e := newEnv(t)
	raw := e.cwd + sep
	e.codexFolders(raw)
	must(t, e.hub.SetName("codex:a", "甲"))
	d := newDesk(e.hub)
	press(d, "p")
	initial := d.hub.paths
	changed := filepath.Join(e.home, "PrOj")
	insensitive := isDir(changed)
	must(t, os.Rename(e.cwd, changed))
	e.cwd = changed
	e.claude("b", "cli")
	must(t, e.hub.SetName("claude:b", "乙"))
	d.Update(tea.BlurMsg{})
	d.lastReload = time.Now().Add(-refreshCooldown)
	d.Update(tea.FocusMsg{})
	if initial == d.hub.paths || len(d.convos) != 2 {
		t.Fatal("回焦未重新載入")
	}
	cache := e.hub.tool("codex").(*codexTool).stores[0].db.rows[0]
	if cache.Cwd != raw || d.cur.s.rawCwd != raw {
		t.Fatal(cache.Cwd, d.cur.s)
	}
	if !insensitive {
		d.open()
		if len(d.groups) != 2 || d.mode != placing || d.leaving {
			t.Fatal("舊目錄已消失，不可直接開啟")
		}
		return
	}
	if len(d.groups) != 1 || d.groups[0].name != "PrOj" || d.cur.s.Cwd != changed {
		t.Fatal(d.groups, d.cur.s)
	}
	fake := e.fakeCLI("codex", "cwd")
	launch := d.open()().(leaveMsg)
	must(t, launch.cmd.Run())
	if got := readFile(t, fake+".log"); got != changed+"\nresume a -C ." {
		t.Fatal(got)
	}
}
