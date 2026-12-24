package src

import (
	"bufio"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/Anong0u0/aise/src/startup"
	"github.com/charmbracelet/colorprofile"
)

func usage() string {
	return tr(`aise                  AI 對話一覽：claude、codex、agy，和有裝的 pi、omp、copilot、opencode、
                      qwen、goose、grok、vibe。Enter 接續、n 命名、i 複製 ID、? 看全部按鍵
aise list             以 TSV 列出(工具、id、更新時間、執行中、自訂名、標題、目錄)，含自動化 session
aise add <工具> [參數]  加別的工具，要支援 ACP 才行。參數是啟動 ACP 用的，不寫就自己從 --help 找
aise remove <工具>    不再列出這個工具，用 aise add 加回來
aise setup            在 claude、codex、agy、pi、omp 裝 hook，打 "aise 名字" 命名，打 "aise" 查 ID
                      也裝 skill，打 /aise-waiting 調整「在等你回」的規則，codex 是 $aise-waiting，
                      pi 和 omp 是 /skill:aise-waiting
                      agy 命名句可能送給模型，要保密請在 aise 按 n
aise setup --remove   移除上面裝的，刪掉 aise 前先執行
aise asks [規則檔]    列出對話的結尾，或拿它們試一份「在等你回」的規則
aise --version        版本

設定檔 ~/.config/aise/config.json，每一項都可以不寫：
  "lang": "zh"                             介面語言，zh 或 en，不寫就看系統語言
  "resume": {"claude": ["claude", "參數"]}  接續時用什麼開，一個工具一項
  "folders": {"claude": ["~/work/claude"]}  claude、codex 另外放對話的資料夾；~/.claude-工作 這類慣用的位置會自己找
  "title": "small"                         天空上不放大字
  "sky": "now"                             頂欄時間照現在走
  "focus": "beam"                          焦點效果：off 關、soft 柔光（預設）、beam 光束
  "keys": {"name": "m"}                    改過的按鍵
  "hints": ["find", "name", "quit"]        底列要顯示的提示與順序，[] 是全部隱藏
  "ask": {"days": 14, "add": [], "ignore": []}  「在等你回」的天數（0 不限）與本機 RE2 規則
folders 和自訂規則請直接改設定檔，其餘項目在 aise 裡按 , 就能改`,
		`aise                     AI sessions at a glance: claude, codex, agy, plus pi, omp, copilot, opencode,
                         qwen, goose, grok and vibe when installed. Enter resumes, n names, i copies the ID, ? shows all keys
aise list                print as TSV (tool, id, updated, running, name, title, folder), automated sessions included
aise add <tool> [args]   add another tool that supports ACP; args start it in ACP mode, found from --help if omitted
aise remove <tool>       stop listing a tool; aise add brings it back
aise setup               install hooks for claude, codex, agy, pi and omp. Type "aise <name>" to name a session, "aise" to see its ID
                         also installs a skill. Run /aise-waiting, $aise-waiting in codex, or /skill:aise-waiting in pi and omp,
                         to fit the waiting-for-you rules
                         agy may send names to the model. For private names, press n in aise
aise setup --remove      remove what setup installed; run it before deleting aise
aise asks [rules file]   print how sessions end, or try a file of waiting-for-you rules on them
aise --version           print the version

Config file ~/.config/aise/config.json, every key is optional:
  "lang": "en"                             interface language, zh or en; defaults to the system language
  "resume": {"claude": ["claude", "flag"]}  command used to resume, one entry per tool
  "folders": {"claude": ["~/work/claude"]}  more claude or codex data folders; usual ones like ~/.claude-work are found for you
  "title": "small"                         no large title in the sky
  "sky": "now"                             header clock follows current local time
  "focus": "beam"                          focus light: off, soft (default), or beam
  "keys": {"name": "m"}                    keys you changed
  "hints": ["find", "name", "quit"]        footer hints to show and their order; [] hides all
  "ask": {"days": 14, "add": [], "ignore": []}  waiting-for-you day limit (0 = all) and local RE2 rules
Edit folders and custom regex rules in the config file. Press , in aise to change the rest.`)
}

// version 是 go install 或在打了標籤的 repo 裡編譯時，go 自己寫進去的版本
func version() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		return info.Main.Version
	}
	return "unknown"
}

func appendTitle(line []byte, title string) []byte {
	n := 0
	for _, r := range title {
		if n == 80 {
			break
		}
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			r = ' '
		}
		line = utf8.AppendRune(line, r)
		n++
	}
	return line
}

