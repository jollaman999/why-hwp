package model

import (
	"fmt"
	"strings"
)

// View selects how tracked changes are shown.
type View string

const (
	// ViewAccepted shows the document with every change accepted:
	// inserted text is kept and deleted text is left out. Apart from line
	// breaks and spacing this is what Hancom Office writes when it saves
	// such a document as text.
	ViewAccepted View = "accepted"
	// ViewOriginal shows the document with every change rejected:
	// deleted text is kept and inserted text is left out.
	ViewOriginal View = "original"
	// ViewMarkup shows both, inserted text as [+text+] and deleted text
	// as [-text-]. A changed paragraph break is shown as "\n" inside the
	// marks.
	ViewMarkup View = "markup"
)

// Views lists every view, default first.
var Views = []View{ViewAccepted, ViewOriginal, ViewMarkup}

// ParseView checks a view name.
func ParseView(s string) (View, error) {
	for _, v := range Views {
		if string(v) == s {
			return v, nil
		}
	}
	return "", fmt.Errorf("unknown view %q (want accepted, original or markup)", s)
}

// Change tells whether text is part of a tracked insertion, a tracked
// deletion, or both (inserted by one change and deleted by a later one).
type Change uint8

const (
	Inserted Change = 1 << iota
	Deleted
)

// hides reports whether v leaves out text with change c.
func (v View) hides(c Change) bool {
	switch v {
	case ViewAccepted:
		return c&Deleted != 0
	case ViewOriginal:
		return c&Inserted != 0
	}
	return false
}

// Span is a run of text with one change.
type Span struct {
	Text   string
	Change Change
}

// Spans is text split by change.
type Spans []Span

// Add appends text with change c, joining it to the last span when that
// has the same change.
func (s *Spans) Add(text string, c Change) {
	if text == "" {
		return
	}
	if n := len(*s); n > 0 && (*s)[n-1].Change == c {
		(*s)[n-1].Text += text
		return
	}
	*s = append(*s, Span{text, c})
}

// Append adds every span of t.
func (s *Spans) Append(t Spans) {
	for _, sp := range t {
		s.Add(sp.Text, sp.Change)
	}
}

// Len is the length of all spans in bytes.
func (s Spans) Len() int {
	n := 0
	for _, sp := range s {
		n += len(sp.Text)
	}
	return n
}

// Changed reports whether any span is part of a tracked change.
func (s Spans) Changed() bool {
	for _, sp := range s {
		if sp.Change != 0 {
			return true
		}
	}
	return false
}

// Lines collects the text of a paragraph list in an object, one line per
// paragraph. The paragraphs of a text box inside the list come before the
// paragraph that holds it, each on a line of its own, so the lines are in the
// order in which the paragraphs end. The hwpx and the hwp reader both use it.
type Lines struct {
	Text    Spans
	Count   int
	HasText bool // a line has text; a text box without any is left out
	Nested  bool // a text box is inside another

	brk   Change // change of the line break to add before the next line
	cover Change // change that covers all of the last line
}

// Add adds the line of a paragraph whose break has the change brk.
func (l *Lines) Add(line Spans, brk Change) {
	if l.Count > 0 {
		l.Text.Add("\n", l.brk)
	}
	l.Text.Append(line)
	l.Count++
	l.HasText = l.HasText || line.Len() > 0
	l.brk, l.cover = brk, line.cover()
}

// Break adds c to the change of the last line break.
func (l *Lines) Break(c Change) { l.brk |= c }

// Box adds the paragraphs that add puts in, those of a text box with the
// change c inside the paragraph whose line comes next. A changed break before
// them joins the paragraph before to that one and not to the text box, so it
// is left as a line break unless the change takes the whole line.
func (l *Lines) Box(c Change, add func() error) error {
	brk, n := l.brk, l.Count
	l.brk &= l.cover
	err := add()
	if l.Count == n {
		l.brk = brk
		return err
	}
	l.Nested = true
	l.brk = c
	return err
}

// cover returns the change that covers all of s.
func (s Spans) cover() Change {
	c := Inserted | Deleted
	for _, sp := range s {
		c &= sp.Change
	}
	return c
}

// Text returns the spans as shown in view v.
func (s Spans) Text(v View) string {
	var b strings.Builder
	for _, sp := range s {
		switch {
		case v == ViewMarkup:
			b.WriteString(markup(sp))
		case !v.hides(sp.Change):
			b.WriteString(sp.Text)
		}
	}
	return b.String()
}

