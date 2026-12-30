package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jollaman999/why-hwp/internal/model"
)

// Marks added by apply are listed by info, and convert warns only when the
// engine did not carry one over.
func TestProofMarkCommands(t *testing.T) {
	engineEnv(t)
	dir := t.TempDir()
	spec := filepath.Join(dir, "spec.json")
	if err := os.WriteFile(spec, []byte(`{"ops":[
		{"op":"proof_mark","loc":"s0/p2","mark":"space","find":"이 문서는"},
		{"op":"proof_mark","loc":"s0/p2","mark":"replace","find":"가짜","text":"모의"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.hwpx")
	stdout, _ := runOK(t, "apply", "-spec", spec, "-o", out, "-no-track", "../../testdata/sample.hwpx")
	if !strings.Contains(stdout, ", 2 proofreading marks added, untracked") {
		t.Errorf("summary: %s", stdout)
	}
	stdout, _ = runOK(t, "info", out)
	if want := "proof marks    2\n  s0/p2\tspace\t\n  s0/p2\treplace\t가짜 -> 모의\n"; !strings.Contains(stdout, want) {
		t.Errorf("info:\n%s\nwant\n%s", stdout, want)
	}
	stdout, _ = runOK(t, "info", "-format", "json", "../../testdata/sample.hwpx")
	if !strings.Contains(stdout, `"proofMarks": []`) {
		t.Errorf("info -format json: %s", stdout)
	}

	hwpFile := filepath.Join(dir, "out.hwp")
	_, stderr := runOK(t, "convert", "-o", hwpFile, out)
	in, err := proofCounts(out)
	if err != nil {
		t.Fatal(err)
	}
	got, err := proofCounts(hwpFile)
	if err != nil {
		t.Fatal(err)
	}
	// Which marks survive depends on the engine; the warning must agree.
	lost, _ := proofLoss(in, got)
	if warned := strings.Contains(stderr, "proofreading marks were lost"); warned != (lost > 0) {
		t.Errorf("%d marks lost, stderr %q", lost, stderr)
	}
}

// Every kind of mark apply writes comes through HWP and back.
func TestProofMarksSurviveConversion(t *testing.T) {
	engineEnv(t)
	dir := t.TempDir()
	spec := filepath.Join(dir, "spec.json")
	if err := os.WriteFile(spec, []byte(`{"ops":[
		{"op":"proof_mark","loc":"s0/p2","mark":"space","find":"이 문서는"},
		{"op":"proof_mark","loc":"s0/p2","mark":"insert","find":"시험용","text":"으로만"},
		{"op":"proof_mark","loc":"s0/p2","mark":"join","find":"만든"},
		{"op":"proof_mark","loc":"s0/p2","mark":"replace","find":"가짜","text":"모의"},
		{"op":"proof_mark","loc":"s0/p2","mark":"delete","find":"실제"},
		{"op":"proof_mark","loc":"s0/p2","mark":"punct","find":"없다","text":"!"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	marked := filepath.Join(dir, "a.hwpx")
	runOK(t, "apply", "-spec", spec, "-o", marked, "-no-track", "../../testdata/sample.hwpx")
	marks := func(name string) string {
		t.Helper()
		stdout, _ := runOK(t, "info", name)
		_, list, _ := strings.Cut(stdout, "proof marks ")
		list, _, _ = strings.Cut(list, "track changes")
		return list
	}
	want := marks(marked)
	if !strings.HasPrefix(strings.TrimSpace(want), "6\n") {
		t.Fatalf("marks of the input: %s", want)
	}
	from := marked
	for _, name := range []string{"b.hwp", "c.hwpx", "d.hwp"} {
		to := filepath.Join(dir, name)
		if _, stderr := runOK(t, "convert", "-o", to, from); strings.Contains(stderr, "proofreading marks were lost") {
			t.Errorf("%s: %s", name, stderr)
		}
		if got := marks(to); got != want {
			t.Errorf("%s: marks %s\nwant %s", name, got, want)
		}
		from = to
	}
}

// Only a mark outside the text of a paragraph says where it is.
func TestPrintProofMarks(t *testing.T) {
	var b strings.Builder
	printProofMarks(&b, []model.ProofMark{
		{Loc: "s0/p1", Kind: "replace", Text: "가", Insert: "나"},
		{Loc: "s0/p1#box", Kind: "space"},
		{Loc: "s0/p1", In: "header", Kind: "join", Text: "가 나"},
		{Loc: "s0/p2", In: "memo", Kind: "sign", Command: "$RevisionSign;3;"},
	})
	want := "proof marks    4\n" +
		"  s0/p1\treplace\t가 -> 나\n" +
		"  s0/p1#box\tspace\t\n" +
		"  s0/p1\tjoin (header)\t가 나\n" +
		"  s0/p2\tsign $RevisionSign;3; (memo)\t\n"
	if b.String() != want {
		t.Errorf("got\n%s\nwant\n%s", b.String(), want)
	}
}

func TestProofLoss(t *testing.T) {
	for _, c := range []struct {
		in, out     map[string]int
		lost, total int
	}{
		{nil, nil, 0, 0},
		{map[string]int{"SIGN": 2}, map[string]int{"SIGN": 2}, 0, 2},
		{map[string]int{"SIGN": 2, "LINE": 1}, map[string]int{"SIGN": 1, "ATTACH": 5}, 2, 3},
	} {
		if lost, total := proofLoss(c.in, c.out); lost != c.lost || total != c.total {
			t.Errorf("proofLoss(%v, %v) = %d, %d", c.in, c.out, lost, total)
		}
	}
	var b strings.Builder
	warnProofLoss(&b, "convert", "a.hwp", map[string]int{"SIGN": 2}, map[string]int{"SIGN": 2})
	if b.Len() != 0 {
		t.Errorf("warned without a loss: %s", b.String())
	}
	warnProofLoss(&b, "convert", "a.hwp", map[string]int{"SIGN": 2}, nil)
	if !strings.Contains(b.String(), "2 of 2 proofreading marks were lost") {
		t.Errorf("warning %q", b.String())
	}
}
