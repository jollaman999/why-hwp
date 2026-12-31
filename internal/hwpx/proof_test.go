package hwpx

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jollaman999/why-hwp/internal/limits"
	"github.com/jollaman999/why-hwp/internal/model"
	"github.com/jollaman999/why-hwp/internal/xmldepth"
)

func proofBeginXML(id, typ, command string) string {
	return `<hp:ctrl><hp:fieldBegin id="` + id + `" type="PROOFREADING_MARKS_` + typ + `" name="" editable="0" dirty="1" zorder="1" fieldid="1">` +
		`<hp:parameters cnt="2" name=""><hp:integerParam name="Prop">0</hp:integerParam><hp:stringParam name="Command">` + command + `</hp:stringParam></hp:parameters>` +
		`</hp:fieldBegin></hp:ctrl>`
}

func proofEndXML(id string) string {
	return `<hp:ctrl><hp:fieldEnd beginIDRef="` + id + `" fieldid="1"/></hp:ctrl>`
}

// Marks are listed with the text they cover and the loc text gives their
// paragraph, in cells and text boxes too; the paragraph text does not change.
func TestProofMarks(t *testing.T) {
	cell := p(ht("셀 ") + proofBeginXML("4", "SIMPLECHANGE", "$RevisionSimpleChange?나;") + ht("가") + proofEndXML("4"))
	sec := `<hs:sec ` + ns + `>` +
		p(ht("감리결과 등")+proofBeginXML("1", "ATTACH", "$RevisionAttach;")+ht("록 확")+proofEndXML("1")+ht("인서")) +
		p(ht("신청")+proofBeginXML("2", "SIGN", "$RevisionSign;1;")+proofEndXML("2")+ht("시")) +
		p(proofBeginXML("3", "DELETE", "$RevisionDelete;")+ht("앞 문단")) +
		p(ht("뒤 문단")+proofEndXML("3")) +
		p(`<hp:tbl rowCnt="1" colCnt="1"><hp:tr>`+tc(0, 0, cell)+`</hp:tr></hp:tbl>`) +
		p(`<hp:rect><hp:drawText><hp:subList>`+p(proofBeginXML("5", "SIGN", "$RevisionSign;1;")+proofEndXML("5")+ht("상자"))+`</hp:subList></hp:drawText></hp:rect>`) +
		`</hs:sec>`
	doc, err := Parse(buildHWPX(t, map[string]string{
		"Contents/section0.xml": sec,
		"Contents/content.hpf":  `<opf:package xmlns:opf="http://www.idpf.org/2007/opf/"><opf:manifest><opf:item id="s" href="Contents/section0.xml"/></opf:manifest><opf:spine><opf:itemref idref="s"/></opf:spine></opf:package>`,
	}, []string{"Contents/content.hpf", "Contents/section0.xml"}))
	if err != nil {
		t.Fatal(err)
	}
	want := []model.ProofMark{
		{Loc: "s0/p0", Kind: "join", Text: "록 확", Command: "$RevisionAttach;"},
		{Loc: "s0/p1", Kind: "space", Command: "$RevisionSign;1;"},
		{Loc: "s0/p2", Kind: "delete", Text: "앞 문단", Command: "$RevisionDelete;"},
		{Loc: "s0/p4/t0/r0/c0/p0", Kind: "replace", Text: "가", Insert: "나", Command: "$RevisionSimpleChange?나;"},
		{Loc: "s0/p5#box", Kind: "space", Command: "$RevisionSign;1;"},
	}
	if got := doc.Summary.ProofMarks; !reflect.DeepEqual(got, want) {
		t.Errorf("marks\n%+v\nwant\n%+v", got, want)
	}
	if want := map[string]int{"ATTACH": 1, "SIGN": 2, "DELETE": 1, "SIMPLECHANGE": 1}; !reflect.DeepEqual(doc.ProofCounts, want) {
		t.Errorf("counts %v, want %v", doc.ProofCounts, want)
	}
	if got := doc.Blocks[0].Text; got != "감리결과 등록 확인서" {
		t.Errorf("text %q", got)
	}
}

func parseSection(t *testing.T, body string) (*model.Document, error) {
	t.Helper()
	return Parse(buildHWPX(t, map[string]string{
		"Contents/section0.xml": `<hs:sec ` + ns + `>` + body + `</hs:sec>`,
	}, []string{"Contents/section0.xml"}))
}

