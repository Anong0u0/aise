package src

import (
	"slices"
	"strings"
	"unicode/utf8"
)

var emphasis = strings.NewReplacer("**", "", "`", "")

// inline 處理一行裡的粗體、程式碼、連結；ask 是它在問你的那句，整句標出來
func inline(s string, base ink, ask string) line {
	if before, after, ok := strings.Cut(s, ask); ok && ask != "" {
		if strings.Count(before, "**")%2 == 1 {
			before, after = strings.ReplaceAll(before, "**", ""), strings.Replace(after, "**", "", 1)
		}
		return slices.Concat(inline(before, base, ""), line{{text: emphasis.Replace(ask), ink: inkAsk, bold: true}}, inline(after, base, ""))
	}
	var out line
	between := func(s, open, end string) (string, int) { // 回傳中間的字，和到結尾共幾個位元組
		if !strings.HasPrefix(s, open) || len(s) <= len(open) {
			return "", 0
		}
		_, n := utf8.DecodeRuneInString(s[len(open):])
		i := strings.Index(s[len(open)+n:], end)
		if i < 0 {
			return "", 0
		}
		i += len(open) + n
		return s[len(open):i], i + len(end)
	}
	for len(s) > 0 {
		if t, n := between(s, "**", "**"); n > 0 {
			out = append(out, run{text: strings.ReplaceAll(t, "`", ""), ink: inkMain, bold: true})
			s = s[n:]
			continue
		}
		if t, n := between(s, "`", "`"); n > 0 && t[0] != '`' {
			out = append(out, run{text: t, ink: inkCode})
			s = s[n:]
			continue
		}
		if m := linkRe().FindStringSubmatchIndex(s); m != nil && m[0] == 0 {
			out = append(out, run{text: s[m[2]:m[3]], ink: base})
			s = s[m[1]:]
			continue
		}
		n := strings.IndexAny(s, "*`[")
		if n < 0 {
			n = len(s)
		}
		n = max(n, 1)
		out = append(out, run{text: s[:n], ink: base})
		s = s[n:]
	}
	return out
}

func tableRow(s string) []string {
	var out []string
	s = edgeRe().ReplaceAllString(s, "")
	from := 0
	for i := range len(s) {
		if s[i] == '|' && (i == 0 || s[i-1] != '\\') {
			out = append(out, strings.TrimSpace(s[from:i]))
			from = i + 1
		}
	}
	return append(out, strings.TrimSpace(s[from:]))
}

// table 放得下就對齊成表格，放不下改成一列一列的「欄名：值」
func table(src []string, w int, hits [][]rune) []line {
	var rows [][]string
	columns := 0
	for _, s := range src {
		r := tableRow(s)
		rows, columns = append(rows, r), max(columns, len(r))
	}
	head := len(rows) > 1 && !slices.ContainsFunc(rows[1], func(c string) bool { return !dividerRe().MatchString(c) })
	if head {
		rows = slices.Delete(rows, 1, 2)
	}
	widths, total := make([]int, columns), 3*(columns-1)
	for i := range rows {
		for len(rows[i]) < columns {
			rows[i] = append(rows[i], "")
		}
		for j, c := range rows[i] {
			widths[j] = max(widths[j], inline(c, inkBody, "").cells())
		}
	}
	for _, n := range widths {
		total += n
	}
	for total > w {
		j := slices.Index(widths, slices.Max(widths))
		if widths[j] <= 12 {
			break
		}
		widths[j]--
		total--
	}
	var out []line
	if total <= w {
		for k, r := range rows {
			base := inkBody
			if head && k == 0 {
				base = inkDim
			}
			parts, tall := make([][]line, columns), 1
			for j, c := range r {
				parts[j] = wrap(highlight(inline(c, base, ""), hits), widths[j])
				tall = max(tall, len(parts[j]))
			}
			for i := range tall {
				var l line
				for j, p := range parts {
					var runs line
					if i < len(p) {
						runs = p[i]
					}
					for _, r := range runs {
						r.cont = 0
						l = append(l, r)
					}
					if j < columns-1 {
						l = append(l, run{text: strings.Repeat(" ", max(1, widths[j]+3-runs.cells())), ink: inkBody})
					}
				}
				out = append(out, l)
			}
		}
		return out
	}
	first := 0
	if head {
		first = 1
	}
	for _, r := range rows[first:] {
		for j, c := range r {
			if c == "" {
				continue
			}
			base, indent := inkMain, ""
			var name line
			if j > 0 {
				base, indent = inkBody, "  "
				if head && rows[0][j] != "" {
					name = line{{text: rows[0][j] + "：", ink: inkDim}}
				}
			}
			for _, l := range wrap(highlight(append(name, inline(c, base, "")...), hits), w-2) {
				out = append(out, append(line{{text: indent, ink: inkBody}}, l...))
			}
		}
	}
	return out
}

// markdown 排好它的回覆。airy 是每一條之間空一列
func markdown(s string, w int, ask string, airy bool, hits [][]rune) []line {
	var out []line
	gap := func(l line) {
		if len(out) > 0 && out[len(out)-1].cells() > 0 {
			out = append(out, l)
		}
	}
	fence := false
	src := strings.Split(strings.Trim(s, "\n"), "\n")
	for i := 0; i < len(src); i++ {
		l := src[i]
		body := strings.TrimSpace(l)
		if airy && !fence && body != "" {
			gap(line{{mute: true}}) // 原文沒有的空列，複製時不要
		}
		switch {
		case strings.HasPrefix(body, "```"):
			fence = !fence
		case body == "":
			gap(nil)
		case fence:
			out = append(out, wrap(highlight(line{{text: "  ", mute: true}, {text: l, ink: inkCode}}, hits), w)...)
		case body[0] == '|':
			from := i
			for i+1 < len(src) && strings.HasPrefix(strings.TrimSpace(src[i+1]), "|") {
				i++
			}
			out = append(out, table(src[from:i+1], w, hits)...)
		case hrRe().MatchString(l):
		default:
			if m := headRe().FindStringSubmatch(l); m != nil {
				gap(nil)
				out = append(out, wrap(highlight(line{{text: strings.ReplaceAll(m[1], "**", ""), ink: inkMain, bold: true}}, hits), w)...)
			} else if m := bulletRe().FindStringSubmatch(l); m != nil {
				mark := "• "
				if m[2] != "" {
					mark = m[2] + " "
				}
				lead := strings.Repeat(" ", min(utf8.RuneCountInString(m[1]), 4))
				for k, x := range wrap(highlight(inline(m[3], inkBody, ask), hits), w-len(lead)-utf8.RuneCountInString(mark)) {
					if k == 1 {
						mark = strings.Repeat(" ", utf8.RuneCountInString(mark))
					}
					out = append(out, append(line{{text: lead + mark, ink: inkDim}}, x...))
				}
			} else {
				out = append(out, wrap(highlight(inline(l, inkBody, ask), hits), w)...)
			}
		}
	}
	for len(out) > 0 && len(out[len(out)-1]) == 0 {
		out = out[:len(out)-1]
	}
	return out
}
