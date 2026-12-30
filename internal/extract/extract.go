// Package extract cuts an HWPX document down to chosen pages, using a page
// map that says which paragraphs, table rows and cell paragraphs each page
// holds.
//
// As in package apply, section XML is not re-serialized: what is kept is
// copied byte for byte, and only the elements that change are rewritten.
// What is cut goes without a tracked change. Paragraphs whose layout the
// cut changes, or whose position on the page it moves, lose their
// hp:linesegarray (cached line layout), which Hancom Office rebuilds.
// Package parts that could still hold what is cut, such as the preview and
// the document history, are emptied or left out (see cleanCut).
package extract

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jollaman999/why-hwp/internal/hwpx"
	"github.com/jollaman999/why-hwp/internal/limits"
)

// Result is the cut document and what was cut.
type Result struct {
	Data      []byte
	Pages     int // pages chosen
	Sections  int // sections kept
	Paras     int // body paragraphs kept
	Tables    int // tables cut to fewer rows
	Rows      int // table rows removed
	CellParas int // cell paragraphs removed
	// Unpaired is the number of field ends and tracked-change marks
	// removed because the other end of their pair was cut: a memo whose
	// range starts on a chosen page and ends on another loses its memo.
	Unpaired int
	// BinFiles is the number of BinData and Chart files (pictures, OLE
	// objects, charts and such) removed because nothing kept uses them, and
	// BinBytes their compressed size.
	BinFiles int
	BinBytes int64
	// Parts is the number of other parts removed because they are not known
	// to hold only what is kept, such as the document history and the
	// master pages of removed sections. The preview is not counted.
	Parts int
}

const (
	headerName = "Contents/header.xml"
	hpfName    = "Contents/content.hpf"
)

// Extract keeps of the HWPX package src only what pm puts on pages (page
// numbers from 1, as in pm). pm must be the page map of the same document.
func Extract(src []byte, pm *PageMap, pages []int) (*Result, error) {
	if err := pm.check(); err != nil {
		return nil, err
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("no pages chosen")
	}
	chosen := map[int]bool{}
	for _, n := range pages {
		if n < 1 || n > len(pm.Pages) {
			return nil, fmt.Errorf("page %d: the document has %d pages", n, len(pm.Pages))
		}
		chosen[n] = true
	}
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

	plans := make([]*plan, len(names))
	for i := range plans {
		plans[i] = &plan{keep: map[int]bool{}, ctrls: map[int][]int{}, tables: map[int]map[int][]*Item{}}
	}
	for pi := range pm.Pages {
		p := &pm.Pages[pi]
		if p.Section < 0 || p.Section >= len(names) {
			return nil, fmt.Errorf("page %d: section %d, the document has %d", p.Page, p.Section, len(names))
		}
		pl := plans[p.Section]
		for ii := range p.Items {
			it := &p.Items[ii]
			if it.Para < 0 {
				return nil, fmt.Errorf("page %d: paragraph %d", p.Page, it.Para)
			}
			if it.Kind == KindTable {
				if !containsInt(pl.ctrls[it.Para], it.Control) {
					pl.ctrls[it.Para] = append(pl.ctrls[it.Para], it.Control)
				}
			}
			if !chosen[p.Page] {
				continue
			}
			pl.keep[it.Para] = true
			if it.Kind == KindTable {
				if pl.tables[it.Para] == nil {
					pl.tables[it.Para] = map[int][]*Item{}
				}
				pl.tables[it.Para][it.Control] = append(pl.tables[it.Para][it.Control], it)
			}
		}
	}
	for _, pl := range plans {
		for _, c := range pl.ctrls {
			sort.Ints(c)
		}
	}

	res := &Result{Pages: len(chosen)}
	parts := map[string][]byte{}
	removed := map[string]bool{}
	for i, name := range names {
		pl := plans[i]
		if !sectionChosen(pm, chosen, i) {
			removed[name] = true
			continue
		}
		raw, err := readFile(files, name)
		if err != nil {
			return nil, err
		}
		out, err := cutSection(i, raw, pl, res)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		parts[name] = out
		res.Sections++
	}
	rename := map[string]string{}
	if len(removed) > 0 {
		rename = sectionRename(names, removed)
		header, err := readFile(files, headerName)
		if err != nil {
			return nil, err
		}
		if parts[headerName], err = setSecCnt(header, res.Sections); err != nil {
			return nil, fmt.Errorf("%s: %w", headerName, err)
		}
	}
	if err := cleanCut(zr, files, names, parts, removed, rename, res); err != nil {
		return nil, err
	}
	data, err := writePackage(zr, files, parts, removed, rename)
	if err != nil {
		return nil, err
	}
	// The result must still read as HWPX: this catches malformed XML.
	zr2, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("output check: %w", err)
	}
	if _, err := hwpx.Parse(zr2); err != nil {
		return nil, fmt.Errorf("output check: %w", err)
	}
	res.Data = data
	return res, nil
}

