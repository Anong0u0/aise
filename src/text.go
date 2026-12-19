package src

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

func shortPath(p string) string {
	home, _ := os.UserHomeDir()
	if p == home || strings.HasPrefix(p, home+string(filepath.Separator)) {
		return "~" + p[len(home):]
	}
	return p
}

// shorten 太長就從前面截掉
func shorten(path string, n int) string {
	r := []rune(path)
	for len(r) > 8 && cells(string(r)) > n {
		r = r[1:]
		r[0] = '…'
	}
	return string(r)
}

// 和 Bubble Tea 算欄寬的方式相同，兩邊不一致畫面就會歪掉
var narrow = runewidth.Condition{StrictEmojiNeutral: true}

func width(r rune) int {
	switch {
	case r < 0x20, r >= 0x7f && r < 0xa0:
		return 0
	case r < 0x7f:
		return 1
	case r >= 0x4e00 && r <= 0x9fff:
		return 2
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf):
		return 0
	}
	return narrow.RuneWidth(r)
}

func cells(s string) int {
	n := 0
	for _, r := range s {
		n += width(r)
	}
	return n
}

// plain 拿掉終端機畫不出來或寬度不一定的字元，換行留著。
func plain(s string) string { return displayText(s, false) }

func oneLine(s string) string { return displayText(s, true) }

// [文字](網址) 和 ![文字](網址) 只保留文字。長段程式碼裡的中括號也只掃一次。
func linkLabels(s string) string {
	if !strings.Contains(s, "](") {
		return s
	}
	var b strings.Builder
	from := 0
	for at := 0; at < len(s); {
		open := strings.IndexByte(s[at:], '[')
		if open < 0 {
			break
		}
		open += at
		close := strings.IndexByte(s[open+1:], ']')
		if close < 0 {
			break
		}
		close += open + 1
		at = close + 1
		if at == len(s) || s[at] != '(' {
			continue
		}
		end := strings.IndexByte(s[at:], ')')
		if end < 0 {
			break
		}
		b.WriteString(strings.TrimSuffix(s[from:open], "!"))
		b.WriteString(s[open+1 : close])
		at += end + 1
		from = at
	}
	if from == 0 {
		return s
	}
	b.WriteString(s[from:])
	return b.String()
}

// 只有真的要轉換時才複製，直接寫入兩次轉換之間的整段原文。
func displayText(s string, single bool) string {
	var b strings.Builder
	from, space := 0, single
	for i := 0; i < len(s); {
		if c := s[i]; c > ' ' && c < 0x7f {
			i++
			space = false
			continue
		} else if c == ' ' && !space || !single && c == '\n' {
			i++
			space = single
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		if r >= 0x4e00 && r <= 0x9fff || r >= 0xff01 && r <= 0xff60 || r >= 0x3001 && r <= 0x303f {
			i += n
			space = false
			continue
		}
		out := r
		switch {
		case r == '\t' || r == '\r' || r == '\u2028' || r == '\u2029':
			out = ' '
		case r != '\n' && r != ' ' && (!unicode.IsGraphic(r) || r >= 0xfe00 && r <= 0xfe0f || r >= 0x1f3fb && r <= 0x1f3ff):
			out = -1
		}
		if single && out >= 0 {
			if out == ' ' || out == '\n' || out > 0x7f && unicode.IsSpace(out) {
				out = ' '
				if space {
					out = -1
				}
				space = true
			} else {
				space = false
			}
		}
		if out != r || r == utf8.RuneError && n == 1 {
			if b.Cap() == 0 {
				b.Grow(len(s))
			}
			b.WriteString(s[from:i])
			if out >= 0 {
				b.WriteRune(out)
			}
			from = i + n
		}
		i += n
	}
	if from > 0 {
		b.WriteString(s[from:])
		s = b.String()
	}
	if single {
		return strings.TrimSuffix(s, " ")
	}
	return s
}

// trim 截到 n 格，放不下就以 … 結尾
func trim(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) <= n {
		return s
	}
	used, keep := 0, 0 // keep：留下 … 的位置時，最多能留到哪
	for i, r := range s {
		k := width(r)
		if used+k > n {
			return s[:keep] + "…"
		}
		used += k
		if used < n {
			keep = i + utf8.RuneLen(r)
		}
	}
	return s
}

