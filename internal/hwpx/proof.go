package hwpx

import (
	"encoding/xml"
	"strings"

	"github.com/jollaman999/why-hwp/internal/limits"
	"github.com/jollaman999/why-hwp/internal/model"
)

// openProof is a proofreading mark whose hp:fieldEnd has not been read.
type openProof struct {
	idx  int // index in Summary.ProofMarks
	from int // length of the paragraph's text before the mark
}

// ProofType returns the proofreading mark type of an hp:fieldBegin, without
// its common prefix, or "" for any other field.
func ProofType(se xml.StartElement) string {
	typ, ok := strings.CutPrefix(attr(se, "type"), model.ProofTypePrefix)
	if !ok {
		return ""
	}
	return typ
}

// markParts names the elements whose paragraphs are not part of the text.
var markParts = map[string]string{
	"header":        model.InHeader,
	"footer":        model.InFooter,
	"footNote":      model.InFootnote,
	"endNote":       model.InEndnote,
	"hiddenComment": model.InComment,
	"caption":       model.InCaption,
}

// IsPart reports whether local names an element whose paragraphs are not part
// of the text.
func IsPart(local string) bool { return markParts[local] != "" }

// marks reads the rest of the current element, whose paragraphs are not part
// of the text, and adds the proofreading marks in it. It leaves the state of
// the tracked changes as it was.
func (w *walker) marks(at model.MarkPlace) error {
	track, params, stored := w.track, w.params, w.stored
	w.params, w.stored = nil, nil
	err := w.flatten(at, &model.Lines{})
	w.track, w.params, w.stored = track, params, stored
	return err
}

// ownText is what flatten keeps of an open paragraph: its text without that
// of objects in it, its open marks, the offset just after its start tag and
// the cover of what is around it.
type ownText struct {
	at     int64
	cover  model.Change
	sp     model.Spans
	proofs openProofs
}

// openProofs is the open marks of a paragraph by their id. A file can leave
// any number open.
type openProofs map[string][]openProof

// proofBegin reads the rest of the hp:fieldBegin se of a proofreading mark
// of type typ and adds the mark, to open too. from is the length of the text
// before it.
func (w *walker) proofBegin(open *openProofs, se xml.StartElement, typ string, at model.MarkPlace, from int) error {
	command, err := FieldCommand(w.dec)
	if err != nil {
		return unexpected(err)
	}
	sum := &w.doc.Summary
	sum.ProofMarks = append(sum.ProofMarks, at.Mark(typ, command))
	if *open == nil {
		*open = openProofs{}
	}
	id := attr(se, "id")
	(*open)[id] = append((*open)[id], openProof{idx: len(sum.ProofMarks) - 1, from: from})
	return nil
}

// proofEnd closes the last open mark with the given id, if there is one, and
// gives it the text from its start on.
func (w *walker) proofEnd(open openProofs, id string, sp model.Spans) {
	if marks := open[id]; len(marks) > 0 {
		w.closeProof(marks[len(marks)-1], sp)
		open[id] = marks[:len(marks)-1]
	}
}

// proofsEnd closes every open mark, as the end of the paragraph does.
func (w *walker) proofsEnd(open openProofs, sp model.Spans) {
	for _, marks := range open {
		for _, o := range marks {
			w.closeProof(o, sp)
		}
	}
}

func (w *walker) closeProof(o openProof, sp model.Spans) {
	if *w.covered += int64(sp.Len() - o.from); *w.covered <= limits.Covered {
		w.doc.Summary.ProofMarks[o.idx].Text = sp.From(o.from).Text(model.ViewAccepted)
	}
}

// tokens is what FieldCommand reads from.
type tokens interface{ Token() (xml.Token, error) }

// FieldCommand reads the rest of an hp:fieldBegin, whose start tag has been
// read, and returns its Command parameter.
func FieldCommand(dec tokens) (string, error) {
	var b strings.Builder
	in := false
	for depth := 0; ; {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			in = t.Name.Local == "stringParam" && attr(t, "name") == "Command"
		case xml.EndElement:
			if depth == 0 {
				return b.String(), nil
			}
			depth--
			in = false
		case xml.CharData:
			if in {
				b.Write(t)
			}
		}
	}
}
