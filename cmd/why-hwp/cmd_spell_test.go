package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, name, text string) string {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return name
}

// The spec spell writes corrects a document through apply, in a paragraph
// and in a table cell.
func TestSpellSpecApplies(t *testing.T) {
	dir := t.TempDir()
	wrong := filepath.Join(dir, "wrong.hwpx")
	set := writeFile(t, filepath.Join(dir, "set.json"), `{"ops":[
		{"op":"set_text","loc":"s0/p2","text":"메세지를 볼때 메세지를 할수있다. 되서 되서울 되서"},
		{"op":"set_text","loc":"s0/p4/t0/r1/c1","text":"진행중"}]}`)
	runOK(t, "apply", "-spec", set, "-o", wrong, "-no-track", sampleHWPX)

	fixes := filepath.Join(dir, "fixes.json")
	var out, errOut bytes.Buffer
	if code := run([]string{"spell", "-spec", fixes, wrong}, &out, &errOut); code != 1 {
		t.Fatalf("exit code = %d (stderr %q)", code, errOut.String())
	}
	if want := "s0/p2\terror\t메세지 → 메시지\t외래어 표기법\n"; strings.Count(out.String(), want) != 2 {
		t.Errorf("stdout = %q, want %q twice", out.String(), want)
	}
	if want := "corrects 7 of 7 errors"; !strings.Contains(errOut.String(), want) {
		t.Errorf("stderr = %q, want %q", errOut.String(), want)
	}
	if code := run([]string{"spell", "-spec", fixes, wrong}, &out, &errOut); code != 2 {
		t.Errorf("existing spec without -force: exit code = %d, want 2", code)
	}

	fixed := filepath.Join(dir, "fixed.hwpx")
	runOK(t, "apply", "-spec", fixes, "-o", fixed, "-author", "tester", "-date", "2026-01-02T03:04:05Z", wrong)
	runOK(t, "spell", fixed)
	text, _ := runOK(t, "text", fixed)
	for _, want := range []string{"s0/p2\t메시지를 볼 때 메시지를 할 수 있다. 돼서 되서울 돼서\n", "s0/p4/t0/r1/c1\t진행 중\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("text = %q, want %q", text, want)
		}
	}
	before, _ := runOK(t, "text", "-view", "original", fixed)
	if want := "메세지를 볼때 메세지를 할수있다."; !strings.Contains(before, want) {
		t.Errorf("original view = %q, want %q", before, want)
	}
}

func TestSpellExit(t *testing.T) {
	dir := t.TempDir()
	bad := writeFile(t, filepath.Join(dir, "bad.txt"), "메세지\n타겟\n")
	ignore := writeFile(t, filepath.Join(dir, "ignore.txt"), "# 이름\n메세지\n")
	md := writeFile(t, filepath.Join(dir, "a.md"), "```\n메세지\n```\n`버젼`\n")
	for _, tt := range []struct {
		args []string
		want int
	}{
		{[]string{bad}, 1},
		{[]string{"-ignore", ignore, bad}, 0},
		{[]string{md}, 0},
		{[]string{sampleHWPX}, 0},
		{[]string{"-ignore", filepath.Join(dir, "none.txt"), bad}, 2},
		{[]string{"-spec", filepath.Join(dir, "s.json"), bad}, 2},
		{[]string{"-spec", filepath.Join(dir, "s.json"), "-view", "original", sampleHWPX}, 2},
		{[]string{"-format", "xml", bad}, 2},
		{[]string{filepath.Join(dir, "none.hwpx")}, 2},
		{[]string{filepath.Join(dir, "a.pdf")}, 2},
		{nil, 2},
	} {
		var out, errOut bytes.Buffer
		if code := run(append([]string{"spell"}, tt.args...), &out, &errOut); code != tt.want {
			t.Errorf("%v: exit code = %d, want %d (stderr %q)", tt.args, code, tt.want, errOut.String())
		}
	}
	var out, errOut bytes.Buffer
	run([]string{"spell", "-format", "json", bad}, &out, &errOut)
	var rep struct {
		Errors, Checks int
		Findings       []struct{ Loc, Level, Rule, Wrong, Right, Why string }
	}
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil || rep.Errors != 1 || rep.Checks != 1 || len(rep.Findings) != 2 || rep.Findings[0].Right != "메시지" {
		t.Errorf("%+v, %v", rep, err)
	}
}
