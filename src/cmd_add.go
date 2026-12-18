package src

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// addTool 是 aise add：自己試出怎麼列對話、怎麼接續，列給你看，答 y 才存。args 是自己指定的 ACP 參數
func addTool(home, cli string, args []string, in *bufio.Reader, out io.Writer) error {
	if !validToolName(cli) {
		return fmt.Errorf(tr("工具名稱 %q 不能含路徑或冒號，請先把它放進 PATH 再用指令名加入", "tool name %q can't include a path or colon; put it on your PATH and add it by command name"), cli)
	}
	if slices.Contains([]string{"claude", "codex", "agy"}, cli) {
		return fmt.Errorf(tr("%s 本來就支援，不用加", "%s is already supported"), cli)
	}
	i := slices.IndexFunc(acpKnown, func(k acpKnownTool) bool { return k.cli == cli })
	if i >= 0 && len(args) == 0 {
		added, err := readMap[acpSpec](addedPath(home))
		if err != nil {
			return err
		}
		if _, off := added[cli]; !off {
			return fmt.Errorf(tr("aise 認得 %s，有安裝就會自動列出，不用加", "aise knows %s and lists it automatically when it is installed"), cli)
		}
		_, err = update(addedPath(home), func(m map[string]acpSpec) { delete(m, cli) })
		if err == nil {
			fmt.Fprintf(out, tr("%s 會再列出來\n", "%s will be listed again\n"), cli)
		}
		return err
	}
	if _, err := exec.LookPath(cli); err != nil {
		return fmt.Errorf(tr("找不到 %s 這個指令", "%s: command not found"), cli)
	}
	help := helpOf(cli)
	if len(args) == 0 {
		if args = acpArgs(help); args == nil {
			return fmt.Errorf(tr("%[1]s 的說明裡沒有提到 ACP（Agent Client Protocol），aise 讀不到它有哪些對話。\n如果它其實支援，把啟動 ACP 的參數接在後面，例如：aise add %[1]s --acp",
				"%[1]s --help doesn't mention ACP (Agent Client Protocol), so aise can't list its sessions.\nIf it does support ACP, add the arguments that start it, for example: aise add %[1]s --acp"), cli)
		}
	}
	t := &acpTool{home: home, cli: cli, acpSpec: acpSpec{Ask: append([]string{cli}, args...)}}
	fmt.Fprintf(out, tr("用 %s 問它有哪些對話…\n", "Asking %s for its sessions…\n"), strings.Join(t.Ask, " "))
	list, err := t.fetch()
	if errors.Is(err, errNoList) {
		return fmt.Errorf(tr("%s 支援 ACP，但沒有提供對話清單，aise 列不出它的對話", "%s speaks ACP but offers no session list, so aise can't list its sessions"), cli)
	} else if err != nil {
		return fmt.Errorf(tr("問不到 %s 的對話：%v", "Couldn't get sessions from %s: %v"), cli, err)
	}
	if len(list) == 0 {
		return fmt.Errorf(tr("%s 現在一段對話都沒有。先用它聊過一次再加，才試得出對話檔放在哪裡", "%s has no sessions yet. Use it once first, so aise can find where it keeps them"), cli)
	}
	if t.Resume = resumeArgs(help); t.Resume == nil {
		fmt.Fprintf(out, tr("看不出怎麼接續一段對話。指令是什麼？對話 id 寫成 {id}，例如 %s --resume {id}\n> ", "Couldn't tell how to resume a session. What is the command? Write {id} for the session id, for example %s --resume {id}\n> "), cli)
		answer, _ := in.ReadString('\n')
		t.Resume = strings.Fields(strings.TrimPrefix(strings.TrimSpace(answer), cli+" "))
		if !strings.Contains(answer, "{id}") {
			return errors.New(tr("裡面沒有 {id}，沒有加", "No {id} in it, nothing was added"))
		}
	}
	t.Files = findFiles(home, cli, list)
	t.readFiles(list)

	recent := slices.SortedFunc(slices.Values(list), func(a, b acpSession) int { return b.Updated.Compare(a.Updated) })
	fmt.Fprintf(out, tr("\n找到 %d 段對話，最近的：\n", "\nFound %d sessions, most recent:\n"), len(list))
	for _, a := range recent[:min(3, len(recent))] {
		fmt.Fprintf(out, "  %s  %s\n", a.Updated.Local().Format("2006-01-02 15:04"), cmp.Or(trim(oneLine(a.Title), 60), tr("沒有名稱", "Untitled")))
	}
	content := tr("找不到對話檔，只能看標題", "transcripts not found, titles only")
	if t.Files != "" {
		content = t.Files
	}
	fmt.Fprintf(out, tr("\n接續    %s %s\n內容    %s\n\n要加進 aise 嗎？[y/N] ", "\nResume      %s %s\nTranscripts %s\n\nAdd it to aise? [y/N] "), cli, strings.Join(t.Resume, " "), content)
	if answer, _ := in.ReadString('\n'); !strings.EqualFold(strings.TrimSpace(answer), "y") {
		return errors.New(tr("沒有加", "Not added"))
	}
	if _, err := update(addedPath(home), func(m map[string]acpSpec) { m[cli] = t.acpSpec }); err != nil {
		return err
	}
	_, err = t.save(list)
	fmt.Fprintf(out, tr("加好了，打開 aise 就看得到。不要的時候用 aise remove %s\n", "Added. Open aise to see it. To undo: aise remove %s\n"), cli)
	return err
}

