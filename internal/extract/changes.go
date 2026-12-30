package extract

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/jollaman999/why-hwp/internal/hwpx"
	"github.com/jollaman999/why-hwp/internal/model"
)

// ChangeAction is what Changes does with the tracked changes it takes.
type ChangeAction int

const (
	// KeepChanges leaves every tracked change as it is.
	KeepChanges ChangeAction = iota
	// AcceptChanges keeps inserted text and new shapes and takes deleted
	// text out.
	AcceptChanges
	// RejectChanges takes inserted text out, keeps deleted text and puts
	// the shapes before a shape change back.
	RejectChanges
)

// ChangeOptions says which tracked changes Changes takes, and what else it
// does.
type ChangeOptions struct {
	Action ChangeAction
	// Author, when not empty, takes only the changes of that author.
	Author string
	// Locs, when not empty, takes only the changes in these locations, as
	// 'why-hwp text' prints them. A location takes in what is inside it: a
	// paragraph its tables, a table or a cell its paragraphs.
	Locs []string
	// DeleteMemos takes every memo out.
	DeleteMemos bool
}

// ChangeResult is the new package and what was done.
type ChangeResult struct {
	Data    []byte
	Texts   int // insertions and deletions no longer tracked, counted as hwpx.ChangeMarks does
	Shapes  int // runs and paragraphs whose shape change is no longer tracked
	Memos   int
	Left    int // insertions and deletions still tracked
	History int // document history parts left out
}

// errNothing is returned when there is nothing for Changes to do.
var errNothing = errors.New("the document has no tracked changes to settle")

// Changes accepts or rejects tracked changes of an HWPX package, or takes
// its memos out, and returns the new package. Changes that are not taken
// stay tracked. Paragraphs with nothing to do keep their bytes.
//
// The result is read back and compared with the view of the original that
// the action asks for; when the two differ nothing is returned.
func Changes(src []byte, opt ChangeOptions) (*ChangeResult, error) {
	zr, err := zip.NewReader(bytes.NewReader(src), int64(len(src)))
	if err != nil {
		return nil, err
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	if files["mimetype"] == nil {
		return nil, fmt.Errorf("not an HWPX package: no mimetype entry")
	}
	hpf, err := readFile(files, hpfName)
	if err != nil {
		return nil, err
	}
	names, err := sectionNames(hpf)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", hpfName, err)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no sections in package")
	}
	list, err := readTracks(files)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", headerName, err)
	}
	if opt.Author != "" && !list.hasAuthor(opt.Author) {
		return nil, fmt.Errorf("no tracked change by %q; %s", opt.Author, list.authorNames())
	}

	res := &ChangeResult{}
	parts := map[string][]byte{}
	sec := map[string]int{}
	for i, name := range names {
		sec[name] = i
	}
	locs := map[string]*locUse{}
	for _, l := range opt.Locs {
		locs[l] = &locUse{}
	}
	var before viewMarks
	bodies := bodyParts(files, nil)
	sort.Strings(bodies)
	for _, name := range bodies {
		raw, err := readFile(files, name)
		if err != nil {
			return nil, err
		}
		root, err := parseTree(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		c := &changer{raw: raw, opt: opt, list: list, locs: locs, res: res}
		loc := ""
		if i, ok := sec[name]; ok {
			loc = "s" + strconv.Itoa(i)
		}
		if err := c.section(root, loc); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if loc != "" {
			before.add(c)
			before.shapes += countShapes(root)
		}
		if root.touched {
			parts[name] = render(raw, root)
		}
	}
	if err := checkLocs(opt.Locs, locs); err != nil {
		return nil, err
	}
	if len(parts) == 0 {
		switch {
		case opt.Action == KeepChanges:
			return nil, errors.New("the document has no memos")
		case opt.Author != "":
			return nil, fmt.Errorf("no tracked change by %q there", opt.Author)
		}
		return nil, errNothing
	}

	removed := map[string]bool{}
	resetPreview(files, parts, removed)
	for name := range files {
		// The versions saved in the document hold its text as it was.
		if strings.HasPrefix(name, historyDir) {
			removed[name] = true
			if !strings.HasSuffix(name, "/") {
				res.History++
			}
		}
	}
	// hh:trackchageConfig stays as it is: documents without a tracked change
	// have it too, and it has no text. The one document with changes that
	// Hancom Office wrote has flags="60", those without have 56 or 0; what
	// the differing bit does is not documented.
	if err := cleanTracks(files, parts, removed); err != nil {
		return nil, fmt.Errorf("tracked changes: %w", err)
	}
	if err := cleanMemoLinks(files, names, parts, removed); err != nil {
		return nil, fmt.Errorf("%s: %w", memoLinks, err)
	}
	if _, _, err := pruneData(zr, files, parts, removed, false); err != nil {
		return nil, fmt.Errorf("binary data: %w", err)
	}
	if err := cleanMetadata(files, parts, removed, false); err != nil {
		return nil, fmt.Errorf("%s: %w", hpfName, err)
	}
	if err := fixLists(files, parts, removed, nil); err != nil {
		return nil, err
	}
	data, err := writePackage(zr, files, parts, removed, nil)
	if err != nil {
		return nil, err
	}
	if err := checkChanges(zr, data, opt, before, res); err != nil {
		return nil, fmt.Errorf("output check: %w; nothing is written", err)
	}
	res.Data = data
	return res, nil
}

