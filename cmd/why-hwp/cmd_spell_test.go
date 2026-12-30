package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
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

// withTextBox writes the sample to name with a paragraph at its end, s0/p10,
// that holds a text box with the given paragraphs, each the content of a run.
func withTextBox(t *testing.T, name string, paras ...string) {
	t.Helper()
	zr, err := zip.OpenReader(sampleHWPX)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	para := func(body string) string {
		return `<hp:p id="0" paraPrIDRef="0" styleIDRef="0"><hp:run charPrIDRef="0">` + body + `</hp:run></hp:p>`
	}
	var box strings.Builder
	for _, p := range paras {
		box.WriteString(para(p))
	}
	added := para(`<hp:rect id="900"><hp:drawText><hp:subList>` + box.String() + `</hp:subList></hp:drawText></hp:rect><hp:t/>`)
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, f := range zr.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == "Contents/section0.xml" {
			data = bytes.Replace(data, []byte("</hs:sec>"), []byte(added+"</hs:sec>"), 1)
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: f.Name, Method: f.Method})
		if err == nil {
			_, err = w.Write(data)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Errors in a text box are corrected too, and rejecting the corrections
// brings the text back.
func TestSpellSpecTextBox(t *testing.T) {
	dir := t.TempDir()
	in, fixes, fixed, back := filepath.Join(dir, "in.hwpx"), filepath.Join(dir, "fixes.json"), filepath.Join(dir, "fixed.hwpx"), filepath.Join(dir, "back.hwpx")
	withTextBox(t, in, `<hp:t>메세지를 볼때</hp:t>`, `<hp:t>메세지 되서</hp:t>`, `<hp:t>되서울</hp:t>`)
	var out, errOut bytes.Buffer
	if code := run([]string{"spell", "-spec", fixes, in}, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "corrects 4 of 4 errors") {
		t.Fatalf("exit code = %d (stdout %q, stderr %q)", code, out.String(), errOut.String())
	}
	runOK(t, "apply", "-spec", fixes, "-o", fixed, "-author", "tester", "-date", "2026-01-02T03:04:05Z", in)
	runOK(t, "changes", "-reject", "-o", back, fixed)
	for name, want := range map[string]string{
		in:    `메세지를 볼때\n메세지 되서\n되서울`,
		fixed: `메시지를 볼 때\n메시지 돼서\n되서울`,
		back:  `메세지를 볼때\n메세지 되서\n되서울`,
	} {
		if text, _ := runOK(t, "text", name); !strings.Contains(text, "s0/p10#box\t"+want+"\n") {
			t.Errorf("%s: text = %q, want %q", filepath.Base(name), text, want)
		}
	}
}

// apply takes the spec as it is, also when a text box holds text that is not
// printed (a memo, a note or a table), an inner text box, or a paragraph that
// apply does not edit.
func TestSpellSpecAlwaysApplies(t *testing.T) {
	dir := t.TempDir()
	list := func(text string) string {
		return `<hp:subList><hp:p paraPrIDRef="0" styleIDRef="0"><hp:run charPrIDRef="0"><hp:t>` + text + `</hp:t></hp:run></hp:p></hp:subList>`
	}
	memo := `<hp:ctrl><hp:fieldBegin id="77" type="MEMO" name="">` + list("컨텐츠") + `</hp:fieldBegin></hp:ctrl><hp:t>메모 자리</hp:t><hp:ctrl><hp:fieldEnd beginIDRef="77"/></hp:ctrl>`
	inner := `<hp:rect id="901"><hp:drawText>` + list("몇일") + `</hp:drawText></hp:rect>`
	note := `<hp:ctrl><hp:footNote number="1">` + list("갯수") + `</hp:footNote></hp:ctrl>`
	table := `<hp:tbl rowCnt="1" colCnt="1"><hp:tr><hp:tc>` + list("버젼") + `<hp:cellAddr colAddr="0" rowAddr="0"/></hp:tc></hp:tr></hp:tbl>`
	stray := `<hp:p paraPrIDRef="0" styleIDRef="0"><hp:run charPrIDRef="0"><hp:t>갯수</hp:t></hp:run></hp:p>`
	for _, tt := range []struct {
		name, odd string
		errors    int
		refused   int // corrections that have to be left out
	}{
		{"memo", memo, 1, 0},
		{"note", note, 1, 0},
		{"inner box", `<hp:t>할께 </hp:t>` + inner + `<hp:t> 할께</hp:t>`, 4, 0},
		{"table", table + `<hp:t>할께</hp:t>`, 2, 0},
		{"all", `<hp:t>할께 </hp:t>` + memo + inner + note + table, 3, 0},
		{"paragraph in a paragraph", stray, 2, 1},
	} {
		in, fixes, fixed := filepath.Join(dir, "in.hwpx"), filepath.Join(dir, "fixes.json"), filepath.Join(dir, "fixed.hwpx")
		withTextBox(t, in, `<hp:t>메세지</hp:t>`, tt.odd, `<hp:t>끝</hp:t>`)
		var out, errOut bytes.Buffer
		if code := run([]string{"spell", "-force", "-spec", fixes, in}, &out, &errOut); code != 1 {
			t.Fatalf("%s: exit code = %d (stderr %q)", tt.name, code, errOut.String())
		}
		// Every error is either corrected or named with the reason.
		total := strings.Count(out.String(), "\terror\t")
		named := strings.Count(errOut.String(), "why-hwp spell: not in ")
		if want := fmt.Sprintf("corrects %d of %d errors", total-named, total); !strings.Contains(errOut.String(), want) {
			t.Errorf("%s: stderr = %q, want %q", tt.name, errOut.String(), want)
		}
		if total != tt.errors || named != tt.refused {
			t.Errorf("%s: %d errors, %d left out, want %d and %d: %q", tt.name, total, named, tt.errors, tt.refused, errOut.String())
		}
		if named > 0 && !strings.Contains(errOut.String(), fmt.Sprintf("%d errors not in %s: %d apply refuses", named, fixes, named)) {
			t.Errorf("%s: stderr = %q, want the count of the %d left out", tt.name, errOut.String(), named)
		}
		runOK(t, "apply", "-force", "-spec", fixes, "-o", fixed, "-author", "tester", in)
		if text, _ := runOK(t, "text", fixed); !strings.Contains(text, "s0/p10#box\t메시지") {
			t.Errorf("%s: the plain paragraph is not corrected: %q", tt.name, text)
		}
	}
}

// For an .hwp file the corrections are checked with the document apply makes
// of it.
func TestSpellSpecHWP(t *testing.T) {
	tmp := engineEnv(t)
	dir := t.TempDir()
	src, in := filepath.Join(dir, "src.hwpx"), filepath.Join(dir, "in.hwp")
	fixes, fixed := filepath.Join(dir, "fixes.json"), filepath.Join(dir, "fixed.hwpx")
	set := writeFile(t, filepath.Join(dir, "set.json"), `{"ops":[{"op":"set_text","loc":"s0/p2","text":"메세지를 볼때"}]}`)
	runOK(t, "apply", "-spec", set, "-o", src, "-no-track", sampleHWPX)
	runOK(t, "convert", "-o", in, src)
	var out, errOut bytes.Buffer
	if code := run([]string{"spell", "-spec", fixes, in}, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "corrects 2 of 2 errors") {
		t.Fatalf("exit code = %d (stderr %q)", code, errOut.String())
	}
	runOK(t, "apply", "-spec", fixes, "-o", fixed, "-author", "tester", in)
	if text, _ := runOK(t, "text", fixed); !strings.Contains(text, "s0/p2\t메시지를 볼 때\n") {
		t.Errorf("text = %q", text)
	}
	assertEmptyDir(t, tmp)

	if code := run([]string{"spell", "-force", "-spec", fixes, "-timeout", "0s", in}, &out, &errOut); code != 2 {
		t.Errorf("-timeout 0s: exit code = %d, want 2", code)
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
