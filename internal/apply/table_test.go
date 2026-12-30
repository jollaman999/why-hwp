package apply

import (
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/jollaman999/why-hwp/internal/model"
)

// tableRows returns the row count the reader gives the table at loc.
func tableRows(t *testing.T, data []byte, loc string) int {
	t.Helper()
	for _, tb := range parse(t, data).Summary.Tables {
		if tb.Loc == loc {
			return tb.Rows
		}
	}
	t.Fatalf("no table %s", loc)
	return 0
}

// cellTags lists "rRcC span=RS" for every cell of the first table in the
// section, in document order.
func cellTags(t *testing.T, data []byte) []string {
	t.Helper()
	raw := part(t, data, "Contents/section0.xml")
	s, err := indexSection(0, "Contents/section0.xml", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range s.tblSeq[0].cells {
		out = append(out, "r"+strconv.Itoa(c.row)+"c"+strconv.Itoa(c.col)+" span="+strconv.Itoa(c.rowSpan))
	}
	return out
}

// The sample's table is 3x3. Rows go after the base row, later rows move
// down, the new cells copy the base row's cells and hold the given text
// as tracked insertions; the rows themselves are not tracked.
func TestInsertRow(t *testing.T) {
	src := readSample(t)
	res := applyOps(t, src, true,
		Op{Op: "insert_row", Loc: "s0/p4/t0/r1", Rows: [][]string{{"새 항목", "새 내용", "(C)"}, {"둘째", "", "(D)"}}},
		Op{Op: "insert_row", Loc: "s0/p4/t0/r2", Count: 1},
		Op{Op: "set_text", Loc: "s0/p4/t0/r2/c1", Text: str("바뀐 기능")},
	)
	if res.Rows != 3 {
		t.Errorf("Rows = %d, want 3", res.Rows)
	}
	if n := tableRows(t, res.Data, "s0/p4/t0"); n != 6 {
		t.Errorf("rows = %d, want 6", n)
	}
	got := texts(t, res.Data)
	for loc, want := range map[string]string{
		"s0/p4/t0/r1/c2": "(A)",
		"s0/p4/t0/r2/c0": "새 항목",
		"s0/p4/t0/r2/c2": "(C)",
		"s0/p4/t0/r3/c0": "둘째",
		"s0/p4/t0/r3/c1": "",
		"s0/p4/t0/r4/c0": "시제품 개발",
		"s0/p4/t0/r4/c1": "바뀐 기능",
		"s0/p4/t0/r5/c2": "",
	} {
		if v, ok := got[loc]; !ok || v != want {
			t.Errorf("%s = %q (present %v), want %q", loc, v, ok, want)
		}
	}
	// Rejecting every change leaves the rows, empty, as in Hancom Office.
	orig := viewTexts(t, res.Data, model.ViewOriginal)
	if orig["s0/p4/t0/r2/c0"] != "" || orig["s0/p4/t0/r4/c1"] != "핵심 기능 구현" {
		t.Errorf("original view: r2/c0 %q r4/c1 %q", orig["s0/p4/t0/r2/c0"], orig["s0/p4/t0/r4/c1"])
	}
	sec := part(t, res.Data, "Contents/section0.xml")
	if n := strings.Count(sec, `<hp:tr>`); n != 6 {
		t.Errorf("%d hp:tr, want 6", n)
	}
	// The empty new row is what Hancom Office writes: one empty run with
	// the character shape of the base cell's paragraph.
	if !regexp.MustCompile(`<hp:p id="0" paraPrIDRef="0" styleIDRef="0"[^>]*><hp:run charPrIDRef="0"/></hp:p></hp:subList><hp:cellAddr colAddr="0" rowAddr="5"/>`).MatchString(sec) {
		t.Errorf("empty new cell not in Hancom Office form:\n%s", sec)
	}
	if !strings.Contains(sec, `rowCnt="6"`) {
		t.Errorf("rowCnt not updated")
	}
	// The table's anchor paragraph lost its cached line layout, which has
	// the table's old height.
	if a := paraXML(t, src, "s0/p4"); !strings.Contains(a[strings.LastIndex(a, "</hp:tbl>"):], "linesegarray") {
		t.Fatal("sample anchor has no line layout")
	}
	if a := paraXML(t, res.Data, "s0/p4"); strings.Contains(a[strings.LastIndex(a, "</hp:tbl>"):], "linesegarray") {
		t.Errorf("anchor kept its line layout")
	}

	plain := applyOps(t, src, false, Op{Op: "insert_row", Loc: "s0/p4/t0/r0", Rows: [][]string{{"a", "b", "c"}}})
	if sec := part(t, plain.Data, "Contents/section0.xml"); strings.Contains(sec, "insertBegin") {
		t.Errorf("untracked insert_row has insertion marks")
	}
	if got := texts(t, plain.Data); got["s0/p4/t0/r1/c1"] != "b" || got["s0/p4/t0/r2/c0"] != "요구사항 정리" {
		t.Errorf("untracked: r1/c1 %q r2/c0 %q", got["s0/p4/t0/r1/c1"], got["s0/p4/t0/r2/c0"])
	}
}

// mergedDoc makes cell r1/c0 of the sample's table span rows 1 and 2.
func mergedDoc(t *testing.T) []byte {
	t.Helper()
	src := readSample(t)
	raw := part(t, src, "Contents/section0.xml")
	// The sample's cells hold no tables, so a cell runs from the last
	// <hp:tc before its address to the next </hp:tc>.
	cell := func(addr string) []int {
		i := strings.Index(raw, addr)
		if i < 0 {
			t.Fatalf("no %s", addr)
		}
		return []int{strings.LastIndex(raw[:i], "<hp:tc "), i + strings.Index(raw[i:], "</hp:tc>") + len("</hp:tc>")}
	}
	r1c0 := cell(`<hp:cellAddr colAddr="0" rowAddr="1"/>`)
	r2c0 := cell(`<hp:cellAddr colAddr="0" rowAddr="2"/>`)
	merged := strings.Replace(raw[r1c0[0]:r1c0[1]], `rowSpan="1"`, `rowSpan="2"`, 1)
	return withSection(t, src, raw[:r1c0[0]]+merged+raw[r1c0[1]:r2c0[0]]+raw[r2c0[1]:])
}

// Rows added inside merged cells make them taller and get cells only for
// the other columns; rows added after the last row of merged cells get a
// full row, as Hancom Office does.
func TestInsertRowMerged(t *testing.T) {
	src := mergedDoc(t)
	if got := strings.Join(cellTags(t, src), " "); got != "r0c0 span=1 r0c1 span=1 r0c2 span=1 r1c0 span=2 r1c1 span=1 r1c2 span=1 r2c1 span=1 r2c2 span=1" {
		t.Fatalf("merged doc: %s", got)
	}
	inside := applyOps(t, src, true, Op{Op: "insert_row", Loc: "s0/p4/t0/r1", Rows: [][]string{{"x", "y"}}})
	if got, want := strings.Join(cellTags(t, inside.Data), " "), "r0c0 span=1 r0c1 span=1 r0c2 span=1 r1c0 span=3 r1c1 span=1 r1c2 span=1 r2c1 span=1 r2c2 span=1 r3c1 span=1 r3c2 span=1"; got != want {
		t.Errorf("inside:\n got %s\nwant %s", got, want)
	}
	if got := texts(t, inside.Data); got["s0/p4/t0/r2/c1"] != "x" || got["s0/p4/t0/r3/c1"] != "핵심 기능 구현" {
		t.Errorf("inside: r2/c1 %q r3/c1 %q", got["s0/p4/t0/r2/c1"], got["s0/p4/t0/r3/c1"])
	}
	after := applyOps(t, src, true, Op{Op: "insert_row", Loc: "s0/p4/t0/r2", Count: 1})
	if got, want := strings.Join(cellTags(t, after.Data), " "), "r0c0 span=1 r0c1 span=1 r0c2 span=1 r1c0 span=2 r1c1 span=1 r1c2 span=1 r2c1 span=1 r2c2 span=1 r3c0 span=1 r3c1 span=1 r3c2 span=1"; got != want {
		t.Errorf("after:\n got %s\nwant %s", got, want)
	}
	// Both in one spec: the input's numbering for both, the merged cell
	// grows by the row inside it only.
	both := applyOps(t, src, false,
		Op{Op: "insert_row", Loc: "s0/p4/t0/r2", Count: 1},
		Op{Op: "insert_row", Loc: "s0/p4/t0/r1", Count: 1},
	)
	if got, want := strings.Join(cellTags(t, both.Data), " "), "r0c0 span=1 r0c1 span=1 r0c2 span=1 r1c0 span=3 r1c1 span=1 r1c2 span=1 r2c1 span=1 r2c2 span=1 r3c1 span=1 r3c2 span=1 r4c0 span=1 r4c1 span=1 r4c2 span=1"; got != want {
		t.Errorf("both:\n got %s\nwant %s", got, want)
	}
	if n := tableRows(t, both.Data, "s0/p4/t0"); n != 5 {
		t.Errorf("both: rows = %d, want 5", n)
	}
}

// checkGrid checks that the first table of the section is whole: rowCnt is
// the number of hp:tr, each cell is in the hp:tr its address names and every
// slot of the grid belongs to one cell. It returns the height of the table.
func checkGrid(t *testing.T, name string, data []byte, cols int) int {
	t.Helper()
	raw := part(t, data, "Contents/section0.xml")
	s, err := indexSection(0, "Contents/section0.xml", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	tb := s.tblSeq[0]
	if got := tagAttr(raw[tb.start:tb.tagEnd], "rowCnt"); got != strconv.Itoa(len(tb.rowEnd)) {
		t.Errorf("%s: rowCnt %s, %d rows", name, got, len(tb.rowEnd))
	}
	slots := map[[2]int]int{}
	for _, c := range tb.cells {
		if tr := sort.Search(len(tb.rowEnd), func(i int) bool { return c.start < tb.rowEnd[i] }); tr != c.row {
			t.Errorf("%s: cell r%d/c%d is in hp:tr %d", name, c.row, c.col, tr)
		}
		for r := c.row; r < c.row+c.rowSpan; r++ {
			for k := c.col; k < c.col+c.colSpan; k++ {
				slots[[2]int{r, k}]++
			}
		}
	}
	for r := range len(tb.rowEnd) {
		for k := range cols {
			if n := slots[[2]int{r, k}]; n != 1 {
				t.Errorf("%s: slot r%d/c%d has %d cells", name, r, k, n)
			}
		}
	}
	if len(slots) != cols*len(tb.rowEnd) {
		t.Errorf("%s: %d slots for %dx%d", name, len(slots), len(tb.rowEnd), cols)
	}
	h, err := strconv.Atoi(tagAttr(raw[tb.sz[0]:tb.sz[1]], "height"))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// Rows above a row copy the cells that start there; the first row of the
// table can have rows above it too.
func TestInsertRowAbove(t *testing.T) {
	src := readSample(t)
	height := checkGrid(t, "input", src, 3)
	column := func(data []byte) string {
		got := texts(t, data)
		var out []string
		for r := range tableRows(t, data, "s0/p4/t0") {
			out = append(out, got[fmt.Sprintf("s0/p4/t0/r%d/c0", r)])
		}
		return strings.Join(out, "|")
	}
	row := func(where string, r int, text string) Op {
		return Op{Op: "insert_row", Loc: fmt.Sprintf("s0/p4/t0/r%d", r), Where: where, Rows: [][]string{{text, "", ""}}}
	}
	for _, c := range []struct {
		ops  []Op
		want string
	}{
		{[]Op{row("above", 0, "ㄱ")}, "ㄱ|항목|요구사항 정리|시제품 개발"},
		{[]Op{row("above", 1, "ㄱ")}, "항목|ㄱ|요구사항 정리|시제품 개발"},
		{[]Op{row("below", 1, "ㄱ")}, "항목|요구사항 정리|ㄱ|시제품 개발"},
		{[]Op{row("", 1, "ㄱ")}, "항목|요구사항 정리|ㄱ|시제품 개발"},
		{[]Op{row("above", 1, "ㄱ"), row("above", 1, "ㄴ")}, "항목|ㄱ|ㄴ|요구사항 정리|시제품 개발"},
		// Between two rows, those below the upper one come first.
		{[]Op{row("above", 1, "ㄴ"), row("below", 0, "ㄱ")}, "항목|ㄱ|ㄴ|요구사항 정리|시제품 개발"},
		{[]Op{row("below", 2, "ㅁ"), row("above", 2, "ㄹ"), row("above", 0, "ㄱ"), row("below", 0, "ㄴ"), row("above", 1, "ㄷ")},
			"ㄱ|항목|ㄴ|ㄷ|요구사항 정리|ㄹ|시제품 개발|ㅁ"},
	} {
		for _, track := range []bool{false, true} {
			res := applyOps(t, src, track, c.ops...)
			if got := column(res.Data); got != c.want {
				t.Errorf("track=%v %+v: %s, want %s", track, c.ops, got, c.want)
			}
			// Every cell of the sample is 282 high.
			if got, want := checkGrid(t, c.want, res.Data, 3), height+282*len(c.ops); res.Rows != len(c.ops) || got != want {
				t.Errorf("%s: %d rows added, table height %d, want %d", c.want, res.Rows, got, want)
			}
			if track && strings.ContainsAny(strings.Join(mapValues(rejected(t, res.Data)), ""), "ㄱㄴㄷㄹㅁ") {
				t.Errorf("%s: rejecting leaves the new texts", c.want)
			}
		}
	}
}

func mapValues(m map[string]string) (out []string) {
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

// In the document whose r1/c0 spans r1 and r2: above r2 the merged cell
// grows, above r1 it moves down.
func TestInsertRowAboveMerged(t *testing.T) {
	src := mergedDoc(t)
	above := func(r int, texts ...string) Op {
		return Op{Op: "insert_row", Loc: fmt.Sprintf("s0/p4/t0/r%d", r), Where: "above", Rows: [][]string{texts}}
	}
	for _, c := range []struct {
		name string
		ops  []Op
		want string
	}{
		{"above r2", []Op{above(2, "x", "y")}, "r0c0 span=1 r0c1 span=1 r0c2 span=1 r1c0 span=3 r1c1 span=1 r1c2 span=1 r2c1 span=1 r2c2 span=1 r3c1 span=1 r3c2 span=1"},
		{"above r1", []Op{above(1, "x", "y", "z")}, "r0c0 span=1 r0c1 span=1 r0c2 span=1 r1c0 span=1 r1c1 span=1 r1c2 span=1 r2c0 span=2 r2c1 span=1 r2c2 span=1 r3c1 span=1 r3c2 span=1"},
		{"mixed", []Op{
			above(2, "x", "y"),
			{Op: "insert_row", Loc: "s0/p4/t0/r1", Count: 1},
			above(1, "x", "y", "z"),
			{Op: "insert_row", Loc: "s0/p4/t0/r2", Count: 1, Where: "below"},
		}, "r0c0 span=1 r0c1 span=1 r0c2 span=1 r1c0 span=1 r1c1 span=1 r1c2 span=1 r2c0 span=4 r2c1 span=1 r2c2 span=1 r3c1 span=1 r3c2 span=1 r4c1 span=1 r4c2 span=1 r5c1 span=1 r5c2 span=1 r6c0 span=1 r6c1 span=1 r6c2 span=1"},
	} {
		res := applyOps(t, src, true, c.ops...)
		if got := strings.Join(cellTags(t, res.Data), " "); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
		checkGrid(t, c.name, res.Data, 3)
	}
	if err := runErr(t, src, true, above(2, "x", "y", "z")); !strings.Contains(err.Error(), "a new row above s0/p4/t0/r2 has 2 cells (c1 c2)") {
		t.Errorf("wrong count: %v", err)
	}
	all := withParas(t, xp(`<hp:tbl rowCnt="2" colCnt="1"><hp:tr><hp:tc>`+xlist(xp(xt("a")))+`<hp:cellAddr colAddr="0" rowAddr="0"/><hp:cellSpan colSpan="1" rowSpan="2"/></hp:tc></hp:tr><hp:tr></hp:tr></hp:tbl>`))
	if err := runErr(t, all, true, Op{Op: "insert_row", Loc: "s0/p10/t0/r1", Where: "above", Count: 1}); !strings.Contains(err.Error(), "every cell of the row starts further up") {
		t.Errorf("row without a cell of its own: %v", err)
	}
}

// A table inside a cell is addressed by its own loc.
func TestInsertRowNested(t *testing.T) {
	res := applyOps(t, nestedDoc(t), true, Op{Op: "insert_row", Loc: "s0/p4/t0/r0/c0/p1/t0/r0", Rows: [][]string{{"아래 왼쪽", "아래 오른쪽"}}})
	got := texts(t, res.Data)
	if got["s0/p4/t0/r0/c0/p1/t0/r1/c0"] != "아래 왼쪽" || got["s0/p4/t0/r0/c0/p1/t0/r1/c1"] != "아래 오른쪽" || got["s0/p4/t0/r1/c0"] != "요구사항 정리" {
		t.Errorf("nested: %q", got)
	}
	if n := tableRows(t, res.Data, "s0/p4/t0"); n != 3 {
		t.Errorf("outer table rows = %d, want 3", n)
	}
}

func TestInsertRowErrors(t *testing.T) {
	src := readSample(t)
	for _, c := range []struct {
		op   Op
		want string
	}{
		{Op{Op: "insert_row", Loc: "s0/p4/t0", Count: 1}, "bad loc"},
		{Op{Op: "insert_row", Loc: "s0/p4/t0/r1/c0", Count: 1}, "bad loc"},
		{Op{Op: "insert_row", Loc: "s0/p3/t0/r0", Count: 1}, "no table"},
		{Op{Op: "insert_row", Loc: "s1/p4/t0/r0", Count: 1}, "no section 1"},
		{Op{Op: "insert_row", Loc: "s0/p4/t0/r3", Count: 1}, "has 3 rows"},
		{Op{Op: "insert_row", Loc: "s0/p4/t0/r1", Rows: [][]string{{"a", "b"}}}, "has 3 cells (c0 c1 c2)"},
	} {
		if err := runErr(t, src, true, c.op); !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c.op, err)
		}
	}
	// A new row's cells cannot be addressed by later ops: they are not in
	// the input.
	if err := runErr(t, src, true,
		Op{Op: "insert_row", Loc: "s0/p4/t0/r2", Count: 1},
		Op{Op: "set_text", Loc: "s0/p4/t0/r3/c0", Text: str("x")},
	); !strings.Contains(err.Error(), "not found") {
		t.Errorf("new cell loc: %v", err)
	}
}

func TestParseSpecInsertRow(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`{"ops":[{"op":"insert_row","count":1}]}`, "loc is required"},
		{`{"ops":[{"op":"insert_row","loc":"s0/p4/t0/r1"}]}`, "count or rows is required"},
		{`{"ops":[{"op":"insert_row","loc":"s0/p4/t0/r1","count":1,"rows":[["a"]]}]}`, "not both"},
		{`{"ops":[{"op":"insert_row","loc":"s0/p4/t0/r1","count":1001}]}`, "1 to 1000"},
		{`{"ops":[{"op":"insert_row","loc":"s0/p4/t0/r1","count":-1}]}`, "1 to 1000"},
		{`{"ops":[{"op":"insert_row","loc":"s0/p4/t0/r1","rows":[["a\u0001"]]}]}`, "control character"},
		{`{"ops":[{"op":"set_text","loc":"s0/p1","text":"x","count":1}]}`, "only for insert_row"},
		{`{"ops":[{"op":"insert_row","loc":"s0/p4/t0/r1","count":1,"where":"up"}]}`, `where must be above or below, not "up"`},
		{`{"ops":[{"op":"insert_row","loc":"s0/p4/t0/r1","count":1,"where":"Above"}]}`, "where must be above or below"},
		{`{"ops":[{"op":"insert_after","loc":"s0/p1","paras":[{"text":"x"}],"where":"above"}]}`, "where is only for insert_row"},
	} {
		_, err := ParseSpec(strings.NewReader(c.in))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.in, err)
		}
	}
	s, err := ParseSpec(strings.NewReader(`{"ops":[{"op":"insert_row","loc":"s0/p4/t0/r1","rows":[["a","b","c"]]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if o := s.Ops[0]; o.Op != "insert_row" || len(o.Rows) != 1 || o.Rows[0][2] != "c" {
		t.Errorf("parsed %+v", o)
	}
}

// Tables three deep, with siblings before and after the inner tables: every
// nested cell must be found under its final location and no placeholder may
// stay behind.
func TestIndexNestedCells(t *testing.T) {
	cell := func(row, col int, body string) string {
		return fmt.Sprintf(`<hp:tc><hp:subList>%s</hp:subList><hp:cellAddr colAddr="%d" rowAddr="%d"/></hp:tc>`, body, col, row)
	}
	para := func(body string) string {
		return `<hp:p paraPrIDRef="0" styleIDRef="0"><hp:run charPrIDRef="0">` + body + `</hp:run></hp:p>`
	}
	table := func(a, b, c string) string {
		return `<hp:tbl><hp:tr>` + cell(0, 0, a) + cell(0, 1, b) + `</hp:tr><hp:tr>` + cell(1, 0, c) + `</hp:tr></hp:tbl>`
	}
	text := para(`<hp:t>x</hp:t>`)
	inner := table(text, text, text)
	mid := table(text, para(inner+inner), text)
	raw := `<hs:sec xmlns:hs="s" xmlns:hp="` + nsParagraph + `" xmlns:hc="` + nsCore + `">` + para(table(para(mid), text, para(inner))) + `</hs:sec>`
	s, err := indexSection(0, "section0.xml", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	leaf := func(loc string) []string { return []string{loc + "/r0/c0", loc + "/r0/c1", loc + "/r1/c0"} }
	want := leaf("s0/p0/t0")
	want = append(want, leaf("s0/p0/t0/r0/c0/p0/t0")...)
	want = append(want, leaf("s0/p0/t0/r0/c0/p0/t0/r0/c1/p0/t0")...)
	want = append(want, leaf("s0/p0/t0/r0/c0/p0/t0/r0/c1/p0/t1")...)
	want = append(want, leaf("s0/p0/t0/r1/c0/p0/t0")...)
	var got []string
	for loc, c := range s.cells {
		if c.loc != loc {
			t.Errorf("cell %q is listed as %q", c.loc, loc)
		}
		got = append(got, loc)
	}
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("cells:\n got %q\nwant %q", got, want)
	}
}
