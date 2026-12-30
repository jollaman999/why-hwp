package apply

import (
	"regexp"
	"strings"
	"testing"
)

// A memo and proofreading marks of one spec on the same text: every field
// ends before one opened earlier does, as HWP needs.
func TestMemoWithProofMarks(t *testing.T) {
	src := readSample(t)
	memo := func(find string) Op {
		return Op{Op: "add_memo", Loc: "s0/p2", Find: find, Text: str("메모")}
	}
	fields := regexp.MustCompile(`<hp:field(Begin|End) (?:id|beginIDRef)="(\d+)"(?: type="(\w+)")?`)
	for _, c := range []struct {
		name string
		ops  []Op
		want string // m, a and s are memo, join and space; upper case ends them
	}{
		{"same text", []Op{mark("join", "가짜 문서", ""), memo("가짜 문서")}, "maAM"},
		{"memo first in the spec", []Op{memo("가짜 문서"), mark("join", "가짜 문서", "")}, "maAM"},
		{"memo longer at the end", []Op{mark("join", "가짜", ""), memo("가짜 문서")}, "maAM"},
		{"memo longer at the start", []Op{mark("join", "짜 문서", ""), memo("가짜 문서")}, "maAM"},
		{"memo at the start of the mark", []Op{mark("join", "가짜 문서", ""), memo("가짜")}, "amMA"},
		{"memo at the end of the mark", []Op{mark("join", "가짜 문서", ""), memo("짜 문서")}, "amMA"},
		{"memo inside the mark", []Op{mark("join", "만든 가짜 문서다", ""), memo("가짜")}, "amMA"},
		{"from the start of the paragraph", []Op{mark("join", "이 문서는", ""), memo("이 문서")}, "amMA"},
		{"point mark at the end", []Op{mark("space", "가짜 문서", ""), memo("가짜 문서")}, "msSM"},
		{"side by side", []Op{mark("join", "만든 ", ""), memo("가짜")}, "aAmM"},
	} {
		res := applyOps(t, src, true, c.ops...)
		x := paraXML(t, res.Data, "s0/p2")
		got, kind := "", map[string]string{}
		var open []string
		for _, f := range fields.FindAllStringSubmatch(x, -1) {
			if f[1] == "Begin" {
				kind[f[2]] = map[string]string{"MEMO": "m", "PROOFREADING_MARKS_ATTACH": "a", "PROOFREADING_MARKS_SIGN": "s"}[f[3]]
				got += kind[f[2]]
				open = append(open, f[2])
				continue
			}
			got += strings.ToUpper(kind[f[2]])
			if len(open) == 0 || open[len(open)-1] != f[2] {
				t.Errorf("%s: a field ends out of order: %s", c.name, got)
				break
			}
			open = open[:len(open)-1]
		}
		if got != c.want {
			t.Errorf("%s: fields %s, want %s", c.name, got, c.want)
		}
		if texts(t, res.Data)["s0/p2"] != texts(t, src)["s0/p2"] {
			t.Errorf("%s: the text changed", c.name)
		}
	}

	_, err := Apply(src, &Spec{Ops: []Op{mark("join", "만든 가짜", ""), memo("가짜 문서")}}, Options{Author: "나"})
	if err == nil || !strings.Contains(err.Error(), "only a part of the text of a proof_mark") {
		t.Errorf("partly over a mark: err = %v", err)
	}

	// A mark the same spec deletes does not get in the way.
	marked := applyOps(t, src, true, mark("join", "만든 가짜", "")).Data
	res := applyOps(t, marked, true, Op{Op: "delete_proof_mark", Loc: "s0/p2"}, memo("가짜 문서"))
	if n := len(fields.FindAllString(paraXML(t, res.Data, "s0/p2"), -1)); n != 2 || proofList(t, res.Data) != "" {
		t.Errorf("after delete_proof_mark: %d field ends, marks %q", n, proofList(t, res.Data))
	}
}
