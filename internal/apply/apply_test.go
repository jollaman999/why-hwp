package apply

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jollaman999/why-hwp/internal/extract"
	"github.com/jollaman999/why-hwp/internal/hwpx"
	"github.com/jollaman999/why-hwp/internal/model"
)

const samplePath = "../../testdata/sample.hwpx"

var testDate = time.Date(2026, 11, 11, 5, 0, 0, 0, time.UTC)

func readSample(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(samplePath)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func str(s string) *string { return &s }

func applyOps(t *testing.T, src []byte, track bool, ops ...Op) *Result {
	t.Helper()
	res, err := Apply(src, &Spec{Ops: ops}, Options{Track: track, Author: "Tester", Date: testDate, BaseDir: "../../testdata/apply"})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func runErr(t *testing.T, src []byte, track bool, ops ...Op) error {
	t.Helper()
	_, err := Apply(src, &Spec{Ops: ops}, Options{Track: track, Author: "Tester", Date: testDate, BaseDir: "../../testdata/apply"})
	if err == nil {
		t.Fatalf("ops %+v: no error", ops)
	}
	return err
}

func parse(t *testing.T, data []byte) *model.Document {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := hwpx.Parse(zr)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func texts(t *testing.T, data []byte) map[string]string {
	t.Helper()
	m := map[string]string{}
	for _, b := range parse(t, data).Blocks {
		m[b.Loc] = b.Text
	}
	return m
}

// viewTexts returns the text of each block in view v.
func viewTexts(t *testing.T, data []byte, v model.View) map[string]string {
	t.Helper()
	m := map[string]string{}
	for _, b := range parse(t, data).InView(v).Blocks {
		m[b.Loc] = b.Text
	}
	return m
}

func part(t *testing.T, data []byte, name string) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range zr.File {
		if f.Name == name {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			defer rc.Close()
			b, err := io.ReadAll(rc)
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
	}
	t.Fatalf("no %s in package", name)
	return ""
}

// paraXML returns the raw XML of the paragraph at loc in the given package.
func paraXML(t *testing.T, data []byte, loc string) string {
	t.Helper()
	raw := part(t, data, "Contents/section0.xml")
	s, err := indexSection(0, "Contents/section0.xml", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	p := s.byLoc[loc]
	if p == nil {
		if c := s.cells[loc]; c != nil {
			p = c.paras[0]
		}
	}
	if p == nil {
		t.Fatalf("no %s", loc)
	}
	return raw[p.start:p.end]
}

func TestIndexMatchesReader(t *testing.T) {
	for _, src := range [][]byte{readSample(t), nestedDoc(t)} {
		raw := part(t, src, "Contents/section0.xml")
		s, err := indexSection(0, "Contents/section0.xml", []byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		// A cell with one paragraph is one block at the cell's loc, a cell
		// with more is one block per paragraph.
		var got []string
		for loc := range s.byLoc {
			if strings.Count(loc, "/t") == 0 {
				got = append(got, loc)
			}
		}
		for loc, c := range s.cells {
			if len(c.paras) == 1 {
				got = append(got, loc)
				continue
			}
			for _, p := range c.paras {
				got = append(got, p.loc)
			}
		}
		var want []string
		for _, b := range parse(t, src).Blocks {
			want = append(want, b.Loc)
		}
		sort.Strings(got)
		sort.Strings(want)
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("locs:\n got %v\nwant %v", got, want)
		}
	}
}

// nestedDoc puts a 1x2 table inside cell r0/c0 of the sample's table.
func nestedDoc(t *testing.T) []byte {
	t.Helper()
	src := readSample(t)
	raw := part(t, src, "Contents/section0.xml")
	inner := `<hp:p id="0" paraPrIDRef="0" styleIDRef="0" pageBreak="0" columnBreak="0" merged="0"><hp:run charPrIDRef="0"><hp:tbl id="7" rowCnt="1" colCnt="2"><hp:tr>` +
		`<hp:tc><hp:subList><hp:p id="0" paraPrIDRef="0" styleIDRef="0"><hp:run charPrIDRef="0"><hp:t>안쪽 왼쪽</hp:t></hp:run></hp:p></hp:subList><hp:cellAddr colAddr="0" rowAddr="0"/></hp:tc>` +
		`<hp:tc><hp:subList><hp:p id="0" paraPrIDRef="0" styleIDRef="0"><hp:run charPrIDRef="0"><hp:t>안쪽 오른쪽</hp:t></hp:run></hp:p></hp:subList><hp:cellAddr colAddr="1" rowAddr="0"/></hp:tc>` +
		`</hp:tr></hp:tbl><hp:t/></hp:run></hp:p>`
	anchor := `<hp:t>항목</hp:t></hp:run>`
	i := strings.Index(raw, anchor)
	if i < 0 {
		t.Fatal("anchor not found")
	}
	j := strings.Index(raw[i:], "</hp:p>") + i + len("</hp:p>")
	return withSection(t, src, raw[:j]+inner+raw[j:])
}

// withSection returns src with section0.xml replaced, written the plain
// way (no apply code involved).
func withSection(t *testing.T, src []byte, section string) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(src), int64(len(src)))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: f.Name, Method: f.Method})
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == "Contents/section0.xml" {
			io.WriteString(w, section)
			continue
		}
		rc, _ := f.Open()
		io.Copy(w, rc)
		rc.Close()
	}
	zw.Close()
	return buf.Bytes()
}

func TestSetText(t *testing.T) {
	src := readSample(t)
	old := "이 문서는 why-hwp 시험용으로 만든 가짜 문서다. 실제 내용은 없다."

	res := applyOps(t, src, true, Op{Op: "set_text", Loc: "s0/p2", Text: str("새 글")})
	if got := viewTexts(t, res.Data, model.ViewAccepted)["s0/p2"]; got != "새 글" {
		t.Errorf("tracked s0/p2 accepted = %q", got)
	}
	if got := viewTexts(t, res.Data, model.ViewOriginal)["s0/p2"]; got != old {
		t.Errorf("tracked s0/p2 original = %q", got)
	}
	x := paraXML(t, res.Data, "s0/p2")
	want := `<hp:t><hp:deleteBegin Id="2" TcId="2"/>` + old + `<hp:deleteEnd Id="2" TcId="2" paraend="0"/><hp:insertBegin Id="1" TcId="1"/>새 글<hp:insertEnd Id="1" TcId="1" paraend="0"/></hp:t>`
	if !strings.Contains(x, want) {
		t.Errorf("tracked XML:\n%s\nwant part\n%s", x, want)
	}
	if strings.Contains(x, "linesegarray") {
		t.Error("edited paragraph keeps its linesegarray")
	}

	res = applyOps(t, src, false, Op{Op: "set_text", Loc: "s0/p2", Text: str("새 글")})
	if got := texts(t, res.Data)["s0/p2"]; got != "새 글" {
		t.Errorf("untracked s0/p2 = %q", got)
	}
	if x := paraXML(t, res.Data, "s0/p2"); strings.Contains(x, "Begin") {
		t.Errorf("untracked edit has markers: %s", x)
	}

	// A cell names its first paragraph.
	res = applyOps(t, src, false, Op{Op: "set_text", Loc: "s0/p4/t0/r1/c2", Text: str("(C)")})
	if got := texts(t, res.Data)["s0/p4/t0/r1/c2"]; got != "(C)" {
		t.Errorf("cell = %q", got)
	}
	// An empty paragraph without hp:t gets one.
	res = applyOps(t, src, true, Op{Op: "set_text", Loc: "s0/p5", Text: str("빈 칸 채움")})
	if got := texts(t, res.Data)["s0/p5"]; got != "빈 칸 채움" {
		t.Errorf("empty paragraph = %q", got)
	}
}

func TestSetTextKeepsMemo(t *testing.T) {
	src := readSample(t)
	for _, track := range []bool{true, false} {
		res := applyOps(t, src, track, Op{Op: "set_text", Loc: "s0/p7", Text: str("바뀐 기대 효과")})
		doc := parse(t, res.Data)
		if len(doc.Summary.Memos) != 1 || doc.Summary.Memos[0].Text != "가짜 메모: 표현을 다듬을 것" {
			t.Errorf("track=%v memos = %+v", track, doc.Summary.Memos)
		}
		if !strings.Contains(paraXML(t, res.Data, "s0/p7"), `type="MEMO"`) {
			t.Errorf("track=%v memo field gone", track)
		}
	}
}

func TestReplace(t *testing.T) {
	src := readSample(t)
	res := applyOps(t, src, true, Op{Op: "replace", Loc: "s0/p7", Find: "프로그램이", With: str("도구가")})
	if got := viewTexts(t, res.Data, model.ViewAccepted)["s0/p7"]; got != "문서 구조를 도구가 읽을 수 있다 (가)." {
		t.Errorf("tracked accepted = %q", got)
	}
	if got := viewTexts(t, res.Data, model.ViewMarkup)["s0/p7"]; got != "문서 구조를 [-프로그램이-][+도구가+] 읽을 수 있다 (가)." {
		t.Errorf("tracked markup = %q", got)
	}
	res = applyOps(t, src, false, Op{Op: "replace", Loc: "s0/p7", Find: "프로그램이", With: str("도구가")})
	if got := texts(t, res.Data)["s0/p7"]; got != "문서 구조를 도구가 읽을 수 있다 (가)." {
		t.Errorf("untracked = %q", got)
	}

	if err := runErr(t, src, true, Op{Op: "replace", Loc: "s0/p7", Find: "없는 말", With: str("x")}); !strings.Contains(err.Error(), "not found") {
		t.Errorf("missing find: %v", err)
	}
	if err := runErr(t, src, true, Op{Op: "replace", Loc: "s0/p2", Find: "다.", With: str("x")}); !strings.Contains(err.Error(), "occurs 2 times") {
		t.Errorf("ambiguous find: %v", err)
	}
	res = applyOps(t, src, false, Op{Op: "replace", Loc: "s0/p2", Find: "다.", With: str("다!"), All: true})
	if got := texts(t, res.Data)["s0/p2"]; got != "이 문서는 why-hwp 시험용으로 만든 가짜 문서다! 실제 내용은 없다!" {
		t.Errorf("all = %q", got)
	}
}

