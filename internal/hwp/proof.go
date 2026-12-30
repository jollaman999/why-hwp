package hwp

import (
	"encoding/binary"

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
	w.doc.Summary.ProofMarks[o.idx].Text = sp.From(o.from).Text(model.ViewAccepted)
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
