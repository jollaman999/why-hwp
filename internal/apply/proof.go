package apply

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jollaman999/why-hwp/internal/model"
)

// proof is one proofreading mark that starts in a paragraph.
type proof struct {
	p       *para
	id      string
	mark    model.ProofMark // Text is not set, see text
	span    [2]int          // fieldBegin, or the hp:ctrl that holds only it
	deleted bool
}

// proofKind describes a mark proof_mark writes.
type proofKind struct {
	covers bool   // the mark covers find; otherwise it is a point right after it
	text   bool   // the mark carries text
	field  uint32 // fieldid Hancom Office gives the type, the id of the HWP field
}

func fourCC(s string) uint32 {
	return uint32(s[0])<<24 | uint32(s[1])<<16 | uint32(s[2])<<8 | uint32(s[3])
}

var proofKinds = map[string]proofKind{
	model.ProofSpace:   {field: fourCC("%sig")},
	model.ProofInsert:  {text: true, field: fourCC("%sig")},
	model.ProofPunct:   {text: true, field: fourCC("%sig")},
	model.ProofJoin:    {covers: true, field: fourCC("%%*a")},
	model.ProofDelete:  {covers: true, field: fourCC("%%*d")},
	model.ProofReplace: {covers: true, text: true, field: fourCC("%%*c")},
}

func (o *Op) checkProof() error {
	k, known := proofKinds[o.Mark]
	if o.Op == "delete_proof_mark" {
		switch {
		case o.Loc == "" && !o.All:
			return fmt.Errorf("loc is required (or \"all\": true for every mark of the document)")
		case o.Text != nil:
			return fmt.Errorf("text is only for proof_mark; pick a mark with find")
		}
		return nil
	}
	switch {
	case o.Loc == "":
		return fmt.Errorf("loc is required")
	case !known:
		return fmt.Errorf("mark must be space, insert, punct, join, delete or replace, not %q", o.Mark)
	case o.Find == "":
		return fmt.Errorf("find is required")
	case !k.text && o.Text != nil:
		return fmt.Errorf("a %s mark carries no text", o.Mark)
	case !k.text:
		return nil
	case o.Text == nil || *o.Text == "":
		return fmt.Errorf("text is required for a %s mark", o.Mark)
	case strings.ContainsAny(*o.Text, "\t\n"):
		return fmt.Errorf("the text of a mark is one line without tabs")
	case o.Mark == model.ProofPunct && utf8.RuneCountInString(*o.Text) != 1:
		return fmt.Errorf("a punct mark carries one character; use insert for more")
	}
	return checkText(*o.Text)
}

// addProof writes a proofreading mark the way Hancom Office saves one: a
// field whose type and command name the mark. The text stays as it is, and
// so does the record of changes.
func (ed *editor) addProof(o *Op) error {
	if err := notInBox(o.Loc, "add proofreading marks"); err != nil {
		return err
	}
	p, _, err := ed.resolve(o.Loc)
	if err != nil {
		return err
	}
	e, err := ed.edit(p)
	if err != nil {
		return err
	}
	if e.owner != "" {
		return fmt.Errorf("%s: already changed by %s", p.loc, e.owner)
	}
	text, refs := e.visible()
	find := []rune(o.Find)
	var hits []int
	for i := 0; i+len(find) <= len(text); i++ {
		if string(text[i:i+len(find)]) == o.Find {
			hits = append(hits, i)
			i += len(find) - 1
		}
	}
	switch {
	case len(hits) == 0:
		return fmt.Errorf("%s: %q not found in %q", p.loc, o.Find, string(text))
	case len(hits) > 1 && !o.All:
		return fmt.Errorf("%s: %q occurs %d times; set \"all\": true or use a longer find", p.loc, o.Find, len(hits))
	}
	k := proofKinds[o.Mark]
	insert := ""
	if o.Text != nil {
		insert = *o.Text
	}
	typ, command, _ := model.ProofField(o.Mark, insert)
	for _, h := range hits {
		first, last := refs[h], refs[h+len(find)-1]
		order, dirty := "-1", 0
		if k.covers {
			if err := p.canCover(e, first, last); err != nil {
				return fmt.Errorf("%s: %q: %w", p.loc, o.Find, err)
			}
			order, dirty = strconv.Itoa(ed.proofOrder()), 1
		}
		ed.nextObj++
		pfx := p.sec.pfx
		begin := fmt.Sprintf(`<%[1]s:ctrl><%[1]s:fieldBegin id="%[2]d" type="%[3]s" name="" editable="0" dirty="%[4]d" zorder="%[5]s" fieldid="%[6]d">`+
			`<%[1]s:parameters cnt="2" name=""><%[1]s:integerParam name="Prop">0</%[1]s:integerParam>`+
			`<%[1]s:stringParam name="Command">%[7]s</%[1]s:stringParam></%[1]s:parameters></%[1]s:fieldBegin></%[1]s:ctrl>`,
			pfx, ed.nextObj, model.ProofTypePrefix+typ, dirty, order, k.field, escText(command))
		end := fmt.Sprintf(`<%[1]s:ctrl><%[1]s:fieldEnd beginIDRef="%[2]d" fieldid="%[3]d"/></%[1]s:ctrl>`, pfx, ed.nextObj, k.field)
		// The mark is a sibling of the hp:t it goes into, so that is split.
		out := func(x string) string { return fmt.Sprintf("</%[1]s:t>%[2]s<%[1]s:t>", pfx, x) }
		a, b := e.ts[first.t], e.ts[last.t]
		if k.covers {
			a.atoms[first.a].pre = append(a.atoms[first.a].pre, out(begin))
			b.atoms[last.a].after = append(b.atoms[last.a].after, out(end))
			a.changed = true
			e.proofs = append(e.proofs, newProof{first, last, out(end)})
		} else {
			b.atoms[last.a].after = append(b.atoms[last.a].after, out(begin+end))
		}
		b.changed = true
		e.dirty = true
		ed.nProofAdd++
	}
	return nil
}

