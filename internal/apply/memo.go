package apply

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/jollaman999/why-hwp/internal/model"
)

// memoField is the field code Hancom Office writes as fieldid on both ends
// of a memo ("%%me").
const memoField = "623209829"

// field is the start of a field other than a memo, a link for one.
type field struct {
	p     *para
	id    string
	start int // of the hp:ctrl that holds it, -1 when it is not first in one
}

// newMemo is a memo to add: on the text from atom from to atom to of p, or
// as a reply to parent.
type newMemo struct {
	label    string
	p        *para
	text     string
	from, to cref
	whole    bool // on all text of the paragraph, new text included
	parent   *memo

	begin, end int // byte range it covers in the input
}

// addMemo checks an add_memo and notes it. It is placed by placeMemos once
// every op has run, as other ops may change the text it is on.
func (ed *editor) addMemo(o *Op) error {
	if strings.TrimSpace(ed.opt.Author) == "" {
		return fmt.Errorf("an author is required to add a memo")
	}
	if err := notInBox(o.Loc, "add memos"); err != nil {
		return err
	}
	p, cell, err := ed.resolve(o.Loc)
	if err != nil {
		return err
	}
	m := newMemo{p: p, text: *o.Text}
	if o.ReplyTo != "" {
		if m.parent, err = pickMemo(p, o.ReplyTo); err != nil {
			return err
		}
		if m.parent, err = ed.memoRoot(p.sec, m.parent); err != nil {
			return err
		}
		ed.newMemos = append(ed.newMemos, m)
		return nil
	}
	several := cell != nil && len(cell.paras) > 1
	if several && o.Find == "" {
		return fmt.Errorf("cell %s has %d paragraphs; address one as %s/pN", o.Loc, len(cell.paras), o.Loc)
	}
	e, err := ed.edit(p)
	if err != nil {
		return err
	}
	text, refs := e.input()
	if len(text) == 0 {
		return fmt.Errorf("%s has no text to put a memo on", p.loc)
	}
	if o.Find == "" {
		// To the end of the last hp:t with text, which is where set_text
		// puts new text or behind it.
		m.whole = true
		m.from, m.to = refs[0], refs[len(refs)-1]
		if ti := textSlot(e); ti < m.from.t {
			m.from = cref{ti, 0} // set_text puts new text there, after deleted text
		}
		m.to.a = len(e.ts[m.to.t].atoms) - 1
		ed.newMemos = append(ed.newMemos, m)
		return nil
	}
	find := []rune(o.Find)
	hits := 0
	for i := 0; i+len(find) <= len(text); i++ {
		if string(text[i:i+len(find)]) == o.Find {
			hits++
			m.from, m.to = refs[i], refs[i+len(find)-1]
		}
	}
	switch {
	case hits == 0 && several:
		return fmt.Errorf("%s: %q not found in %q; cell %s has %d paragraphs and its loc names the first, address the others as %s/pN",
			p.loc, o.Find, string(text), o.Loc, len(cell.paras), o.Loc)
	case hits == 0:
		return fmt.Errorf("%s: %q not found in %q", p.loc, o.Find, string(text))
	case hits > 1:
		return fmt.Errorf("%s: %q occurs %d times; use a longer find", p.loc, o.Find, hits)
	}
	ed.newMemos = append(ed.newMemos, m)
	return nil
}

// input returns the paragraph's text in the input that is not already
// deleted there, with the atom each character comes from.
func (e *paraEdit) input() ([]rune, []cref) {
	var text []rune
	var refs []cref
	for ti, tc := range e.ts {
		for ai, a := range tc.atoms {
			if a.kind == atomChar && !a.del {
				text = append(text, a.ch)
				refs = append(refs, cref{ti, ai})
			}
		}
	}
	return text, refs
}

// atomSpan returns the byte range of an atom in the section.
func (e *paraEdit) atomSpan(r cref) (int, int) {
	at := e.p.ts[r.t].tagEnd
	for _, a := range e.ts[r.t].atoms[:r.a] {
		at += len(a.raw)
	}
	return at, at + len(e.ts[r.t].atoms[r.a].raw)
}

