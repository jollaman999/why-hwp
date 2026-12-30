package verify

import (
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
		"! proofreading marks in text boxes, notes, headers, footers and memos 1 -> 0\n",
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