// TestReplaceAcrossRuns splits s0/p2 into two runs with different
// character shapes and replaces text that spans both.
func TestReplaceAcrossRuns(t *testing.T) {
	src := readSample(t)
	raw := part(t, src, "Contents/section0.xml")
	from := `<hp:t>이 문서는 why-hwp 시험용으로 만든 가짜 문서다. 실제 내용은 없다.</hp:t></hp:run>`
	to := `<hp:t>이 문서는 why-hwp 시험용</hp:t></hp:run><hp:run charPrIDRef="6"><hp:t>으로 만든 가짜 문서다. 실제 내용은 없다.</hp:t></hp:run>`
	if !strings.Contains(raw, from) {
		t.Fatal("anchor not found")
	}
	src = withSection(t, src, strings.Replace(raw, from, to, 1))

	res := applyOps(t, src, true, Op{Op: "replace", Loc: "s0/p2", Find: "시험용으로", With: str("예시로")})
	x := paraXML(t, res.Data, "s0/p2")
	for _, want := range []string{
		`<hp:t>이 문서는 why-hwp <hp:deleteBegin Id="2" TcId="2"/>시험용<hp:deleteEnd Id="2" TcId="2" paraend="0"/></hp:t>`,
		`<hp:run charPrIDRef="6"><hp:t><hp:deleteBegin Id="3" TcId="2"/>으로<hp:deleteEnd Id="3" TcId="2" paraend="0"/><hp:insertBegin Id="1" TcId="1"/>예시로<hp:insertEnd Id="1" TcId="1" paraend="0"/> 만든`,
	} {
		if !strings.Contains(x, want) {
			t.Errorf("XML:\n%s\nwant part\n%s", x, want)
		}
	}
	res = applyOps(t, src, false, Op{Op: "replace", Loc: "s0/p2", Find: "시험용으로", With: str("예시로")})
	if got := texts(t, res.Data)["s0/p2"]; got != "이 문서는 why-hwp 예시로 만든 가짜 문서다. 실제 내용은 없다." {
		t.Errorf("untracked = %q", got)
	}
}

func TestInsert(t *testing.T) {
	src := readSample(t)
	ops := []Op{
		{Op: "insert_after", Loc: "s0/p1", Paras: []NewPara{{Text: "가"}, {Text: "나", Like: "s0/p7"}}},
		{Op: "insert_before", Loc: "s0/p3", Paras: []NewPara{{Text: "다"}}},
		{Op: "insert_after", Loc: "s0/p2", Paras: []NewPara{{Text: "라"}}},
		{Op: "insert_after", Loc: "s0/p4/t0/r2/c1", Paras: []NewPara{{Text: "셀 둘째 줄"}}},
	}
	for _, track := range []bool{true, false} {
		res := applyOps(t, src, track, ops...)
		got := texts(t, res.Data)
		want := map[string]string{
			"s0/p1": "1. 개요", "s0/p2": "가", "s0/p3": "나", "s0/p4": "이 문서는 why-hwp 시험용으로 만든 가짜 문서다. 실제 내용은 없다.",
			"s0/p5": "라", "s0/p6": "다", "s0/p7": "2. 추진 일정 및 담당",
			"s0/p8/t0/r2/c1/p0": "핵심 기능 구현", "s0/p8/t0/r2/c1/p1": "셀 둘째 줄",
		}
		for loc, w := range want {
			if got[loc] != w {
				t.Errorf("track=%v %s = %q, want %q", track, loc, got[loc], w)
			}
		}
		x := paraXML(t, res.Data, "s0/p2")
		if track && !strings.Contains(x, `paraend="1"`) {
			t.Errorf("inserted paragraph is not marked as a new paragraph: %s", x)
		}
		if !strings.HasPrefix(x, `<hp:p id="0" paraPrIDRef="0" styleIDRef="0"`) {
			t.Errorf("inserted paragraph: %s", x)
		}
	}
	// The original neighbours keep their bytes, line layout included.
	res := applyOps(t, src, true, ops...)
	if paraXML(t, res.Data, "s0/p1") != paraXML(t, src, "s0/p1") {
		t.Error("s0/p1 changed")
	}
}

func TestInsertLike(t *testing.T) {
	src := readSample(t)
	raw := part(t, src, "Contents/section0.xml")
	from := `<hp:p id="0" paraPrIDRef="0" styleIDRef="0" pageBreak="0" columnBreak="0" merged="0"><hp:run charPrIDRef="0"><hp:t>3. 기대 효과</hp:t>`
	to := `<hp:p id="0" paraPrIDRef="5" styleIDRef="2" pageBreak="0" columnBreak="0" merged="0"><hp:run charPrIDRef="5"><hp:t>3. 기대 효과</hp:t>`
	if !strings.Contains(raw, from) {
		t.Fatal("anchor not found")
	}
	src = withSection(t, src, strings.Replace(raw, from, to, 1))
	res := applyOps(t, src, true, Op{Op: "insert_after", Loc: "s0/p2", Paras: []NewPara{{Text: "새 제목", Like: "s0/p6"}}})
	x := paraXML(t, res.Data, "s0/p3")
	if !strings.HasPrefix(x, `<hp:p id="0" paraPrIDRef="5" styleIDRef="2" pageBreak="0" columnBreak="0" merged="0"><hp:run charPrIDRef="5">`) {
		t.Errorf("like shapes not copied: %s", x)
	}
}

// TestInsertCharShape puts paragraphs with mixed character shapes after
// s0/p0 of the sample and checks the shape each new paragraph takes:
// insert_after the last run, insert_before the first run with text or a
// control, like the first run with text.
func TestInsertCharShape(t *testing.T) {
	src := readSample(t)
	raw := part(t, src, "Contents/section0.xml")
	const pOpen = `<hp:p id="0" paraPrIDRef="0" styleIDRef="0" pageBreak="0" columnBreak="0" merged="0">`
	run := func(c, body string) string {
		if body == "-" {
			return `<hp:run charPrIDRef="` + c + `"/>`
		}
		return `<hp:run charPrIDRef="` + c + `">` + body + `</hp:run>`
	}
	text := func(s string) string { return "<hp:t>" + s + "</hp:t>" }
	paras := pOpen + run("5", text("가")) + run("6", text("나")) + "</hp:p>" + // s0/p1
		pOpen + run("5", text("다")) + run("6", "-") + "</hp:p>" + // s0/p2
		pOpen + run("5", text("라")) + run("6", "<hp:t/>") + "</hp:p>" + // s0/p3
		pOpen + run("2", "-") + run("5", text("마")) + run("6", text("바")) + "</hp:p>" + // s0/p4
		pOpen + run("2", "<hp:t/>") + run("5", text("사")) + "</hp:p>" + // s0/p5
		pOpen + run("2", `<hp:ctrl><hp:bookmark name="b"/></hp:ctrl>`) + run("5", text("아")) + "</hp:p>" // s0/p6
	end := strings.Index(raw, "</hp:p>") + len("</hp:p>")
	if strings.Count(raw[:end], "<hp:p ") != 1 {
		t.Fatal("s0/p0 is not a flat paragraph")
	}
	src = withSection(t, src, raw[:end]+paras+raw[end:])
	if got := texts(t, src)["s0/p6"]; got != "아" {
		t.Fatalf("s0/p6 = %q", got)
	}
	for _, track := range []bool{true, false} {
		res := applyOps(t, src, track,
			Op{Op: "insert_after", Loc: "s0/p1", Paras: []NewPara{{Text: "A1"}, {Text: "A2"}}},
			Op{Op: "insert_after", Loc: "s0/p2", Paras: []NewPara{{Text: "B"}}},
			Op{Op: "insert_after", Loc: "s0/p3", Paras: []NewPara{{Text: "C"}, {Text: "L", Like: "s0/p4"}}},
			Op{Op: "insert_before", Loc: "s0/p1", Paras: []NewPara{{Text: "D"}}},
			Op{Op: "insert_before", Loc: "s0/p4", Paras: []NewPara{{Text: "E"}}},
			Op{Op: "insert_before", Loc: "s0/p5", Paras: []NewPara{{Text: "F"}}},
			Op{Op: "insert_before", Loc: "s0/p6", Paras: []NewPara{{Text: "G"}}},
			Op{Op: "image", After: "s0/p2", Src: "figure.png", WidthMM: 10},
		)
		got := texts(t, res.Data)
		want := []struct{ text, charPr string }{
			{"D", "5"}, {"가나", ""}, {"A1", "6"}, {"A2", "6"},
			{"다", ""}, {"B", "6"}, {"", "6"},
			{"라", ""}, {"C", "6"}, {"L", "5"},
			{"E", "5"}, {"마바", ""},
			{"F", "5"}, {"사", ""},
			{"G", "2"}, {"아", ""},
		}
		for i, w := range want {
			loc := "s0/p" + strconv.Itoa(i+1)
			if got[loc] != w.text {
				t.Fatalf("track=%v %s = %q, want %q", track, loc, got[loc], w.text)
			}
			if w.charPr == "" {
				continue
			}
			x := paraXML(t, res.Data, loc)
			if !strings.HasPrefix(x, pOpen+`<hp:run charPrIDRef="`+w.charPr+`">`) {
				t.Errorf("track=%v %s (%q) want charPr %s: %s", track, loc, w.text, w.charPr, x)
			}
		}
	}
}

