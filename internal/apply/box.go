package apply

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jollaman999/why-hwp/internal/model"
)

// boxPartRe matches what follows "#box" in a loc.
var boxPartRe = regexp.MustCompile(`^(?:/p(\d+))?$`)

// boxParas returns the paragraphs of the text boxes a loc with "#box" names
// and the number of the one after it, -1 without a number. The numbers are
// those of the lines of the block 'why-hwp text' prints, a forced line break
// not counted as a new line.
func (ed *editor) boxParas(loc string) ([]*para, int, error) {
	at, part, _ := strings.Cut(loc, model.BoxSuffix)
	m := boxPartRe.FindStringSubmatch(part)
	if m == nil {
		if strings.Contains(part, "/t") {
			return nil, 0, fmt.Errorf("loc %q is in a table in a text box, which apply cannot edit", loc)
		}
		return nil, 0, fmt.Errorf("bad loc %q (want e.g. s0/p3#box or s0/p3#box/p1)", loc)
	}
	p, cell, err := ed.resolve(at)
	switch {
	case err != nil:
		return nil, 0, err
	case cell != nil && len(cell.paras) > 1:
		return nil, 0, fmt.Errorf("cell %s has %d paragraphs; address the text boxes of one as %s/pN%s", at, len(cell.paras), at, model.BoxSuffix)
	case p.oddBox:
		return nil, 0, fmt.Errorf("loc %q: %s has a text box in its settings; apply cannot tell its paragraphs apart", loc, at)
	case len(p.box) == 0:
		return nil, 0, fmt.Errorf("loc %q: %s has no text box with text (see 'why-hwp text')", loc, at)
	case m[1] == "":
		return p.box, -1, nil
	}
	n := atoi([]byte(m[1]))
	if n >= len(p.box) {
		return nil, 0, fmt.Errorf("loc %q: the text boxes have %d paragraphs: %s", loc, len(p.box), listParas(p.box))
	}
	return p.box, n, nil
}

// listParas names the paragraphs of a text box with the start of their text.
func listParas(box []*para) string {
	const most, runes = 20, 20
	var out []string
	for i, p := range box {
		if i == most {
			out = append(out, "...")
			break
		}
		text := []rune(p.inputText())
		s := strconv.Quote(string(text))
		if len(text) > runes {
			s = strconv.Quote(string(text[:runes])) + "..."
		}
		if p.why != "" {
			s = "(" + p.why + ")"
		}
		out = append(out, fmt.Sprintf("p%d %s", i, s))
	}
	return strings.Join(out, ", ")
}

// inputText returns the own text of p in the input.
func (p *para) inputText() string {
	var b strings.Builder
	for _, ts := range p.ts {
		atoms, err := parseT(string(p.sec.raw[ts.tagEnd:ts.contentEnd]))
		if err != nil {
			continue
		}
		for _, a := range atoms {
			if a.kind == atomChar {
				b.WriteRune(a.ch)
			}
		}
	}
	return b.String()
}

// notInBox refuses a loc in a text box for an op that does not work there.
func notInBox(loc, what string) error {
	if strings.Contains(loc, model.BoxSuffix) {
		return fmt.Errorf("loc %q is in a text box, where apply cannot %s", loc, what)
	}
	return nil
}

// target resolves the loc of an op that changes text. A text box goes with
// the paragraph that holds it, so its text cannot be changed once an op
// deletes that paragraph.
func (ed *editor) target(loc string) (*para, *container, error) {
	p, cell, err := ed.resolve(loc)
	if err == nil {
		err = p.anchorDeleted()
	}
	return p, cell, err
}

func (p *para) anchorDeleted() error {
	for q := p; q.anchor != nil; q = q.anchor {
		if e := q.anchor.edit; e != nil && e.owner == "delete" {
			return fmt.Errorf("%s: another op deletes %s, which holds the text box", p.loc, q.anchor.loc)
		}
	}
	return nil
}

// changesText reports whether an op changes the text of the paragraph or
// adds paragraphs next to it.
func (e *paraEdit) changesText() bool {
	if e.owner != "" || len(e.before)+len(e.after) > 0 {
		return true
	}
	for _, tc := range e.ts {
		if tc.changed {
			return true
		}
	}
	return false
}

// occurrences returns where find starts in text, left to right without
// overlap.
func occurrences(text []rune, find string) []int {
	n := len([]rune(find))
	var hits []int
	for i := 0; i+n <= len(text); {
		if string(text[i:i+n]) == find {
			hits = append(hits, i)
			i += n
			continue
		}
		i++
	}
	return hits
}

// substitute replaces the hits of o.Find in the visible text of a paragraph.
func (ed *editor) substitute(e *paraEdit, refs []cref, hits []int, o *Op) {
	n := len([]rune(o.Find))
	for _, h := range hits {
		span := refs[h : h+n]
		ed.remove(e, span)
		if *o.With != "" {
			last := span[len(span)-1]
			a := &e.ts[last.t].atoms[last.a]
			a.after = append(a.after, ed.insertText(e.p.sec.pfx, *o.With, false))
		}
	}
}

// replaceInBox runs a replace whose loc names no paragraph of the text
// boxes: it looks for the text in all of them.
func (ed *editor) replaceInBox(o *Op) error {
	box, _, err := ed.boxParas(o.Loc)
	if err != nil {
		return err
	}
	if err := box[0].anchorDeleted(); err != nil {
		return err
	}
	type found struct {
		e    *paraEdit
		refs []cref
		hits []int
	}
	var all []found
	var in, owned []string
	var blocked *para
	total := 0
	for _, p := range box {
		e, err := ed.edit(p)
		if err != nil {
			return err
		}
		if e.owner != "" {
			owned = append(owned, p.loc+" is already changed by "+e.owner)
			continue
		}
		text, refs := e.visible()
		hits := occurrences(text, o.Find)
		if len(hits) == 0 {
			continue
		}
		total += len(hits)
		in = append(in, p.loc)
		all = append(all, found{e, refs, hits})
		if p.why != "" && blocked == nil {
			blocked = p
		}
	}
	switch {
	case total == 0 && len(owned) > 0:
		return fmt.Errorf("%s: %q not found; %s", o.Loc, o.Find, strings.Join(owned, ", "))
	case total == 0:
		return fmt.Errorf("%s: %q not found in any one paragraph: %s", o.Loc, o.Find, listParas(box))
	case total > 1 && !o.All:
		return fmt.Errorf("%s: %q occurs %d times (in %s); set \"all\": true, use a longer find or address one paragraph", o.Loc, o.Find, total, strings.Join(in, ", "))
	case blocked != nil:
		return fmt.Errorf("%s: %q occurs in %s, which is %s; apply cannot edit it", o.Loc, o.Find, blocked.loc, blocked.why)
	}
	for _, f := range all {
		ed.substitute(f.e, f.refs, f.hits, o)
	}
	return nil
}
