package verify

import (
	"slices"
	"strings"
	"testing"

	"github.com/jollaman999/why-hwp/internal/model"
)

func TestProofMarksLost(t *testing.T) {
	doc := func(counts map[string]int, marks ...model.ProofMark) *model.Document {
		return &model.Document{Format: "hwpx", ProofCounts: counts, Summary: model.Summary{ProofMarks: marks}}
	}
	space := model.ProofMark{Loc: "s0/p1", Kind: "space"}
	replace := model.ProofMark{Loc: "s0/p2", Kind: "replace", Text: "옛말", Insert: "새말"}
	edited := replace
	edited.Loc, edited.Text = "s0/p3", "옛 말"
	orig := doc(map[string]int{"SIGN": 2, "SIMPLECHANGE": 1}, space, replace)

	for name, cur := range map[string]*model.Document{
		"same":                           orig,
		"mark moved and its text edited": doc(map[string]int{"SIGN": 2, "SIMPLECHANGE": 1}, space, edited),
	} {
		if r := Check(orig, cur, Options{}); len(r.Preserved) != 0 {
			t.Errorf("%s: %+v", name, r.Preserved)
		}
	}

	r := Check(orig, doc(map[string]int{"SIGN": 1}, space), Options{})
	if r.Violations != 2 || len(r.Preserved) != 2 {
		t.Fatalf("lost: %d violations, %+v", r.Violations, r.Preserved)
	}
	for _, want := range []string{
		"! proofreading mark at s0/p2 is gone or changed: replace 옛말 -> 새말\n",
		"! proofreading marks that info does not list 1 -> 0\n",
	} {
		if out := plain(t, r); !strings.Contains(out, want) {
			t.Errorf("plain lacks %q:\n%s", want, out)
		}
	}

	a, err := ParseAllow(strings.NewReader("proof: s0/p2\n"))
	if err != nil {
		t.Fatal(err)
	}
	if r := Check(orig, doc(map[string]int{"SIGN": 2}, space), Options{Allow: a}); r.Violations != 0 || len(r.Preserved) != 1 {
		t.Errorf("proof:s0/p2: %d violations, %+v", r.Violations, r.Preserved)
	}
	if _, err := ParseAllow(strings.NewReader("proof:\n")); err == nil {
		t.Error("empty proof pattern accepted")
	}
}

// A mark lost outside the text of paragraphs is reported once, at its
// location, and is not made up for by a like mark in another kind of place.
func TestProofMarksLostOutsideText(t *testing.T) {
	doc := func(marks ...model.ProofMark) *model.Document {
		return &model.Document{Format: "hwpx", ProofCounts: map[string]int{"SIGN": len(marks)}, Summary: model.Summary{ProofMarks: marks}}
	}
	mark := func(loc, in string) model.ProofMark { return model.ProofMark{Loc: loc, In: in, Kind: "space"} }
	body, box, header, memo := mark("s0/p1", ""), mark("s0/p1#box", ""), mark("s0/p1", "header"), mark("s0/p2", "memo")
	orig := doc(body, box, header, memo)
	for _, c := range []struct {
		name  string
		cur   *model.Document
		allow string
		want  []string // lines of the plain report
	}{
		{"same", doc(body, box, header, memo), "", nil},
		{"moved", doc(mark("s0/p4", ""), mark("s0/p4/t0/r0/c0#box", ""), mark("s0/p3", "header"), mark("s0/p5", "memo")), "", nil},
		{"lost", doc(body), "", []string{
			"! proofreading mark at s0/p1#box is gone or changed: space",
			"! proofreading mark at s0/p1 (header) is gone or changed: space",
			"! proofreading mark at s0/p2 (memo) is gone or changed: space",
		}},
		{"replaced elsewhere", doc(body, mark("s0/p6", ""), header, memo), "", []string{
			"! proofreading mark at s0/p1#box is gone or changed: space",
		}},
		{"allowed", doc(body), "proof:s0/p1#box\nproof:s0/p1\nmemo:s0/p2\n", []string{
			"  proofreading mark at s0/p1#box is gone or changed: space  [allowed by -allow]",
			"  proofreading mark at s0/p1 (header) is gone or changed: space  [allowed by -allow]",
			"  proofreading mark at s0/p2 (memo) is gone or changed: space  [allowed by -allow]",
		}},
		{"box not named", doc(body, header, memo), "proof:s0/p1\n", []string{
			"! proofreading mark at s0/p1#box is gone or changed: space",
		}},
	} {
		a, err := ParseAllow(strings.NewReader(c.allow))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, l := range strings.Split(plain(t, Check(orig, c.cur, Options{Allow: a})), "\n") {
			if strings.Contains(l, "proofreading mark") {
				got = append(got, l)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s:\n%s\nwant\n%s", c.name, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
		}
	}
}

func TestAllowSettledChanges(t *testing.T) {
	doc := func(n int) *model.Document {
		return &model.Document{Format: "hwpx", Summary: model.Summary{TrackChanges: n}}
	}
	a, err := ParseAllow(strings.NewReader("changes:*\n"))
	if err != nil {
		t.Fatal(err)
	}
	r := Check(doc(3), doc(0), Options{Allow: a})
	if r.Violations != 0 || !strings.Contains(plain(t, r), "trackChanges 3 -> 0  [allowed by -allow]") {
		t.Errorf("%d violations\n%s", r.Violations, plain(t, r))
	}
	if r := Check(doc(3), doc(0), Options{}); r.Violations != 1 {
		t.Errorf("without the line: %d violations", r.Violations)
	}
	if _, err := ParseAllow(strings.NewReader("changes:s0/p1\n")); err == nil {
		t.Error("changes: with a location accepted")
	}
}