func (pm *PageMap) check() error {
	if pm == nil || len(pm.Pages) == 0 {
		return fmt.Errorf("page map: no pages")
	}
	for i, p := range pm.Pages {
		if p.Page != i+1 {
			return fmt.Errorf("page map: entry %d is page %d, want %d", i, p.Page, i+1)
		}
	}
	return nil
}

// sectionChosen reports whether a chosen page is in section sec, even one
// with no items.
func sectionChosen(pm *PageMap, chosen map[int]bool, sec int) bool {
	for _, p := range pm.Pages {
		if p.Section == sec && chosen[p.Page] {
			return true
		}
	}
	return false
}

func containsInt(s []int, v int) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// plan is what the chosen pages hold of one section.
type plan struct {
	keep   map[int]bool            // body paragraphs on a chosen page
	ctrls  map[int][]int           // control numbers of the tables of each paragraph on any page, ascending
	tables map[int]map[int][]*Item // table items on chosen pages by paragraph and control
}

// cutSection removes from one section what is not on the chosen pages.
func cutSection(sec int, raw []byte, pl *plan, res *Result) ([]byte, error) {
	root, err := parseTree(raw)
	if err != nil {
		return nil, err
	}
	var body []*node
	root.walk(func(n *node) bool {
		if n.name == "p" {
			body = append(body, n)
			return false
		}
		return true
	})
	for para := range pl.keep {
		if para >= len(body) {
			return nil, fmt.Errorf("the page map has paragraph s%d/p%d, the section has %d paragraphs", sec, para, len(body))
		}
	}
	for para := range pl.ctrls {
		if para >= len(body) {
			return nil, fmt.Errorf("the page map has paragraph s%d/p%d, the section has %d paragraphs", sec, para, len(body))
		}
	}
	shifted := false // a paragraph before this one was cut or changed
	for i, p := range body {
		loc := fmt.Sprintf("s%d/p%d", sec, i)
		if !pl.keep[i] {
			if hasSecPr(p) {
				clearPara(p)
				shifted = true
				continue
			}
			p.remove()
			shifted = true
			continue
		}
		res.Paras++
		changed := false
		tables := paraTables(p)
		ctrls := pl.ctrls[i]
		if len(ctrls) > 0 {
			if len(ctrls) != len(tables) {
				return nil, fmt.Errorf("%s: the page map has %d tables in the paragraph, the document %d", loc, len(ctrls), len(tables))
			}
			for k, t := range tables {
				items := pl.tables[i][ctrls[k]]
				if len(items) == 0 {
					t.remove()
					changed = true
					continue
				}
				c, err := cutTable(t, items, res)
				if err != nil {
					return nil, fmt.Errorf("%s/t%d: %w", loc, k, err)
				}
				changed = changed || c
			}
		}
		if changed || shifted {
			dropLineseg(p)
		}
		shifted = shifted || changed
	}
	res.Unpaired += unpair(root)
	return render(raw, root), nil
}

func hasSecPr(p *node) bool {
	for _, r := range p.children("run") {
		if r.child("secPr") != nil {
			return true
		}
	}
	return false
}

// settingCtrls are the hp:ctrl children that set up the pages of the
// section rather than add content: they stay in a cleared first paragraph.
var settingCtrls = map[string]bool{
	"colPr": true, "header": true, "footer": true, "pageNum": true,
	"pageNumCtrl": true, "pageHiding": true, "newNum": true,
}

// clearPara empties a paragraph, such as the one that holds the section
// settings: its runs keep the hp:secPr and the controls that set up the
// pages, and lose text, tables, pictures and every other control.
func clearPara(p *node) {
	for _, k := range p.kids {
		switch k.name {
		case "run":
			for _, x := range k.kids {
				if x.name == "secPr" || x.name == "ctrl" && isSettingCtrl(x) {
					continue
				}
				x.remove()
			}
		case "linesegarray":
			k.remove()
		}
	}
}