func TestDelete(t *testing.T) {
	src := readSample(t)
	res := applyOps(t, src, true, Op{Op: "delete", Loc: "s0/p2"})
	x := paraXML(t, res.Data, "s0/p2")
	if !strings.Contains(x, `<hp:run charPrIDRef="0"><hp:t><hp:deleteBegin Id="1" TcId="1"/></hp:t><hp:t>`) ||
		!strings.Contains(x, `<hp:t><hp:deleteEnd Id="1" TcId="1" paraend="1"/></hp:t></hp:run>`) {
		t.Errorf("tracked delete XML: %s", x)
	}
	// The last paragraph of a list keeps its break; the break before it is
	// deleted instead, which is what Hancom Office records.
	res = applyOps(t, src, true, Op{Op: "delete", Loc: "s0/p9"})
	if x := paraXML(t, res.Data, "s0/p9"); !strings.Contains(x, `<hp:deleteEnd Id="1" TcId="1" paraend="0"/>`) {
		t.Errorf("last paragraph delete: %s", x)
	}
	if x := paraXML(t, res.Data, "s0/p8"); !strings.Contains(x, `<hp:t>그림 1. 가짜 도형<hp:deleteBegin Id="2" TcId="1"/><hp:deleteEnd Id="2" TcId="1" paraend="1"/></hp:t>`) {
		t.Errorf("break before the last paragraph: %s", x)
	}

	res = applyOps(t, src, false, Op{Op: "delete", Loc: "s0/p2"})
	got := texts(t, res.Data)
	if got["s0/p2"] != "2. 추진 일정 및 담당" {
		t.Errorf("untracked delete: s0/p2 = %q", got["s0/p2"])
	}

	for _, c := range []struct {
		loc, want string
		track     bool
	}{
		{"s0/p0", "section settings", true},
		{"s0/p4", "table", true},
		{"s0/p7", "memo", false},
		{"s0/p4/t0/r0/c0", "only paragraph", false},
	} {
		if err := runErr(t, src, c.track, Op{Op: "delete", Loc: c.loc}); !strings.Contains(err.Error(), c.want) {
			t.Errorf("delete %s: %v", c.loc, err)
		}
	}
}

func TestImage(t *testing.T) {
	src := readSample(t)
	png, err := os.ReadFile("../../testdata/apply/figure.png")
	if err != nil {
		t.Fatal(err)
	}
	for _, track := range []bool{true, false} {
		res := applyOps(t, src, track,
			Op{Op: "image", After: "s0/p8", Src: "figure.png", WidthMM: 120},
			Op{Op: "image", Loc: "s0/p4/t0/r2/c1", Src: "figure.png", WidthMM: 30},
		)
		doc := parse(t, res.Data)
		var pics []string
		for _, p := range doc.Summary.Pictures {
			pics = append(pics, p.Loc+"="+p.Ref)
		}
		if got, want := strings.Join(pics, " "), "s0/p4/t0/r2/c1/p0=image3 s0/p9=image2 s0/p10=image1"; got != want {
			t.Errorf("track=%v pictures %s, want %s", track, got, want)
		}
		if b := part(t, res.Data, "BinData/image2.png"); b != string(png) {
			t.Errorf("track=%v stored image differs from the source PNG", track)
		}
		hpf := part(t, res.Data, "Contents/content.hpf")
		if !strings.Contains(hpf, `<opf:item id="image2" href="BinData/image2.png" media-type="image/png" isEmbeded="1"/>`) {
			t.Errorf("manifest: %s", hpf)
		}
		x := paraXML(t, res.Data, "s0/p9")
		// 120 mm = 34016 HWPUNIT; 1200x600 px keeps 2:1.
		for _, want := range []string{`<hp:sz width="34016" widthRelTo="ABSOLUTE" height="17008"`, `treatAsChar="1"`, `<hp:imgDim dimwidth="90000" dimheight="45000"/>`, `binaryItemIDRef="image2"`} {
			if !strings.Contains(x, want) {
				t.Errorf("track=%v pic XML lacks %s", track, want)
			}
		}
		if track && !strings.Contains(x, `paraend="1"/></hp:t></hp:run></hp:p>`) {
			t.Errorf("tracked picture paragraph: %s", x)
		}
	}
	for _, mm := range []float64{0.0001, 1e8, 1e300} {
		if err := runErr(t, src, true, Op{Op: "image", After: "s0/p8", Src: "figure.png", WidthMM: mm}); !strings.Contains(err.Error(), "HWPX cannot hold") {
			t.Errorf("width_mm %g: %v", mm, err)
		}
	}
	if err := runErr(t, src, true, Op{Op: "image", After: "s0/p8", Src: "spec.json", WidthMM: 10}); !strings.Contains(err.Error(), "not a PNG") {
		t.Errorf("non-PNG: %v", err)
	}
}

func TestPackage(t *testing.T) {
	src := readSample(t)
	res := applyOps(t, src, true,
		Op{Op: "set_text", Loc: "s0/p2", Text: str("x")},
		Op{Op: "image", After: "s0/p8", Src: "figure.png", WidthMM: 50},
	)
	in, _ := zip.NewReader(bytes.NewReader(src), int64(len(src)))
	out, _ := zip.NewReader(bytes.NewReader(res.Data), int64(len(res.Data)))
	if out.File[0].Name != "mimetype" || out.File[0].Method != zip.Store {
		t.Errorf("first entry %s method %d", out.File[0].Name, out.File[0].Method)
	}
	var kept []*zip.File
	for _, f := range in.File {
		if f.Name != "Preview/PrvImage.png" { // it shows the document before the edit
			kept = append(kept, f)
		}
	}
	if len(kept) != len(in.File)-1 || len(out.File) != len(kept)+1 {
		t.Fatalf("%d entries, want %d", len(out.File), len(in.File))
	}
	for i, f := range kept {
		g := out.File[i]
		if g.Name != f.Name || g.Method != f.Method {
			t.Errorf("entry %d: %s/%d, want %s/%d", i, g.Name, g.Method, f.Name, f.Method)
		}
	}
	if last := out.File[len(out.File)-1]; last.Name != "BinData/image2.png" || last.Method != zip.Store {
		t.Errorf("new image entry %s method %d", last.Name, last.Method)
	}
	// Untouched paragraphs keep their bytes.
	for _, loc := range []string{"s0/p0", "s0/p1", "s0/p3", "s0/p4", "s0/p7"} {
		if paraXML(t, res.Data, loc) != paraXML(t, src, loc) {
			t.Errorf("%s changed", loc)
		}
	}
	if part(t, res.Data, "settings.xml") != part(t, src, "settings.xml") {
		t.Error("settings.xml changed")
	}
}

func TestHeader(t *testing.T) {
	src := readSample(t)
	res := applyOps(t, src, true,
		Op{Op: "set_text", Loc: "s0/p2", Text: str("x")},
		Op{Op: "delete", Loc: "s0/p3"},
	)
	h := part(t, res.Data, "Contents/header.xml")
	want := `<hh:trackChanges itemCnt="2"><hh:trackChange type="Insert" date="2026-11-11T05:00:00Z" authorID="1" hide="0" id="1"/>` +
		`<hh:trackChange type="Delete" date="2026-11-11T05:00:00Z" authorID="1" hide="0" id="2"/></hh:trackChanges>` +
		`<hh:trackChangeAuthors itemCnt="1"><hh:trackChangeAuthor name="Tester" mark="1" id="1"/></hh:trackChangeAuthors></hh:refList>`
	if !strings.Contains(h, want) {
		t.Errorf("header lacks\n%s", want)
	}
	if n := parse(t, res.Data).Summary.TrackChanges; n != 3 {
		t.Errorf("trackChanges = %d", n)
	}

	// A second run by the same author reuses the author and continues ids.
	res2, err := Apply(res.Data, &Spec{Ops: []Op{{Op: "set_text", Loc: "s0/p1", Text: str("y")}}}, Options{Track: true, Author: "Tester", Date: testDate})
	if err != nil {
		t.Fatal(err)
	}
	h2 := part(t, res2.Data, "Contents/header.xml")
	if res2.AuthorID != "1" || !strings.Contains(h2, `<hh:trackChangeAuthors itemCnt="1">`) || !strings.Contains(h2, `<hh:trackChanges itemCnt="4">`) {
		t.Errorf("second run: author %s\n%s", res2.AuthorID, h2[strings.Index(h2, "<hh:trackChanges"):])
	}
	ids := map[string]int{}
	for _, m := range regexp.MustCompile(`Begin Id="(\d+)"`).FindAllStringSubmatch(part(t, res2.Data, "Contents/section0.xml"), -1) {
		ids[m[1]]++
	}
	for id, n := range ids {
		if n != 1 {
			t.Errorf("marker id %s used by %d ranges", id, n)
		}
	}

	// Another author is added.
	res3, err := Apply(res.Data, &Spec{Ops: []Op{{Op: "set_text", Loc: "s0/p1", Text: str("z")}}}, Options{Track: true, Author: "Other & Co", Date: testDate})
	if err != nil {
		t.Fatal(err)
	}
	h3 := part(t, res3.Data, "Contents/header.xml")
	if res3.AuthorID != "2" || !strings.Contains(h3, `<hh:trackChangeAuthors itemCnt="2"><hh:trackChangeAuthor name="Tester" mark="1" id="1"/><hh:trackChangeAuthor name="Other &amp; Co" mark="1" id="2"/>`) {
		t.Errorf("new author: %s", res3.AuthorID)
	}

	// Without tracking the header is untouched.
	res4 := applyOps(t, src, false, Op{Op: "set_text", Loc: "s0/p2", Text: str("x")})
	if part(t, res4.Data, "Contents/header.xml") != part(t, src, "Contents/header.xml") {
		t.Error("untracked run changed header.xml")
	}
}

func TestLocsAreOriginal(t *testing.T) {
	src := readSample(t)
	res := applyOps(t, src, true,
		Op{Op: "insert_after", Loc: "s0/p0", Paras: []NewPara{{Text: "a"}, {Text: "b"}}},
		Op{Op: "set_text", Loc: "s0/p1", Text: str("개요")},
		Op{Op: "delete", Loc: "s0/p2"},
	)
	got := viewTexts(t, res.Data, model.ViewOriginal)
	if got["s0/p3"] != "1. 개요" || !strings.HasPrefix(got["s0/p4"], "이 문서는") {
		t.Errorf("original p3 %q p4 %q", got["s0/p3"], got["s0/p4"])
	}
	got = viewTexts(t, res.Data, model.ViewAccepted)
	if _, ok := got["s0/p4"]; got["s0/p1"] != "a" || got["s0/p3"] != "개요" || ok {
		t.Errorf("accepted p1 %q p3 %q p4 %q (present %v)", got["s0/p1"], got["s0/p3"], got["s0/p4"], ok)
	}
}

