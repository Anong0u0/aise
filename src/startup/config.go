package startup

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

type Ask struct {
	Days   *int     `json:"days,omitempty"` // nil 是預設，0 是不限
	Add    []string `json:"add,omitempty"`
	Ignore []string `json:"ignore,omitempty"`
}

// Config 是 ~/.config/aise/config.json，各項的意思見 usage
type Config[Keys, Rules any] struct {
	Lang    string              `json:"lang"`
	Resume  map[string][]string `json:"resume"`
	Folders map[string][]string `json:"folders"`
	Title   string              `json:"title"`
	Sky     string              `json:"sky"`
	Focus   string              `json:"focus"`
	Keys    Keys                `json:"keys"`
	Hints   *[]string           `json:"hints"` // nil 是預設，[] 是全部隱藏
	Ask     Rules               `json:"ask"`
}

func ConfigPath(home string) string { return filepath.Join(home, ".config/aise/config.json") }

func ReadConfig(home string, c any) error {
	path := ConfigPath(home)
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil {
		err = json.Unmarshal(b, c)
	}
	if err != nil {
		return errors.New(path + ": " + err.Error())
	}
	return nil
}