// tail 留最後 n 格，放不下就以 … 開頭
func tail(s string, n int) string {
	over := cells(s) - n
	if over <= 0 {
		return s
	}
	for i, r := range s {
		if over < 0 && width(r) > 0 {
			return "…" + s[i:]
		}
		over -= width(r)
	}
	return trim("…", n)
}

func padRight(s string, n int) string {
	s = trim(s, n)
	return s + strings.Repeat(" ", max(0, n-cells(s)))
}

func padLeft(s string, n int) string {
	s = trim(s, n)
	return strings.Repeat(" ", max(0, n-cells(s))) + s
}

// ink 是墨色的名字，畫的時候才換成當下天光的顏色，所以排好的文字不必因為天色變了而重排
type ink uint8

const (
	inkTool ink = iota // 用 run.color
	inkMain
	inkBody
	inkDim
	inkFaint
	inkCode
	inkAsk
	inkAlive
	inkTitle
	inkRule
	inkName
	inkLine
	inkNode
	inkHit   // 搜尋到的字，反白
	inkSaid  // 更早說過的，越早越淡，共四階
	inkCount = inkSaid + 4
)

type run struct {
	text  string
	ink   ink
	bold  bool
	color rgb
	key   string // 點下去等於按這個鍵
	chip  bool   // 選中的選項或分頁，鋪一塊底色
	tag   int    // 這是第幾句的開頭，-1 是它的回覆；搜尋要捲過去時用
	mute  bool   // 排版用的，複製時不要
	cont  glue   // 折行折出來的，複製時接回上一行
}

type glue uint8

const (
	joined glue = iota + 1 // 直接接
	spaced                 // 中間有一格空白
)

type line []run

func (l line) cells() int {
	n := 0
	for _, r := range l {
		n += cells(r.text)
	}
	return n
}

const closers = "。，、；：！？）」』】),.;:!?]"

func isCloser(s string) bool {
	_, n := utf8.DecodeRuneInString(s)
	return n == len(s) && strings.Contains(closers, s)
}

// wrap 依欄寬折行。英數字串不拆開；標點不放行首，和前一個字一起換行
func wrap(src line, w int) []line {
	type token struct{ run, from, to, cells int }
	text := func(t token) string { return src[t.run].text[t.from:t.to] }
	var out []line
	var local [48]token
	cur := local[:0]
	var next glue
	used := 0
	flush := func(ts []token) {
		var l line
		if len(ts) != 0 {
			l = make(line, 0, ts[len(ts)-1].run-ts[0].run+1)
		}
		for i, t := range ts {
			if i > 0 && ts[i-1].run == t.run && ts[i-1].to == t.from { // 連著的併回同一段
				last := &l[len(l)-1]
				last.text = src[t.run].text[t.from-len(last.text) : t.to]
				continue
			}
			r := src[t.run]
			r.text = text(t)
			l = append(l, r)
		}
		if len(l) > 0 {
			l[0].cont = next
		}
		out = append(out, l)
	}
	add := func(t token) {
		if used+t.cells > w {
			s := text(t)
			carry := 0
			if isCloser(s) {
				j := 1
				for j < len(cur) && isCloser(text(cur[len(cur)-j])) {
					j++
				}
				size := t.cells
				for _, c := range cur[max(0, len(cur)-j):] {
					size += c.cells
				}
				if j < len(cur) && size <= w {
					carry = j
				}
			}
			flush(cur[:len(cur)-carry])
			next = joined
			copy(cur, cur[len(cur)-carry:])
			cur = cur[:carry]
			used = 0
			for _, c := range cur {
				used += c.cells
			}
			if s == " " {
				next = spaced
				return
			}
		}
		cur = append(cur, t)
		used += t.cells
	}
	for i, r := range src {
		for at := 0; at < len(r.text); {
			end := at
			for end < len(r.text) && r.text[end] > ' ' && r.text[end] < 0x7f {
				end++
			}
			if n := end - at; n > 0 {
				if n <= w {
					add(token{i, at, end, n})
				} else {
					for ; at < end; at++ {
						add(token{i, at, at + 1, 1})
					}
				}
				at = end
				continue
			}
			c, n := utf8.DecodeRuneInString(r.text[at:])
			add(token{i, at, at + n, width(c)})
			at += n
		}
	}
	if len(cur) > 0 {
		flush(cur)
	}
	return out
}