func isSettingCtrl(c *node) bool {
	if len(c.kids) == 0 {
		return false
	}
	for _, k := range c.kids {
		if !settingCtrls[k.name] {
			return false
		}
	}
	return true
}

// paraTables returns the tables of a body paragraph in document order: the
// hp:tbl elements in its runs, not those nested in cells or text boxes.
func paraTables(p *node) []*node {
	var out []*node
	for _, r := range p.children("run") {
		out = append(out, r.children("tbl")...)
	}
	return out
}

func dropLineseg(p *node) {
	for _, k := range p.children("linesegarray") {
		k.remove()
	}
}

// tcell is one hp:tc of a table being cut.
type tcell struct {
	n                 *node
	row, col, rowSpan int
	addr, span, sz    *node
	height            int
	hasHeight         bool
	margin            int   // top and bottom margins: the cell's own, or the table's
	rows              []int // the rows kept of those the cell spans
	cut               bool  // paragraphs of the cell were removed
}

// cutTable keeps the rows that items put on the chosen pages, and of a
// cell split between pages the paragraphs shown on them. It reports
// whether the table changed.
func cutTable(t *node, items []*Item, res *Result) (bool, error) {
	trs := t.children("tr")
	nRows := len(trs)
	if v, ok := t.getInt("rowCnt"); ok && v != nRows {
		return false, fmt.Errorf("rowCnt is %d but the table has %d hp:tr", v, nRows)
	}
	keepRow := make([]bool, nRows)
	for _, it := range items {
		if it.RowStart < 0 || it.RowEnd <= it.RowStart || it.RowEnd > nRows {
			return false, fmt.Errorf("the page map has rows %d to %d, the table has %d rows", it.RowStart, it.RowEnd, nRows)
		}
		for r := it.RowStart; r < it.RowEnd; r++ {
			keepRow[r] = true
		}
		for r := 0; r < it.HeaderRows && r < nRows; r++ {
			keepRow[r] = true
		}
	}
	newRow := make([]int, nRows)
	kept := 0
	for r := range keepRow {
		newRow[r] = kept
		if keepRow[r] {
			kept++
		}
	}

	tblMargin := marginOf(t.child("inMargin"))
	var cells []*tcell
	for r, tr := range trs {
		for _, tc := range tr.children("tc") {
			c := &tcell{n: tc, rowSpan: 1, addr: tc.child("cellAddr"), span: tc.child("cellSpan"), sz: tc.child("cellSz")}
			if c.addr == nil {
				return false, fmt.Errorf("row %d: a cell has no hp:cellAddr", r)
			}
			var ok bool
			if c.row, ok = c.addr.getInt("rowAddr"); !ok || c.row != r {
				return false, fmt.Errorf("row %d: a cell has rowAddr %q", r, c.addr.get("rowAddr"))
			}
			c.col, _ = c.addr.getInt("colAddr")
			if c.span != nil {
				if v, ok := c.span.getInt("rowSpan"); ok && v > 0 {
					c.rowSpan = v
				}
			}
			if c.row+c.rowSpan > nRows {
				c.rowSpan = nRows - c.row
			}
			if c.sz != nil {
				c.height, c.hasHeight = c.sz.getInt("height")
			}
			c.margin = tblMargin
			if tc.get("hasMargin") == "1" {
				c.margin = marginOf(tc.child("cellMargin"))
			}
			cells = append(cells, c)
		}
	}
	rowH, known := rowHeights(cells, nRows)

	changed := false
	moved := map[int][]*node{}
	for _, c := range cells {
		var rows []int
		for r := c.row; r < c.row+c.rowSpan; r++ {
			if keepRow[r] {
				rows = append(rows, r)
			}
		}
		c.rows = rows
		if len(rows) == 0 {
			c.n.remove()
			continue
		}
		if newRow[rows[0]] != c.row {
			c.addr.setAttr("rowAddr", strconv.Itoa(newRow[rows[0]]))
			changed = true
		}
		if rows[0] != c.row {
			moved[rows[0]] = append(moved[rows[0]], c.n)
			c.n.parent = trs[rows[0]]
			c.n.touch()
		}
		if len(rows) != c.rowSpan {
			c.span.setAttr("rowSpan", strconv.Itoa(len(rows)))
			changed = true
		}
		if cutCell(c, items, res) {
			c.cut = true
			changed = true
		}
	}
	newH, newKnown, shrunk := fitHeights(cells, rowH, known)
	for r, ns := range moved {
		tr := trs[r]
		order := append([]*node{}, tr.kids...)
		order = append(order, ns...)
		sort.SliceStable(order, func(i, j int) bool { return colOf(order[i]) < colOf(order[j]) })
		tr.order = order
		tr.touch()
	}
	removedRows := 0
	for r, tr := range trs {
		if !keepRow[r] {
			tr.remove()
			removedRows++
		}
	}
	if removedRows > 0 {
		changed = true
		res.Tables++
		res.Rows += removedRows
		t.setAttr("rowCnt", strconv.Itoa(kept))
	}
	if sz := t.child("sz"); sz != nil && (removedRows > 0 || shrunk) {
		if h, ok := sz.getInt("height"); ok {
			var all, keptRows []int
			for r := 0; r < nRows; r++ {
				all = append(all, r)
				if keepRow[r] {
					keptRows = append(keptRows, r)
				}
			}
			sumAll, ok1 := sumRows(rowH, known, all)
			sumKept, ok2 := sumRows(newH, newKnown, keptRows)
			if ok1 && ok2 {
				v := sumKept
				if sumAll > 0 && h >= sumAll {
					v = int((int64(h)*int64(sumKept) + int64(sumAll)/2) / int64(sumAll))
				}
				sz.setAttr("height", strconv.Itoa(min(v, h)))
			}
		}
	}
	return changed, nil
}

