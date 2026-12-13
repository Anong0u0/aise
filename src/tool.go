package src

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// tool 是一家 CLI，名字就是它的指令。claude、codex、agy 各有專屬的讀法
type tool interface {
	name() string
	sessions(sel selection, refresh bool) ([]Session, error) // 出錯時仍給讀得到的
	resume(s Session) []string                               // 接續一段對話的參數
	close()
}

// remover 能永久刪除一段對話。可以在背景跑，不碰清單的狀態
type remover interface{ remove(s Session) error }

// renamer 會把名字也寫進自己的紀錄
type renamer interface {
	rename(s Session, name string) error
}

func (h *Hub) tool(name string) tool {
	for _, t := range h.tools {
		if t.name() == name {
			return t
		}
	}
	return nil
}

// resumeArgv 是接續的指令：設定檔寫的開頭，後面接各家的接續參數
func (h *Hub) resumeArgv(s Session) []string {
	argv := h.conf.Resume[s.Tool]
	if len(argv) == 0 {
		argv = []string{s.Tool}
	}
	return append(argv[:len(argv):len(argv)], h.tool(s.Tool).resume(s)...)
}

func (h *Hub) remove(s Session) error {
	if s.Running {
		return errors.New(tr("執行中，先關掉再刪", "still running, close it first"))
	}
	for _, c := range append([]Session{s}, s.Copies...) { // 留著別份的話，重讀又會列出來
		if err := h.tool(s.Tool).(remover).remove(c); err != nil {
			return err
		}
	}
	return nil
}

func runCLI(env string, argv ...string) error {
	cmd := exec.Command(argv[0], argv[1:]...)
	if err := prepareCmd(cmd); err != nil {
		return err
	}
	cmd.Env = withEnv(env)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf(tr("%v：%s", "%v: %s"), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func untilde(home, p string) string {
	if rest, ok := strings.CutPrefix(p, "~"); ok {
		return filepath.Join(home, rest)
	}
	return p
}
