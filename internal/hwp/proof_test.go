package hwp

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/jollaman999/why-hwp/internal/hwpx"
	"github.com/jollaman999/why-hwp/internal/limits"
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

// The test documents below are lists of paragraphs, written both as HWP
// records and as HWPX.
type (
	tPara []any  // string, tDel, tTrack, tMark and tObj
	tDel  string // text of a tracked deletion
	tMark struct{ insert, text any }
	// tTrack is a tracked deletion, or insertion, of items; brk takes the
	// break of the paragraph too, at whose end it must be.
	tTrack struct {
		ins, brk bool
		items    tPara
	}
	tObj struct {
		kind    string
		paras   []tPara // of a table: one cell each
		caption tPara
		boxes   []tObj // of a group
		delEnd  bool   // memo: its field end is in a tracked deletion
	}
)

// tHWP builds the records of the paragraphs. Memo bodies are kept in memos.
type tHWP struct{ memos []*node }

func (h *tHWP) paras(ps []tPara) []*node {
	var out []*node
	for _, p := range ps {
		var u []uint16
		var tags [][3]uint32
		var ctrls []*node
		end := []uint16{4, 0, 0, 0, 0, 0, 0, 4}
		str := func(s string) {
			for _, r := range s {
				u = append(u, uint16(r))
			}
		}
		deleted := func(f func()) {
			from := len(u)
			f()
			tags = append(tags, [3]uint32{rangeDelete, uint32(from), uint32(len(u))})
		}
		var emit func(x any)
		emit = func(x any) {
			switch x := x.(type) {
			case string:
				str(x)
			case tTrack:
				from := len(u)
				for _, y := range x.items {
					emit(y)
				}
				tag := [3]uint32{rangeDelete, uint32(from), uint32(len(u))}
				if x.ins {
					tag[0] = rangeInsert
				}
				if x.brk {
					tag[2]++
				}
				tags = append(tags, tag)
			case tDel:
				deleted(func() { str(string(x)) })
			case tMark:
				f, c := revisionField(ctrlID("%%*c"), fmt.Sprintf("$RevisionSimpleChange?%s;", x.insert))
				u, ctrls = append(u, f...), append(ctrls, c)
				if d, ok := x.text.(tDel); ok {
					str("x")
					deleted(func() { str(string(d)) })
				} else {
					str(x.text.(string))
				}
				u = append(u, end...)
			case tObj:
				c, id, kids := h.object(x)
				u = append(u, c, uint16(id), uint16(id>>16), 0, 0, 0, 0, c)
				data := binary.LittleEndian.AppendUint32(nil, id)
				if x.kind == "memo" {
					data = append(data, make([]byte, 5+2+4)...)
					data = binary.LittleEndian.AppendUint32(data, uint32(len(h.memos)))
					n := binary.LittleEndian.AppendUint32(nil, uint32(len(h.memos)))
					h.memos = append(h.memos, &node{record: record{tag: tagMemoList, data: n}, kids: kids})
					kids = nil
					if x.delEnd {
						deleted(func() { u = append(u, end...) })
					} else {
						u = append(u, end...)
					}
				}
				ctrls = append(ctrls, &node{record: record{tag: tagCtrlHeader, data: data}, kids: kids})
			}
		}
		for _, x := range p {
			emit(x)
		}
		out = append(out, trackedPara(append(u, 13), tags, ctrls...))
	}
	return out
}