func markup(sp Span) string {
	switch sp.Change {
	case Inserted:
		return "[+" + sp.Text + "+]"
	case Deleted:
		return "[-" + sp.Text + "-]"
	case Inserted | Deleted:
		return "[-[+" + sp.Text + "+]-]"
	}
	return sp.Text
}

// spans returns b's text split by change.
func (b Block) spans() Spans {
	if b.Spans != nil {
		return b.Spans
	}
	if b.Text == "" {
		return nil
	}
	return Spans{{b.Text, 0}}
}

// InView returns a copy of d showing view v. For a reader without views it
// returns d unchanged.
//
// In the markup view every block stays. In the accepted and original
// views a paragraph whose break the view leaves out is joined to the next
// paragraph of the same section or the same table cell, as the editor
// would show it. The joined text keeps the location of the first of those
// paragraphs that the view still has, so a paragraph that only exists in
// the other view (all of it, break included, inside an insertion or
// deletion) gives up its block and no location is reused for a different
// paragraph.
func (d *Document) InView(v View) *Document {
	if !d.Tracked {
		return d
	}
	out := *d
	out.Summary.View = v
	out.Blocks = make([]Block, 0, len(d.Blocks))
	bs := d.Blocks
	joined := make([]*string, len(bs)) // text of a block that took in other paragraphs
	gone := make([]bool, len(bs))      // paragraph joined into another block
	seen := make([]bool, len(bs))
	for i := range bs {
		if v == ViewMarkup || seen[i] || !bs[i].isPara() || !v.hides(bs[i].Break) {
			continue
		}
		members := []int{i}
		for j := i; v.hides(bs[j].Break); {
			k := nextPara(bs, j)
			if k < 0 {
				break
			}
			members = append(members, k)
			j = k
		}
		var text strings.Builder
		keep := members[len(members)-1]
		for _, m := range members {
			text.WriteString(bs[m].spans().Text(v))
		}
		for _, m := range members {
			if !v.hides(bs[m].Whole) {
				keep = m
				break
			}
		}
		for _, m := range members {
			seen[m] = true
			gone[m] = m != keep
		}
		t := text.String()
		joined[keep] = &t
	}
	for i, b := range bs {
		switch {
		case gone[i]:
		case joined[i] != nil:
			out.Blocks = append(out.Blocks, Block{Loc: b.Loc, Kind: b.Kind, Text: *joined[i]})
		default:
			out.Blocks = append(out.Blocks, b.render(v))
		}
	}
	out.Summary.OwnerMarks = FindOwnerMarks(out.Blocks)
	return &out
}

// isPara reports whether b is one paragraph: a top-level paragraph, a
// cell with one paragraph or one paragraph of a cell.
func (b Block) isPara() bool {
	return b.Kind == KindPara || b.Kind == KindCell
}

// render returns b alone in view v.
func (b Block) render(v View) Block {
	sp := b.spans()
	if v == ViewMarkup && b.isPara() && b.Break != 0 {
		sp = append(Spans(nil), sp...)
		sp.Add("\n", b.Break)
	}
	return Block{Loc: b.Loc, Kind: b.Kind, Text: sp.Text(v), Stored: b.Stored}
}

// nextPara returns the index of the paragraph after bs[i] in the same
// section or the same cell, or -1.
func nextPara(bs []Block, i int) int {
	list := paraList(bs[i])
	for k := i + 1; k < len(bs); k++ {
		if !strings.HasPrefix(bs[k].Loc, list+"/") {
			return -1
		}
		if bs[k].Kind == bs[i].Kind && paraList(bs[k]) == list {
			return k
		}
	}
	return -1
}

// paraList names the paragraph list b is in: the section of a top-level
// paragraph, the cell of a cell paragraph. A cell with one paragraph is a
// list of its own.
func paraList(b Block) string {
	if b.Kind == KindPara {
		return section(b.Loc)
	}
	if i := strings.LastIndexByte(b.Loc, '/'); i >= 0 && isParaPart(b.Loc[i+1:]) {
		return b.Loc[:i]
	}
	return b.Loc
}

// isParaPart reports whether part is a paragraph step of a location, "p"
// and a number.
func isParaPart(part string) bool {
	if len(part) < 2 || part[0] != 'p' {
		return false
	}
	for _, c := range part[1:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func section(loc string) string {
	if i := strings.IndexByte(loc, '/'); i >= 0 {
		return loc[:i]
	}
	return loc
}
