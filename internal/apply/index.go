package apply

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/jollaman999/why-hwp/internal/hwpx"
	"github.com/jollaman999/why-hwp/internal/limits"
	"github.com/jollaman999/why-hwp/internal/model"
	"github.com/jollaman999/why-hwp/internal/xmldepth"
)

// section is one Contents/sectionN.xml with byte offsets of every
// addressable paragraph. Offsets index into raw, the original bytes;
// edits are collected as patches and applied in one pass at the end, so
// everything outside the patched ranges stays byte for byte.
type section struct {
	idx    int
	name   string
	raw    []byte
	pfx    string // prefix bound to the paragraph namespace, e.g. "hp"
	core   string // prefix bound to the core namespace, e.g. "hc"
	paras  []*para
	byLoc  map[string]*para // paragraphs of the body and of cells, those of text boxes are in para.box
	cells  map[string]*container
	*scope         // fields of the body and of cells
	fields []field // the other fields there, in document order

	tables map[string]*table // tables by loc, nested ones included
	tblSeq []*table          // the same tables in document order
}

// scope holds the fields that start and end in the same list of paragraphs.
// A text box, note or memo has one of its own, so that an id used again in
// it does not take the place of one in the body.
type scope struct {
	ends   map[string]fieldEnd // field ends by the id of their fieldBegin
	memos  map[string]*memo    // memos by the id of their fieldBegin
	proofs map[string]*proof   // proofreading marks by the id of their fieldBegin

	// open is the fields that have not ended by their id, the last one last:
	// the proofreading mark, or nil for any other field.
	open map[string][]*proof
}

func newScope() *scope {
	return &scope{ends: map[string]fieldEnd{}, memos: map[string]*memo{}, proofs: map[string]*proof{}, open: map[string][]*proof{}}
}

// table is one hp:tbl with the byte offsets insert_row patches: its start
// tag (rowCnt), its hp:sz (height), the start of the first hp:tr, the end of
// each hp:tr and the parts of each hp:tc.
type table struct {
	loc    string
	anchor *para // the paragraph that holds the table
	start  int   // '<' of the hp:tbl start tag
	tagEnd int   // just after the start tag
	sz     [2]int
	top    int   // '<' of the first hp:tr
	rowEnd []int // just after each </hp:tr>, in document order
	cells  []*tcell
}

// tcell is one hp:tc. Offsets index into the section's raw bytes.
type tcell struct {
	cont          *container
	start, tagEnd int
	// The hp:subList start tag ends at subTagEnd; its end tag starts at
	// subClose and ends at subEnd.
	subTagEnd, subClose, subEnd int
	end                         int
	addr, span, size            [2]int // start tags of hp:cellAddr, hp:cellSpan, hp:cellSz; {-1, -1} when absent
	row, col, rowSpan, colSpan  int
	height                      int
}

// memo is one memo anchored in a paragraph: an hp:fieldBegin of type MEMO,
// which holds the memo body, and the hp:fieldEnd that closes its range.
type memo struct {
	p       *para // paragraph of the fieldBegin
	id      string
	text    string // body paragraphs joined by "\n"
	span    [2]int // fieldBegin, or the hp:ctrl that holds only it
	deleted bool
}

type fieldEnd struct {
	p    *para
	span [2]int // fieldEnd, or the hp:ctrl that holds only it
}

// container is the list of paragraphs that are siblings: a section body,
// the paragraph list of one table cell or, with a scope of its own, that of
// a text box, note or memo.
type container struct {
	loc   string // cell loc, "" for the others
	paras []*para
	sc    *scope // nil for a section body and a cell
}