func marginOf(m *node) int {
	if m == nil {
		return 0
	}
	top, _ := m.getInt("top")
	bottom, _ := m.getInt("bottom")
	return top + bottom
}

// fitHeights sets the cell heights after rows and cell paragraphs go, and
// returns the new row heights and whether a row got lower. Hancom Office
// takes a cell height as the least height of the cell and grows it to its
// content, so a cut cell that kept its height would keep the space of the
// removed paragraphs as empty table frame. A row with a cut cell that now
// spans that row alone goes down to the largest top and bottom margins of
// the cells in it, the height Hancom gives a cell with no lines, and so do
// those cells. A merged cell that still spans more than one row does not
// lower its rows: it gets the sum of their heights, as does a merged cell
// that lost rows. A height is never raised to the margins.
func fitHeights(cells []*tcell, rowH []int, known []bool) ([]int, []bool, bool) {
	h := append([]int(nil), rowH...)
	k := append([]bool(nil), known...)
	low := map[int]int{}
	for _, c := range cells {
		if c.cut && len(c.rows) == 1 {
			low[c.rows[0]] = 0
		}
	}
	for _, c := range cells {
		if len(c.rows) != 1 {
			continue
		}
		if m, ok := low[c.rows[0]]; ok && c.margin > m {
			low[c.rows[0]] = c.margin
		}
	}
	lowered := map[int]bool{}
	for r, m := range low {
		if !k[r] || m < h[r] {
			h[r], k[r] = m, true
			lowered[r] = true
		}
	}
	for _, c := range cells {
		if len(c.rows) == 0 || c.sz == nil || !c.hasHeight {
			continue
		}
		if len(c.rows) == 1 && lowered[c.rows[0]] {
			if h[c.rows[0]] < c.height {
				c.sz.setAttr("height", strconv.Itoa(h[c.rows[0]]))
			}
			continue
		}
		spansLowered := false
		for _, r := range c.rows {
			spansLowered = spansLowered || lowered[r]
		}
		if len(c.rows) != c.rowSpan || spansLowered {
			if s, ok := sumRows(h, k, c.rows); ok {
				c.sz.setAttr("height", strconv.Itoa(s))
			}
		}
	}
	return h, k, len(lowered) > 0
}

func colOf(n *node) int {
	if a := n.child("cellAddr"); a != nil {
		if v, ok := a.getInt("colAddr"); ok {
			return v
		}
	}
	return -1
}

// rowHeights works out the height of each row from the cell sizes: that
// of a cell spanning one row, or what a merged cell has left over when the
// heights of its other rows are known.
func rowHeights(cells []*tcell, nRows int) ([]int, []bool) {
	h := make([]int, nRows)
	known := make([]bool, nRows)
	for _, c := range cells {
		if c.rowSpan == 1 && c.hasHeight && (!known[c.row] || c.height > h[c.row]) {
			h[c.row], known[c.row] = c.height, true
		}
	}
	for progress := true; progress; {
		progress = false
		for _, c := range cells {
			if c.rowSpan < 2 || !c.hasHeight {
				continue
			}
			missing, rest := -1, c.height
			for r := c.row; r < c.row+c.rowSpan; r++ {
				if known[r] {
					rest -= h[r]
					continue
				}
				if missing >= 0 {
					missing = -2
					break
				}
				missing = r
			}
			if missing >= 0 && rest >= 0 {
				h[missing], known[missing] = rest, true
				progress = true
			}
		}
	}
	return h, known
}