// cut 最多留 n 行，放不下的併進最後一行、以 … 結尾
func cut(ls []line, n, w int) []line {
	if len(ls) <= n {
		return ls
	}
	var rest, last line
	for i, l := range ls[n-1:] {
		for _, r := range l {
			if i > 0 {
				if r.cont == spaced {
					rest = append(rest, run{text: " "})
				}
				r.cont = 0 // 併進同一行，不再是折出來的
			}
			rest = append(rest, r)
		}
	}
	for used := 0; len(rest) > 0; rest = rest[1:] {
		r := rest[0]
		if k := cells(r.text); used+k+min(1, len(rest)-1) <= w {
			last, used = append(last, r), used+k
			continue
		}
		r.text = trim(r.text+"…", w-used)
		last = append(last, r)
		break
	}
	return append(slices.Clone(ls[:n-1]), last)
}

// pattern 到用的時候才編譯，開 aise 時不用等
func pattern(src string) func() *regexp.Regexp {
	return sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(src) })
}

var (
	linkRe    = pattern(`^!?\[([^\]]+)\]\([^)]+\)`)
	hrRe      = pattern(`^\s*([-*_]\s*){3,}$`)
	headRe    = pattern(`^#+\s+(.*)`)
	bulletRe  = pattern(`^(\s*)(?:[-*]|(\d+\.))\s+(.*)`)
	dividerRe = pattern(`^:?-+:?$`)
	edgeRe    = pattern(`^\s*\||\|\s*$`)
)

