// Package hwpx reads HWPX (OWPML) documents into the model package's
// block list and structure summary.
//
// An HWPX file is a zip. Contents/content.hpf lists the parts, the spine
// gives the section order, Contents/header.xml holds the shape, style and
// change-tracking tables, and Contents/sectionN.xml holds the body. Section
// XML is parsed as a token stream so large documents are not loaded into a
// tree.
package hwpx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/jollaman999/why-hwp/internal/limits"
	"github.com/jollaman999/why-hwp/internal/model"
	"github.com/jollaman999/why-hwp/internal/xmldepth"
)

// Read opens the HWPX file at name and parses it.
func Read(name string) (*model.Document, error) {
	zr, err := zip.OpenReader(name)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return Parse(&zr.Reader)
}

// Parse parses an HWPX package that is already open as a zip.
func Parse(zr *zip.Reader) (*model.Document, error) {
	if err := limits.CheckZip(zr); err != nil {
		return nil, err
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}

	pkg, err := readPackage(files)
	if err != nil {
		return nil, err
	}

	doc := &model.Document{Format: "hwpx"}
	sum := &doc.Summary
	sum.Format = "hwpx"
	sum.Sections = len(pkg.sections)
	sum.BinData = pkg.binData

	var recs changeRecords
	if f := files["Contents/header.xml"]; f != nil {
		if recs, err = readHeader(f, sum); err != nil {
			return nil, fmt.Errorf("Contents/header.xml: %w", err)
		}
	}

	var tally model.ChangeTally
	var covered int64
	for i, name := range pkg.sections {
		f := files[name]
		if f == nil {
			return nil, fmt.Errorf("%s: listed in content.hpf but missing", name)
		}
		if err := readSection(f, i, doc, &covered); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		err := changeMarks(f, doc, func(deleted bool, tc string) {
			sum.TrackChanges++
			c := recs.changes[tc]
			tally.Add(recs.authors[c.authorID], c.date, deleted)
		})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	sum.ChangeAuthors = tally.Authors
	for _, b := range doc.Blocks {
		if b.Kind == model.KindPara {
			sum.Paragraphs++
		}
	}
	sum.OwnerMarks = model.FindOwnerMarks(doc.Blocks)
	doc.Tracked = true
	return doc, nil
}

type pkgInfo struct {
	sections []string
	binData  []model.BinItem
}

// readPackage takes the section order and binary items from content.hpf.
// Without a manifest it falls back to the Contents/sectionN.xml entries.
func readPackage(files map[string]*zip.File) (*pkgInfo, error) {
	var pkg pkgInfo
	type item struct{ id, href, media string }
	var items []item
	var spine []string

	if f := files["Contents/content.hpf"]; f != nil {
		dec, closer, err := openXML(f)
		if err != nil {
			return nil, err
		}
		for {
			tok, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				closer.Close()
				return nil, fmt.Errorf("Contents/content.hpf: %w", err)
			}
			se, ok := tok.(xml.StartElement)
			if !ok {
				continue
			}
			switch se.Name.Local {
			case "item":
				items = append(items, item{attr(se, "id"), attr(se, "href"), attr(se, "media-type")})
			case "itemref":
				spine = append(spine, attr(se, "idref"))
			}
		}
		closer.Close()
	}

	refs := make([]ItemRef, len(items))
	for i, it := range items {
		refs[i] = ItemRef{it.id, it.href}
	}
	var err error
	if pkg.sections, err = SectionParts(refs, spine); err != nil {
		return nil, fmt.Errorf("Contents/content.hpf: %w", err)
	}
	if len(pkg.sections) == 0 {
		for name := range files {
			if isSection(name) {
				pkg.sections = append(pkg.sections, name)
			}
		}
		sort.Slice(pkg.sections, func(i, j int) bool {
			return sectionNum(pkg.sections[i]) < sectionNum(pkg.sections[j])
		})
	}

	seen := map[string]bool{}
	for _, it := range items {
		if !strings.HasPrefix(it.href, "BinData/") {
			continue
		}
		bi := model.BinItem{ID: it.id, Path: it.href, MediaType: it.media}
		if f := files[it.href]; f != nil {
			bi.Size = int64(f.UncompressedSize64)
		}
		pkg.binData = append(pkg.binData, bi)
		seen[it.href] = true
	}
	var orphans []string
	for name := range files {
		if strings.HasPrefix(name, "BinData/") && !seen[name] && !strings.HasSuffix(name, "/") {
			orphans = append(orphans, name)
		}
	}
	sort.Strings(orphans)
	for _, name := range orphans {
		pkg.binData = append(pkg.binData, model.BinItem{Path: name, Size: int64(files[name].UncompressedSize64)})
	}
	return &pkg, nil
}