func removeTool(home, cli string) error {
	known := slices.ContainsFunc(acpKnown, func(k acpKnownTool) bool { return k.cli == cli })
	added, err := readMap[acpSpec](addedPath(home))
	if err != nil {
		return err
	}
	if _, ok := added[cli]; !known && !ok {
		return fmt.Errorf(tr("%s 不是加進來的工具", "%s was never added"), cli)
	}
	_, err = update(addedPath(home), func(m map[string]acpSpec) {
		if delete(m, cli); known {
			m[cli] = acpSpec{}
		}
	})
	return err
}

func helpOf(cli string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cli, "--help")
	if prepareCmd(cmd) != nil {
		return ""
	}
	cmd.WaitDelay = time.Second
	out, _ := cmd.CombinedOutput() // 有的印完說明會回非 0
	return string(out)
}

// acpArgs 只照說明裡寫的試，不亂猜：有的工具會把不認得的字當成你說的話，送出去就花錢了
func acpArgs(help string) []string {
	switch {
	case regexp.MustCompile(`(^|[\s,])--acp\b`).MatchString(help):
		return []string{"--acp"}
	case regexp.MustCompile(`(?m)^\s*(\S+ )?acp\b`).MatchString(help):
		return []string{"acp"}
	}
	return nil
}

func resumeArgs(help string) []string {
	for _, flag := range []string{"--resume-id", "--resume", "--session-id", "--session", "--conversation"} {
		at := regexp.MustCompile(`(^|[\s,])` + flag + `(\[?=|[\s,\[]|$)`).FindStringSubmatch(help)
		switch {
		case at == nil:
		case strings.HasSuffix(at[2], "="):
			return []string{flag + "={id}"}
		default:
			return []string{flag, "{id}"}
		}
	}
	if regexp.MustCompile(`(?m)^\s*(\S+ )?resume\b`).MatchString(help) {
		return []string{"resume", "{id}"}
	}
	return nil
}

// findFiles 找這些對話的檔案放在哪個資料夾底下：先找名字像的，再有限度找家目錄下其他設定和資料目錄
func findFiles(home, cli string, list []acpSession) string {
	ids := map[string]bool{}
	for _, a := range list {
		ids[a.ID] = true
	}
	want := strings.ToLower(cli)
	var like, other []string
	// Library/Application Support 與 AppData/Local 含系統受保護或大型目錄，只掃名稱相符者以免觸發權限彈窗或卡住。
	for _, spec := range []struct {
		pattern  string
		likeOnly bool
	}{
		{".*", false},
		{".config/*", false},
		{".local/share/*", false},
		{".local/state/*", false},
		{"AppData/Roaming/*", false},
		{"AppData/Local/*", true},
		{"Library/Application Support/*", true},
	} {
		dirs, _ := filepath.Glob(filepath.Join(home, spec.pattern))
		for _, dir := range dirs {
			name := filepath.Base(dir)
			switch {
			case !isDir(dir), skipScanDir(name):
			case strings.Contains(strings.ToLower(name), want):
				like = append(like, dir)
			case !spec.likeOnly:
				other = append(other, dir)
			}
		}
	}
	likeBudget := scanLimit{depth: 6, entries: 5000, deadline: time.Now().Add(2 * time.Second)}
	for _, dir := range like {
		if len(transcriptsWithLimit(dir, ids, nil, &likeBudget)) > 0 {
			return "~" + strings.TrimPrefix(dir, home)
		}
	}
	otherBudget := scanLimit{depth: 3, entries: 1500, deadline: time.Now().Add(1500 * time.Millisecond)}
	for _, dir := range other {
		if otherBudget.exhausted() {
			break
		}
		if len(transcriptsWithLimit(dir, ids, nil, &otherBudget)) > 0 {
			return "~" + strings.TrimPrefix(dir, home)
		}
	}
	return ""
}

const fromSettings = "AISE_FROM_SETTINGS"

func addMain(home string, args []string) {
	in := bufio.NewReader(os.Stdin)
	err := addTool(home, args[0], args[1:], in, os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	if os.Getenv(fromSettings) != "" { // 回去就看不到上面這些了，等看完
		fmt.Print(tr("\n按 Enter 回到 aise ", "\nPress Enter to return to aise "))
		in.ReadString('\n')
	}
	if err != nil {
		os.Exit(1)
	}
}