func (h *tHWP) object(o tObj) (c uint16, id uint32, kids []*node) {
	list := &node{record: record{tag: tagListHeader}}
	if o.caption != nil {
		kids = append([]*node{list}, h.paras([]tPara{o.caption})...)
	}
	switch o.kind {
	case "table":
		kids = append(kids, &node{record: record{tag: tagTable, data: []byte{0, 0, 0, 0, 1, 0, byte(len(o.paras)), 0}}})
		for i, p := range o.paras {
			addr := make([]byte, 12)
			addr[8] = byte(i)
			kids = append(append(kids, &node{record: record{tag: tagListHeader, data: addr}}), h.paras([]tPara{p})...)
		}
		return 11, ctrlTable, kids
	case "box":
		comp := &node{record: record{tag: tagShapeComp}, kids: append([]*node{list}, h.paras(o.paras)...)}
		return 11, ctrlShape, append(kids, comp)
	case "group":
		comp := &node{record: record{tag: tagShapeComp}}
		for _, b := range o.boxes {
			_, _, k := h.object(b)
			comp.kids = append(comp.kids, k...)
		}
		return 11, ctrlShape, append(kids, comp)
	case "equation":
		return 11, ctrlID("eqed"), kids
	case "memo":
		return 3, fieldMemo, h.paras(o.paras)
	}
	kids = append([]*node{list}, h.paras(o.paras)...)
	switch o.kind {
	case "header":
		return 16, ctrlHead, kids
	case "footer":
		return 16, ctrlFoot, kids
	case "footNote":
		return 17, ctrlFn, kids
	case "endNote":
		return 17, ctrlEn, kids
	case "hiddenComment":
		return 15, ctrlNote, kids
	}
	panic(o.kind)
}

func (h *tHWP) parse(ps []tPara) *model.Document {
	doc := &model.Document{ProofCounts: map[string]int{}}
	w := &walker{doc: doc}
	roots := h.paras(ps)
	last := roots[len(roots)-1]
	for _, m := range h.memos {
		body := m.kids
		m.kids = nil
		last.kids = append(append(last.kids, m, &node{record: record{tag: tagListHeader}}), body...)
	}
	w.section(0, roots)
	countProof(roots, doc.ProofCounts)
	w.pairMemos()
	return doc
}

// tHWPX writes the same as HWPX. The value is the last id used.
type tHWPX int

func (h *tHWPX) del(s string) string {
	*h++
	return fmt.Sprintf(`<hp:deleteBegin Id="%d" TcId="1"/>%s<hp:deleteEnd Id="%[1]d" TcId="1"/>`, *h, s)
}

func (h *tHWPX) paras(ps []tPara) string {
	var b strings.Builder
	text := func(s string) string { return "<hp:t>" + s + "</hp:t>" }
	for _, p := range ps {
		b.WriteString("<hp:p><hp:run>")
		var emit func(x any)
		emit = func(x any) {
			switch x := x.(type) {
			case string:
				b.WriteString(text(x))
			case tTrack:
				*h++
				id, kind, paraend := *h, "delete", 0
				if x.ins {
					kind = "insert"
				}
				if x.brk {
					paraend = 1
				}
				fmt.Fprintf(&b, `<hp:%sBegin Id="%d" TcId="1"/>`, kind, id)
				for _, y := range x.items {
					emit(y)
				}
				fmt.Fprintf(&b, `<hp:%sEnd Id="%d" TcId="1" paraend="%d"/>`, kind, id, paraend)
			case tDel:
				b.WriteString(h.del(text(string(x))))
			case tMark:
				*h++
				id := *h
				cover, ok := x.text.(string)
				if ok {
					cover = text(cover)
				} else {
					cover = text("x") + h.del(text(string(x.text.(tDel))))
				}
				fmt.Fprintf(&b, `<hp:ctrl><hp:fieldBegin id="%d" type="PROOFREADING_MARKS_SIMPLECHANGE"><hp:parameters><hp:stringParam name="Command">$RevisionSimpleChange?%s;</hp:stringParam></hp:parameters></hp:fieldBegin></hp:ctrl>%s<hp:ctrl><hp:fieldEnd beginIDRef="%[1]d"/></hp:ctrl>`, id, x.insert, cover)
			case tObj:
				b.WriteString(h.object(x))
			}
		}
		for _, x := range p {
			emit(x)
		}
		b.WriteString("</hp:run></hp:p>")
	}
	return b.String()
}