// para is one hp:p with the parts of it that apply edits. Only the
// paragraph's own runs and text nodes are listed: text inside tables,
// memos, text boxes and other sub-lists belongs to other paragraphs.
type para struct {
	sec    *section
	sc     *scope
	loc    string
	cont   *container
	start  int // '<' of the start tag
	tagEnd int // just after the start tag
	end    int // just after the end tag
	paraPr string
	style  string
	ls     [2]int // own hp:linesegarray, {-1, -1} when absent
	runs   []run
	ts     []tslot

	memos  []*memo
	proofs []*proof
	ends   []string // ids of the fieldBegins whose fieldEnd is in it

	proofEnds []*proof // proofreading marks that end in it

	hasSecPr, hasTable, hasPic bool

	// box is the paragraphs of the text boxes anchored in it, in the order
	// 'why-hwp text' prints them, those of text boxes inside others included.
	// oddBox tells that they may not be the ones text prints.
	box    []*para
	oddBox bool
	// parts is every paragraph in its objects but tables: those of box and
	// the ones text leaves out, such as those of tables in text boxes, of
	// notes, headers, captions and memos.
	parts []*para

	// Of a paragraph in an object: the paragraph that holds that, the memo it
	// is in, whether it is in a text box of the outermost paragraph and not
	// in a part text leaves out, why its text cannot be edited ("" when it
	// can) and whether a text box is inside it.
	anchor *para
	inMemo *memo
	boxed  bool
	why    string
	nested bool

	edit *paraEdit
}

// Reasons the text of a paragraph in a text box cannot be edited. They need a
// paragraph or text in a place where the format has none.
const (
	whyInner = "a paragraph inside another without a text box of its own"
	whyMixed = "text that shares its line of 'why-hwp text' with text outside the paragraph"
	whyStray = "text outside any paragraph"
)

// gone reports whether an untracked edit removes the object p is in.
func (p *para) gone() bool {
	for q := p; q.anchor != nil; q = q.anchor {
		if q.inMemo != nil && q.inMemo.deleted || q.anchor.edit != nil && q.anchor.edit.deleted {
			return true
		}
	}
	return false
}

// boxScan collects the paragraphs of the text boxes of one paragraph in the
// order the hwpx reader prints them, that in which they end.
type boxScan struct {
	paras []*para
	text  bool // the outermost text box being read has text
}

// inner is where a paragraph in an object of another is.
type inner struct {
	root   *para    // paragraph of the body or a cell that holds it all
	anchor *para    // paragraph that holds the object
	scan   *boxScan // nil where the reader prints no text
	line   *[]*para // paragraph of each hp:t with text since the last line, nil for one outside a paragraph
	boxed  bool     // see para
	why    string
	memo   *memo
}

// add notes an hp:t with text of p.
func (in *inner) add(p *para) {
	if in.scan != nil {
		*in.line = append(*in.line, p)
		in.scan.text = true
	}
}

// end notes the end of p, which ends a line. Paragraphs whose text shares the
// line are marked: a number would not tell which of them is meant.
func (in *inner) end(p *para) {
	if in.scan == nil {
		return
	}
	mixed := func(q *para) {
		if q != nil && q.why == "" {
			q.why = whyMixed
		}
	}
	for _, q := range *in.line {
		if q != p {
			mixed(p)
			mixed(q)
		}
	}
	*in.line = (*in.line)[:0]
	in.scan.paras = append(in.scan.paras, p)
}

// inside returns the place of what is inside p, p being at in.
func (p *para) inside(in *inner) *inner {
	if in == nil {
		return &inner{root: p, anchor: p}
	}
	n := *in
	n.anchor = p
	return &n
}

// apart returns the place of a part at in that text leaves out.
func (in *inner) apart() *inner {
	n := *in
	n.scan, n.line = nil, nil
	return &n
}

type run struct {
	start, tagEnd, closeStart, end int
	self                           bool
	charPr                         string
}

type tslot struct {
	start, tagEnd, contentEnd, end int
	self                           bool
	run                            int
}

