package spell

import (
	"strings"
	"unicode/utf8"

	"github.com/jollaman999/why-hwp/internal/apply"
	"github.com/jollaman999/why-hwp/internal/model"
)

// Corrections is a spec with the findings each of its operations corrects.
type Corrections struct {
	apply.Spec
	fixes [][]Finding // parallel to Ops
}

// Refused is a finding whose correction apply refuses, and its reason.
type Refused struct {
	Finding
	Err error
}

// Check takes out the operations apply refuses for the document whose HWPX
// package is src, and returns the findings they were for. Apply itself
// judges: which paragraphs of a text box it can edit does not show in the
// text the findings come from.
func (c *Corrections) Check(src []byte) ([]Refused, error) {
	errs, err := apply.CheckReplace(src, &c.Spec)
	if err != nil {
		return nil, err
	}
	var out []Refused
	ops, fixes := c.Ops, c.fixes
	c.Ops, c.fixes = []apply.Op{}, nil
	for i, err := range errs {
		if err == nil {
			c.Ops, c.fixes = append(c.Ops, ops[i]), append(c.fixes, fixes[i])
			continue
		}
		for _, f := range fixes[i] {
			out = append(out, Refused{f, err})
		}
	}
	return out, nil
}

// Spec returns the replace operations of 'why-hwp apply' that correct the
// errors of r, and the errors no operation can correct. stored is the
// document as read and shown its accepted view, which r was made from.
//
// Left out are paragraphs the view joined from several, whose loc names only
// one of them, and text boxes with paragraphs joined that way. The operations
// for a text box name it as a whole, and apply looks in all its paragraphs.
// Some of them it may still refuse: see Check.
func Spec(r *Report, stored, shown *model.Document) (*Corrections, []Finding) {
	text := map[string]string{}
	for _, b := range stored.Blocks {
		text[b.Loc] = b.Text
	}
	joined := map[string]bool{}
	for _, b := range shown.Blocks {
		joined[b.Loc] = text[b.Loc] != b.Text
	}
	for _, b := range stored.Blocks {
		if isBox(b.Loc) && breakDeleted(b) {
			joined[b.Loc] = true
		}
	}
	spec := &Corrections{Spec: apply.Spec{Ops: []apply.Op{}}}
	var left []Finding
	for i := 0; i < len(r.Findings); {
		loc := r.Findings[i].Loc
		var fs []Finding
		for ; i < len(r.Findings) && r.Findings[i].Loc == loc; i++ {
			if f := r.Findings[i]; f.Level == Error {
				fs = append(fs, f)
			}
		}
		if len(fs) == 0 {
			continue
		}
		if joined[loc] {
			left = append(left, fs...)
			continue
		}
		ops, fixes, rest := blockOps(loc, text[loc], fs)
		spec.Ops = append(spec.Ops, ops...)
		spec.fixes = append(spec.fixes, fixes...)
		left = append(left, rest...)
	}
	return spec, left
}

func isBox(loc string) bool { return strings.HasSuffix(loc, model.BoxSuffix) }

// breakDeleted reports whether a tracked change deletes a line break of b.
func breakDeleted(b model.Block) bool {
	for _, s := range b.Spans {
		if s.Change&model.Deleted != 0 && strings.Contains(s.Text, "\n") {
			return true
		}
	}
	return false
}

// blockOps corrects the findings fs of one paragraph or text box. Each operation looks
// for its text in what the ones before it left, not seeing what they put
// in, so the text around a finding is added to it until it occurs once.
func blockOps(loc, s string, fs []Finding) (ops []apply.Op, fixes [][]Finding, left []Finding) {
	gone := make([]bool, len(s))
	done := make([]bool, len(fs))
	visible := func() string {
		var b strings.Builder
		for i := 0; i < len(s); i++ {
			if !gone[i] {
				b.WriteByte(s[i])
			}
		}
		return b.String()
	}
	for i, f := range fs {
		if done[i] {
			continue
		}
		// A line break in a text box can be the end of a paragraph, which
		// replace does not look beyond.
		if !f.Fixed() || isBox(loc) && strings.Contains(f.Wrong, "\n") {
			left = append(left, f)
			continue
		}
		var same []int
		for j := i; j < len(fs); j++ {
			if !done[j] && fs[j].Wrong == f.Wrong && fs[j].Right == f.Right {
				same = append(same, j)
			}
		}
		vis := visible()
		if n := strings.Count(vis, f.Wrong); n == len(same) {
			with := f.Right
			ops = append(ops, apply.Op{Op: "replace", Loc: loc, Find: f.Wrong, With: &with, All: n > 1})
			var fixed []Finding
			for _, j := range same {
				done[j] = true
				mark(gone, fs[j].Start, fs[j].End)
				fixed = append(fixed, fs[j])
			}
			fixes = append(fixes, fixed)
			continue
		}
		start, end := f.Start, f.End
		lo, hi := 0, len(s)
		if i > 0 {
			lo = fs[i-1].End
		}
		if i+1 < len(fs) {
			hi = fs[i+1].Start
		}
		for strings.Count(vis, s[start:end]) != 1 {
			grown := false
			if start > lo {
				if r, size := utf8.DecodeLastRuneInString(s[:start]); r >= ' ' {
					start -= size
					grown = true
				} else {
					lo = start
				}
			}
			if end < hi {
				if r, size := utf8.DecodeRuneInString(s[end:]); r >= ' ' {
					end += size
					grown = true
				} else {
					hi = end
				}
			}
			if !grown {
				break
			}
		}
		if strings.Count(vis, s[start:end]) != 1 {
			left = append(left, f)
			continue
		}
		with := s[start:f.Start] + f.Right + s[f.End:end]
		ops = append(ops, apply.Op{Op: "replace", Loc: loc, Find: s[start:end], With: &with})
		fixes = append(fixes, []Finding{f})
		done[i] = true
		mark(gone, start, end)
	}
	return ops, fixes, left
}

func mark(gone []bool, start, end int) {
	for i := start; i < end; i++ {
		gone[i] = true
	}
}