var (
	askRe = pattern(`[嗎吗呢][?？]|[?？][」』"”）)*]*\s*$`)
	urlRe = pattern("^https?://[^\\s)）\\]】」』\"'，。！？；;<>]+")
	// 五語（EN / 繁 / 簡 / JP / KR）高頻無問號確認句
	cueRe = pattern(strings.Join([]string{
		// 中文（繁簡通用）
		`(由|等|要|[請请])你([來来])?([決决]定|定|[選选]|[確确][認认]|回|填|看[過过]|勾|[點点][頭头]|授[權权])`,
		`(^|[：:、]\s*|\s)要不要([^，,]*[。：:]?$|.*(你[決决]定|由你))`,
		`你[決决]定[。：:]?$|替你[決决]定`,
		`回(我|一句)`,
		`你([選选]|[確确][認认]|看|[決决]定|填|[測测]|[試试])[^，,]{0,24}([後后]|好|完)[，,]?\s*我`,
		`你[說说](一[聲声]|好|完)?[^，,。了]{0,10}[，,]?\s*我(再|立刻|[馬马]上|就[^沒没了]*$)|要我.{1,40}[嗎吗]`,
	}, "|"))
	enCueRe = pattern(
		`(?i:\b(your call|up to you|waiting (for|on) you|please (confirm|choose|pick|select|approve|specify|advise|reply|paste|share|provide)|confirm (before|how|which|whether|if you)|pick (one|an option)|choose (one|an option|between))\b|(^|[!,;:]\s*)(please\s+)?reply with\b)`,
	)
	otherCueRe = pattern(strings.Join([]string{
		// 日文（句號疑問與等待回覆）
		`(でしょうか|ですか|ますか|ましょうか)[。.]?$`,
		`(指示|確認|返信|返答|回答)をお待ち(して)?います`,
		`どちらに(しますか|されますか|しましょうか)`,
		// 韓文（疑問與等待回覆）
		`(진행|계속|적용|수정|삭제|배포|시작)(할까요|하시겠어요|하시겠습니까|해도\s*될까요)[.。]?$`,
		`(어느|어떤)\s*(것|방식|옵션).{0,12}(할까요|선택|원하시)`,
		`(응답|확인|결정|답변)을?\s*기다리`,
	}, "|"))
	// 軟提示（配合 offerRe 排除「有需要再說」類客套，中日韓與英文分開過濾避免互相誤殺）
	cjkSoftCueRe = pattern(strings.Join([]string{
		`告[訴诉]我|跟我[說说]`,
		`([貼贴]|[傳传]|[發发]|提供|[給给])[給给]?我[，,。]?(我(立刻|就|再)|$)`,
		`(ご確認|お選び|お知らせ|ご指示|ご判断|ご回答|教えて|貼って|共有して)(ください|下さい|いただけますか|願います)[。.]?$`,
		`(확인|선택|결정|알려|말씀|공유|붙여넣어|답변)해?\s*주(세요|십시오|시겠어요|시면)[.。]?$`,
	}, "|"))
	cjkOfferRe = pattern(strings.Join([]string{
		`的[話话]|如果|如需|若你|(之[後后]|以[後后])有.{0,12}再|要[^，,。]{0,20}(再|，)?(跟我[說说]|告[訴诉]我|[說说]一[聲声])|需要我.*再告[訴诉]我|[隨随][時时]|告[訴诉]我的`,
		`必要(があれば|でしたら|な場合|に応じて)|あれば.*(お知らせ|お申し付け|教えて|言って)|いつでも`,
		`(필요하시면|원하시면|있으시면|언제든).{0,16}(말씀|알려)`,
	}, "|"))
	enSoftCueRe = pattern(`(?i:\blet me know (which|whether|what|how|when|once)\b)`)
	enOfferRe   = pattern(`(?i:\bif\b|\bwhenever\b|\banytime\b|\bfeel free\b)`)
	greetRe     = pattern(strings.Join([]string{
		`^((你)?(今天|今日|接[著着]|接下[來来]).{0,14}(想|需要|要)?(我)?([幫帮]你|[幫帮]忙)?|(你)?(想|需要|要)?我([幫帮]你|[幫帮]忙))([處处]理|做|[幫帮])[點点些]?(什[麼么]|啥)(呢)?[？?]$`,
		`(有|[還还]有)什[麼么].{0,8}([幫帮]|[協协]助)`,
		`(?i:(^|[.!] )(what|how) (would you like|can i|do you want|shall we) (me )?(to )?((help|assist)( you)?( with)?|work on|tackle|start with|do( in [^?]+)?)( today| next)?\?$)`,
		`(?i:(^|[.!] )(is there )?(anything|something) else (i can |you('d| would) like|to )[^.]*\?$)`,
		`(?i:(^|[.!] )(need|want) (anything else|any(thing| more) help)[^.]*\?$)`,
		`(他|ほか)に((何|なに)か)?(お手伝い|ご質問|でき|必要|気にな).{0,16}[か？?。]?$`,
		`(何|なに)か(お手伝い|ご質問|ご用|サポート).{0,16}(ありますか|でしょうか|ですか)[？?。]?$`,
		`(더 |다른 |추가로 )?(도와드릴|필요하신|궁금하신|물어보실).{0,14}(있을까요|있으신가요|있나요|있으세요|있습니까)[?？.]?$`,
		`(무엇을|뭘) 도와드릴까요[?？.]?$`,
	}, "|"))
	itemRe    = pattern(`^\s*([-*•]|\d+[.)])\s+`)
	hidePunct = strings.NewReplacer("?", "\ue000", "？", "\ue001", "。", "\ue002", "!", "\ue003", "！", "\ue004", ";", "\ue005", "；", "\ue006", ".", "\ue007")
	showPunct = strings.NewReplacer("\ue000", "?", "\ue001", "？", "\ue002", "。", "\ue003", "!", "\ue004", "！", "\ue005", ";", "\ue006", "；", "\ue007", ".")
)

type askRules struct {
	plan   string
	key    int64
	add    []*regexp.Regexp
	ignore []*regexp.Regexp
	bad    []string
}

func compileAskRules(cfg askConfig) *askRules {
	r := &askRules{plan: tr("計畫等你同意", "The plan needs your approval")}
	data, _ := json.Marshal([]any{r.plan, cfg.Add, cfg.Ignore})
	hash := sha256.Sum256(data)
	r.key = int64(binary.LittleEndian.Uint64(hash[:]))
	compile := func(src []string, dst *[]*regexp.Regexp) {
		for _, s := range src {
			if strings.TrimSpace(s) == "" {
				continue
			}
			re, err := regexp.Compile(s)
			if err != nil {
				r.bad = append(r.bad, s)
				continue
			}
			*dst = append(*dst, re)
		}
	}
	compile(cfg.Add, &r.add)
	compile(cfg.Ignore, &r.ignore)
	return r
}

func matchAny(res []*regexp.Regexp, a, b string) bool {
	for _, re := range res {
		if re.MatchString(a) || a != b && re.MatchString(b) {
			return true
		}
	}
	return false
}

