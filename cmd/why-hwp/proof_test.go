package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Marks added by apply are listed by info, and convert warns about the ones
// the engine does not carry to HWP while it keeps the document.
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
