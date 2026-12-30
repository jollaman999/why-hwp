package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jollaman999/why-hwp/internal/engine"
)

// engineEnv keeps the engine's compile and font caches and apply's
// temporary files in directories of the test, and stops font downloads.
// It returns the temporary directory apply uses.
func engineEnv(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("TMPDIR", tmp)
	t.Setenv(engine.EnvOffline, "1")
	t.Setenv(engine.EnvSystemFonts, "0")
	return tmp
}

func runOK(t *testing.T, args ...string) (string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	if code := run(args, &out, &errOut); code != 0 {
		t.Fatalf("%v: exit code = %d (stderr %q)", args, code, errOut.String())
	}
	return out.String(), errOut.String()
}

func assertEmptyDir(t *testing.T, dir string) {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		t.Errorf("left behind in the temporary directory: %s", e.Name())
	}
}

// The HWPX the engine makes from an .hwp file has the locations and text
// that 'why-hwp text' prints for the .hwp file, so locations taken from
// the .hwp work in apply.
func TestEngineHWPXMatchesHWP(t *testing.T) {
	engineEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	conv := filepath.Join(t.TempDir(), "sample.hwpx")
	if err := engine.Convert(ctx, sampleHWP, conv, "hwpx"); err != nil {
		t.Fatal(err)
	}
	want, _ := runOK(t, "text", sampleHWP)
	got, _ := runOK(t, "text", conv)
	if got != want {
		t.Errorf("text of the converted file differs\n got:\n%s\nwant:\n%s", got, want)
	}
}

