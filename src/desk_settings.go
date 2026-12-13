package src

import (
	"cmp"
	"slices"
	"strings"
)

// action 是可以換按鍵的動作。key 是預設的鍵，程式裡一律用它代表這個動作
type action struct{ name, key, zh, en string }

var actions = []action{
	{"find", "/", "找", "Find"},
	{"chart", "tab", "作息圖", "Timeline"},
	{"only", "v", "作息圖只看選中那段", "Timeline of this session only"},
	{"project", "p", "依專案、依時間", "By project, by time"},
	{"tool", "t", "換一家工具", "Switch tool"},
	{"unnamed", "u", "列出未命名的", "List unnamed sessions"},
	{"auto", "a", "列出自動化的", "List automated sessions"},
	{"reload", "r", "重讀", "Reload"},
	{"previous", "[", "上一組", "Previous group"},
	{"next", "]", "下一組", "Next group"},
	{"name", "n", "命名", "Name"},
	{"copyID", "i", "查看並複製 ID", "Show and copy session ID"},
	{"unname", "d", "拿掉名字", "Remove the name"},
	{"delete", "D", "永久刪除", "Delete for good"},
	{"ignore", "I", "忽略", "Ignore"},
	{"help", "?", "全部按鍵", "All keys"},
	{"quit", "q", "離開", "Quit"},
}

type keymap map[string]string

func (k keymap) of(a action) string { return cmp.Or(k[a.name], a.key) }

// means 是按下 pressed 等於按哪個預設的鍵。預設的鍵換掉之後，原本那個就沒作用
func (k keymap) means(pressed string) string {
	for _, a := range actions {
		if k.of(a) == pressed {
			return a.key
		}
	}
	if slices.ContainsFunc(actions, func(a action) bool { return a.key == pressed }) {
		return ""
	}
	return pressed
}

func keyName(key string) string {
	if name, ok := map[string]string{"tab": "Tab", "space": tr("空白", "Space"), "backspace": "Backspace", "delete": "Delete", "insert": "Insert"}[key]; ok {
		return name
	}
	mods := ""
	for _, m := range [][2]string{{"ctrl+", "Ctrl+"}, {"alt+", "Alt+"}, {"shift+", "Shift+"}} {
		if rest, ok := strings.CutPrefix(key, m[0]); ok && rest != "" {
			mods, key = mods+m[1], rest
		}
	}
	if mods != "" && key != "tab" {
		return mods + strings.ToUpper(key)
	}
	if mods != "" {
		return mods + "Tab"
	}
	if len(key) > 1 && key[0] == 'f' {
		return strings.ToUpper(key)
	}
	return key
}

// label 是預設鍵 key 現在要寫成什麼；兩個鍵用空白隔開。不能改的照寫
func (d *desk) label(key string) string {
	words := strings.Fields(key)
	for i, w := range words {
		at := slices.IndexFunc(actions, func(a action) bool { return a.key == w || keyName(a.key) == w })
		if at < 0 {
			return key
		}
		words[i] = keyName(d.hub.conf.Keys.of(actions[at]))
	}
	return strings.Join(words, " ")
}
