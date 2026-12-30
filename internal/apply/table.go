package apply

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// rowLocRe matches a table row loc: the loc of a table, nested ones
// included, and a row number.
var rowLocRe = regexp.MustCompile(`^(s(\d+)/p\d+(?:/t\d+/r\d+/c\d+/p\d+)*/t\d+)/r(\d+)$`)

// rowToken stands for the rowAddr of a new row until render knows how many
// rows the other insert_row ops of the table add before it.
const rowToken = "\x00row\x00"

// rowInsert is what one insert_row op adds to a table.
type rowInsert struct {
	at     int      // input row the new rows go in front of, the number of rows for the end
	above  bool     // added above row at, not below the row before it
	rows   []string // hp:tr XML, rowToken in place of the rowAddr
	height int      // height of one new row
}

// insertRow adds rows below a table row, as Hancom Office does with
// "insert row below": each new row copies the cells that end at that row,
// with their properties and one empty paragraph, and a cell that spans
// past it grows by the new rows instead. Above a row it copies the cells
// that start there, and a cell that reaches into the row from further up
// grows. The row itself is not a tracked change (Hancom Office does not
// record one either); text given in rows is inserted into the new cells as
// tracked text.
func (ed *editor) insertRow(o *Op) error {
	if err := notInBox(o.Loc, "add table rows"); err != nil {
		return err
	}
	m := rowLocRe.FindStringSubmatch(o.Loc)
	if m == nil {
		return fmt.Errorf("bad loc %q (want a table row, e.g. s0/p3/t0/r1)", o.Loc)
	}
	si := atoi([]byte(m[2]))
	if si >= len(ed.secs) {
		return fmt.Errorf("loc %q: no section %d", o.Loc, si)
	}
	s := ed.secs[si]
	tb := s.tables[m[1]]
	if tb == nil {
		return fmt.Errorf("loc %q: no table %s (see 'why-hwp info')", o.Loc, m[1])
	}
	if err := tb.check(); err != nil {
		return fmt.Errorf("table %s: %w", tb.loc, err)
	}
	base := atoi([]byte(m[3]))
	if base >= len(tb.rowEnd) {
		return fmt.Errorf("table %s has %d rows (r0 to r%d)", tb.loc, len(tb.rowEnd), len(tb.rowEnd)-1)
	}
	above := o.Where == whereAbove
	// The cells of the new row: those that end at the base row or, above it,
	// start there.
	var tmpl []*tcell
	for _, c := range tb.cells {
		if above && c.row == base || !above && c.row <= base && c.row+c.rowSpan-1 == base {
			tmpl = append(tmpl, c)
		}
	}
	if len(tmpl) == 0 && above {
		return fmt.Errorf("%s: every cell of the row starts further up; insert above the first row of the merged cells", o.Loc)
	}
	if len(tmpl) == 0 {
		return fmt.Errorf("%s: every cell of the row spans further down; insert after the last row of the merged cells", o.Loc)
	}
	sort.Slice(tmpl, func(i, j int) bool { return tmpl[i].col < tmpl[j].col })
	n := o.Count
	if len(o.Rows) > 0 {
		n = len(o.Rows)
	}
	for i, r := range o.Rows {
		if len(r) != len(tmpl) {
			var cols []string
			for _, c := range tmpl {
				cols = append(cols, "c"+strconv.Itoa(c.col))
			}
			side := "after"
			if above {
				side = "above"
			}
			return fmt.Errorf("rows[%d] has %d texts; a new row %s %s has %d cells (%s)", i, len(r), side, o.Loc, len(tmpl), strings.Join(cols, " "))
		}
	}
	h := rowHeight(tb, base, tmpl)
	ins := rowInsert{at: base + 1, height: h}
	if above {
		ins.at, ins.above = base, true
	}
	pfx := s.pfx
	for i := 0; i < n; i++ {
		var b strings.Builder
		b.WriteString("<" + pfx + ":tr>")
		for k, c := range tmpl {
			text := ""
			if len(o.Rows) > 0 {
				text = o.Rows[i][k]
			}
			x, err := ed.newCell(s, c, h, text)
			if err != nil {
				return fmt.Errorf("%s: %w", o.Loc, err)
			}
			b.WriteString(x)
		}
		b.WriteString("</" + pfx + ":tr>")
		ins.rows = append(ins.rows, b.String())
	}
	// The paragraph that holds the table has a cached line as tall as the
	// table: drop it so Hancom Office lays the line out again.
	e, err := ed.edit(tb.anchor)
	if err != nil {
		return err
	}
	e.dirty = true
	if ed.rows == nil {
		ed.rows = map[*table][]rowInsert{}
	}
	ed.rows[tb] = append(ed.rows[tb], ins)
	ed.nRows += n
	return nil
}