// maskQuoted 遮住引號、程式碼與網址裡的標點，網址尾端的句末標點留著
func maskQuoted(m string) string {
	tail := ""
	if strings.HasPrefix(m, "http://") || strings.HasPrefix(m, "https://") {
		trimmed := strings.TrimRight(m, "?.!,;")
		tail, m = m[len(trimmed):], trimmed
	}
	return hidePunct.Replace(m) + tail
}

// 引號、行內程式和 Markdown 連結都是成對的固定分隔符。先遮標點再切句，
// 套用規則時把整段引文換成空引號。網址只在真的遇到 http 時才需要比對。
func replaceQuoted(s string, mask bool) string {
	var b strings.Builder
	from := 0
	var open [5]bool
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		start := i
		i += size
		var end string
		var kind int
		switch r {
		case '`':
			end, kind = "`", 0
		case '「':
			end, kind = "」", 1
		case '『':
			end, kind = "』", 2
		case '“':
			end, kind = "”", 3
		case ']':
			if !strings.HasPrefix(s[i:], "(") {
				continue
			}
			i++
			end, kind = ")", 4
		case 'h':
			if !strings.HasPrefix(s[i:], "ttp") {
				continue
			}
			loc := urlRe().FindStringIndex(s[start:])
			if loc == nil {
				continue
			}
			i = start + loc[1]
		default:
			continue
		}
		if end != "" {
			if open[kind] {
				continue
			}
			n := strings.Index(s[i:], end)
			if n < 0 {
				open[kind] = true
				continue
			}
			i += n + len(end)
		}
		out := "「」"
		if mask {
			out = maskQuoted(s[start:i])
			if out == s[start:i] {
				continue
			}
		}
		if b.Cap() == 0 {
			b.Grow(len(s))
		}
		b.WriteString(s[from:start])
		b.WriteString(out)
		from = i
	}
	if from == 0 {
		return s
	}
	b.WriteString(s[from:])
	return b.String()
}

// splitSentences 依中日韓句末標點或英文「. 」切句
func splitSentences(l string) []string {
	var out []string
	start := 0
	for i := 0; i < len(l); {
		r, n := utf8.DecodeRuneInString(l[i:])
		end := i + n
		split := sentenceEnd(r)
		if !split && r == '.' {
			// 跳過緊接在句點後的閉合引號／括號，後面若是空白或行尾就斷句
			j := end
			for j < len(l) {
				cr, cn := utf8.DecodeRuneInString(l[j:])
				if !strings.ContainsRune("」』”）\"'*`)", cr) {
					break
				}
				j += cn
			}
			if j == len(l) || l[j] == ' ' || l[j] == '\t' {
				end, split = j, true
			}
		}
		if split {
			for end < len(l) {
				cr, cn := utf8.DecodeRuneInString(l[end:])
				if !sentenceEnd(cr) && !strings.ContainsRune("」』”）\"'*`)", cr) {
					break
				}
				end += cn
			}
			if s := strings.TrimSpace(l[start:end]); s != "" {
				out = append(out, s)
			}
			start, i = end, end
			continue
		}
		i = end
	}
	if s := strings.TrimSpace(l[start:]); s != "" {
		out = append(out, s)
	}
	return out
}

func sentenceEnd(r rune) bool {
	switch r {
	case '。', '！', '？', '!', '?', '；', ';':
		return true
	}
	return false
}

func question(reply string) string { return (*askRules)(nil).question(reply) }

// 使用者自己的規則看結尾幾行。要你做的事常寫在前面，後面再補幾行說明；內建規則是給所有人用的，只看最後兩三行
const askLines = 8

// closing 是回覆的結尾，最多 n 行。程式碼、表格、標題、引用不算
func closing(reply string, n int) []string {
	fence := false
	ls := make([]string, 0, n)
	for l := range strings.SplitSeq(reply, "\n") {
		trimmed := strings.TrimSpace(l)
		if strings.HasPrefix(trimmed, "```") {
			fence = !fence
		} else if !fence && trimmed != "" {
			switch strings.TrimLeft(l, " \t\r\n\f")[0] {
			case '|', '#', '>':
				continue
			}
			if len(ls) == n {
				ls = ls[:copy(ls, ls[1:])]
			}
			ls = append(ls, l)
		}
	}
	return ls
}

