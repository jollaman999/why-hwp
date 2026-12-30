package hwpx

import (
	"encoding/xml"
	"strings"

	"github.com/jollaman999/why-hwp/internal/limits"
	"github.com/jollaman999/why-hwp/internal/model"
)

// openProof is a proofreading mark whose hp:fieldEnd has not been read.
type openProof struct {
	id   string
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
// of objects in it, and its open marks.
type ownText struct {
	sp     model.Spans
	proofs []openProof
}

// proofBegin reads the rest of the hp:fieldBegin se of a proofreading mark
// of type typ and adds the mark. from is the length of the text before it.
func (w *walker) proofBegin(se xml.StartElement, typ string, at model.MarkPlace, from int) (openProof, error) {
	command, err := FieldCommand(w.dec)
	if err != nil {
		return openProof{}, unexpected(err)
	}
	sum := &w.doc.Summary
	sum.ProofMarks = append(sum.ProofMarks, at.Mark(typ, command))
	return openProof{id: attr(se, "id"), idx: len(sum.ProofMarks) - 1, from: from}, nil
}

// proofEnd closes the mark with the given id, if it is open, and gives it
// the text from its start on. An empty id closes every open mark, as the end
// of the paragraph does.
func (w *walker) proofEnd(open []openProof, id string, sp model.Spans) []openProof {
	left := open[:0]
	for _, o := range open {
		if id != "" && o.id != id {
			left = append(left, o)
			continue
		}
		if *w.covered += int64(sp.Len() - o.from); *w.covered <= limits.Covered {
			w.doc.Summary.ProofMarks[o.idx].Text = sp.From(o.from).Text(model.ViewAccepted)
		}
	}
	return left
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
