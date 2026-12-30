package hwp

import (
	"encoding/binary"
	"reflect"
	"testing"

	"github.com/jollaman999/why-hwp/internal/model"
)

// revisionField returns the field start character and CTRL_HEADER of a
// proofreading mark. Hancom Office writes the header with the id of an
// unknown field.
func revisionField(id uint32, command string) ([]uint16, *node) {
	d := binary.LittleEndian.AppendUint32(nil, fieldUnknown)
	d = append(d, 0, 0x80, 0, 0, 0)
	d = binary.LittleEndian.AppendUint16(d, uint16(len([]rune(command))))
	for _, c := range command {
		d = binary.LittleEndian.AppendUint16(d, uint16(c))
	}
	d = append(d, make([]byte, 8)...)
	return []uint16{3, uint16(id), uint16(id >> 16), 0, 0, 0, 0, 3}, &node{record: record{tag: tagCtrlHeader, data: d}}
}

func TestProofMarks(t *testing.T) {
	cat := func(parts ...any) []uint16 {
		var u []uint16
		for _, p := range parts {
			switch p := p.(type) {
			case string:
				for _, r := range p {
					u = append(u, uint16(r))
				}
			case []uint16:
				u = append(u, p...)
			}
		}
		return append(u, 13)
	}
	end := []uint16{4, 0, 0, 0, 0, 0, 0, 4}
	attach, attachCtrl := revisionField(ctrlID("%%*a"), "$RevisionAttach;")
	sign, signCtrl := revisionField(ctrlID("%sig"), "$RevisionSign?.;14;")
	line, lineCtrl := revisionField(ctrlID("%%*L"), "$RevisionLine;")
	change, changeCtrl := revisionField(fieldUnknown, "$RevisionSimpleChange?나;")
	unknown, unknownCtrl := revisionField(fieldUnknown, "other;")
	none, noneCtrl := revisionField(0, "$RevisionAttach;")

	paras := []*node{
		textPara(cat("등", attach, "록 확", end, "인서"), attachCtrl),
		textPara(cat("한다", sign, end), signCtrl),
		textPara(cat(line, line, "a", end, "b", end), lineCtrl, lineCtrl),
		textPara(cat(change, "가", unknown, "다", end, end, none, "x", end), changeCtrl, unknownCtrl, noneCtrl),
		textPara(cat(attach, "앞"), attachCtrl),
		textPara(cat("뒤", end)),
	}
	w := &walker{doc: &model.Document{}}
	w.section(0, paras)
	want := []model.ProofMark{
		{Loc: "s0/p0", Kind: "join", Text: "록 확", Command: "$RevisionAttach;"},
		{Loc: "s0/p1", Kind: "punct", Insert: ".", Command: "$RevisionSign?.;14;"},
		{Loc: "s0/p2", Kind: "line", Text: "ab", Command: "$RevisionLine;"},
		{Loc: "s0/p2", Kind: "line", Text: "a", Command: "$RevisionLine;"},
		{Loc: "s0/p3", Kind: "replace", Text: "가다", Insert: "나", Command: "$RevisionSimpleChange?나;"},
		{Loc: "s0/p4", Kind: "join", Text: "앞", Command: "$RevisionAttach;"},
	}
	if got := w.doc.Summary.ProofMarks; !reflect.DeepEqual(got, want) {
		t.Errorf("marks\n%+v\nwant\n%+v", got, want)
	}
	if len(w.openFields) != 0 {
		t.Errorf("open fields %v", w.openFields)
	}

	n := map[string]int{}
	box := &node{record: record{tag: tagCtrlHeader}, kids: []*node{textPara(cat(sign, end), signCtrl)}}
	countProof(append(paras, &node{record: record{tag: tagParaHeader}, kids: []*node{box}}), n)
	if want := map[string]int{"ATTACH": 2, "SIGN": 2, "LINE": 2, "SIMPLECHANGE": 1}; !reflect.DeepEqual(n, want) {
		t.Errorf("counts %v, want %v", n, want)
	}
	countProof([]*node{textPara([]uint16{3, 1}, signCtrl)}, n) // cut short
}