// check refuses a table whose rows apply cannot line up with its cells.
func (tb *table) check() error {
	rows := 0
	for _, c := range tb.cells {
		if c.addr[0] < 0 || c.subTagEnd < 0 || c.subEnd == 0 {
			return fmt.Errorf("cell r%d/c%d lacks hp:cellAddr or hp:subList", c.row, c.col)
		}
		rows = max(rows, c.row+c.rowSpan)
	}
	if rows != len(tb.rowEnd) {
		return fmt.Errorf("its cells span %d rows but it has %d hp:tr elements", rows, len(tb.rowEnd))
	}
	return nil
}

// rowHeight is the height a new row next to row base gets: the smallest
// height of a cell of that row that spans no other row, else that of the
// first cell the new row copies divided by its span.
func rowHeight(tb *table, base int, tmpl []*tcell) int {
	h := -1
	for _, c := range tb.cells {
		if c.row == base && c.rowSpan == 1 && c.size[0] >= 0 && (h < 0 || c.height < h) {
			h = c.height
		}
	}
	if h < 0 {
		h = tmpl[0].height / tmpl[0].rowSpan
	}
	return h
}

// newCell returns a copy of cell c for a new row: its start tag, the start
// tag of its sub-list and everything after the sub-list unchanged except
// the row address, a row span of 1 and height h, and one paragraph with
// the shapes of the first paragraph of c holding text.
func (ed *editor) newCell(s *section, c *tcell, h int, text string) (string, error) {
	raw := s.raw
	pfx := s.pfx
	pp, st, cp := "0", "0", "0"
	if len(c.cont.paras) > 0 {
		pp, st, cp = shapes(c.cont.paras[0], charFirstText)
	}
	body := fmt.Sprintf(`<%s:run charPrIDRef="%s"/>`, pfx, escAttr(cp))
	if text != "" {
		body = fmt.Sprintf(`<%s:run charPrIDRef="%s"><%s:t>%s</%s:t></%s:run>`, pfx, escAttr(cp), pfx, ed.insertText(pfx, text, false), pfx, pfx)
	}
	var b strings.Builder
	b.Write(raw[c.start:c.subTagEnd])
	b.WriteString(paraOpen(pfx, pp, st) + body + "</" + pfx + ":p>")
	b.Write(raw[c.subClose:c.subEnd])
	// The tags after the sub-list, with the address, span and size set.
	tags := []struct {
		span  [2]int
		attrs [][2]string
	}{
		{c.addr, [][2]string{{"rowAddr", rowToken}}},
		{c.span, [][2]string{{"rowSpan", "1"}}},
		{c.size, [][2]string{{"height", strconv.Itoa(h)}}},
	}
	sort.Slice(tags, func(i, j int) bool { return tags[i].span[0] < tags[j].span[0] })
	at := c.subEnd
	for _, t := range tags {
		if t.span[0] < 0 {
			continue
		}
		if t.span[0] < at {
			return "", fmt.Errorf("cell r%d/c%d: unexpected layout", c.row, c.col)
		}
		b.Write(raw[at:t.span[0]])
		tag := string(raw[t.span[0]:t.span[1]])
		for _, a := range t.attrs {
			tag = setAttr(tag, a[0], a[1])
		}
		b.WriteString(tag)
		at = t.span[1]
	}
	b.Write(raw[at:c.end])
	return b.String(), nil
}