// hasText reports whether the paragraph has a character, deleted ones
// included, in the byte range.
func (e *paraEdit) hasText(from, to int) bool {
	for t, tc := range e.ts {
		at := e.p.ts[t].tagEnd
		for _, a := range tc.atoms {
			if a.kind == atomChar && at >= from && at < to {
				return true
			}
			at += len(a.raw)
		}
	}
	return false
}

// placeMemos writes the memos of the add_memo ops into their paragraphs.
func (ed *editor) placeMemos() error {
	if len(ed.newMemos) == 0 {
		return ed.updateMemoLinks(nil)
	}
	style, err := ed.memoStyle()
	if err != nil {
		return err
	}
	number := ed.lastMemoNumber()
	var links [][2]string
	bySec := map[*section][]*newMemo{}
	for i := range ed.newMemos {
		m := &ed.newMemos[i]
		if e := m.p.edit; e != nil && e.owner == "delete" {
			return fmt.Errorf("%s: %s is deleted by another op", m.label, m.p.loc)
		}
		if m.parent == nil {
			if err := ed.memoRange(m); err != nil {
				return fmt.Errorf("%s: %w", m.label, err)
			}
			for _, x := range bySec[m.p.sec] {
				if x.p.cont == m.p.cont && m.begin < x.end && x.begin < m.end {
					return fmt.Errorf("%s: %s: the text already gets a memo by %s", m.label, m.p.loc, x.label)
				}
			}
			bySec[m.p.sec] = append(bySec[m.p.sec], m)
		}
	}
	// Where a memo ends and the next begins, the end is written first.
	order := make([]*newMemo, len(ed.newMemos))
	begins := make([]string, len(order))
	ends := make([]string, len(order))
	for i := range ed.newMemos {
		m := &ed.newMemos[i]
		order[i] = m
		number++
		ed.nextObj++
		id := strconv.FormatInt(ed.nextObj, 10)
		pfx := m.p.sec.pfx
		begins[i] = ed.memoBegin(pfx, id, number, m.text, style)
		ends[i] = fmt.Sprintf(`<%s:ctrl><%s:fieldEnd beginIDRef="%s" fieldid="%s"/></%s:ctrl>`, pfx, pfx, id, memoField, pfx)
		if m.parent != nil {
			links = append(links, [2]string{id, m.parent.id})
		}
	}
	idx := make([]int, len(order))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return order[idx[a]].begin < order[idx[b]].begin })
	for _, i := range idx {
		m := order[i]
		if m.parent != nil {
			err = ed.placeReply(m, begins[i], ends[i])
		} else {
			err = ed.placeMemo(m, begins[i], ends[i])
		}
		if err != nil {
			return fmt.Errorf("%s: %w", m.label, err)
		}
		ed.nMemoAdd++
	}
	return ed.updateMemoLinks(links)
}

