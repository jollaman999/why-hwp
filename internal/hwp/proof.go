package hwp

import (
	"encoding/binary"

	"github.com/jollaman999/why-hwp/internal/limits"
	"github.com/jollaman999/why-hwp/internal/model"
)

// proofTypes are the field ids of table 128 that are proofreading marks
// (FIELD_REVISION_*), with the name HWPX gives the type. Hancom Office
// writes them in the field start character of PARA_TEXT, while the
// CTRL_HEADER of the field has the id of an unknown field.
var proofTypes = map[uint32]string{
	ctrlID("%sig"): "SIGN",
	ctrlID("%%*d"): "DELETE",
	ctrlID("%%*a"): "ATTACH",
	ctrlID("%%*C"): "CLIPPING",
	ctrlID("%%*S"): "SAWTOOTH",
	ctrlID("%%*T"): "THINKING",
	ctrlID("%%*P"): "PRAISE",
	ctrlID("%%*L"): "LINE",
	ctrlID("%%*c"): "SIMPLECHANGE",
	ctrlID("%%*h"): "HYPERLINK",
	ctrlID("%%*A"): "LINEATTACH",
	ctrlID("%%*i"): "LINELINK",
	ctrlID("%%*t"): "LINETRANSFER",
	ctrlID("%%*r"): "RIGHTMOVE",
	ctrlID("%%*l"): "LEFTMOVE",
	ctrlID("%%*n"): "TRANSFER",
	ctrlID("%%*e"): "SIMPLEINSERT",
	ctrlID("%spl"): "SPLIT",
	ctrlID("%%mr"): "CHANGE",
}

var fieldUnknown = ctrlID("%unk")

// openProof is a proofreading mark whose field end has not been read.
type openProof struct {
	depth int // len(walker.openFields) with the mark's field on top
	idx   int // index in Summary.ProofMarks
	from  int // length of the paragraph's text before the mark
}

// proofField returns the type and command of the proofreading mark that the
// field start character with the given id and its CTRL_HEADER make, or "".
func proofField(id uint32, ctrl *node) (typ, command string) {
	typ = proofTypes[id]
	if ctrl == nil || typ == "" && id != fieldUnknown {
		return typ, ""
	}
	rd := &reader{b: ctrl.data}
	rd.take(4 + 4 + 1)
	command = rd.wstr()
	if typ == "" {
		typ = model.ProofType(command)
	}
	return typ, command
}

// proofBegin adds the mark that the field start character with the given id
// and its CTRL_HEADER make, if they make one, to the summary and to open. Its
// field is on top of w.openFields, and t has the text before it.
func (w *walker) proofBegin(open []openProof, id uint32, ctrl *node, at model.MarkPlace, t *textBuilder) []openProof {
	typ, command := proofField(id, ctrl)
	if typ == "" {
		return open
	}
	sum := &w.doc.Summary
	open = append(open, openProof{len(w.openFields), len(sum.ProofMarks), t.spans().Len()})
	sum.ProofMarks = append(sum.ProofMarks, at.Mark(typ, command))
	return open
}

// proofEnd closes the innermost open mark when its field is the one opened
// last, and gives it the text from its start on.
func (w *walker) proofEnd(open []openProof, sp model.Spans) []openProof {
	n := len(open)
	if n == 0 || open[n-1].depth != len(w.openFields) {
		return open
	}
	w.proofText(open[n-1], sp)
	return open[:n-1]
}

func (w *walker) proofText(o openProof, sp model.Spans) {
	if w.covered += int64(sp.Len() - o.from); w.covered <= limits.Covered {
		w.doc.Summary.ProofMarks[o.idx].Text = sp.From(o.from).Text(model.ViewAccepted)
	}
}

// listMarks adds the proofreading marks in a paragraph list that is not part
// of the text, and those in the objects of its paragraphs, as marks at the
// place at. outer is the change of the object the list is in. Fields of the
// list pair among themselves.
func (w *walker) listMarks(paras []*node, at model.MarkPlace, outer model.Change) {
	fields := w.openFields
	w.openFields = nil
	for _, n := range paras {
		cs := paraChanges(n)
		cs.outer = outer
		var t textBuilder
		var proofs []openProof
		readText(n, cs, &t, func(c uint16, id uint32, ctrl *node, ch model.Change) {
			switch c {
			case 4:
				proofs = w.proofEnd(proofs, t.spans())
				w.fieldEnd(ch)
				return
			case 3:
				memo := -1
				if ctrl != nil && id == fieldMemo && !w.inMemo {
					memo = len(w.doc.Summary.Memos)
				}
				w.openFields = append(w.openFields, memo)
				proofs = w.proofBegin(proofs, id, ctrl, at, &t)
				if ctrl != nil && id == fieldMemo {
					w.memoAnchor(at, ctrl, ch)
				}
				return
			}
			if ctrl != nil {
				w.ctrlMarks(c, ctrl, at, ch)
			}
		})
		sp := t.spans()
		for _, o := range proofs {
			w.proofText(o, sp)
		}
	}
	w.openFields = fields
}

