package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jollaman999/why-hwp/internal/hancom"
)

func runCode(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

// convert with the built-in engine writes the text of the document, reports
// the size and MD5 of the file it wrote, refuses to overwrite without
// -force, and leaves nothing in the temporary folder.
func TestConvertBuiltin(t *testing.T) {
	tmp := engineEnv(t)
	dst := filepath.Join(t.TempDir(), "sample.txt")
	stdout, _ := runOK(t, "convert", "-to", "txt", "-o", dst, sampleHWP)
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if first, _, _ := strings.Cut(string(got), "\n"); strings.TrimSpace(first) != "샘플 사업 계획서" {
		t.Errorf("first line = %q, want %q", first, "샘플 사업 계획서")
	}
	sum := md5.Sum(got)
	if want := fmt.Sprintf("%s: txt, %d bytes, md5 %s\n", dst, len(got), hex.EncodeToString(sum[:])); stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}

	if err := os.WriteFile(dst, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, msg := runCode("convert", "-to", "txt", "-o", dst, sampleHWPX)
	if code != 1 || !strings.Contains(msg, "already exists (use -force to overwrite)") {
		t.Errorf("existing output: exit %d, stderr %q", code, msg)
	}
	if b, _ := os.ReadFile(dst); string(b) != "keep" {
		t.Errorf("existing output changed to %q", b)
	}
	runOK(t, "convert", "-force", "-to", "txt", "-o", dst, sampleHWPX)
	if b, _ := os.ReadFile(dst); !bytes.Equal(b, got) {
		t.Errorf("-force: output %q, want %q", b, got)
	}

	hwpx := filepath.Join(t.TempDir(), "sample.hwpx")
	runOK(t, "convert", "-o", hwpx, sampleHWP)
	want, _ := runOK(t, "text", sampleHWP)
	if text, _ := runOK(t, "text", hwpx); text != want {
		t.Errorf("text of the HWPX output differs\n got:\n%s\nwant:\n%s", text, want)
	}

	late := filepath.Join(t.TempDir(), "late.pdf")
	code, _, msg = runCode("convert", "-timeout", "1ms", "-o", late, sampleHWP)
	if code != 1 || !strings.Contains(msg, "did not finish within 1ms") {
		t.Errorf("-timeout 1ms: exit %d, stderr %q", code, msg)
	}
	if _, err := os.Stat(late); err == nil {
		t.Error("-timeout 1ms: output written")
	}
	assertEmptyDir(t, tmp)
}

func TestConvertRefused(t *testing.T) {
	dir := t.TempDir()
	docx := filepath.Join(dir, "a.docx")
	if err := os.WriteFile(docx, []byte("PK"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		code int
		msg  string
	}{
		{[]string{"-engine", "word", "-to", "pdf", sampleHWP}, 2, `unknown -engine "word"`},
		{[]string{"-to", "pdf", docx}, 2, "the built-in engine reads .hwp and .hwpx only"},
		{[]string{"-to", "hwpx", sampleHWPX}, 2, "output is the input file"},
	} {
		code, _, msg := runCode(append([]string{"convert"}, tc.args...)...)
		if code != tc.code || !strings.Contains(msg, tc.msg) {
			t.Errorf("%v: exit %d, stderr %q; want exit %d with %q", tc.args, code, msg, tc.code, tc.msg)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "a.pdf")); err == nil {
		t.Error("docx: output written")
	}
}

func TestConvertHancomNeedsWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Hancom Office may be installed")
	}
	out := filepath.Join(t.TempDir(), "a.pdf")
	code, _, msg := runCode("convert", "-engine", "hancom", "-o", out, sampleHWP)
	if want := "why-hwp convert: -engine hancom: convert needs Windows with Hancom Office\n"; code != 1 || msg != want {
		t.Errorf("exit %d, stderr %q; want exit 1, %q", code, msg, want)
	}
}

func TestConvertDefaultTimeout(t *testing.T) {
	if got := defaultTimeout("builtin"); got != 10*time.Minute {
		t.Errorf("builtin default = %v, want 10m", got)
	}
	if got := defaultTimeout("hancom"); got != 120*time.Second {
		t.Errorf("hancom default = %v, want 120s", got)
	}
	if code, _, msg := runCode("convert", "-timeout", "0s", "-to", "txt", sampleHWP); code != 2 || !strings.Contains(msg, "-timeout must be positive") {
		t.Errorf("-timeout 0s: exit %d, stderr %q", code, msg)
	}
}

