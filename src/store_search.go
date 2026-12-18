package src

import (
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
)

// lowerVariants 反查哪些字元經 ToLower 會變成這個字元，和 EqualFold 的規則不同
var lowerVariants = sync.OnceValue(func() map[rune][]string {
	variants := make(map[rune][]string)
	for _, span := range unicode.CaseRanges {
		for r := rune(span.Lo); r <= rune(span.Hi); r++ {
			if lower := unicode.ToLower(r); lower != r {
				variants[lower] = append(variants[lower], string(r))
			}
		}
	}
	return variants
})

type searchTerm struct {
	text          string
	replacement   bool
	anchors       []string
	before, after []rune
}

func searchTerms(query string) []searchTerm {
	words := strings.Fields(strings.ToLower(query))
	terms := make([]searchTerm, 0, len(words))
	for _, word := range words {
		rs := []rune(word)
		variants := lowerVariants()
		// 優先用不受大小寫影響的連續字元定位；純英文用大小寫候選最少的一個字元。
		start, length, run, least := 0, 0, 0, 0
		for i, r := range rs {
			if len(variants[r]) == 0 {
				run++
				if run > length {
					start, length = i-run+1, run
				}
			} else {
				run = 0
				if len(variants[r]) < len(variants[rs[least]]) {
					least = i
				}
			}
		}
		if length == 0 {
			start, length = least, 1
		}
		anchor := string(rs[start : start+length])
		anchors := []string{anchor}
		if length == 1 {
			anchors = append(anchors, variants[rs[start]]...)
		}
		terms = append(terms, searchTerm{text: word, anchors: anchors, before: rs[:start], after: rs[start+length:], replacement: strings.ContainsRune(word, utf8.RuneError)})
	}
	return terms
}

func (t *searchTerm) around(left, right string) bool {
	for i := len(t.before) - 1; i >= 0; i-- {
		r, n := utf8.DecodeLastRuneInString(left)
		if n == 0 || unicode.ToLower(r) != t.before[i] {
			return false
		}
		left = left[:len(left)-n]
	}
	for _, want := range t.after {
		r, n := utf8.DecodeRuneInString(right)
		if n == 0 || unicode.ToLower(r) != want {
			return false
		}
		right = right[n:]
	}
	return true
}

func (t *searchTerm) contains(s string) bool {
	if t.replacement {
		return strings.Contains(strings.ToLower(s), t.text)
	}
	if len(t.before)+len(t.after) == 0 {
		for _, anchor := range t.anchors {
			if strings.Contains(s, anchor) {
				return true
			}
		}
		return false
	}
	budget := len(s)
	for _, anchor := range t.anchors {
		_, step := utf8.DecodeRuneInString(anchor)
		for off := 0; off < len(s); {
			pos := strings.Index(s[off:], anchor)
			if pos < 0 {
				break
			}
			pos += off
			// 重複字元會產生大量重疊候選；比對成本達到整欄長度時，改一次轉換整欄。
			budget -= len(t.before) + len(t.after)
			if budget < 0 {
				return strings.Contains(strings.ToLower(s), t.text)
			}
			if t.around(s[:pos], s[pos+len(anchor):]) {
				return true
			}
			off = pos + step // 可能重疊，例如「111A」內的「11a」。
		}
	}
	return false
}

func (d *desk) rank(cs []*convo) bool {
	const chunk = 24
	var changed atomic.Bool
	score := func(part []*convo) {
		diff := false
		for _, c := range part {
			if rank := c.hit(d.terms); rank != c.rank {
				c.rank, diff = rank, true
			}
		}
		if diff {
			changed.Store(true)
		}
	}
	if len(cs) < 256 {
		score(cs)
	} else {
		parallel((len(cs)+chunk-1)/chunk, func(i int) {
			score(cs[i*chunk : min((i+1)*chunk, len(cs))])
		})
	}
	return changed.Load()
}