// memoRange sets the byte range of m. It fails when the range overlaps a
// memo of the input, or when nothing of its text stays. HWP pairs the ends of fields by
// nesting, so a range that would cut a link or another field is widened
// over the field when no text comes in with that, and refused otherwise.
func (ed *editor) memoRange(m *newMemo) error {
	e := m.p.edit
	m.begin, _ = e.atomSpan(m.from)
	_, m.end = e.atomSpan(m.to)

	if !m.whole && e.owner != "" {
		return fmt.Errorf("%s: another op replaces all text of the paragraph; leave find out to put the memo on the new text", m.p.loc)
	}
	for _, r := range e.proofs {
		apart := m.to.before(r.first) || r.last.before(m.from)
		around := !r.first.before(m.from) && !m.to.before(r.last)
		if !apart && !around && !r.holds(m) {
			return fmt.Errorf("%s: the text takes in only a part of the text of a proof_mark; choose text that is all inside it or takes it all in", m.p.loc)
		}
	}
	stays := false
	for t := m.from.t; t <= m.to.t; t++ {
		for a, x := range e.ts[t].atoms {
			if t == m.from.t && a < m.from.a || t == m.to.t && a > m.to.a {
				continue
			}
			if x.kind == atomChar && !x.del && !x.mark && !x.drop || len(x.after) > 0 {
				stays = true
			}
		}
	}
	if !stays && !(m.whole && len(e.at) > 0) {
		return fmt.Errorf("%s: another op removes the text the memo is on", m.p.loc)
	}

	sec := m.p.sec
	for widened := true; widened; {
		widened = false
		for _, f := range sec.fields {
			end, ok := sec.ends[f.id]
			if f.p.cont != m.p.cont || !ok || sec.fieldDeleted(f.id) {
				continue
			}
			from, to := f.start, end.span[1]
			if from < 0 {
				from = f.p.start
			}
			switch {
			case from < m.begin && m.begin < to && to < m.end:
				if f.p != m.p || f.start < 0 || e.hasText(from, m.begin) {
					return fmt.Errorf("%s: the text starts inside a link or another field; choose text that is all inside it or takes it all in", m.p.loc)
				}
				m.begin, widened = from, true
			case m.begin < from && from < m.end && m.end < to:
				if end.p != m.p || !isCtrl(sec, end.span) || e.hasText(m.end, to) {
					return fmt.Errorf("%s: the text ends inside a link or another field; choose text that is all inside it or takes it all in", m.p.loc)
				}
				m.end, widened = to, true
			}
		}
	}
	for _, p := range sec.paras {
		if p.cont != m.p.cont {
			continue
		}
		for _, old := range p.memos {
			to := old.span[1]
			if end, ok := sec.ends[old.id]; ok {
				to = end.span[1]
			}
			if !old.deleted && m.begin < to && old.span[0] < m.end {
				return fmt.Errorf("%s: the text already has a memo %q; use reply_to to answer it, or a find that leaves its text out", m.p.loc, old.text)
			}
		}
	}
	return nil
}

// isCtrl reports whether the span is that of an hp:ctrl element.
func isCtrl(s *section, span [2]int) bool {
	return bytes.HasPrefix(s.raw[span[0]:], []byte("<"+s.pfx+":ctrl"))
}

// placeMemo writes the two ends of a memo around its text. An end inside an
// hp:t splits it.
func (ed *editor) placeMemo(m *newMemo, begin, end string) error {
	e, sec := m.p.edit, m.p.sec
	e.dirty = true
	split := func(ts tslot, x string) string {
		return "</" + sec.pfx + ":t>" + x + string(sec.raw[ts.start:ts.tagEnd])
	}

	// A proofreading mark added on the same text shares an end with the memo.
	// The one that holds the other has to start first and end last.
	inFrom, inTo := false, -1
	for i, r := range e.proofs {
		if r.holds(m) {
			inFrom = inFrom || r.first == m.from
			if r.last == m.to {
				inTo = i
			}
		}
	}

	tc, ts := e.ts[m.from.t], m.p.ts[m.from.t]
	switch at, _ := e.atomSpan(m.from); {
	case inFrom:
		a := &tc.atoms[m.from.a]
		a.pre = append(a.pre, split(ts, begin))
		tc.changed = true
	case m.begin < at:
		e.at = append(e.at, insert{m.begin, begin})
	case m.from.a == 0 && len(tc.head) == 0:
		e.at = append(e.at, insert{ts.start, begin})
	default:
		a := &tc.atoms[m.from.a]
		a.pre = append([]string{split(ts, begin)}, a.pre...)
		tc.changed = true
	}

	tc, ts = e.ts[m.to.t], m.p.ts[m.to.t]
	if inTo >= 0 {
		a := &tc.atoms[m.to.a]
		a.after = slices.Insert(a.after, slices.Index(a.after, e.proofs[inTo].end), split(ts, end))
		tc.changed = true
		return nil
	}
	_, at := e.atomSpan(m.to)
	if m.end > at {
		e.at = append(e.at, insert{m.end, end})
		return nil
	}
	if m.to.a < len(tc.atoms)-1 {
		a := &tc.atoms[m.to.a]
		a.post = append(a.post, split(ts, end))
		tc.changed = true
		return nil
	}
	if ts.run < 0 {
		e.at = append(e.at, insert{ts.end, end})
		return nil
	}
	r := m.p.runs[ts.run]
	if m.whole {
		// set_text with char_shape put its text in a run after this one.
		for _, x := range e.at {
			if x.pos == r.end {
				e.at = append(e.at, insert{r.end, fmt.Sprintf(`<%s:run charPrIDRef="%s">%s<%s:t/></%s:run>`, sec.pfx, escAttr(r.charPr), end, sec.pfx, sec.pfx)})
				return nil
			}
		}
	}
	if len(bytes.TrimSpace(sec.raw[ts.end:r.closeStart])) == 0 {
		end += "<" + sec.pfx + ":t/>" // as Hancom Office ends the run
	}
	e.at = append(e.at, insert{ts.end, end})
	return nil
}