// newProof is a mark an op of the spec puts over text.
type newProof struct {
	first, last cref
	end         string // XML of its end, as written after last
}

// holds reports whether the text of m lies in the text of r and is not all
// of it.
func (r newProof) holds(m *newMemo) bool {
	return !m.from.before(r.first) && !r.last.before(m.to) && (m.from != r.first || m.to != r.last)
}

func (c cref) before(d cref) bool { return c.t < d.t || c.t == d.t && c.a < d.a }

var fieldTagRe = regexp.MustCompile(`<[^\s<>/]*:?field(Begin|End)\s[^>]*?\b(?:id|beginIDRef)="([^"]*)"`)

// canCover tells whether a field can start before the atom first and end
// after the atom last. HWP pairs field ends with the field opened last, so
// fields may lie inside one another but must not overlap in part.
func (p *para) canCover(e *paraEdit, first, last cref) error {
	for _, r := range e.proofs {
		if !last.before(r.first) && !r.last.before(first) {
			return fmt.Errorf("overlaps the text of another proof_mark")
		}
	}
	if first.t == last.t {
		return nil
	}
	open := map[string]bool{}
	between := p.sec.raw[p.ts[first.t].end:p.ts[last.t].start]
	for _, m := range fieldTagRe.FindAllSubmatch(between, -1) {
		id := string(m[2])
		if p.sec.fieldDeleted(id) {
			continue
		}
		if string(m[1]) == "Begin" {
			open[id] = true
			continue
		}
		if !open[id] {
			return fmt.Errorf("holds the end of a field that starts before it; use a find inside or around that field")
		}
		delete(open, id)
	}
	if len(open) > 0 {
		return fmt.Errorf("holds the start of a field that ends after it; use a find inside or around that field")
	}
	return nil
}

// fieldDeleted reports whether an earlier op deletes the field with the
// given id.
func (s *section) fieldDeleted(id string) bool {
	if m := s.memos[id]; m != nil {
		return m.deleted
	}
	m := s.proofs[id]
	return m != nil && m.deleted
}

// splitsProof fails when p holds only the start or only the end of a
// proofreading mark: removing p untracked would leave the other one alone.
func (p *para) splitsProof() error {
	for _, m := range p.proofs {
		if end, ok := p.sc.ends[m.id]; ok && end.p != p && !m.deleted {
			return fmt.Errorf("%s holds the start of a proofreading mark that ends in %s; untracked delete would break it (delete_proof_mark it first)", p.loc, end.p.loc)
		}
	}
	for _, id := range p.ends {
		if m := p.sc.proofs[id]; m != nil && m.p != p && !m.deleted {
			return fmt.Errorf("%s holds the end of a proofreading mark of %s; untracked delete would break it (delete_proof_mark it first)", p.loc, m.p.loc)
		}
	}
	return nil
}

var fieldOrderRe = regexp.MustCompile(`\szorder="(\d+)"`)