func (h *tHWPX) object(o tObj) string {
	list := func(ps ...tPara) string { return "<hp:subList>" + h.paras(ps) + "</hp:subList>" }
	caption := ""
	if o.caption != nil {
		caption = "<hp:caption>" + list(o.caption) + "</hp:caption>"
	}
	switch o.kind {
	case "table":
		s := fmt.Sprintf(`<hp:tbl rowCnt="1" colCnt="%d">%s<hp:tr>`, len(o.paras), caption)
		for i, p := range o.paras {
			s += "<hp:tc>" + list(p) + fmt.Sprintf(`<hp:cellAddr colAddr="%d" rowAddr="0"/></hp:tc>`, i)
		}
		return s + "</hp:tr></hp:tbl>"
	case "box":
		return "<hp:rect><hp:drawText>" + list(o.paras...) + "</hp:drawText>" + caption + "</hp:rect>"
	case "group":
		s := "<hp:container>"
		for _, b := range o.boxes {
			s += h.object(b)
		}
		return s + caption + "</hp:container>"
	case "equation":
		return "<hp:equation>" + caption + "</hp:equation>"
	case "memo":
		*h++
		id := *h
		end := fmt.Sprintf(`<hp:ctrl><hp:fieldEnd beginIDRef="%d"/></hp:ctrl>`, id)
		body := list(o.paras...)
		if o.delEnd {
			end = h.del(end)
		}
		return fmt.Sprintf(`<hp:ctrl><hp:fieldBegin id="%d" type="MEMO">%s</hp:fieldBegin></hp:ctrl>`, id, body) + end
	}
	return "<hp:ctrl><hp:" + o.kind + ">" + list(o.paras...) + "</hp:" + o.kind + "></hp:ctrl>"
}

func (h *tHWPX) parse(t *testing.T, ps []tPara) *model.Document {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, err := zw.Create("Contents/section0.xml")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(f, `<hs:sec xmlns:hs="s" xmlns:hp="p">%s</hs:sec>`, h.paras(ps))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := hwpx.Parse(zr)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// The marks in text boxes, headers, footers, notes, captions and memos are
// listed at the paragraph that holds these, the same from both formats.
func TestProofMarksOutsideText(t *testing.T) {
	m := func(name string) tMark { return tMark{name, "글"} }
	obj := func(kind string, ps ...tPara) tObj { return tObj{kind: kind, paras: ps} }
	doc := []tPara{
		{m("body"), obj("header", tPara{"앞", m("header"), "뒤"}, tPara{obj("table", tPara{m("header cell")}), obj("box", tPara{m("header box")})}), obj("footer", tPara{m("footer")})},
		{"글", obj("footNote", tPara{tMark{"note", tDel("지움")}}), m("between"), obj("endNote", tPara{m("endnote")}), tDel("지움"), obj("hiddenComment", tPara{m("comment")})},
		{tObj{kind: "box", caption: tPara{m("box caption")}, paras: []tPara{
			{m("box")},
			{"상자", obj("box", tPara{m("inner box"), obj("box", tPara{m("innermost box")})}), m("after inner box")},
			{tObj{kind: "table", caption: tPara{m("box table caption")}, paras: []tPara{{m("box cell")}, {obj("footNote", tPara{m("box cell note")})}}}},
		}}},
		{tObj{kind: "table", caption: tPara{m("table caption")}, paras: []tPara{
			{m("cell"), obj("box", tPara{m("cell box")}), obj("footNote", tPara{m("cell note")})},
			{tObj{kind: "equation", caption: tPara{m("equation caption")}}},
		}}},
		{m("before memo"), obj("memo", tPara{m("memo")}, tPara{obj("table", tPara{m("memo cell")})}), m("after memo")},
		{tObj{kind: "memo", delEnd: true, paras: []tPara{{m("deleted memo")}}}},
		{obj("box", tPara{obj("memo", tPara{m("box memo")}), m("after box memo")})},
	}
	want := []string{
		"s0/p0  body",
		"s0/p0 header header", "s0/p0 header header cell", "s0/p0 header header box",
		"s0/p0 footer footer",
		"s0/p1 footnote note: x",
		"s0/p1  between",
		"s0/p1 endnote endnote", "s0/p1 comment comment",
		"s0/p2#box  box", "s0/p2#box  inner box", "s0/p2#box  innermost box", "s0/p2#box  after inner box",
		"s0/p2#box caption box table caption", "s0/p2#box  box cell", "s0/p2#box footnote box cell note",
		"s0/p2 caption box caption",
		"s0/p3 caption table caption",
		"s0/p3/t0/r0/c0/p0  cell", "s0/p3/t0/r0/c0#box  cell box", "s0/p3/t0/r0/c0/p0 footnote cell note",
		"s0/p3/t0/r0/c1/p0 caption equation caption",
		"s0/p4  before memo", "s0/p4 memo memo", "s0/p4 memo memo cell", "s0/p4  after memo",
		"s0/p5 memo deleted memo: ",
		"s0/p6#box memo box memo", "s0/p6#box  after box memo",
	}
	list := func(d *model.Document) (out []string) {
		for _, m := range d.Summary.ProofMarks {
			s := m.Loc + " " + m.In + " " + m.Insert
			if m.Text != "글" {
				s += ": " + m.Text
			}
			out = append(out, s)
		}
		return out
	}
	fromHWP, fromHWPX := new(tHWP).parse(doc), new(tHWPX).parse(t, doc)
	for name, d := range map[string]*model.Document{"hwp": fromHWP, "hwpx": fromHWPX} {
		if got := list(d); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: marks\n%s\nwant\n%s", name, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		if n := d.ProofCounts["SIMPLECHANGE"]; n != len(want) {
			t.Errorf("%s: %d marks counted, want %d", name, n, len(want))
		}
	}
	if !reflect.DeepEqual(fromHWP.Summary.ProofMarks, fromHWPX.Summary.ProofMarks) {
		t.Errorf("hwp and hwpx differ\n%+v\n%+v", fromHWP.Summary.ProofMarks, fromHWPX.Summary.ProofMarks)
	}
	if got, want := fromHWP.Summary.Memos, fromHWPX.Summary.Memos; len(got) != 3 || !reflect.DeepEqual(got, want) {
		t.Errorf("memos %+v, want %+v", got, want)
	}
}