func indexSection(idx int, name string, raw []byte) (*section, error) {
	s := &section{idx: idx, name: name, raw: raw, byLoc: map[string]*para{}, cells: map[string]*container{}, scope: newScope(), tables: map[string]*table{}}
	var err error
	if s.pfx, err = rootPrefix(raw, nsParagraph); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if s.core, err = rootPrefix(raw, nsCore); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	ix := &indexer{dec: xmldepth.NewDecoder(bytes.NewReader(raw)), raw: raw, sec: s}
	body := &container{}
	n := 0
	for {
		before := ix.off()
		tok, err := ix.dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "p" {
			continue
		}
		if err := ix.para(fmt.Sprintf("s%d/p%d", idx, n), before, se, body, nil); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		n++
	}
	for _, p := range s.paras {
		if p.anchor == nil {
			s.byLoc[p.loc] = p
		}
	}
	for _, tb := range s.tblSeq {
		s.tables[tb.loc] = tb
	}
	return s, nil
}

// indexer walks section XML the same way the hwpx reader does, so the
// locations it assigns are the ones 'why-hwp text' prints.
type indexer struct {
	dec   *xmldepth.Decoder
	raw   []byte
	sec   *section
	cells int
	conts []*container // the cells read so far, innermost first
}

func (ix *indexer) off() int { return int(ix.dec.InputOffset()) }

// selfClosing reports whether the start tag that ends at off is "<.../>".
func (ix *indexer) selfClosing(off int) bool {
	return off >= 2 && ix.raw[off-2] == '/' && ix.raw[off-1] == '>'
}

// span returns the byte range of the element that started at start and was
// just read to its end. When it is the first child of the hp:ctrl at
// ctrlStart and nothing follows it there, the range is that of the hp:ctrl.
func (ix *indexer) span(start int, first bool, ctrlStart int) [2]int {
	end := ix.off()
	if first {
		name := ix.raw[ctrlStart+1:]
		if k := bytes.IndexAny(name, " \t\r\n/>"); k >= 0 {
			name = name[:k]
		}
		rest := bytes.TrimLeft(ix.raw[end:], " \t\r\n")
		closeTag := "</" + string(name) + ">"
		if bytes.HasPrefix(rest, []byte(closeTag)) {
			return [2]int{ctrlStart, len(ix.raw) - len(rest) + len(closeTag)}
		}
	}
	return [2]int{start, end}
}

// again returns an indexer that reads the element at raw[start:end] once
// more, from just after its start tag.
func (ix *indexer) again(start, end int) (*indexer, error) {
	sub := &indexer{dec: xmldepth.NewDecoder(bytes.NewReader(ix.raw[start:end]))}
	_, err := sub.dec.Token()
	return sub, err
}

// text reads the rest of an hp:t and reports whether the hwpx reader finds
// text in it.
func (ix *indexer) text() (bool, error) {
	has := false
	for {
		tok, err := ix.dec.Token()
		if err != nil {
			return false, unexpected(err)
		}
		switch t := tok.(type) {
		case xml.CharData:
			has = has || len(t) > 0
		case xml.StartElement:
			has = has || hwpx.CharText(t.Name.Local) != ""
			if err := ix.dec.Skip(); err != nil {
				return false, err
			}
		case xml.EndElement:
			return has, nil
		}
	}
}

func isMarker(local string) bool {
	switch local {
	case "insertBegin", "insertEnd", "deleteBegin", "deleteEnd":
		return true
	}
	return false
}

// boxes indexes the text box whose hp:drawText was just opened in p, a
// paragraph of the body or a cell. As the reader does, it leaves out a box
// without any text.
func (ix *indexer) boxes(p *para, scan *boxScan) error {
	n := len(scan.paras)
	scan.text = false
	in := p.inside(nil)
	in.scan, in.boxed = scan, true
	if err := ix.box(in); err != nil {
		return err
	}
	if !scan.text {
		scan.paras = scan.paras[:n]
	}
	for i, q := range scan.paras[n:] {
		q.loc = fmt.Sprintf("%s%s/p%d", p.loc, model.BoxSuffix, n+i)
	}
	p.box = scan.paras
	return nil
}

