package src

import (
	"os"
	"os/exec"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
)

func copyText(text string) tea.Cmd {
	var argv []string
	switch {
	case runtime.GOOS == "darwin":
		argv = []string{"pbcopy"}
	case os.Getenv("TMUX") != "":
		argv = []string{"tmux", "load-buffer", "-w", "-"}
	default:
		return tea.SetClipboard(text)
	}
	return func() tea.Msg {
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Stdin, cmd.Env = strings.NewReader(text), append(os.Environ(), "LC_CTYPE=UTF-8") // pbcopy 照這個認編碼
		cmd.Run()
		return nil
	}
}