// Memos are listed wherever they are, with the part of the paragraph they are
// in, but not those inside a memo.
func TestMemosOutsideText(t *testing.T) {
	m := func(name string) tObj { return tObj{kind: "memo", paras: []tPara{{name}}} }
	obj := func(kind string, ps ...tPara) tObj { return tObj{kind: kind, paras: ps} }
	doc := []tPara{
		{m("body"), obj("header", tPara{m("header"), obj("table", tPara{m("header cell")})}), obj("footer", tPara{m("footer")})},
		{obj("footNote", tPara{m("note")}), obj("endNote", tPara{m("endnote")}), obj("hiddenComment", tPara{m("comment")})},
		{tObj{kind: "box", caption: tPara{m("box caption")}, paras: []tPara{{m("box"), obj("box", tPara{m("inner box")})}}}},
		{tObj{kind: "table", caption: tPara{m("table caption")}, paras: []tPara{{m("cell"), obj("box", tPara{m("cell box")})}, {m("other cell")}}}},
		{tObj{kind: "equation", caption: tPara{m("equation caption"), tObj{kind: "memo", delEnd: true, paras: []tPara{{"deleted"}}}}}},
		{obj("memo", tPara{"outer", obj("memo", tPara{"inner"})}), m("last")},
	}
	want := []string{
		"s0/p0  body", "s0/p0 header header", "s0/p0 header header cell", "s0/p0 footer footer",
		"s0/p1 footnote note", "s0/p1 endnote endnote", "s0/p1 comment comment",
		"s0/p2#box  box", "s0/p2#box  inner box", "s0/p2 caption box caption",
		"s0/p3 caption table caption", "s0/p3/t0/r0/c0/p0  cell", "s0/p3/t0/r0/c0#box  cell box", "s0/p3/t0/r0/c1/p0  other cell",
		"s0/p4 caption equation caption", "s0/p4 caption ",
		"s0/p5  outer", "s0/p5  last",
	}
	for name, d := range map[string]*model.Document{"hwp": new(tHWP).parse(doc), "hwpx": new(tHWPX).parse(t, doc)} {
		var got []string
		for _, m := range d.Summary.Memos {
			got = append(got, m.Loc+" "+m.In+" "+m.Text)
			if m.End != model.MemoEndFound {
				t.Errorf("%s: the memo %q at %s has no field end", name, m.Text, m.Loc)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: memos\n%s\nwant\n%s", name, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

// The text of a text box inside another is in lines of its own before the
// line of the paragraph that holds it. That of notes, memos and captions in a
// box is left out, and so is a box without text. Both formats give the same in
// every view.
func TestBoxText(t *testing.T) {
	box := func(ps ...tPara) tObj { return tObj{kind: "box", paras: ps} }
	del := func(items ...any) tTrack { return tTrack{items: items} }
	delBreak := func(items ...any) tTrack { return tTrack{items: items, brk: true} }
	ins := func(items ...any) tTrack { return tTrack{ins: true, items: items} }
	table := tObj{kind: "table", paras: []tPara{{"칸", box(tPara{"칸 상자"})}}}
	group := func(boxes ...tObj) tObj { return tObj{kind: "group", boxes: boxes} }
	in := func(kind string) tObj {
		return tObj{kind: kind, paras: []tPara{{"안"}, {"둘", box(tPara{"상자"})}}}
	}
	captioned := tObj{kind: "table", caption: tPara{"캡션", table}, paras: []tPara{{"칸"}}}
	for _, c := range []struct {
		name                       string
		box                        tObj
		accepted, original, markup string // original and markup "" when the same as accepted
	}{
		{"not nested", box(tPara{"가"}, tPara{"나"}), "가\n나", "", ""},
		{"in the middle", box(tPara{"앞", box(tPara{"속"}), "뒤"}), "속\n앞뒤", "", ""},
		{"among paragraphs", box(tPara{"가"}, tPara{"나", box(tPara{"1"}, tPara{"2"}), "다", box(tPara{"3"}), "라"}, tPara{"마"}), "가\n1\n2\n3\n나다라\n마", "", ""},
		{"three deep", box(tPara{"a", box(tPara{"b", box(tPara{"c"}), "b"}), "a"}), "c\nbb\naa", "", ""},
		{"only an inner box", box(tPara{box(tPara{"속"})}), "속\n", "", ""},
		{"empty inner box", box(tPara{"겉", box(tPara{})}), "\n겉", "", ""},
		{"notes", box(tPara{"가", in("footNote"), "나", in("endNote"), "다", in("hiddenComment"), in("header"), in("footer"), "라"}, tPara{in("footNote")}), "가나다라\n", "", ""},
		{"memo", box(tPara{"앞", in("memo"), "뒤"}), "앞뒤", "", ""},
		{"captions", box(tPara{"앞", tObj{kind: "equation", caption: tPara{"캡션"}}, "중", captioned, tObj{kind: "box", caption: tPara{"캡션"}, paras: []tPara{{"속"}}}, "뒤"}), "속\n앞중뒤", "", ""},
		{"note in an inner box", box(tPara{"겉", box(tPara{"가", in("footNote"), "나"})}), "가나\n겉", "", ""},
		{"group", group(box(tPara{"가"}), box(tPara{}, tPara{"나"})), "가\n\n나", "", ""},
		{"empty box in a group", group(box(tPara{}), box(tPara{"가"}), box(tPara{}, tPara{}), box(tPara{"나"})), "가\n나", "", ""},
		{"empty paragraphs", box(tPara{}, tPara{"가"}, tPara{}), "\n가\n", "", ""},
		{"deleted note", box(tPara{"앞", del("1", in("footNote"), "2"), "뒤"}), "앞뒤", "앞12뒤", "앞[-12-]뒤"},
		{"table is left out", box(tPara{"겉", table, box(tPara{"속", table})}), "속\n겉", "", ""},
		{"deleted text", box(tPara{"앞", box(tPara{"속", del("1")}), del("2"), "뒤"}), "속\n앞뒤", "속1\n앞2뒤", "속[-1-]\n앞[-2-]뒤"},
		{"deleted inner box", box(tPara{"앞", del(box(tPara{"속"}, tPara{"둘"})), "뒤"}), "앞뒤", "속\n둘\n앞뒤", "[-속\n둘\n-]앞뒤"},
		{"inserted inner box", box(tPara{"앞", ins(box(tPara{"속"})), "뒤"}), "속\n앞뒤", "앞뒤", "[+속\n+]앞뒤"},
		{"break before a paragraph", box(tPara{"가", delBreak("나")}, tPara{"다", box(tPara{"속"})}), "가\n속\n다", "가나\n속\n다", "가[-나-]\n속\n다"},
		{"deleted paragraph", box(tPara{delBreak("나")}, tPara{"다", box(tPara{"속"})}), "속\n다", "나\n속\n다", "[-나\n-]속\n다"},
		{"break in the inner box", box(tPara{"겉", box(tPara{"가", delBreak("나")}, tPara{"다"})}), "가다\n겉", "가나\n다\n겉", "가[-나\n-]다\n겉"},
	} {
		want := map[model.View]string{model.ViewAccepted: c.accepted, model.ViewOriginal: c.original, model.ViewMarkup: c.markup}
		doc := []tPara{{"본문", c.box}, {table}}
		fromHWP, fromHWPX := new(tHWP).parse(doc), new(tHWPX).parse(t, doc)
		fromHWP.Tracked = true
		for _, v := range model.Views {
			if want[v] == "" {
				want[v] = c.accepted
			}
			for name, d := range map[string]*model.Document{"hwp": fromHWP, "hwpx": fromHWPX} {
				b := d.InView(v).Blocks
				if len(b) < 2 || b[0].Text != "본문" || b[1].Loc != "s0/p0#box" || b[1].Text != want[v] {
					t.Errorf("%s: %s %s: %+v, want box %q", c.name, name, v, b, want[v])
				}
			}
		}
	}
}

// Paragraphs without text do not make a text box one that has text, however
// many they are and in whatever boxes.
func TestBoxWithoutText(t *testing.T) {
	box := func(ps ...tPara) tObj { return tObj{kind: "box", paras: ps} }
	note := tObj{kind: "footNote", paras: []tPara{{"각주"}}}
	table := tObj{kind: "table", paras: []tPara{{"칸"}}}
	for name, o := range map[string]tObj{
		"one":   box(tPara{}),
		"two":   box(tPara{}, tPara{}),
		"inner": box(tPara{box(tPara{}, tPara{})}, tPara{}),
		"group": {kind: "group", boxes: []tObj{box(tPara{}, tPara{}), box(tPara{})}},
		"note":  box(tPara{note}, tPara{table}),
	} {
		doc := []tPara{{"가", o}, {"나"}}
		for format, d := range map[string]*model.Document{"hwp": new(tHWP).parse(doc), "hwpx": new(tHWPX).parse(t, doc)} {
			if b := d.Blocks; len(b) != 2 || b[0].Text != "가" || b[1].Text != "나" {
				t.Errorf("%s: %s: %+v", name, format, b)
			}
		}
	}
}

// randomParas makes paragraphs of text, changes, marks and objects inside one
// another. in is what they are in.
func randomParas(r *rand.Rand, depth int, in string, n *int) []tPara {
	text := func() string {
		*n++
		return fmt.Sprintf("%d.", *n)
	}
	box := func() tObj { return tObj{kind: "box", paras: randomParas(r, depth-1, in, n)} }
	object := func() tObj {
		if r.IntN(3) == 0 {
			return box()
		}
		o := tObj{kind: []string{"box", "group", "table", "equation", "memo", "footNote", "endNote", "hiddenComment", "header", "footer"}[r.IntN(10)]}
		switch o.kind {
		case "group":
			for range 1 + r.IntN(3) {
				o.boxes = append(o.boxes, box())
			}
		case "equation":
		case "memo":
			if in == "memo" {
				return box() // see TestMemoInMemo
			}
			o.paras = randomParas(r, depth-1, "memo", n)
		default:
			o.paras = randomParas(r, depth-1, in, n)
		}
		switch o.kind {
		case "box", "group", "table", "equation":
			if r.IntN(3) == 0 {
				o.caption = randomParas(r, depth-1, in, n)[0]
			}
		}
		return o
	}
	var item func(tracked bool) any
	item = func(tracked bool) any {
		switch k := r.IntN(12); {
		case k < 5 && depth > 0:
			return object()
		case k < 7 && !tracked:
			t := tTrack{ins: k == 5}
			for range 1 + r.IntN(3) {
				t.items = append(t.items, item(true))
			}
			return t
		case k == 7:
			return tMark{text(), text()}
		}
		return text()
	}
	var ps []tPara
	for range 1 + r.IntN(3) {
		p := tPara{}
		for range r.IntN(5) {
			p = append(p, item(false))
		}
		if len(p) == 1 {
			// Only the one change of a paragraph says that it takes the break.
			if t, ok := p[0].(tTrack); ok {
				t.brk = r.IntN(2) == 0
				p[0] = t
			}
		}
		ps = append(ps, p)
	}
	return ps
}

// Whatever is inside whatever, both formats give the same text in every view,
// the same memos and the same proofreading marks.
func TestSameFromBothFormats(t *testing.T) {
	boxes := 0
	for seed := range uint64(1000) {
		r := rand.New(rand.NewPCG(seed, 1))
		doc := randomParas(r, 3, "", new(int))
		fromHWP, fromHWPX := new(tHWP).parse(doc), new(tHWPX).parse(t, doc)
		fromHWP.Tracked, fromHWPX.Tracked = true, true
		for _, v := range model.Views {
			lines := func(d *model.Document) (out []string) {
				for _, b := range d.InView(v).Blocks {
					out = append(out, fmt.Sprintf("%s %q", b.Loc, b.Text))
					if b.Kind == model.KindBox {
						boxes++
					}
				}
				return out
			}
			if a, b := lines(fromHWP), lines(fromHWPX); !reflect.DeepEqual(a, b) {
				t.Fatalf("seed %d, %s view of %+v\nhwp\n%s\nhwpx\n%s", seed, v, doc, strings.Join(a, "\n"), strings.Join(b, "\n"))
			}
		}
		if a, b := fromHWP.Summary.ProofMarks, fromHWPX.Summary.ProofMarks; !reflect.DeepEqual(a, b) {
			t.Fatalf("seed %d, marks of %+v\nhwp\n%+v\nhwpx\n%+v", seed, doc, a, b)
		}
		if a, b := fromHWP.Summary.Memos, fromHWPX.Summary.Memos; !reflect.DeepEqual(a, b) {
			t.Fatalf("seed %d, memos of %+v\nhwp\n%+v\nhwpx\n%+v", seed, doc, a, b)
		}
	}
	if boxes < 1000 {
		t.Errorf("only %d text box lines compared", boxes)
	}
}

// A memo in a memo, which Hancom Office does not make, is left to the count.
func TestMemoInMemo(t *testing.T) {
	inner := tObj{kind: "memo", paras: []tPara{{tMark{"inner", "b"}}}}
	d := new(tHWP).parse([]tPara{{tObj{kind: "memo", paras: []tPara{{tMark{"outer", "a"}, inner}, {inner}}}}, {"x"}})
	if got := d.Summary.ProofMarks; len(got) != 1 || got[0].Insert != "outer" || d.ProofCounts["SIMPLECHANGE"] != 3 {
		t.Errorf("marks %+v, counts %v", got, d.ProofCounts)
	}
}

func TestCoveredTextLimit(t *testing.T) {
	sign, ctrl := revisionField(ctrlID("%%*L"), "")
	var u []uint16
	var ctrls []*node
	for range limits.Covered>>20 + 1 {
		u, ctrls = append(u, sign...), append(ctrls, ctrl)
	}
	u = append(u, units(strings.Repeat("a", 1<<20))...)
	w := &walker{doc: &model.Document{}}
	w.section(0, []*node{textPara(u, ctrls...)})
	if w.covered <= limits.Covered {
		t.Errorf("covered %d", w.covered)
	}
	size := 0
	for _, m := range w.doc.Summary.ProofMarks {
		size += len(m.Text)
	}
	if size > limits.Covered || !errors.Is(limits.ErrCovered, limits.ErrTooLarge) {
		t.Errorf("%d bytes kept", size)
	}
}
