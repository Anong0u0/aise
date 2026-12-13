package src

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// config 是 ~/.config/aise/config.json，各項的意思見 usage
type config struct {
	Lang    string              `json:"lang"`
	Resume  map[string][]string `json:"resume"`
	Folders map[string][]string `json:"folders"`
	Title   string              `json:"title"`
	Sky     string              `json:"sky"`
	Focus   string              `json:"focus"`
	Keys    keymap              `json:"keys"`
	Hints   *[]string           `json:"hints"` // nil 是預設，[] 是全部隱藏
}

func configPath(home string) string { return filepath.Join(home, ".config/aise/config.json") }

func readConfig(home string) (config, error) {
	var c config
	path := configPath(home)
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	if err != nil {
		return c, errors.New(path + ": " + err.Error())
	}
	return c, nil
}

var english bool

func tr(zh, en string) string {
	if english {
		return en
	}
	return zh
}

func plural(n int, zh, en string) string {
	if !english {
		return fmt.Sprintf("%d %s", n, zh)
	}
	if n != 1 {
		en += "s"
	}
	return fmt.Sprintf("%d %s", n, en)
}

func wantEnglish(lang string) bool {
	if lang == "" {
		lang = systemLang()
	}
	return !strings.HasPrefix(strings.ToLower(lang), "zh")
}