// Reading the marks of a part the text leaves out changes nothing else: a
// change marker there does not reach the text after it, and a table in a
// caption is no part of the table that has the caption.
func TestMarksLeaveTextAlone(t *testing.T) {
	mark := proofBeginXML("1", "LINE", "$RevisionLine;") + ht("a") + proofEndXML("1")
	note := func(body string) string {
		return `<hp:ctrl><hp:footNote><hp:subList>` + p(body) + `</hp:subList></hp:footNote></hp:ctrl>`
	}
	doc, err := parseSection(t,
		p(note(`<hp:deleteBegin Id="1" TcId="1"/>`+mark)+ht("본문"))+
			p(`<hp:tbl rowCnt="1" colCnt="1"><hp:caption><hp:subList>`+p(mark+`<hp:tbl rowCnt="1" colCnt="1"><hp:tr>`+tc(0, 0, p(ht("캡션 칸")+mark))+`</hp:tr></hp:tbl>`)+
				`</hp:subList></hp:caption><hp:tr>`+tc(0, 0, p(ht("칸")))+`</hp:tr></hp:tbl>`))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, b := range doc.Blocks {
		got = append(got, b.Loc+" "+b.Text)
		if b.Spans.Changed() || b.Break != 0 {
			t.Errorf("%s: changed", b.Loc)
		}
	}
	if want := []string{"s0/p0 본문", "s0/p1 ", "s0/p1/t0/r0/c0 칸"}; !reflect.DeepEqual(got, want) {
		t.Errorf("blocks %q, want %q", got, want)
	}
	want := []model.ProofMark{
		{Loc: "s0/p0", In: "footnote", Kind: "line", Command: "$RevisionLine;"},
		{Loc: "s0/p1", In: "caption", Kind: "line", Text: "a", Command: "$RevisionLine;"},
		{Loc: "s0/p1", In: "caption", Kind: "line", Text: "a", Command: "$RevisionLine;"},
	}
	if !reflect.DeepEqual(doc.Summary.ProofMarks, want) {
		t.Errorf("marks\n%+v\nwant\n%+v", doc.Summary.ProofMarks, want)
	}
	if want := []model.Table{{Loc: "s0/p1/t0", Rows: 1, Cols: 1}}; !reflect.DeepEqual(doc.Summary.Tables, want) {
		t.Errorf("tables %+v, want %+v", doc.Summary.Tables, want)
	}
}

// Text boxes inside one another share the location of the outermost one, and
// nesting past the limit of xmldepth is refused.
func TestNestedBoxMarks(t *testing.T) {
	nest := func(n int) string {
		body := ""
		for range n {
			body = `<hp:rect><hp:drawText><hp:subList>` + p(proofBeginXML("1", "SIGN", "$RevisionSign;1;")+body) + `</hp:subList></hp:drawText></hp:rect>`
		}
		return p(body)
	}
	doc, err := parseSection(t, nest(100))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(doc.Summary.ProofMarks); n != 100 {
		t.Errorf("%d marks, want 100", n)
	}
	for _, m := range doc.Summary.ProofMarks {
		if m.Loc != "s0/p0#box" || m.In != "" {
			t.Fatalf("mark %+v", m)
		}
	}
	if _, err := parseSection(t, nest(300)); !errors.Is(err, xmldepth.ErrTooDeep) {
		t.Errorf("300 boxes: %v", err)
	}
}

// Many marks over one long text must not multiply it in memory.
func TestCoveredTextLimit(t *testing.T) {
	long := ht(strings.Repeat("a", 1<<20))
	begin := proofBeginXML("1", "LINE", "")
	for _, wrap := range []string{"", "footNote"} {
		body := p(strings.Repeat(begin, limits.Covered>>20+1) + long)
		if wrap != "" {
			body = p(`<hp:ctrl><hp:` + wrap + `><hp:subList>` + body + `</hp:subList></hp:` + wrap + `></hp:ctrl>`)
		}
		if _, err := parseSection(t, body); !errors.Is(err, limits.ErrTooLarge) {
			t.Errorf("%q: %v", wrap, err)
		}
	}
}

// A file can leave any number of marks open; finding the one an end closes
// must not take longer for it.
func TestManyOpenMarks(t *testing.T) {
	const n = 100000
	var b strings.Builder
	for i := range n {
		b.WriteString(proofBeginXML(strconv.Itoa(i), "LINE", ""))
	}
	b.WriteString(ht("a"))
	for i := range n {
		fmt.Fprintf(&b, `<hp:ctrl><hp:fieldEnd beginIDRef="%d"/></hp:ctrl>`, i)
	}
	start := time.Now()
	for _, body := range []string{p(b.String()), p(`<hp:rect><hp:drawText><hp:subList>` + p(b.String()) + `</hp:subList></hp:drawText></hp:rect>`)} {
		doc, err := parseSection(t, body)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(doc.Summary.ProofMarks); got != n || doc.Summary.ProofMarks[n/2].Text != "a" {
			t.Errorf("%d marks, the middle one on %q", got, doc.Summary.ProofMarks[n/2].Text)
		}
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("took %v", d)
	}
}

// The deletion of the break of a paragraph does not reach the text boxes
// that follow it in the same paragraph.
func TestDeletedBreakBeforeBox(t *testing.T) {
	doc, err := parseSection(t, p(`<hp:t>a<hp:deleteBegin Id="1" TcId="1"/><hp:deleteEnd Id="1" TcId="1" paraend="1"/></hp:t>`+
		`<hp:rect><hp:drawText><hp:subList>`+p(ht("b"))+p(ht("c"))+`</hp:subList></hp:drawText></hp:rect>`)+p(ht("d")))
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range doc.InView(model.ViewAccepted).Blocks {
		if b.Kind == model.KindBox && b.Text != "b\nc" {
			t.Errorf("text box %q", b.Text)
		}
	}
}