func sumRows(h []int, known []bool, rows []int) (int, bool) {
	s := 0
	for _, r := range rows {
		if !known[r] {
			return 0, false
		}
		s += h[r]
	}
	return s, true
}

// cutCell removes the paragraphs of a split cell that no chosen page
// shows. A cell some chosen page shows whole is kept whole. A cell the
// chosen pages show none of keeps its first paragraph emptied, as a cell
// needs a paragraph. It reports whether the cell changed.
func cutCell(c *tcell, items []*Item, res *Result) bool {
	full, shown := false, false
	var ranges [][2]int
	for _, it := range items {
		if !(c.row < it.RowEnd && c.row+c.rowSpan > it.RowStart) && !(c.row < it.HeaderRows) {
			continue
		}
		shown = true
		listed := false
		for _, cc := range it.Cells {
			if cc.Row == c.row && cc.Col == c.col {
				if !cc.Empty {
					ranges = append(ranges, [2]int{cc.ParaFirst, cc.ParaLast})
				}
				listed = true
			}
		}
		if !listed {
			full = true
		}
	}
	if full || !shown {
		return false
	}
	sub := c.n.child("subList")
	if sub == nil {
		return false
	}
	paras := sub.children("p")
	if len(paras) == 0 {
		return false
	}
	keep := make([]bool, len(paras))
	n := 0
	for i := range paras {
		for _, rg := range ranges {
			if i >= rg[0] && i <= rg[1] {
				keep[i] = true
				n++
				break
			}
		}
	}
	if n == 0 {
		clearPara(paras[0])
		for _, p := range paras[1:] {
			p.remove()
			res.CellParas++
		}
		return true
	}
	if n == len(paras) {
		return false
	}
	for i, p := range paras {
		if keep[i] {
			dropLineseg(p)
			continue
		}
		p.remove()
		res.CellParas++
	}
	return true
}

// unpair removes the field begins and ends and the tracked-change marks
// whose other end was cut, so no memo, field or change range is left open.
// The paragraph that loses one loses its line layout cache too.
func unpair(root *node) int {
	type pair struct{ begin, end *node }
	pairs := map[string]*pair{}
	get := func(key string) *pair {
		if pairs[key] == nil {
			pairs[key] = &pair{}
		}
		return pairs[key]
	}
	var keys []string
	add := func(key string) {
		if pairs[key] == nil {
			keys = append(keys, key)
		}
	}
	root.walk(func(n *node) bool {
		switch n.name {
		case "fieldBegin":
			k := "field " + n.get("id")
			add(k)
			get(k).begin = n
		case "fieldEnd":
			k := "field " + n.get("beginIDRef")
			add(k)
			get(k).end = n
		case "insertBegin", "deleteBegin":
			k := strings.TrimSuffix(n.name, "Begin") + " " + n.get("Id")
			add(k)
			get(k).begin = n
		case "insertEnd", "deleteEnd":
			k := strings.TrimSuffix(n.name, "End") + " " + n.get("Id")
			add(k)
			get(k).end = n
		}
		return true
	})
	count := 0
	for _, k := range keys {
		p := pairs[k]
		if p.begin == nil || p.end == nil {
			continue
		}
		bk, ek := p.begin.kept(), p.end.kept()
		switch {
		case bk && !ek:
			cutMark(p.begin)
			count++
		case ek && !bk:
			cutMark(p.end)
			count++
		}
	}
	return count
}

// cutMark removes n, or the hp:ctrl that holds only n.
func cutMark(n *node) {
	x := n
	if n.parent != nil && n.parent.name == "ctrl" && len(n.parent.kids) == 1 {
		x = n.parent
	}
	x.remove()
	for p := x.parent; p != nil; p = p.parent {
		if p.name == "p" {
			dropLineseg(p)
			return
		}
	}
}