// placeReply writes a reply on the text of its parent, inside the parent's
// ends and after the replies already there, as Hancom Office does.
func (ed *editor) placeReply(m *newMemo, begin, end string) error {
	sec := m.p.sec
	if m.parent.deleted {
		return fmt.Errorf("%s: memo %q is deleted by another op", m.p.loc, m.parent.text)
	}
	last, ok := sec.ends[m.parent.id]
	if !ok {
		return fmt.Errorf("%s: memo %q has no field end", m.p.loc, m.parent.text)
	}
	if !isCtrl(sec, m.parent.span) || !isCtrl(sec, last.span) {
		return fmt.Errorf("%s: memo %q shares its control with another field; replies to it are not supported", m.p.loc, m.parent.text)
	}
	at := m.parent.span[1]
	for _, x := range m.parent.p.memos {
		if x.span[0] == at && ed.memoLinks[x.id] == m.parent.id {
			at = x.span[1]
		}
	}
	for _, x := range []struct {
		p  *para
		in insert
	}{{m.parent.p, insert{at, begin}}, {last.p, insert{last.span[0], end}}} {
		e, err := ed.edit(x.p)
		if err != nil {
			return err
		}
		if e.deleted {
			return fmt.Errorf("%s is deleted by another op", x.p.loc)
		}
		e.at = append(e.at, x.in)
		e.dirty = true
	}
	return nil
}

// memoStyle returns the paragraph shape, style and character shape of memo
// text: those of the document's "Memo" style, else the first of each.
func (ed *editor) memoStyle() ([3]string, error) {
	h := ed.header
	if h == nil {
		var err error
		if h, err = ed.read(headerName); err != nil {
			return [3]string{}, err
		}
	}
	pfx, err := rootPrefix(h, nsHead)
	if err != nil {
		return [3]string{}, fmt.Errorf("%s: %w", headerName, err)
	}
	for _, t := range regexp.MustCompile(`<`+pfx+`:style\s[^>]*>`).FindAll(h, -1) {
		tag := string(t)
		if tagAttr(tag, "engName") == "Memo" || tagAttr(tag, "name") == "메모" {
			return [3]string{tagAttr(tag, "paraPrIDRef"), tagAttr(tag, "id"), tagAttr(tag, "charPrIDRef")}, nil
		}
	}
	return [3]string{"0", "0", "0"}, nil
}

var memoNumRe = regexp.MustCompile(`>MEMO/\d+/(\d+)/|\sname="Number">(\d+)<`)

// lastMemoNumber returns the highest number a memo of the document has,
// those of headers and notes included.
func (ed *editor) lastMemoNumber() int {
	n := 0
	for _, s := range ed.secs {
		for _, m := range memoNumRe.FindAllSubmatch(s.raw, -1) {
			n = max(n, atoi(m[1]), atoi(m[2]))
		}
	}
	return n
}

