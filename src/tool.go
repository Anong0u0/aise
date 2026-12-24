package src

import (
	"errors"
	"fmt"
	"hash/fnv"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// tool 是一家 CLI，名字就是它的指令。claude、codex、agy 各有專屬的讀法，其他的走 ACP(pi 是翻檔案)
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

// look 是清單上代表一家的字母和顏色
type look struct {
	letter string
	ink    rgb
}

var looks = map[string]look{
	"claude": {"C", hex("ffaf00")}, "codex": {"X", hex("e07fe0")}, "agy": {"A", hex("6ea8fe")},
	"omp": {"O", hex("5ad1c8")}, "pi": {"I", hex("ff9a8b")}, "copilot": {"P", hex("a8d86a")}, "opencode": {"E", hex("f2e06b")}, "qwen": {"Q", hex("a99cff")},
	"goose": {"G", hex("d9c7a8")},
}

// lookOf 給沒配過的工具第一個字母，顏色照名字固定挑一個
func lookOf(tool string) look {
	if l, ok := looks[tool]; ok {
		return l
	}
	inks := []rgb{hex("5ad1c8"), hex("a8d86a"), hex("f2e06b"), hex("a99cff"), hex("ff9a8b"), hex("d9c7a8")}
	sum := fnv.New32()
	sum.Write([]byte(tool))
	return look{strings.ToUpper(tool[:1]), inks[sum.Sum32()%uint32(len(inks))]}
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