// ItemRef is the id and href of one opf:item of the manifest.
type ItemRef struct{ ID, Href string }

// SectionParts returns the section parts in the order of the spine, a list of
// item ids. A section the spine names again is read once, as the built-in
// engine reads it. Two items that share the id of a section but not its href
// are an error: another reader may take the other one and show different text.
func SectionParts(items []ItemRef, spine []string) ([]string, error) {
	href := map[string]string{}
	twice := map[string]bool{}
	for _, it := range items {
		if h, ok := href[it.ID]; ok && h != it.Href && (isSection(h) || isSection(it.Href)) {
			twice[it.ID] = true
		}
		href[it.ID] = it.Href
	}
	var secs []string
	seen := map[string]bool{}
	for _, id := range spine {
		if twice[id] {
			return nil, fmt.Errorf("item id %q names more than one section", id)
		}
		if h, ok := href[id]; ok && isSection(h) && !seen[h] {
			seen[h] = true
			secs = append(secs, h)
		}
	}
	return secs, nil
}

func isSection(name string) bool {
	return strings.HasPrefix(name, "Contents/section") && strings.HasSuffix(name, ".xml")
}

func sectionNum(name string) int {
	n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(path.Base(name), "section"), ".xml"))
	if err != nil {
		return 1 << 30
	}
	return n
}

// changeRecords are the change-tracking lists of header.xml. Unused entries
// of earlier edits stay in them, so they are looked up by the markers in the
// text and never counted.
type changeRecords struct {
	changes map[string]changeRecord // hh:trackChange by id
	authors map[string]string       // hh:trackChangeAuthor names by id
}

type changeRecord struct{ date, authorID string }

func readHeader(f *zip.File, sum *model.Summary) (changeRecords, error) {
	recs := changeRecords{map[string]changeRecord{}, map[string]string{}}
	dec, closer, err := openXML(f)
	if err != nil {
		return recs, err
	}
	defer closer.Close()
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return recs, nil
		}
		if err != nil {
			return recs, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "trackChange":
			recs.changes[attr(se, "id")] = changeRecord{attr(se, "date"), attr(se, "authorID")}
		case "trackChangeAuthor":
			recs.authors[attr(se, "id")] = attr(se, "name")
		case "paraPr":
			sum.ParaShapes++
		case "charPr":
			sum.CharShapes++
		case "style":
			sum.Styles = append(sum.Styles, model.Style{
				ID:      attr(se, "id"),
				Type:    attr(se, "type"),
				Name:    attr(se, "name"),
				EngName: attr(se, "engName"),
			})
		}
	}
}

// changeMarks calls each for the tracked insertions and deletions of one
// section that ChangeMarks counts, and adds the proofreading marks of the
// section to doc.ProofCounts.
func changeMarks(f *zip.File, doc *model.Document, each func(deleted bool, tc string)) error {
	rc, err := limits.Open(f)
	if err != nil {
		return err
	}
	defer rc.Close()
	if doc.ProofCounts == nil {
		doc.ProofCounts = map[string]int{}
	}
	return scanMarks(rc, doc.ProofCounts, each)
}

// ChangeMarks counts the tracked insertions and deletions in the section
// XML read from r, those in cells, headers and other objects included: one
// per hp:insertBegin or hp:deleteBegin. An empty range, whose end marker of
// the same Id follows with no text or object between and does not take the
// paragraph break, is not counted, and neither are the hh:trackChange
// entries of the header the markers point to. When tc is not nil, only the
// markers whose TcId is in tc are counted.
func ChangeMarks(r io.Reader, tc map[string]bool) (int, error) {
	n := 0
	err := scanMarks(r, map[string]int{}, func(_ bool, id string) {
		if tc == nil || tc[id] {
			n++
		}
	})
	return n, err
}