// The tracked-change check counts what 'why-hwp info' counts, reads a file
// as what it holds whatever its extension, keeps an output with as many
// tracked changes as the input or more, and refuses one with fewer. apply
// on an HWPX file that already has tracked changes keeps them.
func TestTrackChangeCheck(t *testing.T) {
	engineEnv(t)
	dir := t.TempDir()
	spec := "../../testdata/apply/spec.json"
	tracked := filepath.Join(dir, "tracked.hwpx")
	runOK(t, "apply", "-spec", spec, "-o", tracked, "-author", "tester", "-date", "2026-01-02T03:04:05Z", sampleHWPX)
	small := filepath.Join(dir, "small.json")
	if err := os.WriteFile(small, []byte(`{"ops":[{"op":"set_text","loc":"s0/p0","text":"x"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	again := filepath.Join(dir, "again.hwpx")
	runOK(t, "apply", "-spec", small, "-o", again, "-no-track", tracked)
	misnamed := filepath.Join(dir, "tracked.hwp")
	if b, err := os.ReadFile(tracked); err != nil {
		t.Fatal(err)
	} else if err := os.WriteFile(misnamed, b, 0o644); err != nil {
		t.Fatal(err)
	}
	old := engineTrackChanges
	t.Cleanup(func() { engineTrackChanges = old })
	engineTrackChanges = func(_ context.Context, name string) (int, error) {
		t.Errorf("engine asked to count %s", name)
		return 0, errors.New("not asked")
	}

	for _, tc := range []struct {
		name string
		n    int
	}{
		{sampleHWP, 0},
		{sampleHWPX, 0},
		{tracked, 13},
		{again, 13},
		{misnamed, 13},
	} {
		if n, err := trackChangeCount(t.Context(), tc.name); err != nil || n != tc.n {
			t.Errorf("trackChangeCount(%s) = %d, %v; want %d", tc.name, n, err, tc.n)
		}
	}
	info, _ := runOK(t, "info", tracked)
	if !strings.Contains(info, "track changes  13\n") {
		t.Errorf("info of %s does not say 13 tracked changes:\n%s", tracked, info)
	}

	for _, want := range []int{0, 12, 13} {
		if err := checkTrackChanges(t.Context(), want, tracked); err != nil {
			t.Errorf("input %d, output 13: %v", want, err)
		}
	}
	err := checkTrackChanges(t.Context(), 2, sampleHWPX)
	if want := "tracked changes lost: input 2, output 0; the output is not kept"; err == nil || err.Error() != want {
		t.Errorf("input 2, output 0: %v, want %q", err, want)
	}
	if err := trackChangeLoss(229, 228); err == nil {
		t.Error("input 229, output 228 passed")
	}
	if err := trackChangeLoss(229, 229); err != nil {
		t.Errorf("input 229, output 229: %v", err)
	}
}

// trackedHWPX writes an HWPX file whose header has one hh:trackChange entry
// per defs item ("Insert" or "Delete" and a date) and whose text has one
// change mark per marks item, the id of the entry it points to. The marks
// are spread over the body of section 0, a table cell in it and the page
// header of section 1.
func trackedHWPX(t *testing.T, name string, defs [][2]string, marks []int) string {
	t.Helper()
	const ns = `xmlns:hp="http://www.hancom.co.kr/hwpml/2011/paragraph" xmlns:hs="http://www.hancom.co.kr/hwpml/2011/section" xmlns:hh="http://www.hancom.co.kr/hwpml/2011/head"`
	var head strings.Builder
	fmt.Fprintf(&head, `<hh:head %s><hh:refList><hh:trackChanges itemCnt="%d">`, ns, len(defs))
	for i, d := range defs {
		fmt.Fprintf(&head, `<hh:trackChange type="%s" date="%s" authorID="1" hide="0" id="%d"/>`, d[0], d[1], i+1)
	}
	head.WriteString(`</hh:trackChanges></hh:refList></hh:head>`)
	para := func(i, tc int) string {
		kind := "insert"
		if defs[tc-1][0] == "Delete" {
			kind = "delete"
		}
		return fmt.Sprintf(`<hp:p><hp:run><hp:t><hp:%sBegin Id="%d" TcId="%d"/>글%d<hp:%sEnd Id="%d" TcId="%d" paraend="0"/></hp:t></hp:run></hp:p>`,
			kind, i+1, tc, i, kind, i+1, tc)
	}
	var body, cell, header string
	for i, tc := range marks {
		switch {
		case i < len(marks)-4:
			body += para(i, tc)
		case i < len(marks)-2:
			cell += para(i, tc)
		default:
			header += para(i, tc)
		}
	}
	sec0 := `<hs:sec ` + ns + `>` + body +
		`<hp:p><hp:run><hp:tbl rowCnt="1" colCnt="1"><hp:tr><hp:tc><hp:subList>` + cell +
		`</hp:subList><hp:cellAddr colAddr="0" rowAddr="0"/></hp:tc></hp:tr></hp:tbl></hp:run></hp:p></hs:sec>`
	sec1 := `<hs:sec ` + ns + `><hp:p><hp:run><hp:ctrl><hp:header><hp:subList>` + header +
		`</hp:subList></hp:header></hp:ctrl><hp:t>둘째</hp:t></hp:run></hp:p></hs:sec>`

	path := filepath.Join(t.TempDir(), name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, part := range [][2]string{
		{"mimetype", "application/hwp+zip"},
		{"Contents/header.xml", head.String()},
		{"Contents/section0.xml", sec0},
		{"Contents/section1.xml", sec1},
	} {
		w, err := zw.Create(part[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(part[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// Tracked changes are counted by the change marks in the text, not by the
// header entries they point to. Hancom Office merges entries with the same
// type, date and author when it saves, so an output with 5 entries where
// the input had 13 but with every mark kept passes the check of convert;
// an output that lost a mark does not.
func TestTrackChangeMarks(t *testing.T) {
	engineEnv(t)
	const d1, d2, d3 = "2026-01-02T03:04:05Z", "2026-01-03T03:04:05Z", "2026-01-04T03:04:05Z"
	defs := [][2]string{
		{"Insert", d1}, {"Delete", d1}, {"Insert", d1}, {"Insert", d2}, {"Delete", d2},
		{"Insert", d1}, {"Delete", d1}, {"Insert", d3}, {"Insert", d3}, {"Delete", d2},
		{"Insert", d2}, {"Delete", d1}, {"Insert", d3},
	}
	merged := [][2]string{{"Insert", d1}, {"Delete", d1}, {"Insert", d2}, {"Delete", d2}, {"Insert", d3}}
	to := []int{0, 1, 2, 1, 3, 4, 1, 2, 5, 5, 4, 3, 2, 5}
	marks := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 1, 4}
	var kept []int
	for _, tc := range marks {
		kept = append(kept, to[tc])
	}
	in := trackedHWPX(t, "in.hwpx", defs, marks)
	same := trackedHWPX(t, "same.hwpx", merged, kept)
	lost := trackedHWPX(t, "lost.hwpx", merged, kept[1:])

	for _, tc := range []struct {
		name       string
		entries, n int
	}{
		{in, 13, 15},
		{same, 5, 15},
		{lost, 5, 14},
	} {
		b, err := os.ReadFile(tc.name)
		if err != nil {
			t.Fatal(err)
		}
		if ids, err := trackChangeIDs(b); err != nil || len(ids) != tc.entries {
			t.Errorf("%s: %d header entries, %v; want %d", filepath.Base(tc.name), len(ids), err, tc.entries)
		}
		if n, err := trackChangeCount(t.Context(), tc.name); err != nil || n != tc.n {
			t.Errorf("trackChangeCount(%s) = %d, %v; want %d", filepath.Base(tc.name), n, err, tc.n)
		}
	}

	want, err := trackChangeCount(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	check := func(out string) error { return checkTrackChanges(t.Context(), want, out) }
	copyFrom := func(src string) func(string) (hancom.Result, error) {
		return func(out string) (hancom.Result, error) {
			b, err := os.ReadFile(src)
			if err != nil {
				return hancom.Result{}, err
			}
			return hancom.Result{}, os.WriteFile(out, b, 0o644)
		}
	}
	dir := t.TempDir()
	dst := filepath.Join(dir, "same.hwpx")
	if _, err := convertChecked(dst, hancom.HWPX, false, check, copyFrom(same)); err != nil {
		t.Errorf("merged entries, same marks: %v", err)
	} else if _, err := os.Stat(dst); err != nil {
		t.Errorf("merged entries, same marks: output not kept: %v", err)
	}
	dst = filepath.Join(dir, "lost.hwpx")
	_, err = convertChecked(dst, hancom.HWPX, false, check, copyFrom(lost))
	if want := "tracked changes lost: input 15, output 14; the output is not kept"; err == nil || err.Error() != want {
		t.Errorf("one mark lost: %v, want %q", err, want)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Errorf("one mark lost: output kept: %v", err)
	}
}

// A file the Go readers cannot open, such as HWP 3.0, is counted by the
// engine; when the engine cannot count it either, both reasons are given.
func TestTrackChangeCountEngine(t *testing.T) {
	hwp3 := filepath.Join(t.TempDir(), "old.hwp")
	if err := os.WriteFile(hwp3, []byte("HWP Document File V3.00 \x1a\x01\x02\x03\x04\x05"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := engineTrackChanges
	t.Cleanup(func() { engineTrackChanges = old })
	var asked []string
	engineTrackChanges = func(_ context.Context, name string) (int, error) {
		asked = append(asked, name)
		return 7, nil
	}
	if n, err := trackChangeCount(t.Context(), hwp3); err != nil || n != 7 {
		t.Errorf("HWP 3.0: %d, %v; want 7 from the engine", n, err)
	}
	if n, err := trackChangeCount(t.Context(), sampleHWP); err != nil || n != 0 {
		t.Errorf("%s: %d, %v; want 0", sampleHWP, n, err)
	}
	if want := []string{hwp3}; strings.Join(asked, ",") != strings.Join(want, ",") {
		t.Errorf("engine asked for %q, want %q", asked, want)
	}

	engineTrackChanges = func(context.Context, string) (int, error) { return 0, errors.New("cannot open") }
	_, err := trackChangeCount(t.Context(), hwp3)
	if err == nil || !strings.Contains(err.Error(), "HWP 3.x files are not supported; built-in engine: cannot open") {
		t.Errorf("err = %v, want the reader's and the engine's reason", err)
	}
	if err := checkTrackChanges(t.Context(), 0, hwp3); err == nil || !strings.HasPrefix(err.Error(), "count tracked changes in the output: ") {
		t.Errorf("uncountable output: %v", err)
	}
}

// A failed check writes nothing: an existing output kept by -force has its
// content afterwards, and no temporary file is left. Both engines write
// through convertChecked.
func TestConvertCheckedKeepsOutput(t *testing.T) {
	tmp := engineEnv(t)
	dst := filepath.Join(t.TempDir(), "out.hwpx")
	if err := os.WriteFile(dst, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	conv := func(out string) (hancom.Result, error) {
		return hancom.Result{RegisterModule: true}, os.WriteFile(out, []byte("new"), 0o644)
	}
	var checked string
	lost := func(out string) error {
		b, _ := os.ReadFile(out)
		checked = string(b)
		return trackChangeLoss(3, 1)
	}
	_, err := convertChecked(dst, hancom.HWPX, true, lost, conv)
	if err == nil || !strings.Contains(err.Error(), "tracked changes lost: input 3, output 1") {
		t.Errorf("err = %v, want tracked changes lost", err)
	}
	if checked != "new" {
		t.Errorf("check saw %q, want the converted file", checked)
	}
	if b, _ := os.ReadFile(dst); string(b) != "old" {
		t.Errorf("existing output changed to %q", b)
	}
	assertEmptyDir(t, tmp)

	fresh := filepath.Join(t.TempDir(), "fresh.hwpx")
	if _, err := convertChecked(fresh, hancom.HWPX, false, lost, conv); err == nil {
		t.Error("lost tracked changes passed")
	}
	if _, err := os.Stat(fresh); !os.IsNotExist(err) {
		t.Errorf("output written after a failed check: %v", err)
	}

	res, err := convertChecked(dst, hancom.HWPX, true, func(string) error { return nil }, conv)
	sum := md5.Sum([]byte("new"))
	if want := (hancom.Result{Out: dst, Format: hancom.HWPX, Size: 3, MD5: hex.EncodeToString(sum[:]), RegisterModule: true}); err != nil || res != want {
		t.Errorf("passed check: %+v, %v; want %+v", res, err, want)
	}
	if b, _ := os.ReadFile(dst); string(b) != "new" {
		t.Errorf("output %q, want %q", b, "new")
	}
	if _, err := convertChecked(dst, hancom.HWPX, false, nil, conv); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("existing output without -force: %v", err)
	}
	assertEmptyDir(t, tmp)
}

// convert -engine hancom warns when the output has fewer hidden comments
// with text than the input, whose count skips emptied ones.
func TestCheckHiddenComments(t *testing.T) {
	count := hiddenComments
	t.Cleanup(func() { hiddenComments = count })
	for _, tc := range []struct {
		in, out int
		outErr  error
		want    string
	}{
		{2, 0, nil, "2 of 2 hidden comments were lost"},
		{2, 2, nil, ""},
		{0, 0, errors.New("x"), ""},
		{1, 0, errors.New("broken"), "cannot check the output for lost hidden comments: broken"},
	} {
		hiddenComments = func(_ context.Context, name string) (int, error) {
			if name == "in" {
				return tc.in, nil
			}
			return tc.out, tc.outErr
		}
		var errOut bytes.Buffer
		checkHiddenComments(context.Background(), &errOut, "a.hwp", "in", "out")
		if got := errOut.String(); (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%d -> %d, %v: got %q, want %q", tc.in, tc.out, tc.outErr, got, tc.want)
		}
	}
	hiddenComments = count

	comment := func(paras string) string {
		return `<hp:run charPrIDRef="0"><hp:ctrl><hp:hiddenComment><hp:subList>` + paras + `</hp:subList></hp:hiddenComment></hp:ctrl></hp:run>`
	}
	text := `<hp:p id="0" paraPrIDRef="0" styleIDRef="0"><hp:run charPrIDRef="0"><hp:t>note</hp:t></hp:run></hp:p>`
	empty := `<hp:p id="0" paraPrIDRef="0" styleIDRef="0"><hp:run charPrIDRef="0"/></hp:p>`
	name := filepath.Join(t.TempDir(), "c.hwpx")
	insertRuns(t, "../../testdata/sample.hwpx", name, comment(text)+comment(empty))
	if n, err := hiddenComments(context.Background(), name); err != nil || n != 1 {
		t.Errorf("hiddenComments = %d, %v, want 1", n, err)
	}
}

// insertRuns copies the HWPX file src to dst with runs added to the end of
// the first paragraph of its first section.
func insertRuns(t *testing.T, src, dst, runs string) {
	t.Helper()
	zr, err := zip.OpenReader(src)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	f, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for _, e := range zr.File {
		if e.Name != "Contents/section0.xml" {
			if err := zw.Copy(e); err != nil {
				t.Fatal(err)
			}
			continue
		}
		r, err := e.Open()
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		_, err = b.ReadFrom(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		s := strings.Replace(b.String(), "</hp:run>", "</hp:run>"+runs, 1)
		w, err := zw.Create(e.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

// The views of an HWP tell its tracked changes apart also when all of them
// are in a text box.
func TestTextBoxChangesInHWP(t *testing.T) {
	dir := t.TempDir()
	in, spec, edited, out := filepath.Join(dir, "in.hwpx"), filepath.Join(dir, "s.json"), filepath.Join(dir, "e.hwpx"), filepath.Join(dir, "o.hwp")
	insertRuns(t, sampleHWPX, in, `<hp:run charPrIDRef="0"><hp:rect id="7001" zOrder="1" numberingType="PICTURE" textWrap="IN_FRONT_OF_TEXT" textFlow="BOTH_SIDES" lock="0" groupLevel="0" instid="7001" ratio="0">`+
		`<hp:offset x="0" y="0"/><hp:orgSz width="20000" height="4000"/><hp:curSz width="20000" height="4000"/>`+
		`<hp:drawText lastWidth="20000" name="" editable="0"><hp:subList id="" textDirection="HORIZONTAL" lineWrap="BREAK" vertAlign="TOP"><hp:p id="0" paraPrIDRef="0" styleIDRef="0" pageBreak="0" columnBreak="0" merged="0"><hp:run charPrIDRef="0"><hp:t>상자 글</hp:t></hp:run></hp:p></hp:subList></hp:drawText>`+
		`<hc:pt0 x="0" y="0"/><hc:pt1 x="20000" y="0"/><hc:pt2 x="20000" y="4000"/><hc:pt3 x="0" y="4000"/>`+
		`<hp:sz width="20000" widthRelTo="ABSOLUTE" height="4000" heightRelTo="ABSOLUTE" protect="0"/><hp:pos treatAsChar="0" vertRelTo="PAPER" horzRelTo="PAPER" vertAlign="TOP" horzAlign="LEFT" vertOffset="7200" horzOffset="7200"/></hp:rect></hp:run>`)
	text, _ := runOK(t, "text", in)
	loc, _, ok := strings.Cut(text[:strings.Index(text, "상자 글")], "#box")
	if !ok {
		t.Fatalf("no text box in %q", text)
	}
	loc = loc[strings.LastIndex(loc, "\n")+1:] + "#box"
	if err := os.WriteFile(spec, []byte(`{"ops":[{"op":"replace","loc":"`+loc+`","find":"상자","with":"네모"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	runOK(t, "apply", "-spec", spec, "-author", "A", "-o", edited, in)
	runOK(t, "convert", "-o", out, edited)
	for view, want := range map[string]string{"accepted": "네모 글", "original": "상자 글", "markup": "[-상자-][+네모+] 글"} {
		if got, _ := runOK(t, "text", "-view", view, out); !strings.Contains(got, loc+"\t"+want+"\n") {
			t.Errorf("%s: %q not in\n%s", view, want, got)
		}
	}
}
