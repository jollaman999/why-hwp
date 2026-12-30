package spell

import (
	"strings"
	"unicode/utf8"
)

const (
	openers = "([{「『【〈《（｢"
	closers = ")]}」』】〉》）｣"

	// The half-width and full-width pairs at the end count as the kind
	// they look like.
	kinds = 8
)

// bracketReach is how many of the next paragraphs a bracket may be closed
// in, as in a parenthesis that holds a list.
const bracketReach = 5

// bracketFindings returns, for each paragraph, the brackets without their
// other half in it or in the paragraphs around it.
func bracketFindings(texts []string) [][]Finding {
	type half struct{ block, kind, at, size int }
	var open []half
	out := make([][]Finding, len(texts))
	add := func(h half, why string) {
		if !hasHangul(texts[h.block]) {
			return // code or a formula
		}
		out[h.block] = append(out[h.block], Finding{Level: Check, Rule: "bracket", Start: h.at, End: h.at + h.size, Wrong: texts[h.block][h.at : h.at+h.size], Why: why})
	}
	op, cl := []rune(openers), []rune(closers)
	for b, s := range texts {
		kept := open[:0]
		for _, h := range open {
			if b-h.block > bracketReach {
				add(h, "여는 괄호의 짝이 없음")
			} else {
				kept = append(kept, h)
			}
		}
		open = kept
		for at, r := range s {
			if k := indexRune(op, r); k >= 0 {
				open = append(open, half{b, sameKind(k), at, utf8.RuneLen(r)})
				continue
			}
			k := indexRune(cl, r)
			if k < 0 {
				continue
			}
			k = sameKind(k)
			i := len(open) - 1
			for i >= 0 && open[i].kind != k {
				i--
			}
			switch {
			case i >= 0 && (open[i].block == b || !isLabel(s[:at])):
				open = append(open[:i], open[i+1:]...)
			case !isLabel(s[:at]):
				add(half{b, k, at, utf8.RuneLen(r)}, "닫는 괄호의 짝이 없음")
			}
		}
	}
	for _, h := range open {
		add(h, "여는 괄호의 짝이 없음")
	}
	return out
}

// sameKind maps （ to ( and ｢ to 「.
func sameKind(k int) int {
	switch k {
	case kinds:
		return 0
	case kinds + 1:
		return 3
	}
	return k
}

func indexRune(rs []rune, r rune) int {
	for i, x := range rs {
		if x == r {
			return i
		}
	}
	return -1
}

// isLabel reports whether the text before a closing bracket ends in the
// label of a list item, such as the 1 of "1)" or the 가 of "가)", or in the
// number of a note, as in "대상자3)".
func isLabel(before string) bool {
	word := before[strings.LastIndexAny(before, " \t\n(/~,·:|")+1:]
	base := strings.TrimRight(word, "0123456789")
	if base != word {
		return base == "" || endsHangul(base) || strings.HasSuffix(base, ")")
	}
	n := utf8.RuneCountInString(word)
	return n == 1 || n > 1 && n <= 3 && len(word) == n
}
