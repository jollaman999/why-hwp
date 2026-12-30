package hwpx

import (
	"reflect"
	"testing"

	"github.com/jollaman999/why-hwp/internal/model"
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
// paragraph, in cells too; the paragraph text does not change. Marks in a
// text box are only counted.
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