// box indexes the paragraphs of an hp:drawText just opened at in.
func (ix *indexer) box(in *inner) error {
	if in.scan == nil {
		return ix.list(in)
	}
	n := *in
	var line []*para
	n.line = &line
	if err := ix.list(&n); err != nil {
		return err
	}
	if len(line) > 0 {
		q := &para{sec: ix.sec, loc: in.anchor.loc, anchor: in.anchor, boxed: true, cont: &container{}, why: whyStray}
		ix.sec.paras = append(ix.sec.paras, q)
		n.end(q)
	}
	return nil
}

// list indexes the paragraphs in the rest of the element just opened.
func (ix *indexer) list(in *inner) error {
	cont := &container{sc: newScope()}
	depth := 0
	for {
		before := ix.off()
		tok, err := ix.dec.Token()
		if err != nil {
			return unexpected(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			local := t.Name.Local
			var err error
			switch {
			case isMarker(local) || hwpx.ProofType(t) != "":
				err = ix.dec.Skip()
			case local == "t":
				var has bool
				if has, err = ix.text(); has {
					in.add(nil)
				}
			case local == "tbl" || leftOut(t):
				err = ix.list(in.apart())
			case local == "drawText":
				err = ix.box(in)
			case local == "p":
				err = ix.para(in.anchor.loc, before, t, cont, in)
			default:
				if local == "subList" {
					cont = &container{sc: newScope()}
				}
				depth++
			}
			if err != nil {
				return err
			}
		case xml.EndElement:
			if depth == 0 {
				return nil
			}
			depth--
		}
	}
}

// leftOut reports whether the reader leaves the paragraphs in se out of the
// text of a text box, apart from tables.
func leftOut(se xml.StartElement) bool {
	return hwpx.IsPart(se.Name.Local) || se.Name.Local == "fieldBegin" && attr(se, "type") == "MEMO"
}

// memoText reads the rest of a memo hp:fieldBegin and returns the text of
// its body paragraphs joined by "\n".
func (ix *indexer) memoText() (string, error) {
	var paras []string
	var b strings.Builder
	depth, inT := 0, 0
	for {
		tok, err := ix.dec.Token()
		if err != nil {
			return "", unexpected(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if t.Name.Local == "t" {
				inT++
			} else if inT > 0 {
				b.WriteString(hwpx.CharText(t.Name.Local))
			}
		case xml.CharData:
			if inT > 0 {
				b.Write(t)
			}
		case xml.EndElement:
			if depth == 0 {
				return strings.Join(paras, "\n"), nil
			}
			depth--
			switch t.Name.Local {
			case "t":
				inT--
			case "p":
				paras = append(paras, b.String())
				b.Reset()
			}
		}
	}
}

// para indexes the hp:p that se starts. in is nil for a paragraph of the
// body or of a cell of it; the others are indexed along with it, as objects
// of a paragraph are part of its content.
func (ix *indexer) para(loc string, start int, se xml.StartElement, cont *container, in *inner) error {
	if len(ix.sec.paras) >= limits.Blocks {
		return limits.ErrBlocks
	}
	p := &para{
		sec: ix.sec, loc: loc, cont: cont, start: start, tagEnd: ix.off(),
		paraPr: attr(se, "paraPrIDRef"), style: attr(se, "styleIDRef"), ls: [2]int{-1, -1},
		sc: cont.sc,
	}
	if p.sc == nil {
		p.sc = ix.sec.scope
	}
	lines := 0
	if in != nil {
		p.anchor, p.inMemo, p.boxed, p.why = in.anchor, in.memo, in.boxed, in.why
		in.root.parts = append(in.root.parts, p)
		if in.scan != nil {
			lines = len(in.scan.paras)
		}
	}
	var scan boxScan
	cont.paras = append(cont.paras, p)
	ix.sec.paras = append(ix.sec.paras, p)
	tables := 0
	depth := 0
	cur := -1
	// The open hp:ctrl: its depth (-1 when none), start and child count.
	ctrl, ctrlStart, ctrlKids := -1, 0, 0
	for {
		before := ix.off()
		tok, err := ix.dec.Token()
		if err != nil {
			return unexpected(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			inCtrl := ctrl >= 0 && depth == ctrl+1
			if inCtrl {
				ctrlKids++
			}
			span := func() [2]int {
				return ix.span(before, inCtrl && ctrlKids == 1, ctrlStart)
			}
			// rest reads to the end of the element. In a text box the reader
			// looks for text in all of it.
			rest := func() error {
				if in == nil {
					return ix.dec.Skip()
				}
				odd := p.inside(in)
				odd.why = whyInner
				return ix.list(odd)
			}
			if in != nil && isMarker(t.Name.Local) {
				if err := ix.dec.Skip(); err != nil {
					return err
				}
				continue
			}
			if in != nil && hwpx.IsPart(t.Name.Local) {
				if err := ix.list(p.inside(in).apart()); err != nil {
					return err
				}
				continue
			}
			switch t.Name.Local {
			case "ctrl":
				if ctrl < 0 {
					ctrl, ctrlStart, ctrlKids = depth, before, 0
				}
			case "p":
				if in != nil {
					odd := p.inside(in)
					odd.why = whyInner
					if err := ix.para(p.loc, before, t, &container{sc: newScope()}, odd); err != nil {
						return err
					}
					continue
				}
			case "fieldEnd":
				if err := rest(); err != nil {
					return err
				}
				id := attr(t, "beginIDRef")
				end := fieldEnd{p: p, span: span()}
				p.sc.ends[id] = end
				p.ends = append(p.ends, id)
				if open := p.sc.open[id]; len(open) > 0 {
					if m := open[len(open)-1]; m != nil {
						m.end = &end
						p.proofEnds = append(p.proofEnds, m)
					}
					p.sc.open[id] = open[:len(open)-1]
				}
				continue
			case "run":
				if depth == 0 {
					r := run{start: before, tagEnd: ix.off(), charPr: attr(t, "charPrIDRef")}
					if ix.selfClosing(r.tagEnd) {
						r.self = true
						if err := ix.dec.Skip(); err != nil {
							return err
						}
						r.closeStart, r.end = r.tagEnd, r.tagEnd
						p.runs = append(p.runs, r)
						continue
					}
					p.runs = append(p.runs, r)
					cur = len(p.runs) - 1
				}
			case "t":
				ts := tslot{start: before, tagEnd: ix.off(), run: cur}
				ts.self = ix.selfClosing(ts.tagEnd)
				has, err := ix.text()
				if err != nil {
					return err
				}
				if has && in != nil {
					in.add(p)
				}
				ts.end = ix.off()
				ts.contentEnd = ts.tagEnd
				if !ts.self {
					ts.contentEnd = ts.tagEnd + bytes.LastIndex(ix.raw[ts.tagEnd:ts.end], []byte("</"))
				}
				p.ts = append(p.ts, ts)
				continue
			case "tbl":
				p.hasTable = true
				if in != nil {
					if err := ix.list(p.inside(in).apart()); err != nil {
						return err
					}
					continue
				}
				tb := &table{loc: fmt.Sprintf("%s/t%d", loc, tables), anchor: p, start: before, tagEnd: ix.off(), sz: [2]int{-1, -1}}
				if err := ix.table(tb); err != nil {
					return err
				}
				tables++
				continue
			case "fieldBegin":
				if attr(t, "type") == "MEMO" {
					m := &memo{p: p, id: attr(t, "id")}
					body := p.inside(in).apart()
					body.memo = m
					if err := ix.list(body); err != nil {
						return err
					}
					m.span = span()
					// The text of a memo in a part left out is not needed.
					if in == nil || in.scan != nil {
						sub, err := ix.again(before, ix.off())
						if err != nil {
							return err
						}
						if m.text, err = sub.memoText(); err != nil {
							return err
						}
					}
					p.memos = append(p.memos, m)
					p.sc.memos[m.id] = m
					p.sc.open[m.id] = append(p.sc.open[m.id], nil)
					continue
				}
				if in == nil {
					f := field{p: p, id: attr(t, "id"), start: -1}
					if inCtrl && ctrlKids == 1 {
						f.start = ctrlStart
					}
					ix.sec.fields = append(ix.sec.fields, f)
				}
				if typ := hwpx.ProofType(t); typ != "" {
					command, err := hwpx.FieldCommand(ix.dec)
					if err != nil {
						return unexpected(err)
					}
					m := &proof{
						p: p, id: attr(t, "id"), span: span(),
						mark: model.NewProofMark(loc, typ, command),
					}
					p.proofs = append(p.proofs, m)
					p.sc.proofs[m.id] = m
					p.sc.open[m.id] = append(p.sc.open[m.id], m)
					continue
				}
				id := attr(t, "id")
				p.sc.open[id] = append(p.sc.open[id], nil)
			case "pic":
				p.hasPic = true
				if in == nil {
					if err := ix.list(p.inside(nil)); err != nil {
						return err
					}
					continue
				}
			case "secPr":
				p.hasSecPr = true
				if err := rest(); err != nil {
					return err
				}
				p.oddBox = p.oddBox || bytes.Contains(ix.raw[before:ix.off()], []byte("drawText"))
				continue
			case "drawText":
				var err error
				if in == nil {
					err = ix.boxes(p, &scan)
				} else {
					err = ix.box(p.inside(in))
				}
				if err != nil {
					return err
				}
				continue
			case "subList":
				if in == nil {
					if err := ix.list(p.inside(nil)); err != nil {
						return err
					}
					continue
				}
			case "linesegarray":
				if depth == 0 {
					if err := rest(); err != nil {
						return err
					}
					p.ls = [2]int{before, ix.off()}
					p.oddBox = p.oddBox || bytes.Contains(ix.raw[before:ix.off()], []byte("drawText"))
					continue
				}
			}
			depth++
		case xml.EndElement:
			if depth == 0 {
				p.end = ix.off()
				if in != nil {
					p.nested = in.scan != nil && len(in.scan.paras) > lines
					in.end(p)
				}
				return nil
			}
			depth--
			if depth == ctrl {
				ctrl = -1
			}
			if depth == 0 && t.Name.Local == "run" && cur >= 0 {
				p.runs[cur].closeStart = before
				p.runs[cur].end = ix.off()
				cur = -1
			}
		}
	}
}

func (ix *indexer) table(tb *table) error {
	ix.sec.tblSeq = append(ix.sec.tblSeq, tb)
	row, col := -1, 0
	depth := 0
	for {
		before := ix.off()
		tok, err := ix.dec.Token()
		if err != nil {
			return unexpected(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "sz":
				if depth == 0 {
					tb.sz = [2]int{before, ix.off()}
				}
			case "caption":
				if err := ix.list(tb.anchor.inside(nil)); err != nil {
					return err
				}
				continue
			case "tr":
				if depth == 0 && len(tb.rowEnd) == 0 {
					tb.top = before
				}
				row++
				col = 0
			case "tc":
				c, err := ix.cell(tb.loc, row, col, before)
				if err != nil {
					return err
				}
				tb.cells = append(tb.cells, c)
				col++
				continue
			}
			depth++
		case xml.EndElement:
			if depth == 0 {
				return nil
			}
			depth--
			if depth == 0 && t.Name.Local == "tr" {
				tb.rowEnd = append(tb.rowEnd, ix.off())
			}
		}
	}
}

// cell indexes one hp:tc. As in the reader, the grid address comes after
// the paragraphs, so they are first named under a placeholder prefix.
func (ix *indexer) cell(tblLoc string, row, col, start int) (*tcell, error) {
	ix.cells++
	ph := fmt.Sprintf("\x00c%d", ix.cells)
	first := len(ix.sec.paras)
	firstTbl := len(ix.sec.tblSeq)
	firstCont := len(ix.conts)
	cont := &container{loc: ph}
	c := &tcell{cont: cont, start: start, tagEnd: ix.off(), subTagEnd: -1,
		addr: [2]int{-1, -1}, span: [2]int{-1, -1}, size: [2]int{-1, -1}, rowSpan: 1, colSpan: 1}
	paras := 0
	depth := 0
	for {
		before := ix.off()
		tok, err := ix.dec.Token()
		if err != nil {
			return nil, unexpected(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				if err := ix.para(fmt.Sprintf("%s/p%d", ph, paras), before, t, cont, nil); err != nil {
					return nil, err
				}
				paras++
				continue
			case "subList":
				if depth == 0 && c.subTagEnd < 0 {
					c.subTagEnd = ix.off()
				}
			case "cellAddr":
				if v, err := strconv.Atoi(attr(t, "rowAddr")); err == nil {
					row = v
				}
				if v, err := strconv.Atoi(attr(t, "colAddr")); err == nil {
					col = v
				}
				if depth == 0 {
					c.addr = [2]int{before, ix.off()}
				}
			case "cellSpan":
				if depth == 0 {
					c.span = [2]int{before, ix.off()}
					if v, err := strconv.Atoi(attr(t, "rowSpan")); err == nil && v > 0 {
						c.rowSpan = v
					}
					if v, err := strconv.Atoi(attr(t, "colSpan")); err == nil && v > 0 {
						c.colSpan = v
					}
				}
			case "cellSz":
				if depth == 0 {
					c.size = [2]int{before, ix.off()}
					c.height, _ = strconv.Atoi(attr(t, "height"))
				}
			}
			depth++
		case xml.EndElement:
			if depth > 0 {
				depth--
				if depth == 0 && t.Name.Local == "subList" && c.subEnd == 0 {
					c.subClose, c.subEnd = before, ix.off()
				}
				continue
			}
			c.end = ix.off()
			c.row, c.col = row, col
			loc := fmt.Sprintf("%s/r%d/c%d", tblLoc, row, col)
			fix := func(s *string) {
				if strings.HasPrefix(*s, ph) {
					*s = loc + strings.TrimPrefix(*s, ph)
				}
			}
			// Nested cells were registered under placeholder names.
			for _, c := range ix.conts[firstCont:] {
				delete(ix.sec.cells, c.loc)
				fix(&c.loc)
				ix.sec.cells[c.loc] = c
			}
			for _, p := range ix.sec.paras[first:] {
				fix(&p.loc)
				if p.cont.loc != "" {
					fix(&p.cont.loc)
				}
			}
			for _, tb := range ix.sec.tblSeq[firstTbl:] {
				fix(&tb.loc)
			}
			cont.loc = loc
			ix.sec.cells[loc] = cont
			ix.conts = append(ix.conts, cont)
			return c, nil
		}
	}
}

const (
	nsParagraph = "http://www.hancom.co.kr/hwpml/2011/paragraph"
	nsCore      = "http://www.hancom.co.kr/hwpml/2011/core"
	nsHead      = "http://www.hancom.co.kr/hwpml/2011/head"
	nsOPF       = "http://www.idpf.org/2007/opf/"
)

// rootPrefix returns the prefix the document element binds to uri, so new
// XML uses the same prefixes as the rest of the part.
func rootPrefix(raw []byte, uri string) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	for {
		tok, err := dec.RawToken()
		if err != nil {
			return "", fmt.Errorf("no root element: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		for _, a := range se.Attr {
			if a.Name.Space == "xmlns" && a.Value == uri {
				return a.Name.Local, nil
			}
		}
		return "", fmt.Errorf("root element does not declare namespace %s", uri)
	}
}

func attr(se xml.StartElement, local string) string {
	for _, a := range se.Attr {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

func unexpected(err error) error {
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}