func TestErrors(t *testing.T) {
	src := readSample(t)
	for _, c := range []struct {
		op   Op
		want string
	}{
		{Op{Op: "set_text", Loc: "s0/p99", Text: str("x")}, "not found"},
		{Op{Op: "set_text", Loc: "p3", Text: str("x")}, "bad loc"},
		{Op{Op: "set_text", Loc: "s1/p0", Text: str("x")}, "no section 1"},
		{Op{Op: "insert_before", Loc: "s0/p0", Paras: []NewPara{{Text: "x"}}}, "section settings"},
		{Op{Op: "insert_after", Loc: "s0/p1", Paras: []NewPara{{Text: "x", Like: "s0/p50"}}}, "like"},
	} {
		if err := runErr(t, src, true, c.op); !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c.op, err)
		}
	}
	if err := runErr(t, src, true,
		Op{Op: "set_text", Loc: "s0/p2", Text: str("x")},
		Op{Op: "replace", Loc: "s0/p2", Find: "문서", With: str("y")},
	); !strings.Contains(err.Error(), "already changed") {
		t.Errorf("conflict: %v", err)
	}
	if _, err := Apply(src, &Spec{Ops: []Op{{Op: "delete", Loc: "s0/p2"}}}, Options{Track: true}); err == nil || !strings.Contains(err.Error(), "author") {
		t.Errorf("no author: %v", err)
	}
}

func TestParseSpec(t *testing.T) {
	f, err := os.Open(filepath.Join("..", "..", "testdata", "apply", "spec.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s, err := ParseSpec(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Ops) != 8 {
		t.Errorf("%d ops", len(s.Ops))
	}
	for _, c := range []struct{ in, want string }{
		{`{"ops":[]}`, "no ops"},
		{`{"ops":[{"op":"delete","loc":"s0/p1"}]} {"ops":[{"op":"delete","loc":"s0/p2"}]}`, "more text after"},
		{`{"ops":[{"op":"set_text","loc":"s0/p1"}]}`, "text is required"},
		{`{"ops":[{"op":"set_txt","loc":"s0/p1"}]}`, "unknown op"},
		{`{"ops":[{"op":"set_text","loc":"s0/p1","txt":"x"}]}`, "unknown field"},
		{`{"ops":[{"op":"image","after":"s0/p1","loc":"s0/p2","src":"a.png","width_mm":1}]}`, "exactly one"},
		{`{"ops":[{"op":"image","after":"s0/p1","src":"a.png"}]}`, "width_mm"},
		{`{"ops":[{"op":"set_text","loc":"s0/p1","text":"a\u0001"}]}`, "control character"},
	} {
		_, err := ParseSpec(strings.NewReader(c.in))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.in, err)
		}
	}
}

