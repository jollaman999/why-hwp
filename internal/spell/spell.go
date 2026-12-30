// Package spell finds misspellings in Korean text by fixed rules: wrong
// forms that are wrong wherever they stand, spacing that the form alone
// settles, and slips such as a word typed twice. It has no dictionary and
// does not analyse sentences, so it misses what a spell checker with one
// finds. The rules follow the national language norms (한글 맞춤법, 표준어
// 규정, 외래어 표기법).
package spell

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/jollaman999/why-hwp/internal/model"
)

// Level tells how sure a finding is.
type Level string

const (
	Error Level = "error" // wrong by the norms, whatever the sentence says
	Check Level = "check" // often wrong; a person has to decide
)

// Finding is one misspelling. Start and End are byte offsets into the text
// of the block at Loc. Right is empty when the rule cannot tell the right
// form.
type Finding struct {
	Loc   string `json:"loc"`
	Level Level  `json:"level"`
	Rule  string `json:"rule"`
	Start int    `json:"start"`
	End   int    `json:"end"`
	Wrong string `json:"wrong"`
	Right string `json:"right"`
	Why   string `json:"why"`
}

// Fixed reports whether Right replaces Wrong.
func (f *Finding) Fixed() bool { return f.Right != "" }

// Report is the result of a check.
type Report struct {
	Errors   int       `json:"errors"`
	Checks   int       `json:"checks"`
	Findings []Finding `json:"findings"`
}

// Options sets what Document leaves out.
type Options struct {
	Ignore []string // text that is right as it is, such as a name
}

// Document checks every block of doc. In a Markdown document code, HTML
// tags and link targets are skipped.
func Document(doc *model.Document, opt Options) *Report {
	r := &Report{Findings: []Finding{}}
	texts := make([]string, len(doc.Blocks))
	md := markdown{on: doc.Format == "md"}
	for i, b := range doc.Blocks {
		texts[i] = md.mask(b.Text)
	}
	brackets := bracketFindings(texts)
	for i, b := range doc.Blocks {
		found := append(Text(texts[i]), brackets[i]...)
		for _, f := range resolve(found) {
			// Masked text is as long as the original.
			f.Wrong = b.Text[f.Start:f.End]
			if ignored(b.Text, f, opt.Ignore) {
				continue
			}
			f.Loc = b.Loc
			if f.Level == Error {
				r.Errors++
			} else {
				r.Checks++
			}
			r.Findings = append(r.Findings, f)
		}
	}
	return r
}

// Text checks one paragraph, all but its brackets.
func Text(s string) []Finding {
	if !hasHangul(s) {
		return nil
	}
	var out []Finding
	for i := range entries {
		out = entries[i].find(s, out)
	}
	for i := range patterns {
		out = patterns[i].find(s, out)
	}
	out = repeated(s, out)
	return resolve(out)
}

// resolve orders findings by position and drops those that overlap one that
// is surer, or as sure and longer.
func resolve(fs []Finding) []Finding {
	sort.SliceStable(fs, func(i, j int) bool {
		a, b := fs[i], fs[j]
		if a.Level != b.Level {
			return a.Level == Error
		}
		return a.End-a.Start > b.End-b.Start
	})
	var out []Finding
next:
	for _, f := range fs {
		for _, o := range out {
			if f.Start < o.End && o.Start < f.End {
				continue next
			}
		}
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

// ignored reports whether an ignore word covers f in s or lies in it.
func ignored(s string, f Finding, words []string) bool {
	for _, w := range words {
		for at := 0; ; {
			i := strings.Index(s[at:], w)
			if i < 0 {
				break
			}
			start, end := at+i, at+i+len(w)
			if start <= f.Start && f.End <= end || f.Start <= start && end <= f.End {
				return true
			}
			at = start + 1
		}
	}
	return false
}

// ParseIgnore reads an ignore list: one word per line, with empty lines and
// lines that start with # skipped.
func ParseIgnore(data []byte) ([]string, error) {
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("not UTF-8 text")
	}
	var out []string
	for _, line := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && line[0] != '#' {
			out = append(out, line)
		}
	}
	return out, nil
}

// entry is a word of a table with the table's level and reason.
type entry struct {
	word
	t *wordTable
}

var entries = func() []entry {
	var out []entry
	for i := range wordTables {
		for _, w := range wordTables[i].parse() {
			out = append(out, entry{w, &wordTables[i]})
		}
	}
	return out
}()

func (e *entry) find(s string, out []Finding) []Finding {
	for at := 0; ; {
		i := strings.Index(s[at:], e.wrong)
		if i < 0 {
			return out
		}
		start := at + i
		end := start + len(e.wrong)
		at = end
		next, _ := utf8.DecodeRuneInString(s[end:])
		switch {
		case e.start && endsHangul(s[:start]),
			e.end && isHangul(next),
			e.not != "" && strings.ContainsRune(e.not, next) && end < len(s),
			e.only != "" && !(strings.ContainsRune(e.only, next) && end < len(s)):
			continue
		}
		out = append(out, Finding{Level: e.t.level, Rule: e.t.id, Start: start, End: end, Wrong: e.wrong, Right: e.right, Why: e.t.why})
	}
}

// isHangul reports whether r is a Hangul syllable.
func isHangul(r rune) bool { return r >= '가' && r <= '힣' }

func hasHangul(s string) bool { return strings.IndexFunc(s, isHangul) >= 0 }

func endsHangul(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	return isHangul(r)
}

// Final consonants of a syllable, as numbered in Unicode.
const (
	finalNone  = 0
	finalNieun = 4
)

func final(r rune) int { return int(r-'가') % 28 }