// 英文句型都有一個固定的字後接半形空白。略過夾著 API 名稱和路徑的非英文句子。
func englishCandidate(s string) bool {
	for i := strings.IndexByte(s, ' '); i >= 0; {
		ends := func(w string) bool { return i >= len(w) && strings.EqualFold(s[i-len(w):i], w) }
		if i >= 2 {
			switch s[i-1] | 32 {
			case 'r':
				if ends("your") {
					return true
				}
			case 'p':
				if ends("up") {
					return true
				}
			case 'g':
				if ends("waiting") {
					return true
				}
			case 'e':
				if ends("please") || ends("choose") {
					return true
				}
			case 'm':
				if ends("confirm") {
					return true
				}
			case 'k':
				if ends("pick") {
					return true
				}
			case 'y':
				if ends("reply") {
					return true
				}
			case 't':
				if ends("let") {
					return true
				}
			}
		}
		n := strings.IndexByte(s[i+1:], ' ')
		if n < 0 {
			break
		}
		i += 1 + n
	}
	// Unicode 簡單摺疊的長 s 和 Kelvin 符號會對應到 ASCII。
	return strings.Contains(s, "ſ") || strings.Contains(s, "K")
}

// 先看各組規則必有的字，再跑完整的比對。英文各句一律有空格。
func cue(s string) bool {
	if (strings.Contains(s, "你") || strings.Contains(s, "要不") || strings.Contains(s, "要我") || strings.Contains(s, "回我") || strings.Contains(s, "回一句")) && cueRe().MatchString(s) {
		return true
	}
	if englishCandidate(s) && (enCueRe().MatchString(s) || enSoftCueRe().MatchString(s) && !enOfferRe().MatchString(s)) {
		return true
	}
	// 日文和韓文句型都含平假名或韓文字。
	jk := strings.IndexFunc(s, func(r rune) bool {
		return r >= 0x3040 && r <= 0x309f || r >= 0xac00 && r <= 0xd7af
	}) >= 0
	return jk && otherCueRe().MatchString(s) ||
		(jk || strings.Contains(s, "我")) && cjkSoftCueRe().MatchString(s) && !cjkOfferRe().MatchString(s)
}

func hasQuote(s string) bool {
	return strings.Contains(s, "`") || strings.Contains(s, "「") || strings.Contains(s, "『") ||
		strings.Contains(s, "“") || strings.Contains(s, "](") || strings.Contains(s, "http")
}

// question 找它最後在問你的那一句，沒有就是空字串
func (r *askRules) question(reply string) string {
	n, own := 3, r != nil && len(r.add) > 0
	if own {
		n = askLines
	}
	ls := closing(reply, n)
	if len(ls) > 0 && strings.TrimSpace(ls[len(ls)-1]) == "</proposed_plan>" { // codex 計畫模式寫完計畫會停下來
		if r == nil {
			return tr("計畫等你同意", "The plan needs your approval")
		}
		if matchAny(r.ignore, "</proposed_plan>", r.plan) {
			return ""
		}
		return r.plan
	}
	for k := range ls {
		l := ls[len(ls)-1-k]
		if loc := itemRe().FindStringIndex(l); loc != nil {
			l = l[loc[1]:]
		}
		l = strings.TrimSpace(l)
		quoted := hasQuote(l)
		if quoted {
			l = replaceQuoted(l, true)
		}
		asked, hinted := "", ""
		for _, s := range splitSentences(l) {
			ask := k < 3 && (strings.Contains(s, "?") || strings.Contains(s, "？")) && askRe().MatchString(s)
			if !ask && (k >= 2 && !own || asked != "") {
				continue
			}
			shown := s
			if strings.Contains(s, "\xee\x80") {
				shown = showPunct.Replace(s)
			}
			bare := shown
			if quoted && hasQuote(shown) {
				bare = replaceQuoted(shown, false)
			}
			if strings.Contains(bare, "**") || strings.Contains(bare, "`") {
				bare = strings.TrimSpace(emphasis.Replace(bare))
			}
			if !ask && (k >= 2 || !cue(bare)) && (r == nil || !matchAny(r.add, shown, bare)) {
				continue
			}
			if greetRe().MatchString(bare) || r != nil && matchAny(r.ignore, shown, bare) {
				continue
			}
			if ask {
				asked = shown
			} else {
				hinted = shown
			}
		}
		if asked == "" {
			asked = hinted
		}
		if asked != "" {
			return asked
		}
	}
	return ""
}