// scanMarks calls each for every range ChangeMarks counts, with whether it
// is a deletion and its TcId, and adds the proofreading marks of the section
// to proofs by type.
func scanMarks(r io.Reader, proofs map[string]int, each func(deleted bool, tc string)) error {
	dec := xml.NewDecoder(r)
	type mark struct{ kind, id string }
	// Open ranges by the number of the last thing seen before them. One covers
	// something once a later thing has been seen.
	open := map[mark]int{}
	things := 0
	tcOf := map[mark]string{}
	inText := 0
	count := func(m mark) { each(m.kind == "delete", tcOf[m]) }
	for {
		tok, err := dec.RawToken()
		if err == io.EOF {
			for m := range open {
				count(m)
			}
			return nil
		}
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "insertBegin", "deleteBegin":
				m := mark{strings.TrimSuffix(t.Name.Local, "Begin"), attr(t, "Id")}
				if _, ok := open[m]; ok {
					count(m)
				}
				open[m] = things
				tcOf[m] = attr(t, "TcId")
			case "insertEnd", "deleteEnd":
				m := mark{strings.TrimSuffix(t.Name.Local, "End"), attr(t, "Id")}
				if at, ok := open[m]; ok {
					if things > at || attr(t, "paraend") == "1" {
						count(m)
					}
					delete(open, m)
				}
			case "t":
				inText++
			case "run":
			default:
				if t.Name.Local == "fieldBegin" {
					if typ := ProofType(t); typ != "" {
						proofs[typ]++
					}
				}
				things++
			}
		case xml.EndElement:
			if t.Name.Local == "t" && inText > 0 {
				inText--
			}
		case xml.CharData:
			if inText > 0 && len(t) > 0 {
				things++
			}
		}
	}
}

// readSection reads section sec into doc. covered counts the text that the
// proofreading marks of the document cover.
func readSection(f *zip.File, sec int, doc *model.Document, covered *int64) error {
	dec, closer, err := openXML(f)
	if err != nil {
		return err
	}
	defer closer.Close()
	w := &walker{dec: dec, doc: doc, memos: map[string]memoRef{}, covered: covered}
	return w.section(sec)
}

// section reads section sec, the document w.dec reads.
func (w *walker) section(sec int) error {
	dec := w.dec
	prev := noPara
	p := 0
	root := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			if !root {
				return errors.New("holds no XML element; the file is damaged")
			}
			return nil
		}
		if err != nil {
			return err
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		root = true
		if w.marker(se) {
			if err := dec.Skip(); err != nil {
				return err
			}
			continue
		}
		if se.Name.Local != "p" {
			continue
		}
		loc := fmt.Sprintf("s%d/p%d", sec, p)
		p++
		if err := w.block(se, loc, model.KindPara, &prev); err != nil {
			return err
		}
		if *w.covered > limits.Covered {
			return limits.ErrCovered
		}
	}
}

// Deleted tells what tracked deletions take of a paragraph.
type Deleted struct {
	Break bool // its break, so accepting them joins it to the next one
	All   bool // all of its content
}

// Deletions returns what tracked deletions take of every paragraph of the
// section XML raw, by the offset just after the start tag of its hp:p. Those
// they take nothing of may be missing.
func Deletions(raw []byte) (map[int64]Deleted, error) {
	del := map[int64]Deleted{}
	w := &walker{
		dec: xmldepth.NewDecoder(bytes.NewReader(raw)), doc: &model.Document{},
		memos: map[string]memoRef{}, covered: new(int64), deletions: del,
	}
	if err := w.section(0); err != nil {
		return nil, err
	}
	return del, nil
}

// deleted notes the changes brk and cover, of the break and of all content,
// of the paragraph at.
func (w *walker) deleted(at int64, brk, cover model.Change) {
	if w.deletions == nil || (brk|cover)&model.Deleted == 0 {
		return
	}
	d := w.deletions[at]
	d.Break = d.Break || brk&model.Deleted != 0
	d.All = d.All || cover&model.Deleted != 0
	w.deletions[at] = d
}

// prevPara is what the paragraph before the current one of the same list
// leaves open: whether a deletion takes its break.
type prevPara struct {
	block  int          // index in Blocks, -1 when there is none
	at     int64        // offset just after its start tag
	delEnd bool         // see paraText
	cover  model.Change // changes that cover all of its content
}

var noPara = prevPara{block: -1}

// isMerged reports whether p is a paragraph that lost the break before it.
// Hancom Office writes paraend="1" only for the one range of a paragraph.
// When there are more, that the next paragraph is merged is all that says the
// last deletion takes the break; it prints the two as one.
func isMerged(p xml.StartElement) bool {
	m := attr(p, "merged")
	return m == "1" || m == "true"
}

