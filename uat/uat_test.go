package uat

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

type userMsg struct {
	Content string `json:"content"`
}

type userRow struct {
	Cwd        string  `json:"cwd"`
	Entrypoint string  `json:"entrypoint"`
	Type       string  `json:"type"`
	Message    userMsg `json:"message"`
}

// Type must be the first JSON key to match Claude Code's custom-title format read by aise.
type titleRow struct {
	Type        string `json:"type"`
	CustomTitle string `json:"customTitle"`
}

type textBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type assistantMsg struct {
	Role    string      `json:"role"`
	Content []textBlock `json:"content"`
}

type assistantRow struct {
	Type      string       `json:"type"`
	Timestamp string       `json:"timestamp"`
	Message   assistantMsg `json:"message"`
}

type histRow struct {
	SessionID string `json:"sessionId"`
	Timestamp int64  `json:"timestamp"`
	Display   string `json:"display"`
}

func writeConfig(t *testing.T, home, raw string) string {
	t.Helper()
	p := filepath.Join(home, ".config", "aise", "config.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func viewJSONPath(home string) string {
	return filepath.Join(home, ".local", "share", "aise", "view.json")
}

func dividerCol(screen string) int {
	lines := strings.Split(screen, "\n")
	for y := 14; y < len(lines); y++ {
		if i := strings.Index(lines[y], "│"); i >= 0 {
			return ansi.StringWidth(lines[y][:i])
		}
	}
	return -1
}

func firstListRow(screen string) string {
	for _, line := range strings.Split(screen, "\n") {
		if strings.Contains(line, "C 對話") {
			r := []rune(line)
			if len(r) > 16 {
				r = r[:16]
			}
			return strings.TrimSpace(string(r))
		}
	}
	return ""
}

func TestCore(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	sessions := filepath.Join(home, ".claude", "projects", "example")

	for _, tc := range []struct{ id, name string }{
		{"alpha", "我的進度"},
		{"beta", ""},
	} {
		writeJSONL(t, filepath.Join(sessions, tc.id+".jsonl"),
			userRow{Cwd: home, Entrypoint: "cli", Type: "user", Message: userMsg{Content: "修好登入"}},
			titleRow{Type: "custom-title", CustomTitle: tc.name},
		)
	}
	writeJSONL(t, filepath.Join(sessions, "gamma.jsonl"),
		userRow{Cwd: filepath.Join(home, "gone", "old"), Entrypoint: "cli", Type: "user", Message: userMsg{Content: "舊專案"}},
	)
	writeJSONL(t, filepath.Join(sessions, "delta.jsonl"),
		userRow{Cwd: home, Entrypoint: "sdk-cli", Type: "user", Message: userMsg{Content: "修好登入 自動化"}},
	)

	configPath := writeConfig(t, home, `{"lang": "zh", "resume": {"claude": ["fake-claude", ""]}}`)
	viewPath := viewJSONPath(home)

	s := startSession(t, 100, 30, home)
	s.waitAll([]string{"1/1", "修好登入"}, nil)

	s.focusOut()
	s.checkIdle("失焦")

	s.sendText("/修好")
	s.waitScreen("搜尋結果  含未命名  1/2", "")
	s.paste("x 登入")
	s.sendKey("Left", "Left", "Left", "BSpace")
	s.waitScreen("/ 修好 登入", "")
	s.checkIdle("找")

	s.sendKey("Enter")
	s.sendText("u")
	s.waitScreen("搜尋結果  只看命名  1/1", "")
	s.sendText("a")
	s.waitScreen("搜尋結果  含自動化  3/3", "")
	s.waitScreen("自動 ", "")
	if _, err := os.Stat(viewPath); !os.IsNotExist(err) {
		t.Fatalf("搜尋中切換 u/a 不應寫入 view.json (err=%v)", err)
	}
	s.sendKey("Escape")
	s.waitScreen("1/1", "搜尋結果")

	// Delete confirmation must ignore pasted "y" (prevents accidental deletion).
	s.sendText("D")
	s.waitScreen("永久刪除這段對話？", "")
	s.paste("y")
	time.Sleep(150 * time.Millisecond)
	if scr := s.screen(); !strings.Contains(scr, "永久刪除這段對話？") || strings.Contains(scr, "刪除失敗") {
		t.Fatalf("貼上 y 不應觸發刪除:\n%s", scr)
	}
	s.sendKey("Enter")
	s.waitAll([]string{"1/1", "我的進度"}, []string{"永久刪除這段對話？", "刪除失敗"})

	s.sendText("n")
	s.sendKey("C-u")
	s.paste("度 二")
	s.sendKey("Home")
	s.sendText("進")
	s.sendKey("End")
	s.sendText("號")
	s.waitScreen("│  進度 二號", "")
	s.checkIdle("命名")
	s.sendKey("Enter")
	s.waitScreen("已命名：進度 二號", "")

	s.resize(80, 20)
	s.waitScreen("進度 二號", "")
	s.sendKey("Enter")
	s.waitScreen("CHILD_READY", "")
	s.checkIdle("接續中")
	s.sendKey("Enter")
	s.waitAll([]string{"Enter 接續", "進度 二號"}, []string{"CHILD_READY", "已回到清單"})

	s.sendText("/舊專案")
	s.waitAll([]string{"/ 舊專案", "搜尋結果  含未命名  1/1"}, nil)
	s.sendKey("Enter", "Enter")
	s.waitScreen("資料夾不在了，要在哪裡接續？", "")
	s.checkIdle("換資料夾")
	s.sendText(string(filepath.Separator) + "no")
	s.waitScreen("沒有這個資料夾", "")
	s.sendKey("BSpace", "BSpace", "BSpace", "Enter")
	s.waitScreen("CHILD_READY", "")
	s.sendKey("Enter")
	s.waitScreen("已回到清單", "")
	s.sendKey("Escape")
	s.waitScreen("1/1", "舊專案")

	s.sendText(",")
	s.waitScreen("換分頁", "")
	s.sendText("]]")
	s.waitScreen("作息圖只看選中那段", "")
	s.sendKey("Down", "Down", "Enter")
	s.waitScreen("「作息圖只看選中那段」要用哪個鍵？", "")
	s.checkIdle("等按鍵")
	s.sendText("x")
	s.waitScreen("改成 x", "")
	cfg := waitJSON(t, configPath, func(cfg map[string]any) bool {
		keys, _ := cfg["keys"].(map[string]any)
		return reflect.DeepEqual(keys, map[string]any{"only": "x"})
	})
	_ = cfg
	s.sendKey("Escape")
	s.waitScreen("1/1", "清單   按鍵")

	s.sendText("p")
	s.waitScreen("依專案", "")
	s.sendKey("Left")
	s.waitScreen("▸", "")
	s.sendText("q")
	s.waitExit()

	s2 := startSession(t, 100, 30, home)
	s2.waitScreen("▸", "")
	s2.sendText("q")
	s2.waitExit()
}

func TestMouse(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	sessions := filepath.Join(home, ".claude", "projects", "x")

	var hist []any
	longBodyParts := make([]string, 60)
	nineTens := strings.Repeat("一二三四五六七八九十", 9)
	for k := range 60 {
		longBodyParts[k] = fmt.Sprintf("第 %d 行 內容很長 %s", k, nineTens)
	}
	longBody := strings.Join(longBodyParts, "\n\n")

	now := time.Now()
	for i := range 80 {
		sid := fmt.Sprintf("s%02d", i)
		t0 := now.Add(-time.Duration(i) * 24 * time.Hour)
		iso := t0.UTC().Format(time.RFC3339)
		body := "短的回覆"
		if i == 0 {
			body = longBody
		}
		p := filepath.Join(sessions, sid+".jsonl")
		writeJSONL(t, p,
			userRow{Cwd: home, Entrypoint: "cli", Type: "user", Message: userMsg{Content: fmt.Sprintf("第 %d 段", i)}},
			titleRow{Type: "custom-title", CustomTitle: fmt.Sprintf("對話 %02d", i)},
			assistantRow{Type: "assistant", Timestamp: iso, Message: assistantMsg{Role: "assistant", Content: []textBlock{{Type: "text", Text: body}}}},
		)
		if err := os.Chtimes(p, t0, t0); err != nil {
			t.Fatal(err)
		}
		maxK := 1
		if i == 0 {
			maxK = 60
		}
		for k := maxK; k >= 0; k-- {
			hist = append(hist, histRow{
				SessionID: sid,
				Timestamp: t0.UnixMilli() - int64(60000*k),
				Display:   fmt.Sprintf("第 %d 段 第 %d 句", i, k),
			})
		}
	}
	writeJSONL(t, filepath.Join(sessions, "un.jsonl"),
		userRow{Cwd: home, Entrypoint: "cli", Type: "user", Message: userMsg{Content: "沒命名的 帆船"}},
	)
	writeJSONL(t, filepath.Join(sessions, "auto.jsonl"),
		userRow{Cwd: home, Entrypoint: "sdk-cli", Type: "user", Message: userMsg{Content: "自動化的 帆船"}},
	)
	writeJSONL(t, filepath.Join(home, ".claude", "history.jsonl"), hist...)

	configPath := writeConfig(t, home, `{"lang": "zh"}`)
	viewPath := viewJSONPath(home)

	s := startSession(t, 181, 54, home)
	s.waitAll([]string{"全部按鍵", "一二三"}, nil)

	x, y := s.findWord("一二三", 0, 8)
	seq := s.clipSequence()
	s.drag(x, y, x+60, y+3)
	buf := s.waitClipboard(seq)
	if !strings.HasPrefix(buf, "一二三四五六七八九十") || !strings.Contains(buf, "第 1 行 內容很長") {
		t.Fatalf("複製內容不符: %q", buf)
	}
	if !strings.Contains(buf, nineTens) {
		t.Fatalf("折行未接回: %q", buf)
	}
	if strings.Contains(buf, "對話") || strings.Contains(buf, "句") {
		t.Fatalf("選字跨欄: %q", buf)
	}
	s.waitScreen("已複製", "")

	a := dividerCol(s.screen())
	if a < 0 {
		t.Fatalf("找不到分隔線:\n%s", s.screen())
	}
	s.drag(a, 30, 80, 30)
	s.waitPred("divider moved to 80", func(scr string) bool { return dividerCol(scr) == 80 })
	waitJSON(t, viewPath, func(v map[string]any) bool { return v["listWidth"] == float64(80) })
	// Wait past aise's 400ms doubleClick window so the drag press isn't paired with the first reset click.
	time.Sleep(450 * time.Millisecond)
	s.click(80, 30)
	s.click(80, 30)
	s.waitPred("divider reset", func(scr string) bool { return dividerCol(scr) == a })

	for range 5 {
		s.wheel(100, 30, true)
	}
	s.waitAll([]string{"全部按鍵"}, []string{"第 0 行", "← 回清單"})

	s.click(180, 50)
	s.waitAll([]string{"第 0 段 第 60 句"}, []string{"第 0 段 第 1 句", "← 回中間"})
	s.sendKey("Escape")
	s.waitAll([]string{"第 0 行", "全部按鍵"}, nil)
	s.click(170, 50)
	s.waitScreen("← 回中間", "")
	_, headY := s.findWord("依時間", 0, 8)
	s.click(40, headY)
	s.waitAll([]string{"1/80", "全部按鍵"}, []string{"← 回中間", "← 回清單"})

	beforeTop := firstListRow(s.screen())
	s.drag(a-1, 14, a-1, 48)
	s.waitPred("list scrolled", func(scr string) bool {
		top := firstListRow(scr)
		return top != "" && top != beforeTop
	})

	s.waitScreen("現在 ", "")
	s.wheel(10, 20, true)
	s.waitAll([]string{"2/80"}, []string{"1/80", "現在 "})
	s.click(40, 2)
	s.waitScreen("現在 ", "")
	s.wheel(10, 20, false)
	s.waitScreen("1/80", "現在 ")

	s.sendKey("Tab")
	s.waitAll([]string{"作息圖", "還有"}, nil)
	s.drag(80, 30, 80, 20)
	s.waitAll([]string{"↑ 還有", "對話 00"}, nil)
	sx, sy := s.findWord("第 0 段 第 0 句", 0, 8)
	seq = s.clipSequence()
	s.drag(sx, sy, sx+20, sy)
	buf2 := s.waitClipboard(seq)
	if !strings.Contains(buf2, "第 0 段 第 0 句") {
		t.Fatalf("作息圖摘要複製失敗: %q", buf2)
	}
	s.sendKey("Tab")
	s.waitScreen("更早說過的", "↑ 還有")

	s.sendText("帆")
	s.sendText("船")
	s.waitAll([]string{"/ 帆船", "搜尋結果  含未命名  1/1", "沒命名的 帆船"}, nil)
	s.waitCursor(8, 9)

	hx, hy := s.findWord("含未命名", 0, 8)
	s.click(hx+2, hy)
	s.waitAll([]string{"搜尋結果  含自動化  1/2", "自動 自動化的 帆船"}, nil)
	s.waitCursor(8, 9)

	s.sendKey("Escape")
	s.waitScreen("/80", "搜尋結果")
	v := readJSONMap(t, viewPath)
	if v["unnamed"] == true || v["auto"] == true {
		t.Fatalf("搜尋中切範圍污染了 view.json: %v", v)
	}

	s.sendText(",")
	s.waitAll([]string{"換分頁", "底列提示", "自己排…"}, nil)
	mx, my := s.findWord(" 全部顯示 ", 0, 8)
	s.click(mx+2, my)
	waitJSON(t, configPath, func(cfg map[string]any) bool {
		hints, _ := cfg["hints"].([]any)
		return len(hints) >= 2
	})
	fx, fy := s.findWord("自己排…", 0, 8)
	s.click(fx+2, fy)
	s.waitAll([]string{"預覽", "顯示中"}, nil)
	s.sendKey("Down", "Left")
	waitJSON(t, configPath, func(cfg map[string]any) bool {
		hints, _ := cfg["hints"].([]any)
		return len(hints) >= 2 && hints[0] == "move" && hints[1] == "resume"
	})
	gx, gy := s.findWord("#3", 0, 8)
	s.drag(gx, gy, gx, gy-2)
	waitJSON(t, configPath, func(cfg map[string]any) bool {
		hints, _ := cfg["hints"].([]any)
		return len(hints) == 16 && hints[0] == "read" && hints[1] == "move" && hints[2] == "resume"
	})
	s.sendKey("Escape")
	s.waitAll([]string{"換分頁", "全部隱藏  ● 自訂"}, []string{"顯示中"})
	dx, dy := s.findWord(" 預設 ", 0, 8)
	s.click(dx+2, dy)
	waitJSON(t, configPath, func(cfg map[string]any) bool {
		_, exists := cfg["hints"]
		return !exists
	})

	s.sendText("]")
	s.waitAll([]string{"換分頁", "依專案"}, []string{"自己排…"})
	px, py := s.findWord(" 依專案", 0, 8)
	s.click(px+2, py)
	waitJSON(t, viewPath, func(v map[string]any) bool { return v["byProject"] == true })
	s.sendText("]")
	s.waitAll([]string{"換分頁", "查看並複製 ID"}, nil)
	nx, ny := s.findWord("命名   ", 0, 8)
	s.click(nx+2, ny)
	s.waitScreen("要用哪個鍵？", "")
	s.sendText("m")
	waitJSON(t, configPath, func(cfg map[string]any) bool {
		keys, _ := cfg["keys"].(map[string]any)
		return reflect.DeepEqual(keys, map[string]any{"name": "m"})
	})

	s.sendKey("Escape")
	s.waitScreen("m 命名", "清單   按鍵")
	s.sendText("m")
	s.waitScreen("命名這段對話", "")
	s.sendKey("Escape")
	s.waitScreen("m 命名", "命名這段對話")

	s.sendText("I")
	s.waitAll([]string{"忽略這段對話？", "←→ 切換"}, nil)
	s.sendKey("Left", "Enter")
	s.waitAll([]string{"已忽略", "/79"}, nil)

	s.sendText("q")
	s.waitExit()
}

// TestTmuxSmoke runs only on Unix hosts with tmux installed and verifies the two tmux-specific
// behaviors that a generic PTY cannot exercise: clipboard copy via `tmux load-buffer -w -` and
// clean redraw after `tmux resize-window` scroll-region reset.
func TestTmuxSmoke(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("tmux smoke test skipped on Windows")
	}
	tmuxBin, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux not installed")
	}

	home := t.TempDir()
	socket := filepath.Join(home, "tmux.sock")
	pbcopyOut := filepath.Join(home, "pbcopy.txt")
	env := cleanEnv(home, []string{filepath.Dir(tmuxBin)}, "AISE_UAT_PBCOPY="+pbcopyOut)

	tmuxCmd := func(args ...string) (string, error) {
		full := append([]string{"-u", "-S", socket, "-f", "/dev/null"}, args...)
		cmd := exec.Command(tmuxBin, full...)
		cmd.Env = env
		b, err := cmd.CombinedOutput()
		return string(b), err
	}
	mustTmux := func(args ...string) string {
		t.Helper()
		out, err := tmuxCmd(args...)
		if err != nil {
			t.Fatalf("tmux %v: %v\n%s", args, err, out)
		}
		return out
	}
	t.Cleanup(func() {
		_, _ = tmuxCmd("kill-server")
	})

	sessions := filepath.Join(home, ".claude", "projects", "t")
	nineTens := strings.Repeat("一二三四五六七八九十", 9)
	body := fmt.Sprintf("第 0 行 內容很長 %s\n\n第 1 行 內容很長 %s", nineTens, nineTens)
	writeJSONL(t, filepath.Join(sessions, "s00.jsonl"),
		userRow{Cwd: home, Entrypoint: "cli", Type: "user", Message: userMsg{Content: "第一段"}},
		titleRow{Type: "custom-title", CustomTitle: "對話 00"},
		assistantRow{Type: "assistant", Timestamp: time.Now().UTC().Format(time.RFC3339), Message: assistantMsg{Role: "assistant", Content: []textBlock{{Type: "text", Text: body}}}},
	)
	writeConfig(t, home, `{"lang": "zh"}`)

	mustTmux("new-session", "-d", "-x", "120", "-y", "36", aiseBin)

	waitPane := func(want string) string {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		var out string
		for time.Now().Before(deadline) {
			out = mustTmux("capture-pane", "-p")
			if strings.Contains(out, want) {
				return out
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("tmux pane timeout waiting for %q:\n%s", want, out)
		return ""
	}

	pane := waitPane("一二三")
	waitPane("全部按鍵")

	findColRow := func(screen, word string) (int, int) {
		for y, line := range strings.Split(screen, "\n") {
			if y < 8 {
				continue
			}
			if idx := strings.Index(line, word); idx >= 0 {
				return ansi.StringWidth(line[:idx]), y
			}
		}
		t.Fatalf("cannot locate %q in tmux pane:\n%s", word, screen)
		return 0, 0
	}

	sendHex := func(b []byte) {
		args := make([]string, 0, len(b)+2)
		args = append(args, "send-keys", "-H")
		for _, c := range b {
			args = append(args, fmt.Sprintf("%02x", c))
		}
		mustTmux(args...)
	}

	x, y := findColRow(pane, "一二三")
	sendHex(sgrMouse(0, x, y, false))
	for k := 1; k <= 8; k++ {
		sendHex(sgrMouse(32, x+50*k/8, y+4*k/8, false))
		time.Sleep(5 * time.Millisecond)
	}
	sendHex(sgrMouse(0, x+50, y+4, true))
	waitPane("已複製")

	var buf string
	if runtime.GOOS == "darwin" {
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			if b, err := os.ReadFile(pbcopyOut); err == nil && len(b) > 0 {
				buf = string(b)
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		if buf == "" {
			t.Fatalf("timeout waiting for darwin pbcopy inside tmux")
		}
	} else {
		buf = mustTmux("show-buffer")
	}
	if !strings.HasPrefix(buf, "一二三四五六七八九十") || !strings.Contains(buf, "第 1 行 內容很長") || !strings.Contains(buf, nineTens) {
		t.Fatalf("tmux 複製內容不符: %q", buf)
	}
	if strings.Contains(buf, "對話") {
		t.Fatalf("tmux 選字跨欄: %q", buf)
	}

	mustTmux("resize-window", "-x", "80", "-y", "20")
	waitPane("對話 00")
	mustTmux("resize-window", "-x", "120", "-y", "36")
	deadline := time.Now().Add(5 * time.Second)
	var resized string
	ok := false
	for time.Now().Before(deadline) {
		resized = mustTmux("capture-pane", "-p")
		lines := strings.Split(strings.TrimSuffix(resized, "\n"), "\n")
		if len(lines) == 36 && strings.Contains(lines[34], "┴") &&
			strings.Contains(resized, "對話 00") && strings.Contains(resized, "一二三") {
			ok = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !ok {
		t.Fatalf("tmux resize-window 重繪不完整:\n%s", resized)
	}

	mustTmux("send-keys", "q")
}

func TestSessionIDAndFocus(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	writeConfig(t, home, `{"lang":"zh","keys":{"copyID":"b"}}`)
	const id = "aaaaaaaa-0000-4000-8000-000000000001"
	path := filepath.Join(home, ".claude", "projects", "example", id+".jsonl")
	writeJSONL(t, path,
		userRow{Cwd: home, Entrypoint: "cli", Type: "user", Message: userMsg{Content: "登入"}},
		titleRow{Type: "custom-title", CustomTitle: "刷新前"},
	)
	s := startSession(t, 180, 42, home)
	s.waitScreen("ID "+id, "")
	seq := s.clipSequence()
	x, y := s.findWord(id, 0, 0)
	s.click(x, y)
	if got := s.waitClipboard(seq); got != id {
		t.Fatalf("clicked ID = %q", got)
	}
	s.focusOut()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = fmt.Fprintln(f, `{"type":"custom-title","customTitle":"回焦後的新名字"}`)
	if closeErr := f.Close(); err != nil || closeErr != nil {
		t.Fatalf("append title: %v, close: %v", err, closeErr)
	}
	s.sendText("\x1b[I")
	s.waitScreen("回焦後的新名字", "刷新前")
	s.resize(64, 24)
	s.waitScreen("ID "+id[:10], "")
	s.resize(40, 18)
	s.waitScreen("回焦後的新名字", "ID "+id[:10])
	seq = s.clipSequence()
	s.sendText("b")
	if got := s.waitClipboard(seq); got != id {
		t.Fatalf("ID on narrow screen = %q", got)
	}
	s.waitScreen(id, "")
	s.sendText("q")
	s.waitExit()
}
