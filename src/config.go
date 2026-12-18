package src

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Anong0u0/aise/src/startup"
)

type askConfig startup.Ask

const defaultAskDays = 14

func (a askConfig) days() int {
	if a.Days == nil {
		return defaultAskDays
	}
	return max(0, *a.Days)
}

type config startup.Config[keymap, askConfig]

func configPath(home string) string { return startup.ConfigPath(home) }

func readConfig(home string) (config, error) {
	var c config
	err := startup.ReadConfig(home, &c)
	return c, err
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