// attrPattern returns the expression that finds attribute name in a start tag.
// setAttr runs on every cell below a new row, so each is compiled once.
func attrPattern(name string) *regexp.Regexp {
	if re, ok := attrPatterns.Load(name); ok {
		return re.(*regexp.Regexp)
	}
	re := regexp.MustCompile(`(\s` + regexp.QuoteMeta(name) + `\s*=\s*")[^"]*(")`)
	attrPatterns.Store(name, re)
	return re
}

var attrPatterns sync.Map // attribute name -> *regexp.Regexp

// setAttr sets attribute name of a start tag to value, adding it when the
// tag lacks it.
func setAttr(tag, name, value string) string {
	re := attrPattern(name)
	if re.MatchString(tag) {
		return re.ReplaceAllString(tag, "${1}"+strings.ReplaceAll(value, "$", "$$")+"${2}")
	}
	end := len(tag) - 1
	if strings.HasSuffix(tag, "/>") {
		end = len(tag) - 2
	}
	return tag[:end] + " " + name + `="` + value + `"` + tag[end:]
}

// tablePatches returns the patches for the rows added to tb: the new hp:tr
// elements between the rows, the row addresses of the rows that move
// down, the spans of cells that grow, and the row count and height of the
// table.
func (ed *editor) tablePatches(tb *table) []patch {
	ins := ed.rows[tb]
	// added(r) is the number of rows added in front of input row r or
	// further up.
	added := func(r int) int {
		n := 0
		for _, x := range ins {
			if x.at <= r {
				n += len(x.rows)
			}
		}
		return n
	}
	var ps []patch
	add := func(pos, end int, data string) {
		ps = append(ps, patch{pos: pos, end: end, order: orderInside, data: data})
	}
	raw := tb.anchor.sec.raw
	total, grow := 0, 0
	for _, x := range ins {
		total += len(x.rows)
		grow += len(x.rows) * x.height
	}
	for _, c := range tb.cells {
		if d := added(c.row); d > 0 {
			add(c.addr[0], c.addr[1], setAttr(string(raw[c.addr[0]:c.addr[1]]), "rowAddr", strconv.Itoa(c.row+d)))
		}
		if ext := added(c.row+c.rowSpan-1) - added(c.row); ext > 0 {
			// A cell spanning rows has an hp:cellSpan.
			add(c.span[0], c.span[1], setAttr(string(raw[c.span[0]:c.span[1]]), "rowSpan", strconv.Itoa(c.rowSpan+ext)))
		}
	}
	// The new rows between two input rows in op order, those below the upper
	// one before those above the lower one.
	byPlace := map[int][]string{}
	var places []int
	for _, above := range []bool{false, true} {
		for _, x := range ins {
			if x.above != above {
				continue
			}
			if _, ok := byPlace[x.at]; !ok {
				places = append(places, x.at)
			}
			byPlace[x.at] = append(byPlace[x.at], x.rows...)
		}
	}
	for _, at := range places {
		addr, pos := 0, tb.top
		if at > 0 {
			addr, pos = at+added(at-1), tb.rowEnd[at-1]
		}
		var b strings.Builder
		for _, r := range byPlace[at] {
			b.WriteString(strings.ReplaceAll(r, rowToken, strconv.Itoa(addr)))
			addr++
		}
		add(pos, pos, b.String())
	}
	tag := string(raw[tb.start:tb.tagEnd])
	tag = setAttr(tag, "rowCnt", strconv.Itoa(len(tb.rowEnd)+total))
	add(tb.start, tb.tagEnd, tag)
	if tb.sz[0] >= 0 {
		sz := string(raw[tb.sz[0]:tb.sz[1]])
		if h, err := strconv.Atoi(tagAttr(sz, "height")); err == nil {
			add(tb.sz[0], tb.sz[1], setAttr(sz, "height", strconv.Itoa(h+grow)))
		}
	}
	return ps
}