// memoBegin is the hp:ctrl with the start of a memo and its body, in the
// form Hancom Office writes, which has MemoShapeIDRef 65535 even in a
// document with memo shapes. CreateDateTime is local
// time with a literal Z; the FILETIME in Command is UTC.
func (ed *editor) memoBegin(pfx, id string, number int, text string, style [3]string) string {
	ft := model.Filetime(ed.opt.Date)
	author := escText(ed.opt.Author)
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, strings.ReplaceAll(format, "hp:", pfx+":"), a...) }
	w(`<hp:ctrl><hp:fieldBegin id="%s" type="MEMO" name="" editable="1" dirty="1" zorder="%d" fieldid="%s">`, id, number, memoField)
	w(`<hp:parameters cnt="7" name=""><hp:integerParam name="Prop">0</hp:integerParam>`)
	w(`<hp:stringParam name="Command">MEMO/65535/%d/%d/%d/%s/\;;</hp:stringParam>`, number, uint32(ft), ft>>32, author)
	w(`<hp:stringParam name="ID">memo%d</hp:stringParam><hp:integerParam name="Number">%d</hp:integerParam>`, number, number)
	w(`<hp:stringParam name="Author">%s</hp:stringParam><hp:stringParam name="MemoShapeIDRef">65535</hp:stringParam>`, author)
	w(`<hp:stringParam name="CreateDateTime">%s</hp:stringParam></hp:parameters>`, ed.opt.Date.Local().Format("2006-01-02T15:04:05Z"))
	w(`<hp:subList id="" textDirection="HORIZONTAL" lineWrap="BREAK" vertAlign="TOP" linkListIDRef="0" linkListNextIDRef="0" textWidth="0" textHeight="0" hasTextRef="0" hasNumRef="0">`)
	for _, line := range strings.Split(text, "\n") {
		b.WriteString(paraOpen(pfx, style[0], style[1]))
		if line == "" {
			w(`<hp:run charPrIDRef="%s"/></hp:p>`, escAttr(style[2]))
			continue
		}
		w(`<hp:run charPrIDRef="%s"><hp:t>%s</hp:t></hp:run></hp:p>`, escAttr(style[2]), textXML(pfx, line))
	}
	w(`</hp:subList></hp:fieldBegin></hp:ctrl>`)
	return b.String()
}

// memoLinksName is the part that lists which memo is a reply to which. A
// reply is a memo on the same text as its parent.
const memoLinksName = "Contents/memoExtended.xml"

var memoLinkRe = regexp.MustCompile(`<(?:[A-Za-z_][\w.-]*:)?memo\s[^>]*>`)

// readMemoLinks reads the parent of each reply.
func (ed *editor) readMemoLinks() error {
	if ed.memoLinks != nil {
		return nil
	}
	ed.memoLinks = map[string]string{}
	if ed.files[memoLinksName] == nil {
		return nil
	}
	b, err := ed.read(memoLinksName)
	if err != nil {
		return err
	}
	for _, t := range memoLinkRe.FindAll(b, -1) {
		if id, parent := tagAttr(string(t), "id"), tagAttr(string(t), "parentId"); id != "" && parent != "" {
			if _, dup := ed.memoLinks[id]; !dup {
				ed.memoLinks[id] = parent
				ed.linkOrder = append(ed.linkOrder, id)
			}
		}
	}
	return nil
}

// memoRoot returns the memo that m is a reply to, or m itself: a reply to a
// reply goes to the first memo, as in Hancom Office.
func (ed *editor) memoRoot(s *section, m *memo) (*memo, error) {
	if err := ed.readMemoLinks(); err != nil {
		return nil, err
	}
	for range len(ed.memoLinks) {
		up := s.memos[ed.memoLinks[m.id]]
		if up == nil {
			break
		}
		m = up
	}
	return m, nil
}

// updateMemoLinks adds the links of new replies, as reply and parent ids,
// and drops those of memos this edit deleted.
func (ed *editor) updateMemoLinks(added [][2]string) error {
	if err := ed.readMemoLinks(); err != nil {
		return err
	}
	gone := map[string]bool{}
	for _, s := range ed.secs {
		for id, m := range s.memos {
			if m.deleted {
				gone[id] = true
			}
		}
	}
	var links [][2]string
	for _, id := range ed.linkOrder {
		if parent := ed.memoLinks[id]; !gone[id] && !gone[parent] {
			links = append(links, [2]string{id, parent})
		}
	}
	if len(added) == 0 && len(links) == len(ed.linkOrder) {
		return nil
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes" ?><he:memosEx xmlns:he="http://www.hancom.co.kr/hwpml/2021/extended">`)
	for _, l := range append(links, added...) {
		fmt.Fprintf(&b, `<he:memo id="%s" parentId="%s"/>`, escAttr(l[0]), escAttr(l[1]))
	}
	b.WriteString(`</he:memosEx>`)
	ed.parts[memoLinksName] = []byte(b.String())
	return nil
}