// block reads the hp:p that se starts into a block of its own at loc. The
// cell blocks of its tables follow it, then a text-box block when it anchors
// text boxes. prev is the paragraph before it, and is set to this one.
func (w *walker) block(se xml.StartElement, loc string, kind model.Kind, prev *prevPara) error {
	doc := w.doc
	if prev.delEnd && isMerged(se) {
		b := &doc.Blocks[prev.block]
		b.Break |= model.Deleted
		b.Whole |= prev.cover & model.Deleted
		w.deleted(prev.at, model.Deleted, 0)
	}
	at := w.dec.InputOffset()
	i := len(doc.Blocks)
	if i >= limits.Blocks {
		return limits.ErrBlocks
	}
	doc.Blocks = append(doc.Blocks, model.Block{Loc: loc, Kind: kind})
	pt, err := w.para(loc)
	if err != nil {
		return err
	}
	b := &doc.Blocks[i]
	b.Text = pt.spans.Text(model.ViewAccepted)
	if pt.spans.Changed() {
		b.Spans = pt.spans
	}
	b.Break, b.Whole = pt.brk, pt.whole
	*prev = prevPara{i, at, pt.delEnd, pt.cover}
	w.deleted(at, pt.brk, pt.cover)
	if pt.box.Len() > 0 {
		box := model.Block{Loc: loc + model.BoxSuffix, Kind: model.KindBox, Text: pt.box.Text(model.ViewAccepted), Stored: pt.stored}
		if pt.box.Changed() {
			box.Spans = pt.box
		}
		doc.Blocks = append(doc.Blocks, box)
	}
	return nil
}

// walker turns section XML into blocks. Each method is called right after
// the start tag of its element and returns after consuming the matching
// end tag.
//
// Tracked changes are marked by empty hp:insertBegin / hp:insertEnd and
// hp:deleteBegin / hp:deleteEnd elements, which may span hp:t, run and
// paragraph boundaries. An end marker with paraend="1" takes the break of
// the paragraph it is in into the change.
type walker struct {
	dec   *xmldepth.Decoder
	doc   *model.Document
	cells int                // counter for unique placeholder locations
	memos map[string]memoRef // by the id of the memo's fieldBegin
	memoD int                // how many memos the current position is in

	covered *int64       // see limits.Covered
	stored  *model.Spans // where text puts a copy of what it reads in a text box, see model.Block; nil elsewhere

	track

	deletions map[int64]Deleted // what Deletions returns; nil when not wanted

	params map[string]string // where flatten puts the field's hp:stringParam values; nil when not wanted
}

// memoRef is a memo and the proofreading marks in it: the indexes in
// Summary.Memos and Summary.ProofMarks.
type memoRef struct{ memo, marks, marksEnd int }

// track is the state of the tracked changes at the current position.
type track struct {
	ins, del int          // open insertion and deletion ranges
	brk      model.Change // changes that took the current paragraph's break
	delEnd   bool         // a deletion ended in the current paragraph with no content after it
	insOpen  bool         // the last token that counts was an hp:insertBegin
	insEnd   bool         // an empty insertion ended in it with no content after it
	cover    model.Change // changes that cover all content seen in the current paragraph
}

// paraText is the text of one hp:p.
type paraText struct {
	spans model.Spans
	box   model.Spans  // text of the text boxes anchored in it, one line per paragraph
	brk   model.Change // change that covers the paragraph break
	whole model.Change // change that covers the whole paragraph, break included
	// stored is model.Block.Stored of the text boxes, nil when none is inside another.
	stored model.Spans
	cover  model.Change // change that covers all of its content

	// delEnd tells that a deletion ends at the end of the paragraph and
	// nothing in the paragraph says whether it takes the break.
	delEnd bool
}

// change returns the change in effect at the current position.
func (w *walker) change() model.Change {
	var c model.Change
	if w.ins > 0 {
		c |= model.Inserted
	}
	if w.del > 0 {
		c |= model.Deleted
	}
	return c
}

// marker reports whether se is a change-tracking marker and, if so,
// opens or closes its range.
func (w *walker) marker(se xml.StartElement) bool {
	var open *int
	var c model.Change
	empty := w.insOpen
	switch se.Name.Local {
	case "insertBegin":
		w.ins++
		w.insOpen = true
		return true
	case "deleteBegin":
		w.del++
		w.insOpen = false
		return true
	case "insertEnd":
		open, c = &w.ins, model.Inserted
	case "deleteEnd":
		open, c = &w.del, model.Deleted
	default:
		return false
	}
	w.insOpen = false
	if *open > 0 {
		*open--
		w.delEnd = w.delEnd || c == model.Deleted
		w.insEnd = w.insEnd || c == model.Inserted && empty
	}
	if attr(se, "paraend") == "1" {
		w.brk |= c
	}
	return true
}