// trackEntry is one hh:trackChange of header.xml.
type trackEntry struct {
	kind, author string
	shape        string // the shape before a shape change
}

// trackList is what header.xml says about tracked changes.
type trackList struct {
	entries      map[string]trackEntry // by id
	authors      map[string]string     // name by id
	chars, paras map[string]bool       // ids of the character and paragraph shapes
}

func readTracks(files map[string]*zip.File) (*trackList, error) {
	raw, err := readFile(files, headerName)
	if err != nil {
		return nil, err
	}
	root, err := parseTree(raw)
	if err != nil {
		return nil, err
	}
	l := &trackList{entries: map[string]trackEntry{}, authors: map[string]string{}, chars: map[string]bool{}, paras: map[string]bool{}}
	root.walk(func(n *node) bool {
		switch n.name {
		case "charPr":
			l.chars[n.get("id")] = true
			return false
		case "paraPr":
			l.paras[n.get("id")] = true
			return false
		case "trackChange":
			e := trackEntry{kind: n.get("type"), author: n.get("authorID")}
			switch e.kind {
			case "CharShape":
				e.shape = n.get("charshapeID")
			case "ParaShape":
				e.shape = n.get("parashapeID")
			}
			l.entries[n.get("id")] = e
		case "trackChangeAuthor":
			l.authors[n.get("id")] = n.get("name")
		}
		return true
	})
	return l, nil
}

func (l *trackList) author(tc string) string {
	return l.authors[l.entries[tc].author]
}

func (l *trackList) hasAuthor(name string) bool {
	for id := range l.entries {
		if l.author(id) == name {
			return true
		}
	}
	return false
}

func (l *trackList) authorNames() string {
	seen := map[string]bool{}
	var names []string
	for id := range l.entries {
		if a := l.author(id); a != "" && !seen[a] {
			seen[a] = true
			names = append(names, strconv.Quote(a))
		}
	}
	if len(names) == 0 {
		return "the document has no tracked changes"
	}
	sort.Strings(names)
	return "the authors are " + strings.Join(names, ", ")
}

// locUse tells whether a location asked for is in the document and whether
// it has a change to take.
type locUse struct{ found, used bool }

func checkLocs(order []string, locs map[string]*locUse) error {
	for _, l := range order {
		switch u := locs[l]; {
		case !u.found:
			return fmt.Errorf("%s: no such location", l)
		case !u.used:
			return fmt.Errorf("%s: no tracked change to settle there", l)
		}
	}
	return nil
}

// within reports whether loc is asked or inside it.
func within(loc, asked string) bool {
	return loc == asked || strings.HasPrefix(loc, asked+"/")
}

// textChange is one tracked insertion or deletion: what a pair of marks
// encloses.
type textChange struct {
	del, take  bool
	begin, end *node
	loc        string
	things     int // pieces of text, objects and paragraph breaks in it
	left       int // those that stay
}

// cpara is one hp:p being changed.
type cpara struct {
	n       *node
	loc     string
	boxed   bool // in a text box, header, note or caption: loc is that of the paragraph it is anchored in
	sec     bool // holds the section settings
	left    int  // pieces of text and objects that stay
	gone    bool // its break is taken out
	delEnd  bool // a deletion that stays tracked takes its break
	settled bool // a deletion that was settled took its break
	ends    []*node
}