// proofOrder returns the next number for a mark that covers text. Hancom
// Office numbers them from 1.
func (ed *editor) proofOrder() int {
	if ed.nextProof == 0 {
		for _, s := range ed.secs {
			for _, m := range fieldOrderRe.FindAllSubmatch(s.raw, -1) {
				ed.nextProof = max(ed.nextProof, atoi(m[1]))
			}
		}
	}
	ed.nextProof++
	return ed.nextProof
}

// markParas returns the paragraphs whose marks loc names. The bare loc of text
// boxes takes in all that is in them, as in 'why-hwp info'; any other loc is
// that of one paragraph. more tells that there are marks in its notes,
// headers, captions or memos, which info lists there too.
func (ed *editor) markParas(loc string) (in []*para, more bool, err error) {
	if strings.HasSuffix(loc, model.BoxSuffix) {
		box, _, err := ed.boxParas(loc)
		if err != nil {
			return nil, false, err
		}
		root := box[0]
		for root.anchor != nil {
			root = root.anchor
		}
		for _, p := range root.parts {
			if p.boxed {
				in = append(in, p)
			}
		}
		return in, false, nil
	}
	p, _, err := ed.resolve(loc)
	if err != nil {
		return nil, false, err
	}
	for _, q := range p.parts {
		more = more || !q.boxed && len(q.proofs) > 0
	}
	return []*para{p}, more, nil
}

// deleteProof removes proofreading marks and leaves the text they cover, as
// Hancom Office does.
func (ed *editor) deleteProof(o *Op) error {
	var in []*para
	more := false
	if o.Loc != "" {
		var err error
		if in, more, err = ed.markParas(o.Loc); err != nil {
			return err
		}
	} else {
		for _, s := range ed.secs {
			in = append(in, s.paras...)
		}
	}
	var hits []*proof
	var all []string
	for _, p := range in {
		for _, m := range p.proofs {
			if m.deleted || p.gone() {
				continue
			}
			text, err := ed.proofText(m)
			if err != nil {
				return err
			}
			if o.Loc != "" {
				all = append(all, fmt.Sprintf("%s %q", m.mark.Kind, text+m.mark.Insert))
			}
			if (o.Mark == "" || o.Mark == m.mark.Kind) &&
				(strings.Contains(text, o.Find) || strings.Contains(m.mark.Insert, o.Find)) {
				hits = append(hits, m)
			}
		}
	}
	where := "the document"
	if o.Loc != "" {
		where = o.Loc
	}
	switch {
	case len(hits) == 0 && len(all) > 0:
		return fmt.Errorf("%s: no such proofreading mark; its marks: %s", where, strings.Join(all, ", "))
	case len(hits) == 0 && more:
		return fmt.Errorf("%s: no such proofreading mark in the text of the paragraph; those in its notes, headers, footers, captions and memos are deleted only by \"all\" without a loc", where)
	case len(hits) == 0:
		return fmt.Errorf("%s holds no such proofreading mark (see 'why-hwp info')", where)
	case len(hits) > 1 && !o.All:
		return fmt.Errorf("%s: %d proofreading marks match; set mark, find or \"all\": true: %s", where, len(hits), strings.Join(all, ", "))
	}
	for _, m := range hits {
		e, err := ed.edit(m.p)
		if err != nil {
			return err
		}
		e.cut = append(e.cut, m.span)
		e.dirty = true
		if end, ok := m.p.sc.ends[m.id]; ok {
			if e, err = ed.edit(end.p); err != nil {
				return err
			}
			e.cut = append(e.cut, end.span)
			e.dirty = true
		}
		m.deleted = true
		ed.nProofDel++
	}
	return nil
}

// proofText returns the text a mark of the input covers in its paragraph.
func (ed *editor) proofText(m *proof) (string, error) {
	stop := m.p.end
	if end, ok := m.p.sc.ends[m.id]; ok && end.p == m.p {
		stop = end.span[0]
	}
	var b strings.Builder
	for _, ts := range m.p.ts {
		if ts.start < m.span[1] || ts.end > stop {
			continue
		}
		atoms, err := parseT(string(m.p.sec.raw[ts.tagEnd:ts.contentEnd]))
		if err != nil {
			return "", fmt.Errorf("%s: %w", m.p.loc, err)
		}
		for _, a := range atoms {
			if a.kind == atomChar {
				b.WriteRune(a.ch)
			}
		}
	}
	return b.String(), nil
}