// ctrlParts names the controls whose paragraphs are not part of the text.
var ctrlParts = map[uint32]string{
	ctrlHead: model.InHeader,
	ctrlFoot: model.InFooter,
	ctrlFn:   model.InFootnote,
	ctrlEn:   model.InEndnote,
	ctrlNote: model.InComment,
}

// ctrlMarks adds the proofreading marks in the paragraph lists of a control
// with the character code c in a paragraph at the place at: a header, footer,
// note or hidden comment, or the captions, cells and text boxes of an object.
// The order is that of HWPX. change is the change of the control.
func (w *walker) ctrlMarks(c uint16, ctrl *node, at model.MarkPlace, change model.Change) {
	id := ctrlHeaderID(ctrl)
	if in := ctrlParts[id]; in != "" {
		w.listMarks(paraNodes(ctrl.kids), at.Enter(in), change)
		return
	}
	if c != 11 {
		return
	}
	if id == ctrlShape {
		w.boxMarks(ctrl, at.Box(), change)
	}
	w.captionMarks(ctrl, at, change)
	if id == ctrlTable {
		_, cells := splitCaption(ctrl)
		for i := 0; i < len(cells); i++ {
			j := i
			for j < len(cells) && cells[j].tag == tagParaHeader {
				j++
			}
			w.listMarks(cells[i:j], at, change)
			i = j
		}
	}
}

// boxMarks adds the proofreading marks in the text boxes of the 'gso ' control
// ctrl, whose place is at.
func (w *walker) boxMarks(ctrl *node, at model.MarkPlace, change model.Change) {
	for _, box := range boxLists(ctrl, nil) {
		w.listMarks(box, at, change)
	}
}

// captionMarks adds the proofreading marks in the caption of the object ctrl.
func (w *walker) captionMarks(ctrl *node, at model.MarkPlace, change model.Change) {
	caption, _ := splitCaption(ctrl)
	w.listMarks(paraNodes(caption), at.Enter(model.InCaption), change)
}

// splitCaption divides the records under an object control into those of the
// caption, which come first, and those from the TABLE record of a table on.
func splitCaption(ctrl *node) (caption, cells []*node) {
	for i, k := range ctrl.kids {
		if k.tag == tagTable {
			return ctrl.kids[:i], ctrl.kids[i:]
		}
	}
	return ctrl.kids, nil
}

func paraNodes(nodes []*node) []*node {
	var paras []*node
	for _, n := range nodes {
		if n.tag == tagParaHeader {
			paras = append(paras, n)
		}
	}
	return paras
}

// countProof adds the proofreading marks of every paragraph under nodes,
// those in text boxes, notes and headers too, to n by type.
func countProof(nodes []*node, n map[string]int) {
	for _, nd := range nodes {
		if nd.tag == tagParaHeader {
			for _, f := range fieldStarts(nd) {
				if typ, _ := proofField(f.id, f.ctrl); typ != "" {
					n[typ]++
				}
			}
		}
		countProof(nd.kids, n)
	}
}

type fieldStart struct {
	id   uint32
	ctrl *node // nil when the paragraph has too few CTRL_HEADER records
}

// fieldStarts lists the field start characters of a PARA_HEADER node.
func fieldStarts(n *node) []fieldStart {
	var ctrls []*node
	for _, k := range n.kids {
		if k.tag == tagCtrlHeader {
			ctrls = append(ctrls, k)
		}
	}
	if len(ctrls) == 0 {
		return nil
	}
	var out []fieldStart
	for _, k := range n.kids {
		if k.tag != tagParaText {
			continue
		}
		ci := 0
		for d := k.data; len(d) >= 2; {
			c := binary.LittleEndian.Uint16(d)
			if c >= 32 || ctrlClass(c) == ctrlChar {
				d = d[2:]
				continue
			}
			if ctrlClass(c) == ctrlExtended {
				if c == 3 && len(d) >= 6 {
					f := fieldStart{id: binary.LittleEndian.Uint32(d[2:])}
					if ci < len(ctrls) {
						f.ctrl = ctrls[ci]
					}
					out = append(out, f)
				}
				ci++
			}
			d = d[min(16, len(d)):]
		}
		break
	}
	return out
}