// changer settles the tracked changes of one part. It goes through the
// part in document order as the reader does, so ranges go on across runs,
// paragraphs and cells.
type changer struct {
	raw  []byte
	opt  ChangeOptions
	list *trackList
	locs map[string]*locUse
	res  *ChangeResult

	open   []*textChange
	all    []*textChange
	lists  [][]*cpara
	last   *textChange // the deletion that ended last with nothing after it
	begun  *textChange // the insertion that the mark before this one opened
	added  *textChange // the empty insertion that ended last with nothing after it
	tables []string    // tables taken out
}

func (c *changer) section(root *node, loc string) error {
	err := c.paras(root, loc == "", func(i int) string {
		if loc == "" {
			return ""
		}
		return fmt.Sprintf("%s/p%d", loc, i)
	})
	if err != nil {
		return err
	}
	for _, t := range c.open {
		if t.take {
			return fmt.Errorf("%s: a tracked change (Id %s) has no end mark", t.loc, t.begin.get("Id"))
		}
	}
	for _, t := range c.all {
		if t.take {
			t.begin.remove()
			t.end.remove()
		} else if t.things > 0 && t.left == 0 && t.end != nil {
			// What it covered went with another change.
			t.begin.remove()
			t.end.remove()
		}
	}
	if c.opt.DeleteMemos {
		c.deleteMemos(root)
	}
	unpair(root)
	for _, l := range c.lists {
		if err := c.join(l); err != nil {
			return err
		}
	}
	return nil
}

// takes reports whether the change tc in the paragraph loc is one to
// settle.
func (c *changer) takes(tc, loc string) bool {
	if c.opt.Action == KeepChanges {
		return false
	}
	if c.opt.Author != "" && c.list.author(tc) != c.opt.Author {
		return false
	}
	if len(c.locs) == 0 {
		return true
	}
	take := false
	for l, u := range c.locs {
		if loc != "" && within(loc, l) {
			u.used = true
			take = true
		}
	}
	return take
}

// hidden reports whether t takes its text out.
func (c *changer) hidden(t *textChange) bool {
	return t.take && t.del == (c.opt.Action == AcceptChanges)
}

// thing notes one piece of content at the current position and reports
// whether it goes.
func (c *changer) thing() bool {
	c.last, c.begun, c.added = nil, nil, nil
	gone := false
	for _, t := range c.open {
		gone = gone || c.hidden(t)
	}
	c.count(c.open, gone)
	return gone
}

func (c *changer) count(ts []*textChange, gone bool) {
	for _, t := range ts {
		t.things++
		if !gone {
			t.left++
		}
	}
}

func isMark(n *node) bool {
	switch n.name {
	case "insertBegin", "insertEnd", "deleteBegin", "deleteEnd":
		return true
	}
	return false
}

// mark opens or closes a range. p is the paragraph the mark is in; taker
// gets the changes that take its break.
func (c *changer) mark(n *node, p *cpara, taker *[]*textChange) error {
	loc := ""
	if p != nil {
		loc = p.loc
	}
	del := strings.HasPrefix(n.name, "delete")
	begun := c.begun
	c.begun = nil
	if strings.HasSuffix(n.name, "Begin") {
		t := &textChange{del: del, begin: n, loc: loc, take: c.takes(n.get("TcId"), loc)}
		c.open = append(c.open, t)
		c.all = append(c.all, t)
		if !del {
			c.begun = t
		}
		return nil
	}
	if p != nil {
		p.ends = append(p.ends, n)
	}
	for i := len(c.open) - 1; i >= 0; i-- {
		t := c.open[i]
		if t.del != del || t.begin.get("Id") != n.get("Id") {
			continue
		}
		if t.loc != loc && len(c.locs) > 0 && c.takes(t.begin.get("TcId"), loc) != t.take {
			return fmt.Errorf("a tracked change runs from %s to %s; name both, or neither", t.loc, loc)
		}
		t.end = n
		c.open = append(c.open[:i:i], c.open[i+1:]...)
		if n.get("paraend") == "1" && taker != nil {
			*taker = append(*taker, t)
		}
		if del {
			c.last = t
		} else if t == begun {
			c.added = t
		}
		return nil
	}
	// An end that closes nothing: Hancom Office can store one. It covers no
	// text, but may say that the break goes.
	t := &textChange{del: del, begin: n, end: n, loc: loc, take: c.takes(n.get("TcId"), loc)}
	c.all = append(c.all, t)
	if n.get("paraend") == "1" && taker != nil {
		*taker = append(*taker, t)
	}
	return nil
}