func readFile(files map[string]*zip.File, name string) ([]byte, error) {
	f := files[name]
	if f == nil {
		return nil, fmt.Errorf("%s: missing", name)
	}
	rc, err := limits.Open(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	defer rc.Close()
	b, err := io.ReadAll(rc)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return b, nil
}

// sectionNames returns the section parts in spine order, the way the hwpx
// reader picks sections.
func sectionNames(hpf []byte) ([]string, error) {
	root, err := parseTree(hpf)
	if err != nil {
		return nil, err
	}
	var items []hwpx.ItemRef
	var spine []string
	root.walk(func(n *node) bool {
		switch n.name {
		case "item":
			items = append(items, hwpx.ItemRef{ID: n.get("id"), Href: n.get("href")})
		case "itemref":
			spine = append(spine, n.get("idref"))
		}
		return true
	})
	return hwpx.SectionParts(items, spine)
}

func isSection(name string) bool {
	return strings.HasPrefix(name, "Contents/section") && strings.HasSuffix(name, ".xml")
}

func sectionNum(name string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(path.Base(name), "section"), ".xml"))
	return n, err == nil
}

// sectionRename numbers the kept sections from 0 again when every section
// part is named sectionN.xml in spine order.
func sectionRename(names []string, removed map[string]bool) map[string]string {
	for i, name := range names {
		if n, ok := sectionNum(name); !ok || n != i {
			return map[string]string{}
		}
	}
	rename := map[string]string{}
	k := 0
	for _, name := range names {
		if removed[name] {
			continue
		}
		if nn := fmt.Sprintf("Contents/section%d.xml", k); nn != name {
			rename[name] = nn
		}
		k++
	}
	return rename
}

// editManifest drops the removed parts from content.hpf and points the
// renamed ones at their new part names.
func editManifest(hpf []byte, removed map[string]bool, rename map[string]string) ([]byte, error) {
	root, err := parseTree(hpf)
	if err != nil {
		return nil, err
	}
	gone := map[string]bool{}
	root.walk(func(n *node) bool {
		if n.name != "item" {
			return true
		}
		h := n.get("href")
		switch {
		case removed[h]:
			gone[n.get("id")] = true
			n.remove()
		case rename[h] != "":
			n.setAttr("href", rename[h])
		}
		return true
	})
	root.walk(func(n *node) bool {
		if n.name == "itemref" && gone[n.get("idref")] {
			n.remove()
		}
		return true
	})
	return render(hpf, root), nil
}

// setSecCnt sets the section count of header.xml.
func setSecCnt(header []byte, n int) ([]byte, error) {
	root, err := parseTree(header)
	if err != nil {
		return nil, err
	}
	if root.get("secCnt") == "" {
		return header, nil
	}
	root.setAttr("secCnt", strconv.Itoa(n))
	return render(header, root), nil
}

// writePackage builds the new zip as apply does: mimetype first and
// stored, the other entries in their original order with their original
// compression method. Unchanged entries are copied without recompressing.
func writePackage(zr *zip.Reader, files map[string]*zip.File, parts map[string][]byte, removed map[string]bool, rename map[string]string) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	put := func(f *zip.File, name string, data []byte, method uint16) error {
		fh := f.FileHeader
		fh.Name = name
		fh.Method = method
		// Keep the original MS-DOS time as is; a non-zero Modified would
		// rewrite it and add an extended timestamp field.
		fh.Extra = nil
		fh.Modified = time.Time{}
		fh.CRC32, fh.CompressedSize64, fh.UncompressedSize64 = 0, 0, 0
		fh.CompressedSize, fh.UncompressedSize = 0, 0
		w, err := zw.CreateHeader(&fh)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	copyRaw := func(f *zip.File, name string) error {
		r, err := f.OpenRaw()
		if err != nil {
			return err
		}
		fh := f.FileHeader
		fh.Name = name
		w, err := zw.CreateRaw(&fh)
		if err != nil {
			return err
		}
		_, err = io.Copy(w, r)
		return err
	}
	order := []*zip.File{files["mimetype"]}
	for _, f := range zr.File {
		if f.Name != "mimetype" {
			order = append(order, f)
		}
	}
	for _, f := range order {
		if removed[f.Name] {
			continue
		}
		name := f.Name
		if nn := rename[name]; nn != "" {
			name = nn
		}
		var err error
		switch data, edited := parts[f.Name]; {
		case f.Name == "mimetype" && f.Method != zip.Store:
			var b []byte
			if b, err = readFile(files, f.Name); err == nil {
				err = put(f, name, b, zip.Store)
			}
		case edited:
			err = put(f, name, data, f.Method)
		default:
			err = copyRaw(f, name)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name, err)
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
