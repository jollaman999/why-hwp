package spell

import (
	"strings"
	"unicode/utf8"

	"github.com/jollaman999/why-hwp/internal/apply"
	"github.com/jollaman999/why-hwp/internal/model"
)

// Spec returns the replace operations of 'why-hwp apply' that correct the
// errors of r, and the errors no operation can correct. stored is the
// document as read and shown its accepted view, which r was made from.
//
// Left out are text boxes, which apply does not edit, and paragraphs the
// view joined from several, whose loc names only one of them.
func Spec(r *Report, stored, shown *model.Document) (*apply.Spec, []Finding) {
	text := map[string]string{}
	for _, b := range stored.Blocks {
		text[b.Loc] = b.Text
	}
	joined := map[string]bool{}
	for _, b := range shown.Blocks {
		joined[b.Loc] = text[b.Loc] != b.Text
	}
	spec := &apply.Spec{Ops: []apply.Op{}}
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
		if strings.HasSuffix(loc, model.BoxSuffix) || joined[loc] {
			left = append(left, fs...)
			continue
		}
		ops, rest := blockOps(loc, text[loc], fs)
		spec.Ops = append(spec.Ops, ops...)
		left = append(left, rest...)
	}
	return spec, left
}

// blockOps corrects the findings fs of one paragraph. Each operation looks
// for its text in what the ones before it left, not seeing what they put
// in, so the text around a finding is added to it until it occurs once.
func blockOps(loc, s string, fs []Finding) (ops []apply.Op, left []Finding) {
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
		if !f.Fixed() {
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
			for _, j := range same {
				done[j] = true
				mark(gone, fs[j].Start, fs[j].End)
			}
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
		done[i] = true
		mark(gone, start, end)
	}
	return ops, left
}

func mark(gone []bool, start, end int) {
	for i := start; i < end; i++ {
		gone[i] = true
	}
}