func (h *Hub) list(out *bufio.Writer) {
	line := make([]byte, 0, 512)
	for _, s := range h.Sessions {
		line = append(line[:0], s.Tool...)
		line = append(append(line, '\t'), s.ID...)
		line = s.Updated.Local().AppendFormat(append(line, '\t'), "2006-01-02 15:04")
		line = append(line, '\t')
		if s.Running {
			line = append(line, '*')
		}
		line = append(append(line, '\t'), h.DisplayName(s)...)
		line = appendTitle(append(line, '\t'), s.Title)
		line = append(append(line, '\t'), s.Cwd...)
		out.Write(append(line, '\n'))
	}
}

func isHelp(s string) bool { return s == "-h" || s == "--help" }

func wantsHelp(args []string) bool {
	switch len(args) {
	case 1:
		return isHelp(args[0]) || args[0] == "help"
	case 2:
		return isHelp(args[0]) || isHelp(args[1])
	}
	return false
}

func openHub(home string, cfg config) *Hub {
	hub := newHub(home, cfg)
	if hub.err != nil {
		fmt.Fprintln(os.Stderr, "aise:", hub.err)
		os.Exit(1)
	}
	return hub
}

func Main() {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	args := os.Args[1:]
	if startup.Pending != nil {
		english = wantEnglish(startup.Language)
		os.Exit(applyNaming(home, args[1], startup.Pending, os.Stdout, os.Stderr))
	}
	// 大多是短 I/O。核心多時避免為每一批小檔案喚醒大量執行緒。
	var loadProcs int
	if (len(args) == 0 || len(args) == 1 && args[0] == "list" || len(args) <= 2 && args[0] == "asks" && !wantsHelp(args)) && os.Getenv("GOMAXPROCS") == "" {
		loadProcs = runtime.GOMAXPROCS(0)
		if loadProcs > 4 {
			loadProcs = 4
			runtime.GOMAXPROCS(loadProcs)
		}
	}
	cfg, err := readConfig(home)
	english = wantEnglish(cfg.Lang)
	if err != nil {
		fmt.Fprintln(os.Stderr, "aise:", err)
		os.Exit(1)
	}
	switch {
	case len(args) == 0:
		hub := openHub(home, cfg)
		d := &desk{hub: hub, loadProcs: loadProcs}
		opts := append(display(), tea.WithFilter(settled))
		if profile := colorprofile.Detect(os.Stdout, os.Environ()); profile >= colorprofile.ANSI {
			d.screen = &terminal{File: os.Stdout}
			if profile != colorprofile.TrueColor {
				d.screen.palette = &palette{basic: profile == colorprofile.ANSI, colors: make(map[rgb]uint8)}
			}
			opts = append(opts, tea.WithOutput(d.screen), tea.WithColorProfile(profile))
		}
		_, err := tea.NewProgram(d, opts...).Run()
		hub.Close()
		if err == nil && d.screen != nil {
			err = d.screen.err
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case wantsHelp(args):
		fmt.Println(usage())
	case args[0] == "add" && len(args) > 1:
		addMain(home, args[1:])
	case args[0] == "remove" && len(args) == 2:
		if err := removeTool(home, args[1]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case args[0] == "setup" && len(args) == 1:
		if err := setupTools(home, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "aise:", err)
			os.Exit(1)
		}
	case args[0] == "setup" && len(args) == 2 && args[1] == "--remove":
		if err := removeSetup(home, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "aise:", err)
			os.Exit(1)
		}
	case args[0] == "hook" && len(args) == 2 && startup.IsHookTool(args[1]):
		os.Exit(Hook(home, args[1], os.Stdin, os.Stdout, os.Stderr))
	case args[0] == "asks" && len(args) <= 2:
		if err := asks(home, strings.Join(args[1:], ""), os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "aise:", err)
			os.Exit(1)
		}
	case args[0] == "list" && len(args) == 1:
		hub := openHub(home, cfg)
		defer hub.Close()
		out := bufio.NewWriterSize(os.Stdout, 64<<10)
		defer out.Flush()
		hub.load(exportSessions, true)
		hub.list(out)
		if note := hub.unreadNote(""); note != "" {
			out.Flush()
			fmt.Fprintln(os.Stderr, "aise:", note)
			if len(hub.Sessions) == 0 { // 有列出一些時算成功，接 aise list 的程式才不會整份不要
				os.Exit(1)
			}
		}
	case args[0] == "--version" && len(args) == 1:
		fmt.Println("aise", version())
	default:
		fmt.Fprintln(os.Stderr, usage())
		os.Exit(2)
	}
}