// TestSpecExample applies the documented example spec to the sample.
func TestSpecExample(t *testing.T) {
	f, err := os.Open("../../testdata/apply/spec.json")
	if err != nil {
		t.Fatal(err)
	}
	spec, err := ParseSpec(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	res, err := Apply(readSample(t), spec, Options{Track: false, BaseDir: "../../testdata/apply"})
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, b := range parse(t, res.Data).Blocks {
		lines = append(lines, b.Loc+"\t"+b.Text)
	}
	want := []string{
		"s0/p0\t샘플 사업 계획서",
		"s0/p1\t1. 개요",
		"s0/p2\t1.1 목적",
		"s0/p3\t양식의 서식을 유지한 채 글을 채운다.",
		"s0/p4\t이 문서는 apply 명령 시험용 가짜 문서다.",
		"s0/p5\t2. 추진 일정 및 담당",
		"s0/p6\t",
		"s0/p6/t0/r0/c0\t항목",
		"s0/p6/t0/r0/c1\t내용",
		"s0/p6/t0/r0/c2\t담당",
		"s0/p6/t0/r1/c0\t요구사항 정리",
		"s0/p6/t0/r1/c1\t범위와 일정 확정",
		"s0/p6/t0/r1/c2\t(B)",
		"s0/p6/t0/r2/c0\t시제품 개발",
		"s0/p6/t0/r2/c1\t핵심 기능 구현",
		"s0/p6/t0/r2/c2\t(A/B)",
		"s0/p7\t표 1. 가짜 일정",
		"s0/p8\t3. 기대 효과",
		"s0/p9\t문서 구조를 도구가 읽을 수 있다 (가).",
		"s0/p10\t그림 1. 가짜 도형",
		"s0/p11\t",
		"s0/p12\t",
		"s0/p13\t그림 2. apply 로 넣은 그림",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("blocks:\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

// TestInsertAfterLast checks the form Hancom Office records when text is
// added after the last paragraph of a list: the break of that paragraph
// is the inserted one and the new last paragraph keeps the list's break.
func TestInsertAfterLast(t *testing.T) {
	src := readSample(t)
	res := applyOps(t, src, true,
		Op{Op: "insert_after", Loc: "s0/p9", Paras: []NewPara{{Text: "가"}, {Text: "나"}}},
		Op{Op: "insert_after", Loc: "s0/p4/t0/r0/c0", Paras: []NewPara{{Text: "셀"}}},
	)
	x := paraXML(t, res.Data, "s0/p9")
	if !strings.HasSuffix(x, `<hp:t><hp:insertBegin Id="5" TcId="1"/><hp:insertEnd Id="5" TcId="1" paraend="1"/></hp:t></hp:run></hp:p>`) {
		t.Errorf("s0/p9: %s", x[strings.LastIndex(x, "</hp:pic>"):])
	}
	if x := paraXML(t, res.Data, "s0/p10"); !strings.Contains(x, `가<hp:insertEnd Id="1" TcId="1" paraend="1"/>`) {
		t.Errorf("s0/p10: %s", x)
	}
	if x := paraXML(t, res.Data, "s0/p11"); !strings.Contains(x, `나<hp:insertEnd Id="2" TcId="1" paraend="0"/>`) {
		t.Errorf("s0/p11: %s", x)
	}
	if x := paraXML(t, res.Data, "s0/p4/t0/r0/c0/p0"); !strings.Contains(x, `항목<hp:insertBegin Id="4" TcId="1"/><hp:insertEnd Id="4" TcId="1" paraend="1"/>`) {
		t.Errorf("cell p0: %s", x)
	}
	if x := paraXML(t, res.Data, "s0/p4/t0/r0/c0/p1"); !strings.Contains(x, `셀<hp:insertEnd Id="3" TcId="1" paraend="0"/>`) {
		t.Errorf("cell p1: %s", x)
	}
	got := texts(t, res.Data)
	if got["s0/p4/t0/r0/c0/p0"] != "항목" || got["s0/p4/t0/r0/c0/p1"] != "셀" {
		t.Errorf("cell = %q, %q", got["s0/p4/t0/r0/c0/p0"], got["s0/p4/t0/r0/c0/p1"])
	}
}

// boxDoc adds two paragraphs to the end of the sample: s0/p10 with a text
// box, own text and a 1x2 table whose first cell has three paragraphs
// (the first one empty) and whose second has one, and s0/p11 whose only
// text is in a text box.
func boxDoc(t *testing.T) []byte {
	t.Helper()
	src := readSample(t)
	raw := part(t, src, "Contents/section0.xml")
	const pOpen = `<hp:p id="0" paraPrIDRef="0" styleIDRef="0" pageBreak="0" columnBreak="0" merged="0">`
	p := func(body string) string {
		return pOpen + `<hp:run charPrIDRef="0">` + body + `</hp:run></hp:p>`
	}
	text := func(s string) string { return `<hp:t>` + s + `</hp:t>` }
	box := func(paras ...string) string {
		return `<hp:rect id="900"><hp:drawText><hp:subList>` + strings.Join(paras, "") + `</hp:subList></hp:drawText></hp:rect>`
	}
	cell := func(col int, paras ...string) string {
		return `<hp:tc><hp:subList>` + strings.Join(paras, "") + `</hp:subList><hp:cellAddr colAddr="` + strconv.Itoa(col) + `" rowAddr="0"/></hp:tc>`
	}
	added := p(box(p(text("상자 첫째")), p(text("상자 둘째")))+
		`<hp:tbl id="901" rowCnt="1" colCnt="2"><hp:tr>`+
		cell(0, pOpen+`<hp:run charPrIDRef="0"/></hp:p>`, p(text("둘째 문단 글")), p(text("셋째 문단 글")+box(p(text("칸 안 상자")))))+
		cell(1, p(text("홑문단 칸")+box(p(text("홑칸 상자")))))+
		`</hp:tr></hp:tbl>`+text("닻 문단 글")) +
		p(box(p(text("상자만 있는 글")))+`<hp:t/>`)
	i := strings.LastIndex(raw, "</hs:sec>")
	if i < 0 {
		t.Fatal("no section end tag")
	}
	return withSection(t, src, raw[:i]+added+raw[i:])
}

// What the reader lists for boxDoc after the sample's own blocks.
var boxDocBlocks = []string{
	"para s0/p10 닻 문단 글",
	"cell s0/p10/t0/r0/c0/p0 ",
	"cell s0/p10/t0/r0/c0/p1 둘째 문단 글",
	"cell s0/p10/t0/r0/c0/p2 셋째 문단 글",
	"box s0/p10/t0/r0/c0/p2#box 칸 안 상자",
	"cell s0/p10/t0/r0/c1 홑문단 칸",
	"box s0/p10/t0/r0/c1#box 홑칸 상자",
	"box s0/p10#box 상자 첫째\n상자 둘째",
	"para s0/p11 ",
	"box s0/p11#box 상자만 있는 글",
}

func TestBoxDocBlocks(t *testing.T) {
	var got []string
	for _, b := range parse(t, boxDoc(t)).Blocks {
		got = append(got, string(b.Kind)+" "+b.Loc+" "+b.Text)
	}
	n := len(parse(t, readSample(t)).Blocks)
	if len(got) != n+len(boxDocBlocks) || strings.Join(got[n:], "|") != strings.Join(boxDocBlocks, "|") {
		t.Errorf("blocks:\n got %q\nwant %q", got[min(n, len(got)):], boxDocBlocks)
	}
}

// A cell with several paragraphs is listed by paragraph, and each of
// those locations edits its own paragraph. The bare cell loc still names
// the first paragraph and says so when the text is in another one.
func TestCellParagraphLocs(t *testing.T) {
	src := boxDoc(t)
	const cell = "s0/p10/t0/r0/c0"
	err := runErr(t, src, false, Op{Op: "replace", Loc: cell, Find: "둘째", With: str("고친")})
	if !strings.Contains(err.Error(), `"둘째" not found in ""`) || !strings.Contains(err.Error(), "address the others as "+cell+"/pN") {
		t.Errorf("bare cell loc: %v", err)
	}
	for _, track := range []bool{false, true} {
		res := applyOps(t, src, track,
			Op{Op: "replace", Loc: cell + "/p1", Find: "둘째", With: str("고친")},
			Op{Op: "set_text", Loc: cell + "/p0", Text: str("채운 글")},
		)
		got := viewTexts(t, res.Data, model.ViewAccepted)
		want := map[string]string{
			cell + "/p0": "채운 글", cell + "/p1": "고친 문단 글", cell + "/p2": "셋째 문단 글",
			cell + "/p2#box": "칸 안 상자", "s0/p10/t0/r0/c1": "홑문단 칸",
		}
		for loc, w := range want {
			if got[loc] != w {
				t.Errorf("track=%v %s = %q, want %q", track, loc, got[loc], w)
			}
		}
		if _, ok := got[cell]; ok {
			t.Errorf("track=%v: cell with three paragraphs is also listed as one block", track)
		}
	}
}

// Text-box text is listed apart from its anchor paragraph; an edit of the
// anchor's own text keeps the box as it is.
func TestTextBoxAnchor(t *testing.T) {
	src := boxDoc(t)
	// The box text is not part of the anchor paragraph.
	if err := runErr(t, src, false, Op{Op: "replace", Loc: "s0/p11", Find: "상자만", With: str("x")}); !strings.Contains(err.Error(), `not found in ""`) {
		t.Errorf("box text through its anchor: %v", err)
	}
	for _, track := range []bool{false, true} {
		res := applyOps(t, src, track,
			Op{Op: "set_text", Loc: "s0/p11", Text: str("새 글")},
			Op{Op: "replace", Loc: "s0/p10", Find: "닻", With: str("바뀐")},
			Op{Op: "replace", Loc: "s0/p10/t0/r0/c1", Find: "홑문단", With: str("고친")},
		)
		got := viewTexts(t, res.Data, model.ViewAccepted)
		want := map[string]string{
			"s0/p11": "새 글", "s0/p11#box": "상자만 있는 글",
			"s0/p10": "바뀐 문단 글", "s0/p10#box": "상자 첫째\n상자 둘째",
			"s0/p10/t0/r0/c1": "고친 칸", "s0/p10/t0/r0/c1#box": "홑칸 상자",
		}
		for loc, w := range want {
			if got[loc] != w {
				t.Errorf("track=%v %s = %q, want %q", track, loc, got[loc], w)
			}
		}
	}
}

// Every location the reader lists is one apply takes: an edit at it
// changes that block and no other. For the loc of a text box with several
// paragraphs that goes for replace only.
func TestReaderLocsAreApplyLocs(t *testing.T) {
	src := boxDoc(t)
	blocks := parse(t, src).Blocks
	edited := 0
	for _, track := range []bool{false, true} {
		for _, b := range blocks {
			op := Op{Op: "set_text", Loc: b.Loc, Text: str("채움")}
			want := "채움"
			if f := strings.Fields(b.Text); len(f) > 0 {
				op = Op{Op: "replace", Loc: b.Loc, Find: f[0], With: str("바뀜"), All: true}
				want = strings.ReplaceAll(b.Text, f[0], "바뀜")
			}
			res, err := Apply(src, &Spec{Ops: []Op{op}}, Options{Track: track, Author: "Tester", Date: testDate})
			if err != nil {
				t.Errorf("track=%v %s: %v", track, b.Loc, err)
				continue
			}
			edited++
			after := parse(t, res.Data).InView(model.ViewAccepted).Blocks
			if len(after) != len(blocks) {
				t.Errorf("track=%v %s: %d blocks, want %d", track, b.Loc, len(after), len(blocks))
				continue
			}
			for i, a := range after {
				w := blocks[i].Text
				if blocks[i].Loc == b.Loc {
					w = want
				}
				if a.Loc != blocks[i].Loc || a.Text != w {
					t.Errorf("track=%v edit at %s: %s = %q, want %s = %q", track, b.Loc, a.Loc, a.Text, blocks[i].Loc, w)
				}
			}
		}
	}
	if edited != 2*len(blocks) {
		t.Errorf("edited %d of %d blocks", edited, len(blocks))
	}
}

// Paragraphs added before a deleted last paragraph stay paragraphs of their
// own, in the section and in a cell.
func TestInsertBeforeDeletedLast(t *testing.T) {
	abc := xp(xt("A")) + xp(xt("B")) + xp(xt("C"))
	src := withParas(t, xp(xtable(abc)), abc)
	n := func(s string) []NewPara { return []NewPara{{Text: s}} }
	list := func(data []byte, v model.View, prefix string) string {
		var out []string
		for _, b := range parse(t, data).InView(v).Blocks {
			if strings.HasPrefix(b.Loc, prefix) && b.Loc != "s0/p10" {
				out = append(out, b.Text)
			}
		}
		return strings.Join(out, "|")
	}
	for _, at := range []struct{ b, c, prefix, first string }{ // first: what else the prefix matches
		{"s0/p10/t0/r0/c0/p1", "s0/p10/t0/r0/c0/p2", "s0/p10/t0/r0/c0/p", ""},
		{"s0/p12", "s0/p13", "s0/p1", "1. 개요|A|B|C|"},
	} {
		for _, c := range []struct {
			ops  []Op
			want string
		}{
			{[]Op{{Op: "insert_after", Loc: at.b, Paras: n("N")}, {Op: "delete", Loc: at.c}}, "A|B|N"},
			{[]Op{{Op: "delete", Loc: at.c}, {Op: "insert_before", Loc: at.c, Paras: n("N")}}, "A|B|N"},
			{[]Op{
				{Op: "insert_after", Loc: at.c, Paras: n("3")},
				{Op: "insert_before", Loc: at.c, Paras: n("2")},
				{Op: "delete", Loc: at.c},
				{Op: "insert_after", Loc: at.b, Paras: n("1")},
			}, "A|B|1|2|3"},
		} {
			for _, track := range []bool{false, true} {
				res := applyOps(t, src, track, c.ops...)
				if got := list(res.Data, model.ViewAccepted, at.prefix); got != at.first+c.want {
					t.Errorf("track=%v %s: %s, want %s", track, at.c, got, at.first+c.want)
				}
				if track {
					if got := list(res.Data, model.ViewOriginal, at.prefix); got != at.first+"A|B|C" {
						t.Errorf("%s: original view %s", at.c, got)
					}
					sameTexts(t, "rejected", rejected(t, res.Data), texts(t, src))
				}
			}
		}
	}
}

// deleteList is one of the lists of deleteDoc: the paragraphs A to D as the
// whole of a cell, as the whole of a text box or at the end of the section.
type deleteList struct {
	name string
	loc  func(i int) string
	text func(t *testing.T, data []byte, v model.View) string // joined by "|"
}

func deleteDoc(t *testing.T) ([]byte, []deleteList) {
	t.Helper()
	abcd := xp(xt("A")) + xp(xt("B")) + xp(xt("C")) + xp(xt("D"))
	src := withParas(t, xp(xtable(abcd), xt("표")), xp(xbox(abcd), xt("닻")), abcd)
	blocks := func(pick func(b model.Block) bool) func(*testing.T, []byte, model.View) string {
		return func(t *testing.T, data []byte, v model.View) string {
			var out []string
			for _, b := range parse(t, data).InView(v).Blocks {
				if pick(b) {
					out = append(out, strings.ReplaceAll(b.Text, "\n", "|"))
				}
			}
			return strings.Join(out, "|")
		}
	}
	at := func(prefix string, from int) func(int) string {
		return func(i int) string { return prefix + strconv.Itoa(from+i) }
	}
	return src, []deleteList{
		{"cell", at("s0/p10/t0/r0/c0/p", 0), blocks(func(b model.Block) bool { return strings.HasPrefix(b.Loc, "s0/p10/t0/r0/c0") })},
		{"text box", at("s0/p11#box/p", 0), blocks(func(b model.Block) bool { return b.Loc == "s0/p11#box" })},
		{"section", at("s0/p", 12), blocks(func(b model.Block) bool {
			n, err := strconv.Atoi(strings.TrimPrefix(b.Loc, "s0/p"))
			return err == nil && n >= 12
		})},
	}
}

// checkDeletes applies ops and compares the paragraphs of the list with want,
// and tracked the original with A|B|C|D, also once 'changes' settled them.
func checkDeletes(t *testing.T, src []byte, l deleteList, name string, ops []Op, want string) {
	t.Helper()
	if got := l.text(t, applyOps(t, src, false, ops...).Data, model.ViewAccepted); got != want {
		t.Errorf("%s, %s, untracked: %s, want %s", l.name, name, got, want)
	}
	res := applyOps(t, src, true, ops...)
	if got := l.text(t, res.Data, model.ViewAccepted); got != want {
		t.Errorf("%s, %s, accepted view: %s, want %s", l.name, name, got, want)
	}
	if got := l.text(t, res.Data, model.ViewOriginal); got != "A|B|C|D" {
		t.Errorf("%s, %s, original view: %s", l.name, name, got)
	}
	sameTexts(t, l.name+", "+name+", rejected", rejected(t, res.Data), texts(t, src))
	acc, err := extract.Changes(res.Data, extract.ChangeOptions{Action: extract.AcceptChanges})
	if err != nil {
		t.Fatalf("%s, %s: %v", l.name, name, err)
	}
	if got := l.text(t, acc.Data, model.ViewAccepted); got != want {
		t.Errorf("%s, %s, accepted: %s, want %s", l.name, name, got, want)
	}
}

// Deleting several paragraphs gives the same result in any order.
// The paragraph after a deleted one loses its stored lines, which leave room
// for the deleted one; the others keep theirs, except in a text box, where
// each paragraph is drawn at its stored place.
func TestDeleteDropsNextLines(t *testing.T) {
	line := func(text string, vertpos int) string {
		return strings.TrimSuffix(xp(xt(text)), "</hp:p>") + fmt.Sprintf(`<hp:linesegarray><hp:lineseg textpos="0" vertpos="%d"/></hp:linesegarray></hp:p>`, vertpos)
	}
	abcd := line("A", 0) + line("B", 1600) + line("C", 3200) + line("D", 4800)
	src := withParas(t, abcd, xp(xtable(abcd)), xp(xbox(abcd)))
	for _, tc := range []struct {
		name  string
		track bool
		ops   []Op
		want  map[string]bool // whether the paragraph has stored lines
	}{
		{"one", false, []Op{{Op: "delete", Loc: "s0/p11"}},
			map[string]bool{"s0/p10": true, "s0/p11": false, "s0/p12": true}},
		{"two", false, []Op{{Op: "delete", Loc: "s0/p11"}, {Op: "delete", Loc: "s0/p12"}},
			map[string]bool{"s0/p10": true, "s0/p11": false}},
		{"in a cell", false, []Op{{Op: "delete", Loc: "s0/p14/t0/r0/c0/p1"}},
			map[string]bool{"s0/p10": true, "s0/p13": true, "s0/p14/t0/r0/c0/p0": true, "s0/p14/t0/r0/c0/p1": false, "s0/p14/t0/r0/c0/p2": true}},
		{"next one edited", false, []Op{{Op: "delete", Loc: "s0/p11"}, {Op: "set_text", Loc: "s0/p12", Text: str("c")}},
			map[string]bool{"s0/p10": true, "s0/p11": false, "s0/p12": true}},
		{"tracked", true, []Op{{Op: "delete", Loc: "s0/p11"}},
			map[string]bool{"s0/p10": true, "s0/p11": false, "s0/p12": true, "s0/p13": true}},
	} {
		data := applyOps(t, src, tc.track, tc.ops...).Data
		for loc, want := range tc.want {
			if got := strings.Contains(paraXML(t, data, loc), "linesegarray"); got != want {
				t.Errorf("%s: %s has stored lines: %v, want %v", tc.name, loc, got, want)
			}
		}
	}
	box := paraXML(t, applyOps(t, src, false, Op{Op: "delete", Loc: "s0/p15#box/p1"}).Data, "s0/p15")
	if n := strings.Count(box, "<hp:linesegarray>"); n != 1 || !strings.Contains(box, `vertpos="0"`) {
		t.Errorf("text box: %d paragraphs have stored lines, want the first only: %s", n, box)
	}
}

func TestDeleteOrder(t *testing.T) {
	src, lists := deleteDoc(t)
	for _, l := range lists {
		del := func(is ...int) (ops []Op) {
			for _, i := range is {
				ops = append(ops, Op{Op: "delete", Loc: l.loc(i)})
			}
			return
		}
		ins := func(op string, i int, s string) Op {
			return Op{Op: op, Loc: l.loc(i), Paras: []NewPara{{Text: s}}}
		}
		for _, c := range []struct {
			name string
			ops  []Op
			want string
		}{
			{"D", del(3), "A|B|C"},
			{"D C", del(3, 2), "A|B"},
			{"C D", del(2, 3), "A|B"},
			{"D C B", del(3, 2, 1), "A"},
			{"C D B", del(2, 3, 1), "A"},
			{"D B", del(3, 1), "A|C"},
			{"B A", del(1, 0), "C|D"},
			{"C A D", del(2, 0, 3), "B"},
			{"D, after C, C", []Op{del(3)[0], ins("insert_after", 2, "N"), del(2)[0]}, "A|B|N"},
			{"D, before D, C, after B", []Op{del(3)[0], ins("insert_before", 3, "2"), del(2)[0], ins("insert_after", 1, "1")}, "A|B|1|2"},
			{"D, after D, C, before C", []Op{del(3)[0], ins("insert_after", 3, "2"), del(2)[0], ins("insert_before", 2, "1")}, "A|B|1|2"},
			{"D, new text for C", []Op{del(3)[0], {Op: "set_text", Loc: l.loc(2), Text: str("c")}}, "A|B|c"},
			{"D, part of C", []Op{del(3)[0], {Op: "replace", Loc: l.loc(2), Find: "C", With: str("cc")}}, "A|B|cc"},
		} {
			checkDeletes(t, src, l, c.name, c.ops, c.want)
		}

		// Two ops on the text of one paragraph still conflict.
		replace := Op{Op: "replace", Loc: l.loc(3), Find: "D", With: str("x")}
		for _, track := range []bool{false, true} {
			if err := runErr(t, src, track, replace, del(3)[0]); !strings.Contains(err.Error(), "already changed by replace") {
				t.Errorf("%s: replace and delete: %v", l.name, err)
			}
			if err := runErr(t, src, track, del(3)[0], replace); !strings.Contains(err.Error(), "already changed by delete") {
				t.Errorf("%s: delete and replace: %v", l.name, err)
			}
		}

		if l.name == "section" {
			continue
		}
		// A list cannot be left without a paragraph: tracked, the last stays
		// empty; untracked that is refused unless there are new ones.
		all := del(3, 1, 0, 2)
		if err := runErr(t, src, false, all...); !strings.Contains(err.Error(), "are all paragraphs of their "+l.name) {
			t.Errorf("%s: untracked, all: %v", l.name, err)
		}
		if got := l.text(t, applyOps(t, src, false, append(all, ins("insert_after", 1, "N"))...).Data, model.ViewAccepted); got != "N" {
			t.Errorf("%s: untracked, all but a new one: %q", l.name, got)
		}
		res := applyOps(t, src, true, all...)
		if got := l.text(t, res.Data, model.ViewAccepted); got != "" {
			t.Errorf("%s: tracked, all: %q", l.name, got)
		}
		sameTexts(t, l.name+", all, rejected", rejected(t, res.Data), texts(t, src))
	}
}

// Random specs of deletions, new paragraphs and new texts, their ops in any
// order, against a plain list.
func TestDeleteRandomOrder(t *testing.T) {
	src, lists := deleteDoc(t)
	r := rand.New(rand.NewSource(1))
	for n := range 30 {
		l := lists[n%len(lists)]
		var ops []Op
		keep := r.Intn(4)
		for i := range 4 {
			switch {
			case i != keep && r.Intn(3) > 0:
				ops = append(ops, Op{Op: "delete", Loc: l.loc(i)})
			case r.Intn(3) == 0:
				ops = append(ops, Op{Op: "set_text", Loc: l.loc(i), Text: str(strings.ToLower(string(rune('A' + i))))})
			}
		}
		for k := range r.Intn(4) {
			ops = append(ops, Op{Op: []string{"insert_before", "insert_after"}[r.Intn(2)], Loc: l.loc(r.Intn(4)), Paras: []NewPara{{Text: strconv.Itoa(k)}}})
		}
		if len(ops) == 0 {
			continue
		}
		r.Shuffle(len(ops), func(i, j int) { ops[i], ops[j] = ops[j], ops[i] })
		var name, want []string
		for i := range 4 {
			var before, after []string
			text := []string{string(rune('A' + i))}
			for _, o := range ops {
				if o.Loc != l.loc(i) {
					continue
				}
				switch o.Op {
				case "delete":
					text = nil
				case "set_text":
					text = []string{*o.Text}
				case "insert_before":
					before = append(before, o.Paras[0].Text)
				case "insert_after":
					after = append(after, o.Paras[0].Text)
				}
			}
			want = append(append(append(want, before...), text...), after...)
		}
		for _, o := range ops {
			name = append(name, o.Op+" "+o.Loc)
		}
		checkDeletes(t, src, l, strings.Join(name, ", "), ops, strings.Join(want, "|"))
	}
}

// A spec for a document that already has tracked deletions gives what the
// same ops give when the deleted paragraphs were never there.
func TestDeletedBefore(t *testing.T) {
	src, lists := deleteDoc(t)
	r := rand.New(rand.NewSource(2))
	sorted := func(s string) string {
		list := strings.Split(s, "|")
		sort.Strings(list)
		return strings.Join(list, "|")
	}
	check := func(l deleteList, src []byte, name string, ops []Op, want, rejected string) {
		t.Helper()
		for _, track := range []bool{false, true} {
			res := applyOps(t, src, track, ops...)
			text := func(data []byte) string { return l.text(t, data, model.ViewAccepted) }
			if got := text(res.Data); got != want {
				t.Errorf("%s, %s, track=%v: %s, want %s", l.name, name, track, got, want)
			}
			acc, err := extract.Changes(res.Data, extract.ChangeOptions{Action: extract.AcceptChanges})
			if err != nil {
				t.Fatalf("%s, %s: %v", l.name, name, err)
			}
			if got := text(acc.Data); got != want {
				t.Errorf("%s, %s, track=%v, accepted: %s, want %s", l.name, name, track, got, want)
			}
			if !track {
				// The paragraphs the input had deleted are back, each on its own;
				// new ones may be on the other side of them.
				if got := l.text(t, res.Data, model.ViewOriginal); sorted(got) != sorted(rejected) {
					t.Errorf("%s, %s, untracked, original view: %s, want %s", l.name, name, got, rejected)
				}
				continue
			}
			if got := l.text(t, res.Data, model.ViewOriginal); got != "A|B|C|D" {
				t.Errorf("%s, %s, original view: %s", l.name, name, got)
			}
		}
	}
	for n := range 90 {
		l := lists[n%len(lists)]
		var gone [4]bool
		var name []string
		var first, ops []Op
		keep := r.Intn(4)
		for i := range gone {
			if gone[i] = i != keep && r.Intn(2) == 0; gone[i] {
				first = append(first, Op{Op: "delete", Loc: l.loc(i)})
				name = append(name, "deleted "+string(rune('A'+i)))
			}
		}
		if len(first) == 0 {
			continue
		}
		src := applyOps(t, src, true, first...).Data
		var want, rejected []string
		for i := range gone {
			var before, after []string
			text := []string{string(rune('A' + i))}
			back := text
			if gone[i] {
				text = nil
			} else if i != keep && r.Intn(2) == 0 {
				ops, text, back = append(ops, Op{Op: "delete", Loc: l.loc(i)}), nil, nil
			}
			for range r.Intn(3) {
				s := strconv.Itoa(len(ops))
				op := "insert_before"
				if r.Intn(2) == 0 {
					op, after = "insert_after", append(after, s)
				} else {
					before = append(before, s)
				}
				ops = append(ops, Op{Op: op, Loc: l.loc(i), Paras: []NewPara{{Text: s}}})
			}
			want = append(append(append(want, before...), text...), after...)
			rejected = append(append(append(rejected, before...), back...), after...)
		}
		if len(ops) == 0 {
			continue
		}
		for _, o := range ops {
			name = append(name, o.Op+" "+o.Loc)
		}
		check(l, src, strings.Join(name, ", "), ops, strings.Join(want, "|"), strings.Join(rejected, "|"))
	}
}

// charShapeDoc gives s0/p1 ("1. 개요") character shape 6.
func charShapeDoc(t *testing.T) []byte {
	t.Helper()
	src := readSample(t)
	raw := part(t, src, "Contents/section0.xml")
	from := `<hp:run charPrIDRef="0"><hp:t>1. 개요</hp:t>`
	if !strings.Contains(raw, from) {
		t.Fatal("anchor not found")
	}
	return withSection(t, src, strings.Replace(raw, from, `<hp:run charPrIDRef="6"><hp:t>1. 개요</hp:t>`, 1))
}

func TestCharShapeOption(t *testing.T) {
	src := charShapeDoc(t)
	old := "이 문서는 why-hwp 시험용으로 만든 가짜 문서다. 실제 내용은 없다."

	// The text is the last thing in its run: the new run follows that run.
	res := applyOps(t, src, true, Op{Op: "set_text", Loc: "s0/p2", Text: str("새 글"), CharShape: "s0/p1"})
	x := paraXML(t, res.Data, "s0/p2")
	want := `<hp:run charPrIDRef="0"><hp:t><hp:deleteBegin Id="2" TcId="2"/>` + old + `<hp:deleteEnd Id="2" TcId="2" paraend="0"/></hp:t></hp:run>` +
		`<hp:run charPrIDRef="6"><hp:t><hp:insertBegin Id="1" TcId="1"/>새 글<hp:insertEnd Id="1" TcId="1" paraend="0"/></hp:t></hp:run>`
	if !strings.Contains(x, want) {
		t.Errorf("tracked XML:\n%s\nwant part\n%s", x, want)
	}
	if got := viewTexts(t, res.Data, model.ViewAccepted)["s0/p2"]; got != "새 글" {
		t.Errorf("tracked accepted = %q", got)
	}
	if got := viewTexts(t, res.Data, model.ViewOriginal)["s0/p2"]; got != old {
		t.Errorf("tracked original = %q", got)
	}

	// More follows the text in its run (a memo): the run is split after it.
	res = applyOps(t, src, false, Op{Op: "set_text", Loc: "s0/p7", Text: str("바뀐 글"), CharShape: "s0/p1"})
	x = paraXML(t, res.Data, "s0/p7")
	want = `<hp:run charPrIDRef="0"><hp:t></hp:t></hp:run><hp:run charPrIDRef="6"><hp:t>바뀐 글</hp:t></hp:run><hp:run charPrIDRef="0"><hp:ctrl><hp:fieldBegin `
	if !strings.Contains(x, want) {
		t.Errorf("split XML:\n%s\nwant part\n%s", x, want)
	}
	if got := texts(t, res.Data)["s0/p7"]; got != "바뀐 글" {
		t.Errorf("split text = %q", got)
	}
	if memos := parse(t, res.Data).Summary.Memos; len(memos) != 1 {
		t.Errorf("split memos = %+v", memos)
	}

	// The same shape as the text's run: no new run.
	res = applyOps(t, src, false, Op{Op: "set_text", Loc: "s0/p2", Text: str("새 글"), CharShape: "s0/p3"})
	if x := paraXML(t, res.Data, "s0/p2"); strings.Count(x, "<hp:run ") != 1 || !strings.Contains(x, "<hp:t>새 글</hp:t>") {
		t.Errorf("same shape XML: %s", x)
	}

	// An empty paragraph without hp:t.
	res = applyOps(t, src, true, Op{Op: "set_text", Loc: "s0/p5", Text: str("빈 칸"), CharShape: "s0/p1"})
	if x := paraXML(t, res.Data, "s0/p5"); !strings.Contains(x, `<hp:run charPrIDRef="0"/><hp:run charPrIDRef="6"><hp:t><hp:insertBegin`) {
		t.Errorf("empty paragraph XML: %s", x)
	}

	for _, track := range []bool{true, false} {
		res = applyOps(t, src, track,
			Op{Op: "insert_after", Loc: "s0/p2", Paras: []NewPara{{Text: "가"}, {Text: "나", Like: "s0/p7"}}, CharShape: "s0/p1"},
			Op{Op: "insert_before", Loc: "s0/p6", Paras: []NewPara{{Text: "다"}}, CharShape: "s0/p1"},
			Op{Op: "insert_after", Loc: "s0/p7", Paras: []NewPara{{Text: "라"}}},
		)
		got := texts(t, res.Data)
		for loc, w := range map[string]struct{ text, charPr string }{
			"s0/p3": {"가", "6"}, "s0/p4": {"나", "6"}, "s0/p8": {"다", "6"}, "s0/p11": {"라", "0"},
		} {
			if got[loc] != w.text {
				t.Errorf("track=%v %s = %q, want %q", track, loc, got[loc], w.text)
			}
			if x := paraXML(t, res.Data, loc); !strings.Contains(x, `<hp:run charPrIDRef="`+w.charPr+`">`) {
				t.Errorf("track=%v %s want charPr %s: %s", track, loc, w.charPr, x)
			}
		}
	}

	if err := runErr(t, src, true, Op{Op: "set_text", Loc: "s0/p2", Text: str("x"), CharShape: "s0/p50"}); !strings.Contains(err.Error(), "char_shape") {
		t.Errorf("bad char_shape: %v", err)
	}
}

func memoXML(id, text string) string {
	return `<hp:ctrl><hp:fieldBegin id="` + id + `" type="MEMO" name="" editable="1" dirty="1" zorder="1" fieldid="623209829">` +
		`<hp:parameters cnt="7" name=""><hp:integerParam name="Prop">0</hp:integerParam>` +
		`<hp:stringParam name="Command">MEMO/65535/1/221092112/31289753/why-hwp/\;;</hp:stringParam>` +
		`<hp:stringParam name="ID">memo` + id + `</hp:stringParam><hp:integerParam name="Number">` + id + `</hp:integerParam>` +
		`<hp:stringParam name="Author">why-hwp</hp:stringParam><hp:stringParam name="MemoShapeIDRef">65535</hp:stringParam>` +
		`<hp:stringParam name="CreateDateTime">2026-11-11T13:56:45Z</hp:stringParam></hp:parameters>` +
		`<hp:subList id="" textDirection="HORIZONTAL" lineWrap="BREAK" vertAlign="TOP" linkListIDRef="0" linkListNextIDRef="0" textWidth="0" textHeight="0" hasTextRef="0" hasNumRef="0">` +
		`<hp:p id="0" paraPrIDRef="11" styleIDRef="17" pageBreak="0" columnBreak="0" merged="0"><hp:run charPrIDRef="4"><hp:t>` + text + `</hp:t></hp:run></hp:p>` +
		`</hp:subList></hp:fieldBegin></hp:ctrl>`
}

func memoEndXML(id string) string {
	return `<hp:ctrl><hp:fieldEnd beginIDRef="` + id + `" fieldid="623209829"/></hp:ctrl>`
}

// memoDoc puts two memos in s0/p2; the second one ends in s0/p3.
func memoDoc(t *testing.T) []byte {
	t.Helper()
	src := readSample(t)
	raw := part(t, src, "Contents/section0.xml")
	p2 := `<hp:t>이 문서는 why-hwp 시험용으로 만든 가짜 문서다. 실제 내용은 없다.</hp:t>`
	p3 := `<hp:run charPrIDRef="0"><hp:t>2. 추진 일정 및 담당</hp:t>`
	if !strings.Contains(raw, p2) || !strings.Contains(raw, p3) {
		t.Fatal("anchor not found")
	}
	raw = strings.Replace(raw, p2, `<hp:t>이 문서는 </hp:t>`+memoXML("11", "첫째 메모")+`<hp:t>why-hwp</hp:t>`+memoEndXML("11")+
		`<hp:t> 시험용</hp:t>`+memoXML("12", "둘째 메모")+`<hp:t>으로 만든 가짜 문서다. 실제 내용은 없다.</hp:t>`, 1)
	raw = strings.Replace(raw, p3, `<hp:run charPrIDRef="0">`+memoEndXML("12")+`<hp:t>2. 추진 일정 및 담당</hp:t>`, 1)
	return withSection(t, src, raw)
}

const sampleMemo = "s0/p7=가짜 메모: 표현을 다듬을 것"

func memoTexts(t *testing.T, data []byte) string {
	t.Helper()
	var got []string
	for _, m := range parse(t, data).Summary.Memos {
		got = append(got, m.Loc+"="+m.Text)
	}
	return strings.Join(got, " ")
}

func TestDeleteMemo(t *testing.T) {
	src := readSample(t)
	before := texts(t, src)
	for _, track := range []bool{true, false} {
		res := applyOps(t, src, track, Op{Op: "delete_memo", Loc: "s0/p7"})
		if got := memoTexts(t, res.Data); got != "" {
			t.Errorf("track=%v memos left: %s", track, got)
		}
		x := paraXML(t, res.Data, "s0/p7")
		want := `<hp:run charPrIDRef="0"><hp:t>문서 구조를 프로그램이 읽을 수 있다 </hp:t><hp:t>(가).</hp:t><hp:t/></hp:run>`
		if !strings.Contains(x, want) {
			t.Errorf("track=%v XML:\n%s\nwant part\n%s", track, x, want)
		}
		if got := texts(t, res.Data)["s0/p7"]; got != before["s0/p7"] {
			t.Errorf("track=%v text = %q", track, got)
		}
		if res.Memos != 1 || res.Deleted != 0 || res.Inserted != 0 {
			t.Errorf("track=%v result memos=%d deleted=%d inserted=%d", track, res.Memos, res.Deleted, res.Inserted)
		}
		if h := part(t, res.Data, headerName); strings.Contains(h, "trackChange ") {
			t.Errorf("track=%v memo deletion was recorded as a tracked change", track)
		}
	}

	// A memo can go with the paragraph that holds it.
	res := applyOps(t, src, false, Op{Op: "delete_memo", Loc: "s0/p7"}, Op{Op: "delete", Loc: "s0/p7"})
	if got := texts(t, res.Data)["s0/p7"]; got != "그림 1. 가짜 도형" {
		t.Errorf("untracked delete after delete_memo: s0/p7 = %q", got)
	}
	res = applyOps(t, src, true, Op{Op: "delete", Loc: "s0/p7"}, Op{Op: "delete_memo", Loc: "s0/p7"})
	if got := viewTexts(t, res.Data, model.ViewOriginal)["s0/p7"]; got != before["s0/p7"] || memoTexts(t, res.Data) != "" {
		t.Errorf("tracked delete with delete_memo: s0/p7 = %q, memos %s", got, memoTexts(t, res.Data))
	}

	src = memoDoc(t)
	if got := memoTexts(t, src); got != "s0/p2=첫째 메모 s0/p2=둘째 메모 "+sampleMemo {
		t.Fatalf("memo doc memos: %s", got)
	}
	res = applyOps(t, src, true, Op{Op: "delete_memo", Loc: "s0/p2", Find: "둘째"})
	if got := memoTexts(t, res.Data); got != "s0/p2=첫째 메모 "+sampleMemo {
		t.Errorf("after find: %s", got)
	}
	if x := paraXML(t, res.Data, "s0/p3"); strings.Contains(x, "fieldEnd") || !strings.Contains(x, `merged="0"><hp:run charPrIDRef="0"><hp:t>2. 추진`) {
		t.Errorf("field end in s0/p3 left: %s", x)
	}
	if x := paraXML(t, res.Data, "s0/p2"); !strings.Contains(x, `<hp:t>why-hwp</hp:t>`+memoEndXML("11")+`<hp:t> 시험용</hp:t><hp:t>으로`) {
		t.Errorf("s0/p2 XML: %s", x)
	}
	res = applyOps(t, src, false, Op{Op: "delete_memo", Loc: "s0/p2", Find: "첫째"}, Op{Op: "delete_memo", Loc: "s0/p2", Find: "둘째"})
	if got := memoTexts(t, res.Data); got != sampleMemo || res.Memos != 2 {
		t.Errorf("both: memos %q, count %d", got, res.Memos)
	}
	if got := texts(t, res.Data)["s0/p2"]; got != before["s0/p2"] {
		t.Errorf("both: s0/p2 = %q", got)
	}
	if x := paraXML(t, res.Data, "s0/p2"); strings.Contains(x, "<hp:ctrl>") {
		t.Errorf("both: s0/p2 XML: %s", x)
	}

	// s0/p3 holds only the end of the second memo: an untracked delete
	// would leave its fieldBegin without a fieldEnd.
	if err := runErr(t, src, false, Op{Op: "delete", Loc: "s0/p3"}); !strings.Contains(err.Error(), `s0/p3 holds the end of memo "둘째 메모" of s0/p2`) {
		t.Errorf("untracked delete of a memo end: %v", err)
	}
	res = applyOps(t, src, false, Op{Op: "delete_memo", Loc: "s0/p2", Find: "둘째"}, Op{Op: "delete", Loc: "s0/p3"})
	if got := memoTexts(t, res.Data); got != "s0/p2=첫째 메모 s0/p6="+strings.TrimPrefix(sampleMemo, "s0/p7=") || res.Memos != 1 || res.Deleted != 1 {
		t.Errorf("delete_memo then delete: memos %q, memos %d, deleted %d", got, res.Memos, res.Deleted)
	}
	if x := part(t, res.Data, "Contents/section0.xml"); strings.Count(x, "<hp:fieldEnd ") != strings.Count(x, `type="MEMO"`) {
		t.Errorf("delete_memo then delete: fieldBegin and fieldEnd counts differ")
	}
	res = applyOps(t, src, true, Op{Op: "delete", Loc: "s0/p3"})
	if got := memoTexts(t, res.Data); got != "s0/p2=첫째 메모 s0/p2= "+sampleMemo {
		t.Errorf("tracked delete of a memo end: memos %q", got)
	}
	if x := paraXML(t, res.Data, "s0/p3"); !strings.Contains(x, memoEndXML("12")) {
		t.Errorf("tracked delete of a memo end lost it: %s", x)
	}
	res = applyOps(t, src, false, Op{Op: "delete", Loc: "s0/p1"})
	if got := memoTexts(t, res.Data); got != "s0/p1=첫째 메모 s0/p1=둘째 메모 s0/p6="+strings.TrimPrefix(sampleMemo, "s0/p7=") || res.Deleted != 1 {
		t.Errorf("untracked delete without memo: memos %q, deleted %d", got, res.Deleted)
	}

	for _, c := range []struct {
		ops  []Op
		want string
	}{
		{[]Op{{Op: "delete_memo", Loc: "s0/p1"}}, "holds no memo"},
		{[]Op{{Op: "delete_memo", Loc: "s0/p2"}}, "holds 2 memos"},
		{[]Op{{Op: "delete_memo", Loc: "s0/p2", Find: "셋째"}}, "no memo has"},
		{[]Op{{Op: "delete_memo", Loc: "s0/p2", Find: "메모"}}, "2 memos have"},
		{[]Op{{Op: "delete_memo", Loc: "s0/p2", Find: "첫째"}, {Op: "delete_memo", Loc: "s0/p2", Find: "첫째"}}, "already deleted"},
	} {
		if err := runErr(t, src, true, c.ops...); !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c.ops, err)
		}
	}
}

func TestParseSpecNewOps(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`{"ops":[{"op":"delete_memo"}]}`, "loc is required"},
		{`{"ops":[{"op":"replace","loc":"s0/p1","find":"a","with":"b","char_shape":"s0/p2"}]}`, "char_shape is only"},
		{`{"ops":[{"op":"delete_memo","loc":"s0/p1","char_shape":"s0/p2"}]}`, "char_shape is only"},
	} {
		_, err := ParseSpec(strings.NewReader(c.in))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.in, err)
		}
	}
	s, err := ParseSpec(strings.NewReader(`{"ops":[{"op":"set_text","loc":"s0/p1","text":"x","char_shape":"s0/p2"},{"op":"delete_memo","loc":"s0/p7","find":"메모"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.Ops[0].CharShape != "s0/p2" || s.Ops[1].Op != "delete_memo" || s.Ops[1].Find != "메모" {
		t.Errorf("parsed %+v", s.Ops)
	}
}

// repack returns src with some parts replaced and others added.
func repack(t *testing.T, src []byte, replace, add map[string]string) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(src), int64(len(src)))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	put := func(name, data string, method uint16) {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, data)
	}
	for _, f := range zr.File {
		data, ok := replace[f.Name]
		if !ok {
			data = part(t, src, f.Name)
		}
		put(f.Name, data, f.Method)
	}
	for name, data := range add {
		put(name, data, zip.Deflate)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// holders lists the parts of a package that hold s.
func holders(t *testing.T, data []byte, s string) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range zr.File {
		if strings.Contains(part(t, data, f.Name), s) {
			out = append(out, f.Name)
		}
	}
	return strings.Join(out, " ")
}

// Untracked, text and objects an edit removes are in no part of the
// package. Tracked, they are only where the tracked deletion keeps them.
func TestNothingLeft(t *testing.T) {
	src := readSample(t)
	const (
		sec    = "Contents/section0.xml"
		hpf    = "Contents/content.hpf"
		image  = "BinData/image1.png"
		secret = "SECRET 첫 줄"
	)
	raw := part(t, src, sec)
	if !strings.Contains(raw, "샘플 사업 계획서") || !strings.Contains(part(t, src, hpf), "샘플 사업 계획서") {
		t.Fatal("the sample's title is not its first line")
	}
	raw = strings.Replace(raw, "샘플 사업 계획서", secret, 1)
	pic := strings.Index(raw, `binaryItemIDRef="image1"`)
	at := strings.LastIndex(raw[:pic], "<hp:pic ")
	raw = raw[:at] + `<hp:chart id="901" chartIDRef="Chart/chart1.xml"/>` + raw[at:]
	src = repack(t, src, map[string]string{
		sec:                    raw,
		hpf:                    strings.Replace(part(t, src, hpf), "샘플 사업 계획서", secret, 1),
		"Preview/PrvText.txt":  secret,
		"Preview/PrvImage.png": secret,
		image:                  secret,
	}, map[string]string{"Chart/chart1.xml": "<c>" + secret + "</c>", "Chart/chart2.xml": "<c>unused before the edit</c>"})
	ops := []Op{{Op: "set_text", Loc: "s0/p0", Text: str("가림")}, {Op: "delete", Loc: "s0/p9"}}

	res := applyOps(t, src, false, ops...)
	if got := holders(t, res.Data, secret); got != "" {
		t.Errorf("untracked: %q is still in %s", secret, got)
	}
	if got := holders(t, res.Data, "image1"); got != "" {
		t.Errorf("untracked: %s still names image1", got)
	}
	if part(t, res.Data, "Preview/PrvText.txt") != "\r\n" || holders(t, res.Data, "unused before the edit") == "" {
		t.Error("untracked: preview text not emptied, or a part the edit has nothing to do with is gone")
	}

	res = applyOps(t, src, true, ops...)
	got := strings.Fields(holders(t, res.Data, secret))
	sort.Strings(got)
	if want := image + " Chart/chart1.xml " + hpf + " " + sec; strings.Join(got, " ") != want {
		t.Errorf("tracked: %q is in %v, want %s", secret, got, want)
	}

	// A title that is not the removed text stays.
	res = applyOps(t, src, false, Op{Op: "set_text", Loc: "s0/p2", Text: str("x")})
	if !strings.Contains(part(t, res.Data, hpf), "<opf:title>"+secret+"</opf:title>") {
		t.Error("the title went with an edit elsewhere")
	}
}