// content notes one piece of paragraph content (a character or an
// object) and returns its change.
func (w *walker) content() model.Change {
	c := w.change()
	w.cover &= c
	w.delEnd, w.insOpen, w.insEnd = false, false, false
	return c
}

// endBreak returns the changes that take the break of the paragraph that
// ends here. In a paragraph with more than one range Hancom Office writes
// paraend="0" on all of them, and an insertion of the break alone is an empty
// range at the end.
func (w *walker) endBreak() model.Change {
	c := w.brk | w.change()
	if w.insEnd {
		c |= model.Inserted
	}
	return c
}

// para reads one hp:p and returns its own text and, apart from it, the
// text of its text boxes. Tables found in it are added to the document as
// cell blocks under loc/tN.
func (w *walker) para(loc string) (paraText, error) {
	saveBrk, saveCover := w.brk, w.cover
	w.brk, w.cover, w.delEnd, w.insEnd = 0, model.Inserted|model.Deleted, false, false
	defer func() { w.brk, w.cover, w.delEnd, w.insEnd = saveBrk, saveCover, false, false }()

	var sp, box, stored model.Spans
	nested := false
	tables := 0
	depth := 0
	inRun := false
	var proofs openProofs
	at := model.MarkPlace{Loc: loc}
	part, partDepth := "", 0 // the open element of markParts, and its depth
	for {
		tok, err := w.dec.Token()
		if err != nil {
			return paraText{}, unexpected(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if w.marker(t) {
				if err := w.dec.Skip(); err != nil {
					return paraText{}, err
				}
				continue
			}
			if depth == 0 {
				inRun = t.Name.Local == "run"
			}
			if depth == 1 && inRun {
				w.runChild(t.Name.Local)
			}
			switch t.Name.Local {
			case "t":
				if err := w.text(&sp); err != nil {
					return paraText{}, err
				}
				continue
			case "tbl":
				if err := w.table(fmt.Sprintf("%s/t%d", loc, tables), t, at); err != nil {
					return paraText{}, err
				}
				tables++
				continue
			case "fieldBegin":
				if attr(t, "type") == "MEMO" {
					cover := w.cover
					err := w.memo(t, at)
					w.cover = cover
					if err != nil {
						return paraText{}, err
					}
					continue
				}
				if typ := ProofType(t); typ != "" {
					if err := w.proofBegin(&proofs, t, typ, at, sp.Len()); err != nil {
						return paraText{}, err
					}
					continue
				}
			case "fieldEnd":
				if id := attr(t, "beginIDRef"); id != "" {
					w.proofEnd(proofs, id, sp)
				}
				w.memoEnd(attr(t, "beginIDRef"))
			case "pic":
				if err := w.pic(at); err != nil {
					return paraText{}, err
				}
				continue
			case "drawText":
				c := w.change()
				var text model.Lines
				w.stored = &stored
				err := w.flatten(at.Box(), &text)
				w.stored = nil
				if err != nil {
					return paraText{}, err
				}
				if text.HasText {
					if box.Len() > 0 {
						box.Add("\n", c)
					}
					box.Append(text.Text)
				}
				nested = nested || text.Nested
				continue
			case "subList":
				// Header, footer, footnote, endnote, hidden comment and
				// caption bodies are not part of the paragraph text.
				if part == "" {
					if err := w.dec.Skip(); err != nil {
						return paraText{}, err
					}
				} else if err := w.marks(at.Enter(part)); err != nil {
					return paraText{}, err
				}
				continue
			}
			if in := markParts[t.Name.Local]; in != "" && part == "" {
				part, partDepth = in, depth
			}
			depth++
		case xml.EndElement:
			if depth == 0 {
				w.proofsEnd(proofs, sp)
				brk := w.endBreak()
				if !nested {
					stored = nil
				}
				return paraText{
					spans: sp, box: box, stored: stored, brk: brk, whole: w.cover & brk, cover: w.cover,
					delEnd: w.delEnd && brk&model.Deleted == 0,
				}, nil
			}
			depth--
			if depth == partDepth {
				part = ""
			}
		}
	}
}

// runChild notes a child of an hp:run other than its text: a table, picture
// or shape is content, and a control (a note, header or field) is not but
// still keeps a change before or around it from being one at the end of the
// paragraph.
func (w *walker) runChild(local string) {
	switch local {
	case "t", "secPr":
	case "ctrl":
		w.delEnd, w.insOpen, w.insEnd = false, false, false
	default:
		w.content()
	}
}

// CharText returns the text of an element in an hp:t that stands for a
// character, by its local name, or "" for any other. The hyphen comes in two
// spellings, hp:hypen and hp:hyphen, and the engine reads both too.
func CharText(local string) string {
	switch local {
	case "tab":
		return "\t"
	case "lineBreak":
		return "\n"
	case "nbSpace", "fwSpace":
		return " "
	case "hypen", "hyphen":
		return "-"
	}
	return ""
}

// text appends the content of one hp:t to each of sps.
func (w *walker) text(sps ...*model.Spans) error {
	add := func(s string) {
		c := w.content()
		for _, sp := range sps {
			sp.Add(s, c)
		}
		if w.stored != nil {
			*w.stored = append(*w.stored, model.Span{Text: s, Change: c})
		}
	}
	for {
		tok, err := w.dec.Token()
		if err != nil {
			return unexpected(err)
		}
		switch t := tok.(type) {
		case xml.CharData:
			if len(t) > 0 {
				add(string(t))
			}
		case xml.StartElement:
			if !w.marker(t) {
				if s := CharText(t.Name.Local); s != "" {
					add(s)
				}
			}
			if err := w.dec.Skip(); err != nil {
				return err
			}
		case xml.EndElement:
			return nil
		}
	}
}

// charData returns the text of the current element, which holds no other
// element of interest, and reads past its end.
func (w *walker) charData() (string, error) {
	var b strings.Builder
	for depth := 0; ; {
		tok, err := w.dec.Token()
		if err != nil {
			return "", unexpected(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
		case xml.CharData:
			b.Write(t)
		case xml.EndElement:
			if depth == 0 {
				return b.String(), nil
			}
			depth--
		}
	}
}

// memoOrigin returns the author and date of a memo from its parameters.
// Hancom Office writes CreateDateTime as local time with a literal Z, so the
// date is taken from the FILETIME in Command, which is UTC, and only without
// one from CreateDateTime, less the Z.
func memoOrigin(params map[string]string) (author, date string) {
	author, date = model.MemoCommand(params["Command"])
	if a := params["Author"]; a != "" {
		author = a
	}
	if date == "" {
		date = strings.TrimSuffix(params["CreateDateTime"], "Z")
	}
	return author, date
}

// memo reads the rest of the hp:fieldBegin se of a memo at the place at and
// adds the memo and the proofreading marks in it.
func (w *walker) memo(se xml.StartElement, at model.MarkPlace) error {
	saved := w.params
	w.params = map[string]string{}
	mark := len(w.doc.Summary.ProofMarks)
	var text model.Lines
	w.memoD++
	err := w.flatten(at.Enter(model.InMemo), &text)
	w.memoD--
	params := w.params
	w.params = saved
	if err != nil {
		return err
	}
	author, date := memoOrigin(params)
	w.memos[attr(se, "id")] = memoRef{len(w.doc.Summary.Memos), mark, len(w.doc.Summary.ProofMarks)}
	w.doc.Summary.Memos = append(w.doc.Summary.Memos, model.Memo{Loc: at.Loc, In: at.In, Text: text.Text.Text(model.ViewAccepted), Author: author, Date: date, End: model.MemoEndMissing})
	return nil
}

// memoIn is memo for a memo in a text box or a part that the text leaves out.
// Of a memo inside a memo only the proofreading marks are added. It leaves
// the state of the tracked changes as it was.
func (w *walker) memoIn(se xml.StartElement, at model.MarkPlace) error {
	if w.memoD > 0 {
		return w.marks(at.Enter(model.InMemo))
	}
	track, stored := w.track, w.stored
	w.stored = nil
	err := w.memo(se, at)
	w.track, w.stored = track, stored
	return err
}

// memoEnd closes the memo with the given id, if there is one. A deleted end
// deletes the memo with it.
func (w *walker) memoEnd(id string) {
	m, ok := w.memos[id]
	if !ok {
		return
	}
	w.doc.Summary.Memos[m.memo].End = model.MemoEndFound
	if w.change()&model.Deleted != 0 {
		w.doc.Summary.Memos[m.memo].Text = ""
		for i := m.marks; i < m.marksEnd; i++ {
			w.doc.Summary.ProofMarks[i].Text = ""
		}
		m.marksEnd = m.marks
		w.memos[id] = m
	}
}

// flatten adds the text of every hp:t inside the current element to out, one
// line per paragraph. Tables, notes, captions and memos in it are left out,
// and the paragraphs of a text box in a paragraph have lines of their own. It
// adds the proofreading marks in the element, those in what it leaves out too,
// as marks at the place at.
func (w *walker) flatten(at model.MarkPlace, out *model.Lines) error {
	saveBrk := w.brk
	w.brk = 0
	defer func() { w.brk, w.delEnd, w.insEnd = saveBrk, false, false }()
	delEnd := false // see paraText, of the last paragraph
	var last int64  // offset just after the start tag of the last paragraph
	var line model.Spans
	depth := 0
	inPara := 0
	inRun := -1           // depth of the children of the open hp:run, -1 when none is
	open := []ownText{{}} // the open paragraphs, after one for what is in none
	for {
		tok, err := w.dec.Token()
		if err != nil {
			return unexpected(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if w.marker(t) {
				if err := w.dec.Skip(); err != nil {
					return err
				}
				continue
			}
			if t.Name.Local == "run" {
				inRun = depth + 1
			} else if depth == inRun {
				w.runChild(t.Name.Local)
			}
			switch t.Name.Local {
			case "t":
				if err := w.text(&line, &open[len(open)-1].sp); err != nil {
					return err
				}
				continue
			case "tbl":
				if err := w.marks(at); err != nil {
					return err
				}
				continue
			case "drawText":
				brk := w.brk
				w.brk = 0
				err := out.Box(w.change(), func() error { return w.flatten(at.Box(), out) })
				if err != nil {
					return err
				}
				w.brk, w.insOpen = brk, false
				continue
			case "fieldBegin":
				if attr(t, "type") == "MEMO" {
					if err := w.memoIn(t, at); err != nil {
						return err
					}
					continue
				}
				if typ := ProofType(t); typ != "" {
					p := &open[len(open)-1]
					if err := w.proofBegin(&p.proofs, t, typ, at, p.sp.Len()); err != nil {
						return err
					}
					continue
				}
			case "fieldEnd":
				if id := attr(t, "beginIDRef"); id != "" {
					p := &open[len(open)-1]
					w.proofEnd(p.proofs, id, p.sp)
					w.memoEnd(id)
				}
			case "stringParam":
				if w.params != nil && inPara == 0 {
					s, err := w.charData()
					if err != nil {
						return err
					}
					w.params[attr(t, "name")] = s
					continue
				}
			case "p":
				if inPara == 0 && delEnd && isMerged(t) {
					out.Break(model.Deleted)
					w.deleted(last, model.Deleted, 0)
				}
				w.delEnd, w.insEnd = false, false
				inPara++
				open = append(open, ownText{at: w.dec.InputOffset(), cover: w.cover})
				w.cover = model.Inserted | model.Deleted
			}
			if in := markParts[t.Name.Local]; in != "" {
				if err := w.marks(at.Enter(in)); err != nil {
					return err
				}
				continue
			}
			depth++
		case xml.EndElement:
			if depth == 0 {
				w.proofsEnd(open[0].proofs, open[0].sp)
				if line.Len() > 0 {
					out.Add(line, 0)
				}
				return nil
			}
			depth--
			if depth < inRun {
				inRun = -1
			}
			if t.Name.Local == "p" && inPara > 0 {
				inPara--
				p := open[len(open)-1]
				open = open[:len(open)-1]
				w.proofsEnd(p.proofs, p.sp)
				brk := w.endBreak()
				out.Add(line, brk)
				line = nil
				delEnd, last = w.delEnd && brk&model.Deleted == 0, p.at
				w.deleted(p.at, brk, w.cover)
				w.brk = 0
				w.cover &= p.cover
			}
		}
	}
}

func (w *walker) pic(at model.MarkPlace) error {
	ref := ""
	depth := 0
	for {
		tok, err := w.dec.Token()
		if err != nil {
			return unexpected(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "caption" {
				if err := w.marks(at.Enter(model.InCaption)); err != nil {
					return err
				}
				continue
			}
			if t.Name.Local == "img" && ref == "" {
				ref = attr(t, "binaryItemIDRef")
			}
			depth++
		case xml.EndElement:
			if depth == 0 {
				w.doc.Summary.Pictures = append(w.doc.Summary.Pictures, model.Picture{Loc: at.Loc, Ref: ref})
				return nil
			}
			depth--
		}
	}
}

// table reads the hp:tbl that start starts, anchored at the place at, and adds
// its cells as blocks.
func (w *walker) table(loc string, start xml.StartElement, at model.MarkPlace) error {
	rows, _ := strconv.Atoi(attr(start, "rowCnt"))
	cols, _ := strconv.Atoi(attr(start, "colCnt"))
	w.doc.Summary.Tables = append(w.doc.Summary.Tables, model.Table{Loc: loc, Rows: rows, Cols: cols})
	row, col := -1, 0
	depth := 0
	for {
		tok, err := w.dec.Token()
		if err != nil {
			return unexpected(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "caption":
				if err := w.marks(at.Enter(model.InCaption)); err != nil {
					return err
				}
				continue
			case "tr":
				row++
				col = 0
			case "tc":
				if err := w.cell(loc, row, col); err != nil {
					return err
				}
				col++
				continue
			}
			depth++
		case xml.EndElement:
			if depth == 0 {
				return nil
			}
			depth--
		}
	}
}

// cell reads one hp:tc. A cell with one paragraph is one block at the
// cell's location; a cell with more is one block per paragraph at
// loc/pN. The grid address (hp:cellAddr) comes after the cell's
// paragraphs, so everything is first recorded under a placeholder
// location that is replaced once the address is known.
func (w *walker) cell(tblLoc string, row, col int) error {
	w.cells++
	ph := fmt.Sprintf("\x00c%d", w.cells)
	doc := w.doc
	bi := len(doc.Blocks)
	ti, mi, pi := len(doc.Summary.Tables), len(doc.Summary.Memos), len(doc.Summary.Pictures)
	pri := len(doc.Summary.ProofMarks)

	prev := noPara
	paras := 0
	depth := 0
	for {
		tok, err := w.dec.Token()
		if err != nil {
			return unexpected(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if w.marker(t) {
				if err := w.dec.Skip(); err != nil {
					return err
				}
				continue
			}
			switch t.Name.Local {
			case "p":
				if err := w.block(t, fmt.Sprintf("%s/p%d", ph, paras), model.KindCell, &prev); err != nil {
					return err
				}
				paras++
				continue
			case "cellAddr":
				if v, err := strconv.Atoi(attr(t, "rowAddr")); err == nil {
					row = v
				}
				if v, err := strconv.Atoi(attr(t, "colAddr")); err == nil {
					col = v
				}
			}
			depth++
		case xml.EndElement:
			if depth > 0 {
				depth--
				continue
			}
			loc := fmt.Sprintf("%s/r%d/c%d", tblLoc, row, col)
			fix := func(s *string) {
				if strings.HasPrefix(*s, ph) {
					*s = loc + strings.TrimPrefix(*s, ph)
				}
			}
			only := ph + "/p0"
			for i := bi; i < len(doc.Blocks); i++ {
				b := &doc.Blocks[i]
				if paras == 1 && (b.Loc == only || b.Loc == only+model.BoxSuffix) {
					b.Loc = ph + strings.TrimPrefix(b.Loc, only)
				}
				fix(&b.Loc)
			}
			for i := ti; i < len(doc.Summary.Tables); i++ {
				fix(&doc.Summary.Tables[i].Loc)
			}
			for i := mi; i < len(doc.Summary.Memos); i++ {
				m := &doc.Summary.Memos[i]
				if paras == 1 && m.Loc == only+model.BoxSuffix {
					m.Loc = ph + model.BoxSuffix
				}
				fix(&m.Loc)
			}
			for i := pri; i < len(doc.Summary.ProofMarks); i++ {
				m := &doc.Summary.ProofMarks[i]
				if paras == 1 && m.Loc == only+model.BoxSuffix {
					m.Loc = ph + model.BoxSuffix
				}
				fix(&m.Loc)
			}
			for i := pi; i < len(doc.Summary.Pictures); i++ {
				fix(&doc.Summary.Pictures[i].Loc)
			}
			return nil
		}
	}
}

func openXML(f *zip.File) (*xmldepth.Decoder, io.Closer, error) {
	rc, err := limits.Open(f)
	if err != nil {
		return nil, nil, err
	}
	return xmldepth.NewDecoder(rc), rc, nil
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