// paras goes through the paragraphs of one list: a section, a cell, a text
// box, a header or a note. at gives the location of paragraph i.
func (c *changer) paras(list *node, boxed bool, at func(i int) string) error {
	var ps []*cpara
	kids := list.kids
	for k, n := range kids {
		if isMark(n) {
			if err := c.mark(n, nil, nil); err != nil {
				return err
			}
			continue
		}
		if n.name != "p" {
			continue
		}
		var next *node
		for _, x := range kids[k+1:] {
			if x.name == "p" {
				next = x
				break
			}
		}
		p := &cpara{n: n, loc: at(len(ps)), boxed: boxed}
		for l, u := range c.locs {
			u.found = u.found || p.loc != "" && within(p.loc, l)
		}
		if err := c.para(p, next); err != nil {
			return err
		}
		ps = append(ps, p)
	}
	if len(ps) > 0 {
		c.lists = append(c.lists, ps)
	}
	return nil
}

func isMerged(p *node) bool {
	return p != nil && (p.get("merged") == "1" || p.get("merged") == "true")
}

func (c *changer) para(p *cpara, next *node) error {
	if tc := p.n.get("paraTcId"); tc != "" && c.takes(tc, p.loc) {
		if err := c.shape(p, p.n, tc, "ParaShape", "paraPrIDRef", c.list.paras); err != nil {
			return err
		}
		p.n.dropAttr("paraTcId")
	}
	c.last, c.begun, c.added = nil, nil, nil
	tables := 0
	var takers []*textChange
	if err := c.runs(p.n, p, &takers, &tables); err != nil {
		return err
	}
	takers = append(takers, c.open...)
	takesDel, takesIns := false, false
	for _, t := range takers {
		takesDel = takesDel || t.del
		takesIns = takesIns || !t.del
	}
	if c.added != nil && !takesIns {
		// An insertion of the break alone, in a paragraph with more ranges.
		takers = append(takers, c.added)
	}
	if isMerged(next) && !takesDel && c.last != nil {
		// Hancom Office writes paraend="1" only for the one range of a
		// paragraph. When there are more, that the next paragraph is
		// merged is all that says the last deletion takes the break; it
		// prints the two as one.
		takers = append(takers, c.last)
	}
	for _, t := range takers {
		p.gone = p.gone || c.hidden(t)
	}
	c.count(takers, p.gone)
	for _, t := range takers {
		p.delEnd = p.delEnd || t.del && !t.take
		p.settled = p.settled || t.del && t.take
	}
	c.last, c.begun, c.added = nil, nil, nil
	return nil
}

