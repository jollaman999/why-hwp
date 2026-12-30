package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Edits recorded by apply can be accepted, rejected and taken by author,
// and the text is what the view of the tracked document shows.
func TestChangesCommand(t *testing.T) {
	engineEnv(t)
	dir := t.TempDir()
	spec := "../../testdata/apply/spec.json"
	tracked := filepath.Join(dir, "tracked.hwpx")
	runOK(t, "apply", "-spec", spec, "-o", tracked, "-author", "tester", "-date", "2026-01-02T03:04:05Z", sampleHWPX)

	body := func(args ...string) string {
		out, _ := runOK(t, args...)
		var b strings.Builder
		for _, l := range strings.Split(out, "\n") {
			_, text, _ := strings.Cut(l, "\t")
			b.WriteString(text + "\n")
		}
		return b.String()
	}
	for _, tt := range []struct{ flag, view string }{{"-accept", "accepted"}, {"-reject", "original"}} {
		out := filepath.Join(dir, tt.view+".hwpx")
		msg, _ := runOK(t, "changes", tt.flag, "-o", out, tracked)
		if !strings.Contains(msg, "; 0 insertions and deletions still tracked") {
			t.Errorf("%s: %q", tt.flag, msg)
		}
		if got, want := body("text", out), body("text", "-view", tt.view, tracked); got != want {
			t.Errorf("%s: text\n%s\nwant\n%s", tt.flag, got, want)
		}
	}
	if got, want := body("text", filepath.Join(dir, "original.hwpx")), body("text", sampleHWPX); got != want {
		t.Errorf("rejected: text\n%s\nwant that of the document before the edits\n%s", got, want)
	}

	locs := filepath.Join(dir, "locs.txt")
	markup, _ := runOK(t, "text", "-view", "markup", tracked)
	var chosen string
	for _, l := range strings.Split(markup, "\n") {
		if strings.Contains(l, "[+") {
			chosen = l
			break
		}
	}
	if err := os.WriteFile(locs, []byte(chosen+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	some := filepath.Join(dir, "some.hwpx")
	msg, _ := runOK(t, "changes", "-accept", "-loc-file", locs, "-o", some, tracked)
	if strings.Contains(msg, "; 0 insertions and deletions still tracked") {
		t.Errorf("-loc-file took every change: %q", msg)
	}

	for _, args := range [][]string{
		{"-o", some, tracked},
		{"-accept", "-reject", "-o", some, tracked},
		{"-delete-memos", "-author", "x", "-o", some, tracked},
		{"-accept", "-loc", "s0/p1#box", "-o", filepath.Join(dir, "n.hwpx"), tracked},
		{"-accept", "-loc", " , ", "-o", filepath.Join(dir, "n.hwpx"), tracked},
		{"-accept", "-o", some, tracked},
		{"-accept", "-force", "-o", tracked, tracked},
	} {
		var stdout, errOut bytes.Buffer
		if code := run(append([]string{"changes"}, args...), &stdout, &errOut); code != 2 {
			t.Errorf("changes %q: exit code = %d, want 2 (stderr %q)", args, code, errOut.String())
		}
	}
}
