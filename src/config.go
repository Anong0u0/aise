package src

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type askConfig struct {
	Days   *int     `json:"days,omitempty"` // nil 是預設，0 是不限
	Add    []string `json:"add,omitempty"`
	Ignore []string `json:"ignore,omitempty"`
}

const defaultAskDays = 14

func (a askConfig) days() int {
	if a.Days == nil {
		return defaultAskDays
	}
	return max(0, *a.Days)
}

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
	Ask     askConfig           `json:"ask"`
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

// saveConfig 只改一項，其他的照使用者寫的留著；空的就拿掉這一項
func saveConfig(home, name string, value any) error {
	if _, err := readConfig(home); err != nil { // 開著的時候被改壞了，別蓋掉
		return err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = update(configPath(home), func(m map[string]json.RawMessage) {
		if m[name] = raw; slices.Contains([]string{"null", `""`, "{}"}, string(raw)) {
			delete(m, name)
		}
	})
	return err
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