// runs goes through the runs in n, a paragraph or an element in one that
// holds runs, as hp:switch does around the number text of a list paragraph.
func (c *changer) runs(n *node, p *cpara, takers *[]*textChange, tables *int) error {
	for _, k := range n.kids {
		var err error
		switch {
		case isMark(k):
			err = c.mark(k, p, takers)
		case k.name == "run":
			if tc := k.get("charTcId"); tc != "" && c.takes(tc, p.loc) {
				if err := c.shape(p, k, tc, "CharShape", "charPrIDRef", c.list.chars); err != nil {
					return err
				}
				k.dropAttr("charTcId")
			}
			err = c.run(k, p, takers, tables)
		case k.name != "linesegarray":
			err = c.runs(k, p, takers, tables)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// holdsRuns reports whether n, an element of a paragraph, is a run or has
// runs in it.
func holdsRuns(n *node) bool {
	return n.name == "run" || slices.ContainsFunc(n.kids, holdsRuns)
}

// shape settles a shape change of the run or paragraph n. The header entry
// names the shape n had before: in the documents Hancom Office wrote that
// have such changes, it is the shape of the text around, and the shape n
// has now differs from it by the change alone.
func (c *changer) shape(p *cpara, n *node, tc, kind, ref string, known map[string]bool) error {
	if c.opt.Action != RejectChanges {
		return nil
	}
	e, ok := c.list.entries[tc]
	if !ok || e.kind != kind || !known[e.shape] {
		return fmt.Errorf("%s: tracked shape change %s does not name the shape before it, so it cannot be rejected", p.loc, tc)
	}
	n.setAttr(ref, e.shape)
	return nil
}

func (c *changer) run(run *node, p *cpara, takers *[]*textChange, tables *int) error {
	for _, n := range run.kids {
		switch {
		case isMark(n):
			if err := c.mark(n, p, takers); err != nil {
				return err
			}
		case n.name == "t":
			if err := c.text(n, p, takers); err != nil {
				return err
			}
		case n.name == "secPr":
			p.sec = true
		case n.name == "ctrl":
			if p.sec && n.child("colPr") != nil {
				continue // the columns of the section
			}
			if c.thing() {
				n.remove()
				continue
			}
			if err := c.inner(n, p, tables); err != nil {
				return err
			}
		default:
			if c.thing() {
				if n.name == "tbl" {
					if !p.boxed {
						c.tables = append(c.tables, fmt.Sprintf("%s/t%d", p.loc, *tables))
					}
					*tables++
				}
				for l, u := range c.locs {
					// What is inside goes with it.
					if p.loc != "" && strings.HasPrefix(l, p.loc+"/") {
						u.found, u.used = true, true
					}
				}
				n.remove()
				continue
			}
			p.left++
			if err := c.inner(n, p, tables); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *changer) text(t *node, p *cpara, takers *[]*textChange) error {
	gaps := t.textGaps()
	gap := func(i int) {
		if i >= len(gaps) || gaps[i][0] == gaps[i][1] {
			return
		}
		if c.thing() {
			t.cutGap(i)
		} else {
			p.left++
		}
	}
	for i, n := range t.kids {
		gap(i)
		if isMark(n) {
			if err := c.mark(n, p, takers); err != nil {
				return err
			}
			continue
		}
		switch n.name {
		case "markpenBegin", "markpenEnd", "titleMark":
			// Not text of their own. A highlight left without text is harmless.
			continue
		}
		if c.thing() {
			n.remove()
		} else {
			p.left++
		}
	}
	gap(len(t.kids))
	return nil
}

// inner goes through the paragraphs inside an object or control: those of
// cells by their location, the others by the one of the paragraph it is in.
func (c *changer) inner(n *node, p *cpara, tables *int) error {
	if n.name == "tbl" {
		loc := fmt.Sprintf("%s/t%d", p.loc, *tables)
		*tables++
		return c.table(n, p, loc)
	}
	for _, k := range n.kids {
		var err error
		switch {
		case isMark(k):
			err = c.mark(k, p, nil)
		case hasParas(k):
			err = c.paras(k, true, func(int) string { return p.loc })
		default:
			err = c.inner(k, p, tables)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func hasParas(n *node) bool { return n.child("p") != nil }

func (c *changer) table(tbl *node, p *cpara, loc string) error {
	none := 0
	for row, r := range tbl.children("tr") {
		for col, tc := range r.children("tc") {
			cr, cc := row, col
			if a := tc.child("cellAddr"); a != nil {
				if v, ok := a.getInt("rowAddr"); ok {
					cr = v
				}
				if v, ok := a.getInt("colAddr"); ok {
					cc = v
				}
			}
			for _, sub := range tc.children("subList") {
				one := len(sub.children("p")) == 1
				err := c.paras(sub, p.boxed, func(i int) string {
					// The text reader has no location for a cell in a box.
					if p.boxed {
						return p.loc
					}
					cell := fmt.Sprintf("%s/r%d/c%d", loc, cr, cc)
					if one {
						return cell
					}
					return fmt.Sprintf("%s/p%d", cell, i)
				})
				if err != nil {
					return err
				}
			}
		}
	}
	for _, k := range tbl.kids {
		if k.name == "tr" {
			continue
		}
		// The caption.
		if hasParas(k) {
			if err := c.paras(k, true, func(int) string { return p.loc }); err != nil {
				return err
			}
		} else if err := c.inner(k, p, &none); err != nil {
			return err
		}
	}
	return nil
}

func (c *changer) deleteMemos(root *node) {
	memos := map[string]bool{}
	root.walk(func(n *node) bool {
		if n.name == "fieldBegin" && n.get("type") == "MEMO" {
			memos[n.get("id")] = true
			if n.kept() {
				c.res.Memos++
				cutMark(n)
			}
			return false
		}
		if n.name == "fieldEnd" && memos[n.get("beginIDRef")] && n.kept() {
			cutMark(n)
		}
		return true
	})
}

// join joins the paragraphs of a list whose break went to the next one and
// takes out the runs left empty.
//
// A paragraph that went as a whole leaves nothing behind: the next one
// keeps its own paragraph shape. Otherwise the joined paragraph has the
// shape of its first part. Hancom Office gave the same shapes when it
// accepted the 500 changes of a document. When it rejected them it gave many
// paragraphs, joined or not, the shape recorded for the paragraph before,
// which is not followed: a heading got the shape of the empty line above it.
// It stores the lines of merged="1" paragraphs in the first of them.
func (c *changer) join(ps []*cpara) error {
	stays := true // ps[i] can still be merged to the paragraph before it
	head := ps[0] // the paragraph that holds the lines of the merged ones
	for i := 0; i < len(ps); {
		j := i
		for ps[j].gone && j+1 < len(ps) {
			j++
		}
		group := ps[i : j+1]
		keep := group[len(group)-1]
		for _, p := range group {
			if p.left > 0 || p.sec || !p.gone {
				keep = p
				break
			}
		}
		if want := isMerged(ps[i].n) && stays; want != isMerged(keep.n) {
			keep.n.setAttr("merged", map[bool]string{true: "1", false: "0"}[want])
		}
		if err := c.merge(group, keep); err != nil {
			return err
		}
		if !isMerged(ps[i].n) {
			head = keep
		} else if keep.n.touched {
			dropLineseg(head.n)
		}
		last := group[len(group)-1]
		stays = last.delEnd || !last.settled
		i = j + 1
	}
	return nil
}

func (c *changer) merge(group []*cpara, keep *cpara) error {
	changed := len(group) > 1
	for _, p := range group {
		changed = changed || p.n.touched
	}
	if !changed {
		return nil
	}
	var runs, rest []*node
	filled := false
	for _, p := range group {
		for _, k := range p.n.kids {
			switch {
			case k.name == "linesegarray":
				continue
			case k.name == "run" || p == keep && holdsRuns(k):
				if !k.drop {
					runs = append(runs, k)
					filled = filled || c.filled(k)
				}
			case holdsRuns(k) && !c.filled(k):
				// Its text went with the paragraph.
			case p == keep || k.drop:
				rest = append(rest, k)
			default:
				return fmt.Errorf("%s: cannot join a paragraph that holds hp:%s", p.loc, k.name)
			}
		}
	}
	first := keep.n.child("run")
	var out []*node
	for _, r := range runs {
		mine := r.parent == keep.n
		if c.filled(r) || mine && !r.touched || mine && !filled && r == first {
			out = append(out, r)
		}
	}
	if len(out) == 0 && len(runs) > 0 {
		out = runs[:1]
	}
	for _, r := range out {
		c.tidy(r)
	}
	if len(group) > 1 {
		for i, p := range group {
			if i == len(group)-1 {
				break
			}
			// The break these marks take is no longer theirs.
			for _, e := range p.ends {
				if e.kept() && e.get("paraend") == "1" {
					e.setAttr("paraend", "0")
				}
			}
		}
		for _, r := range out {
			r.parent = keep.n
		}
		for _, p := range group {
			if p != keep {
				p.n.remove()
			}
		}
		keep.n.order = append(append([]*node{}, out...), rest...)
	} else {
		in := map[*node]bool{}
		for _, r := range out {
			in[r] = true
		}
		for _, r := range runs {
			if !in[r] {
				r.remove()
			}
		}
	}
	keep.n.touch()
	for x := keep.n; x != nil; x = x.parent {
		if x.name == "p" {
			dropLineseg(x)
		}
	}
	return nil
}

// filled reports whether anything but empty text elements is left in run,
// or in the runs in it.
func (c *changer) filled(run *node) bool {
	if run.name != "run" {
		return slices.ContainsFunc(run.kids, func(k *node) bool { return !k.drop && holdsRuns(k) && c.filled(k) })
	}
	for _, k := range run.kids {
		if !k.drop && (k.name != "t" || c.hasText(k)) {
			return true
		}
	}
	return false
}

func (c *changer) hasText(t *node) bool {
	for _, k := range t.kids {
		if !k.drop {
			return true
		}
	}
	for i, g := range t.textGaps() {
		if g[0] < g[1] && !t.cut[i] {
			return true
		}
	}
	return false
}

// tidy takes out the text elements that lost all their text.
func (c *changer) tidy(run *node) {
	if run.name != "run" || !run.touched || !c.filled(run) {
		return
	}
	for _, k := range run.children("t") {
		if !k.drop && k.touched && !c.hasText(k) {
			k.remove()
		}
	}
}

// viewMarks is what the text reader does not tell about a package.
type viewMarks struct {
	tables []string // tables taken out
	shapes int      // tracked shape changes
}

func countShapes(root *node) int {
	n := 0
	root.walk(func(x *node) bool {
		if x.get("charTcId") != "" || x.get("paraTcId") != "" {
			n++
		}
		return true
	})
	return n
}

func (v *viewMarks) add(c *changer) {
	v.tables = append(v.tables, c.tables...)
}

// checkChanges reads the new package and compares its text with the
// original: accepting changes, some or all, does not alter the accepted
// view, and rejecting them does not alter the original view.
func checkChanges(orig *zip.Reader, data []byte, opt ChangeOptions, before viewMarks, res *ChangeResult) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	list, err := readTracks(files)
	if err != nil {
		return err
	}
	hpf, err := readFile(files, hpfName)
	if err != nil {
		return err
	}
	names, err := sectionNames(hpf)
	if err != nil {
		return err
	}
	var after viewMarks
	left := 0
	for i, name := range names {
		raw, err := readFile(files, name)
		if err != nil {
			return err
		}
		root, err := parseTree(raw)
		if err != nil {
			return err
		}
		c := &changer{raw: raw, list: list, res: &ChangeResult{}}
		if err := c.section(root, "s"+strconv.Itoa(i)); err != nil {
			return err
		}
		after.add(c)
		after.shapes += countShapes(root)
		root.walk(func(n *node) bool {
			for _, a := range changeRefs {
				if n.get(a) != "" {
					left++
				}
			}
			return true
		})
	}
	if left+len(list.entries) > 0 && opt.Action != KeepChanges && opt.Author == "" && len(opt.Locs) == 0 {
		return fmt.Errorf("%d marks and %d entries of tracked changes are left", left, len(list.entries))
	}
	view := model.ViewMarkup
	switch opt.Action {
	case AcceptChanges:
		view = model.ViewAccepted
	case RejectChanges:
		view = model.ViewOriginal
	}
	a, abox, was, err := viewText(orig, view, before)
	if err != nil {
		return err
	}
	b, bbox, n, err := viewText(zr, view, after)
	if err != nil {
		return err
	}
	res.Left, res.Texts, res.Shapes = n, was-n, before.shapes-after.shapes
	for i := 0; i < len(a) || i < len(b); i++ {
		switch {
		case i >= len(b):
			return fmt.Errorf("%s: its text is missing", a[i].loc)
		case i >= len(a):
			return fmt.Errorf("%s: text that should not be there", b[i].loc)
		case a[i].text != b[i].text:
			return fmt.Errorf("%s: the text differs from the %s view of the original", a[i].loc, view)
		}
	}
	if abox != bbox {
		return fmt.Errorf("the text of the text boxes differs from the %s view of the original", view)
	}
	return nil
}

type viewLine struct{ loc, text string }

// viewText returns the paragraphs of a package in a view, without those of
// the tables taken out, the text of its text boxes, and the number of
// tracked changes. The boxes come as one text without line breaks,
// as the boxes of joined paragraphs move into one.
func viewText(zr *zip.Reader, v model.View, m viewMarks) ([]viewLine, string, int, error) {
	d, err := hwpx.Parse(zr)
	if err != nil {
		return nil, "", 0, err
	}
	var out []viewLine
	var boxes strings.Builder
	for _, b := range d.InView(v).Blocks {
		if b.Kind == model.KindBox {
			text := b.Text
			if b.Stored != nil {
				var sp model.Spans
				sp.Append(b.Stored)
				text = sp.Text(v)
			}
			boxes.WriteString(strings.ReplaceAll(text, "\n", ""))
			continue
		}
		if !slices.ContainsFunc(m.tables, func(t string) bool { return within(b.Loc, t) }) {
			out = append(out, viewLine{b.Loc, b.Text})
		}
	}
	return out, boxes.String(), d.Summary.TrackChanges, nil
}