// apply on an .hwp file gives the same text as apply on the .hwpx copy of
// the same document, says that it converted, and removes its temporary file.
func TestApplyHWP(t *testing.T) {
	tmp := engineEnv(t)
	dir := t.TempDir()
	spec := "../../testdata/apply/spec.json"
	fromHWP, fromHWPX := filepath.Join(dir, "b.hwpx"), filepath.Join(dir, "x.hwpx")
	_, msg := runOK(t, "apply", "-spec", spec, "-o", fromHWP, "-no-track", sampleHWP)
	if want := "converted " + sampleHWP + " to HWPX with the built-in engine"; !strings.Contains(msg, want) {
		t.Errorf("stderr = %q, want %q", msg, want)
	}
	if want := "why-hwp verify -orig " + sampleHWP + " " + fromHWP; !strings.Contains(msg, want) {
		t.Errorf("stderr = %q, want %q", msg, want)
	}
	assertEmptyDir(t, tmp)
	runOK(t, "apply", "-spec", spec, "-o", fromHWPX, "-no-track", sampleHWPX)
	if got, want := textColumn(t, fromHWP), textColumn(t, fromHWPX); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("apply on hwp:\n got %q\nwant %q", got, want)
	}

	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte(`{"ops":[{"op":"delete","loc":"s0/p999"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "bad.hwpx")
	var stdout, errOut bytes.Buffer
	if code := run([]string{"apply", "-spec", bad, "-o", out, "-no-track", sampleHWP}, &stdout, &errOut); code != 1 {
		t.Errorf("bad loc: exit code = %d, want 1 (stderr %q)", code, errOut.String())
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("bad loc: output written")
	}
	assertEmptyDir(t, tmp)
}

// Encrypted .hwp files are refused before the engine sees them.
func TestApplyEncryptedHWP(t *testing.T) {
	tmp := engineEnv(t)
	dir := t.TempDir()
	sample, err := os.ReadFile(sampleHWP)
	if err != nil {
		t.Fatal(err)
	}
	i := bytes.Index(sample, []byte("HWP Document File"))
	if i < 0 {
		t.Fatal("signature not found in sample")
	}
	for _, tc := range []struct {
		bit byte
		msg string
	}{
		{2, "document is encrypted"},
		{4, "distribution document"},
	} {
		data := bytes.Clone(sample)
		data[i+36] |= tc.bit
		in := filepath.Join(dir, "locked.hwp")
		if err := os.WriteFile(in, data, 0o644); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, "out.hwpx")
		var stdout, errOut bytes.Buffer
		code := run([]string{"apply", "-spec", "../../testdata/apply/spec.json", "-o", out, "-no-track", in}, &stdout, &errOut)
		if code != 1 || !strings.Contains(errOut.String(), tc.msg) {
			t.Errorf("bit %d: exit code = %d, stderr %q, want 1 and %q", tc.bit, code, errOut.String(), tc.msg)
		}
		if strings.Contains(errOut.String(), "converted") {
			t.Errorf("bit %d: converted before refusing: %q", tc.bit, errOut.String())
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("bit %d: output written", tc.bit)
		}
		assertEmptyDir(t, tmp)
	}
}

// apply says how many memos it deleted and that the deletion is not
// tracked, and lists delete_memo among the ops in its usage.
func TestApplyDeleteMemoReport(t *testing.T) {
	dir := t.TempDir()
	spec := filepath.Join(dir, "memo.json")
	if err := os.WriteFile(spec, []byte(`{"ops":[{"op":"delete_memo","loc":"s0/p7"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "memo.hwpx")
	stdout, _ := runOK(t, "apply", "-spec", spec, "-o", out, "-author", "tester", "-date", "2026-01-02T03:04:05Z", sampleHWPX)
	if want := out + ": 1 ops, 0 insertions, 0 deletions, 0 images, 1 memo deleted without tracking, tracked as \"tester\""; !strings.HasPrefix(stdout, want) {
		t.Errorf("stdout = %q, want prefix %q", stdout, want)
	}
	info, _ := runOK(t, "info", out)
	if !strings.Contains(info, "memos          0\n") {
		t.Errorf("memo left in the output:\n%s", info)
	}

	plain := filepath.Join(dir, "plain.hwpx")
	stdout, _ = runOK(t, "apply", "-spec", "../../testdata/apply/spec.json", "-o", plain, "-no-track", sampleHWPX)
	if strings.Contains(stdout, "memo") {
		t.Errorf("stdout without delete_memo mentions memos: %q", stdout)
	}

	var usage bytes.Buffer
	if code := run([]string{"apply", "-h"}, &bytes.Buffer{}, &usage); code != 0 {
		t.Fatalf("apply -h: exit %d", code)
	}
	if !strings.Contains(usage.String(), "delete, delete_memo,") {
		t.Errorf("apply -h does not list delete_memo:\n%s", usage.String())
	}
}

// apply says how many table rows it added and that they are not tracked,
// info and text see the rows, and the usage lists insert_row. An .hwp
// input gets the same rows as its HWPX copy.
func TestApplyInsertRow(t *testing.T) {
	engineEnv(t)
	dir := t.TempDir()
	spec := filepath.Join(dir, "rows.json")
	if err := os.WriteFile(spec, []byte(`{"ops":[{"op":"insert_row","loc":"s0/p4/t0/r1","rows":[["가","나","다"]]},{"op":"insert_row","loc":"s0/p4/t0/r2","count":1}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "rows.hwpx")
	stdout, _ := runOK(t, "apply", "-spec", spec, "-o", out, "-author", "tester", "-date", "2026-01-02T03:04:05Z", sampleHWPX)
	if want := out + ": 2 ops, 3 insertions, 0 deletions, 0 images, 2 table rows added without tracking, tracked as \"tester\""; !strings.HasPrefix(stdout, want) {
		t.Errorf("stdout = %q, want prefix %q", stdout, want)
	}
	info, _ := runOK(t, "info", out)
	if !strings.Contains(info, "s0/p4/t0\t5x3\n") {
		t.Errorf("info does not show a 5x3 table:\n%s", info)
	}
	text, _ := runOK(t, "text", out)
	for _, want := range []string{"s0/p4/t0/r2/c1\t나\n", "s0/p4/t0/r3/c0\t시제품 개발\n", "s0/p4/t0/r4/c2\t\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	fromHWP := filepath.Join(dir, "rows-hwp.hwpx")
	runOK(t, "apply", "-spec", spec, "-o", fromHWP, "-author", "tester", "-date", "2026-01-02T03:04:05Z", sampleHWP)
	if got, want := textColumn(t, fromHWP), textColumn(t, out); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("insert_row on hwp:\n got %q\nwant %q", got, want)
	}

	var usage bytes.Buffer
	if code := run([]string{"apply", "-h"}, &bytes.Buffer{}, &usage); code != 0 {
		t.Fatalf("apply -h: exit %d", code)
	}
	if !strings.Contains(usage.String(), "image, insert_row.") {
		t.Errorf("apply -h does not list insert_row:\n%s", usage.String())
	}
}

// apply expects the input's tracked changes plus the entries the edit adds,
// and its message gives both parts and what the output has.
func TestEditTrackChangeLoss(t *testing.T) {
	dir := t.TempDir()
	tracked := filepath.Join(dir, "tracked.hwpx")
	runOK(t, "apply", "-spec", "../../testdata/apply/spec.json", "-o", tracked, "-author", "tester", "-date", "2026-01-02T03:04:05Z", sampleHWPX)
	again := filepath.Join(dir, "again.hwpx")
	small := filepath.Join(dir, "small.json")
	if err := os.WriteFile(small, []byte(`{"ops":[{"op":"set_text","loc":"s0/p0","text":"x"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	runOK(t, "apply", "-spec", small, "-o", again, "-author", "tester", "-date", "2026-01-02T03:04:05Z", tracked)
	ids := func(name string) []string {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		got, err := trackChangeIDs(b)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	orig, first, second := ids(sampleHWPX), ids(tracked), ids(again)
	if len(orig) != 0 || len(first) != 2 || len(second) != 4 {
		t.Fatalf("ids: sample %q, tracked %q, again %q", orig, first, second)
	}
	if got := newIDs(orig, first); strings.Join(got, ",") != strings.Join(first, ",") {
		t.Errorf("added to the sample = %q, want %q", got, first)
	}
	if got := newIDs(first, second); strings.Join(got, ",") != strings.Join(second[2:], ",") {
		t.Errorf("added to tracked = %q, want %q", got, second[2:])
	}
	if got := newIDs([]string{"1", "1", "2"}, []string{"1", "2", "2", "3"}); strings.Join(got, ",") != "2,3" {
		t.Errorf("newIDs with repeated ids = %q, want [2 3]", got)
	}
	marks := func(name string, ids []string) int {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		n, err := marksOf(b, ids)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := marks(tracked, newIDs(orig, first)); n != 13 {
		t.Errorf("marks added to the sample = %d, want 13", n)
	}
	if n := marks(again, newIDs(first, second)); n != 2 {
		t.Errorf("marks added to tracked = %d, want 2", n)
	}
	if n := marks(again, nil); n != 0 {
		t.Errorf("marks of no entries = %d, want 0", n)
	}

	for _, tc := range []struct {
		in, added, out, converted int
		want                      string
	}{
		{229, 2, 2, 0, "tracked changes lost: expected 231 (229 in the input + 2 added by this edit), the output has 2; the conversion to HWPX kept 0 of the 229; the output is not kept"},
		{229, 2, 230, -1, "tracked changes lost: expected 231 (229 in the input + 2 added by this edit), the output has 230; the output is not kept"},
		{229, 2, 230, 229, "tracked changes lost: expected 231 (229 in the input + 2 added by this edit), the output has 230; the output is not kept"},
		{229, 2, 231, 229, ""},
		{229, 0, 229, -1, ""},
		{2, 2, 5, -1, ""},
	} {
		err := editTrackChangeLoss(tc.in, tc.added, tc.out, tc.converted)
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != tc.want {
			t.Errorf("editTrackChangeLoss(%d, %d, %d, %d) = %q, want %q", tc.in, tc.added, tc.out, tc.converted, got, tc.want)
		}
	}
}

// add_memo is counted in the summary, needs an author without tracking too,
// and leaves a document that passes verify and shows the memo in info.
func TestApplyAddMemo(t *testing.T) {
	dir := t.TempDir()
	spec, out := filepath.Join(dir, "s.json"), filepath.Join(dir, "o.hwpx")
	if err := os.WriteFile(spec, []byte(`{"ops":[{"op":"add_memo","loc":"s0/p2","find":"why-hwp","text":"check"},{"op":"add_memo","loc":"s0/p7","reply_to":"가짜","text":"done"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"apply", "-spec", spec, "-o", out, "-no-track", sampleHWPX}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "author is required") {
		t.Errorf("no author: exit code %d, stderr %q", code, stderr.String())
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"apply", "-spec", spec, "-o", out, "-no-track", "-author", "Kim", "-date", "2026-01-02T12:04:05+09:00", sampleHWPX}, "0 images, 2 memos added without tracking, untracked\n"},
		{[]string{"info", out}, "memos          3\n  s0/p2\tcheck\tKim, 2026-01-02T03:04:05Z\n  s0/p7\t가짜 메모: 표현을 다듬을 것\twhy-hwp, 2026-11-11T04:56:45Z\n  s0/p7\tdone\tKim, 2026-01-02T03:04:05Z\n"},
		{[]string{"verify", "-orig", sampleHWPX, out}, "PASS: 0 violations, 0 warnings\n"},
	} {
		stdout.Reset()
		stderr.Reset()
		if code := run(c.args, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), c.want) {
			t.Errorf("%s: exit code %d, stderr %q, stdout lacks %q:\n%s", c.args[0], code, stderr.String(), c.want, stdout.String())
		}
	}
}
