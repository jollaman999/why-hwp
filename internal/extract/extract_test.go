package extract

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/jollaman999/why-hwp/internal/engine"
	"github.com/jollaman999/why-hwp/internal/hwpx"
	"github.com/jollaman999/why-hwp/internal/model"
)

const samplePath = "../../testdata/sample.hwpx"

const lineseg = `<hp:linesegarray><hp:lineseg textpos="0" vertpos="1600" vertsize="1000" textheight="1000" baseline="850" spacing="600" horzpos="0" horzsize="42520" flags="393216"/></hp:linesegarray>`

func para(content string) string {
	return `<hp:p id="0" paraPrIDRef="0" styleIDRef="0" pageBreak="0" columnBreak="0" merged="0"><hp:run charPrIDRef="0">` + content + `</hp:run>` + lineseg + `</hp:p>`
}

func textPara(text string) string { return para(`<hp:t>` + text + `</hp:t>`) }

// cell is one hp:tc of rowSpan rows, 1000 high per row, with one paragraph
// per text.
func cell(row, col, rowSpan int, texts ...string) string {
	var ps strings.Builder
	for _, x := range texts {
		ps.WriteString(textPara(x))
	}
	return fmt.Sprintf(`<hp:tc name="" header="0" hasMargin="0" protect="0" editable="0" dirty="0" borderFillIDRef="3">`+
		`<hp:subList id="" textDirection="HORIZONTAL" lineWrap="BREAK" vertAlign="CENTER" linkListIDRef="0" linkListNextIDRef="0" textWidth="0" textHeight="0" hasTextRef="0" hasNumRef="0">%s</hp:subList>`+
		`<hp:cellAddr colAddr="%d" rowAddr="%d"/><hp:cellSpan colSpan="1" rowSpan="%d"/><hp:cellSz width="20000" height="%d"/>`+
		`<hp:cellMargin left="510" right="510" top="141" bottom="141"/></hp:tc>`, ps.String(), col, row, rowSpan, 1000*rowSpan)
}

func table(id string, rows, cols int, trs ...string) string {
	return fmt.Sprintf(`<hp:tbl id="%s" zOrder="0" numberingType="TABLE" textWrap="TOP_AND_BOTTOM" textFlow="BOTH_SIDES" lock="0" dropcapstyle="None" pageBreak="CELL" repeatHeader="1" rowCnt="%d" colCnt="%d" cellSpacing="0" borderFillIDRef="3" noAdjust="0">`+
		`<hp:sz width="40000" widthRelTo="ABSOLUTE" height="%d" heightRelTo="ABSOLUTE" protect="0"/>`+
		`<hp:pos treatAsChar="0" affectLSpacing="0" flowWithText="1" allowOverlap="0" holdAnchorAndSO="0" vertRelTo="PARA" horzRelTo="COLUMN" vertAlign="TOP" horzAlign="LEFT" vertOffset="0" horzOffset="0"/>`+
		`<hp:outMargin left="283" right="283" top="283" bottom="283"/><hp:inMargin left="510" right="510" top="141" bottom="141"/>`+
		`<hp:tr>%s</hp:tr></hp:tbl><hp:t/>`, id, rows, cols, 1000*rows, strings.Join(trs, `</hp:tr><hp:tr>`))
}

func memoBegin(id, text string) string {
	return `<hp:ctrl><hp:fieldBegin id="` + id + `" type="MEMO" name="" editable="1" dirty="1" zorder="1" fieldid="623209829">` +
		`<hp:parameters cnt="1" name=""><hp:stringParam name="Author">why-hwp</hp:stringParam></hp:parameters>` +
		`<hp:subList id="" textDirection="HORIZONTAL" lineWrap="BREAK" vertAlign="TOP" linkListIDRef="0" linkListNextIDRef="0" textWidth="0" textHeight="0" hasTextRef="0" hasNumRef="0">` +
		`<hp:p id="0" paraPrIDRef="11" styleIDRef="17" pageBreak="0" columnBreak="0" merged="0"><hp:run charPrIDRef="4"><hp:t>` + text + `</hp:t></hp:run></hp:p></hp:subList></hp:fieldBegin></hp:ctrl>`
}

func memoEnd(id string) string {
	return `<hp:ctrl><hp:fieldEnd beginIDRef="` + id + `" fieldid="623209829"/></hp:ctrl>`
}

// The synthetic document. Section 0:
//
//	p0 the sample's first paragraph (section settings, "샘플 사업 계획서")
//	p1 "본문 1"
//	p2 table A, 5x2: row 0 is the header row, r1/c0 spans rows 1-3, r4/c1
//	   has three paragraphs
//	p3 "본문 3"
//	p4 table B, 1x1
//	p5 "메모 시작" with the start of a memo that ends in p6
//	p6 "메모 끝"
//
// Section 1: p0 "둘째 구역" with its own section settings, p1 "둘째 본문".
var (
	tableA = table("101", 5, 2,
		cell(0, 0, 1, "머리 A")+cell(0, 1, 1, "머리 B"),
		cell(1, 0, 3, "가 1")+cell(1, 1, 1, "나 1"),
		cell(2, 1, 1, "나 2"),
		cell(3, 1, 1, "나 3"),
		cell(4, 0, 1, "가 4")+cell(4, 1, 1, "다 0", "다 1", "다 2"),
	)
	tableB   = table("102", 1, 1, cell(0, 0, 1, "표 B"))
	section0 = []string{
		"",
		textPara("본문 1"),
		para(tableA),
		textPara("본문 3"),
		para(tableB),
		para(`<hp:t>메모 </hp:t>` + memoBegin("77", "걸친 메모") + `<hp:t>시작</hp:t>`),
		para(`<hp:t>메모</hp:t>` + memoEnd("77") + `<hp:t> 끝</hp:t>`),
	}
)

// synthPageMap is the page map of the synthetic document: table A runs over
// pages 1-3 with its header row repeated, and r4/c1 is split between pages
// 2 and 3. Table A has control number 3 (the engine counts other controls
// of the paragraph too), table B 0.
func synthPageMap() *PageMap {
	return &PageMap{Pages: []Page{
		{Page: 1, Section: 0, Items: []Item{
			{Kind: KindPara, Para: 0}, {Kind: KindPara, Para: 1},
			{Kind: KindTable, Para: 2, Control: 3, RowStart: 0, RowEnd: 2, HeaderRows: 1},
		}},
		{Page: 2, Section: 0, Items: []Item{
			{Kind: KindTable, Para: 2, Control: 3, RowStart: 2, RowEnd: 5, HeaderRows: 1,
				Cells: []Cell{{Row: 4, Col: 1, ParaFirst: 0, ParaLast: 1}}},
		}},
		{Page: 3, Section: 0, Items: []Item{
			{Kind: KindTable, Para: 2, Control: 3, RowStart: 4, RowEnd: 5, HeaderRows: 1,
				Cells: []Cell{{Row: 4, Col: 1, ParaFirst: 2, ParaLast: 2}}},
			{Kind: KindPara, Para: 3},
			{Kind: KindTable, Para: 4, Control: 0, RowStart: 0, RowEnd: 1},
			{Kind: KindPara, Para: 5, Partial: true},
		}},
		{Page: 4, Section: 0, Items: []Item{{Kind: KindPara, Para: 5, Partial: true}, {Kind: KindPara, Para: 6}}},
		{Page: 5, Section: 1, Items: []Item{{Kind: KindPara, Para: 0}, {Kind: KindOther, Para: 1}}},
	}}
}

func readZip(t *testing.T, data []byte) (*zip.Reader, map[string][]byte) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		parts[f.Name] = b
	}
	return zr, parts
}

// synthDoc builds the synthetic document from the public sample: its
// header, styles and first paragraph, with the body above.
func synthDoc(t *testing.T) []byte {
	t.Helper()
	return synthDocOf(t, section0)
}

// synthDocOf is synthDoc with body as section 0: body[0] stands for the
// sample's first paragraph, and the rest follow it.
func synthDocOf(t *testing.T, body []string) []byte {
	t.Helper()
	src, err := os.ReadFile(samplePath)
	if err != nil {
		t.Fatal(err)
	}
	zr, parts := readZip(t, src)
	raw := string(parts["Contents/section0.xml"])
	firstEnd := strings.Index(raw, "</hp:p>") + len("</hp:p>")
	bodyStart := strings.Index(raw, "<hp:p ")
	head, first := raw[:bodyStart], raw[bodyStart:firstEnd]
	s0 := head + first + strings.Join(body[1:], "") + "</hs:sec>"
	first1 := strings.Replace(first, "샘플 사업 계획서", "둘째 구역", 1)
	s1 := head + first1 + textPara("둘째 본문") + "</hs:sec>"
	hpf := strings.Replace(string(parts["Contents/content.hpf"]),
		`<opf:item id="settings"`, `<opf:item id="section1" href="Contents/section1.xml" media-type="application/xml"/><opf:item id="settings"`, 1)
	hpf = strings.Replace(hpf, `<opf:itemref idref="section0" linear="yes"/>`, `<opf:itemref idref="section0" linear="yes"/><opf:itemref idref="section1" linear="yes"/>`, 1)
	header := strings.Replace(string(parts["Contents/header.xml"]), `secCnt="1"`, `secCnt="2"`, 1)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	put := func(name string, data []byte, method uint16) {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range zr.File {
		data := parts[f.Name]
		switch f.Name {
		case "Contents/section0.xml":
			data = []byte(s0)
		case "Contents/content.hpf":
			data = []byte(hpf)
		case "Contents/header.xml":
			data = []byte(header)
		}
		put(f.Name, data, f.Method)
		if f.Name == "Contents/section0.xml" {
			put("Contents/section1.xml", []byte(s1), f.Method)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func parse(t *testing.T, data []byte) *model.Document {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := hwpx.Parse(zr)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// textOf is what 'why-hwp text' prints: one loc<TAB>text line per block.
func textOf(doc *model.Document) string {
	var b strings.Builder
	for _, bl := range doc.Blocks {
		fmt.Fprintf(&b, "%s\t%s\n", bl.Loc, bl.Text)
	}
	return b.String()
}

// tablesOf is the table list of 'why-hwp info'.
func tablesOf(doc *model.Document) string {
	var out []string
	for _, tb := range doc.Summary.Tables {
		out = append(out, fmt.Sprintf("%s %dx%d", tb.Loc, tb.Rows, tb.Cols))
	}
	return strings.Join(out, ", ")
}

func lines(ls ...string) string { return strings.Join(ls, "\n") + "\n" }

// The synthetic document reads as planned.
func TestSynthDoc(t *testing.T) {
	doc := parse(t, synthDoc(t))
	if got, want := tablesOf(doc), "s0/p2/t0 5x2, s0/p4/t0 1x1"; got != want {
		t.Fatalf("tables = %s, want %s", got, want)
	}
	if doc.Summary.Sections != 2 || len(doc.Summary.Memos) != 1 || doc.Summary.Memos[0].End != model.MemoEndFound {
		t.Fatalf("sections %d, memos %+v", doc.Summary.Sections, doc.Summary.Memos)
	}
}

type extractCase struct {
	name, pages string
	text        string
	tables      string
	sections    int
	memos       int
	res         Result // counts checked; Data ignored
}

var extractCases = []extractCase{
	{
		// (a) body paragraphs go; (c) rows go and a merged cell that starts in
		// a kept row loses the rows it no longer spans.
		name: "page 1", pages: "1",
		text: lines("s0/p0\t샘플 사업 계획서", "s0/p1\t본문 1", "s0/p2\t",
			"s0/p2/t0/r0/c0\t머리 A", "s0/p2/t0/r0/c1\t머리 B", "s0/p2/t0/r1/c0\t가 1", "s0/p2/t0/r1/c1\t나 1"),
		tables: "s0/p2/t0 2x2", sections: 1,
		res: Result{Pages: 1, Sections: 1, Paras: 3, Tables: 1, Rows: 3},
	},
	{
		// (e) the first paragraph is cleared; (c) the merged cell whose first
		// row goes moves to the next kept row; (d) the split cell keeps the
		// paragraphs page 2 shows.
		name: "page 2", pages: "2",
		text: lines("s0/p0\t", "s0/p1\t",
			"s0/p1/t0/r0/c0\t머리 A", "s0/p1/t0/r0/c1\t머리 B", "s0/p1/t0/r1/c0\t가 1", "s0/p1/t0/r1/c1\t나 2",
			"s0/p1/t0/r2/c1\t나 3", "s0/p1/t0/r3/c0\t가 4", "s0/p1/t0/r3/c1/p0\t다 0", "s0/p1/t0/r3/c1/p1\t다 1"),
		tables: "s0/p1/t0 4x2", sections: 1,
		res: Result{Pages: 1, Sections: 1, Paras: 1, Tables: 1, Rows: 1, CellParas: 1},
	},
	{
		// (b) a table paragraph with no row on the chosen pages goes; the
		// memo whose end is cut loses its start.
		name: "page 3", pages: "3",
		text: lines("s0/p0\t", "s0/p1\t",
			"s0/p1/t0/r0/c0\t머리 A", "s0/p1/t0/r0/c1\t머리 B", "s0/p1/t0/r1/c0\t가 4", "s0/p1/t0/r1/c1\t다 2",
			"s0/p2\t본문 3", "s0/p3\t", "s0/p3/t0/r0/c0\t표 B", "s0/p4\t메모 시작"),
		tables: "s0/p1/t0 2x2, s0/p3/t0 1x1", sections: 1,
		res: Result{Pages: 1, Sections: 1, Paras: 4, Tables: 1, Rows: 3, CellParas: 2, Unpaired: 1},
	},
	{
		name: "page 4", pages: "4",
		text:     lines("s0/p0\t", "s0/p1\t메모 시작", "s0/p2\t메모 끝"),
		sections: 1, memos: 1,
		res: Result{Pages: 1, Sections: 1, Paras: 2},
	},
	{
		// A section with no chosen page goes, and the next one is renamed.
		name: "page 5", pages: "5",
		text:     lines("s0/p0\t둘째 구역", "s0/p1\t둘째 본문"),
		sections: 1,
		res:      Result{Pages: 1, Sections: 1, Paras: 2},
	},
	{
		// Pages 2 and 3 together show all of the split cell.
		name: "pages 2-3", pages: "2,3",
		text: lines("s0/p0\t", "s0/p1\t",
			"s0/p1/t0/r0/c0\t머리 A", "s0/p1/t0/r0/c1\t머리 B", "s0/p1/t0/r1/c0\t가 1", "s0/p1/t0/r1/c1\t나 2",
			"s0/p1/t0/r2/c1\t나 3", "s0/p1/t0/r3/c0\t가 4", "s0/p1/t0/r3/c1/p0\t다 0", "s0/p1/t0/r3/c1/p1\t다 1", "s0/p1/t0/r3/c1/p2\t다 2",
			"s0/p2\t본문 3", "s0/p3\t", "s0/p3/t0/r0/c0\t표 B", "s0/p4\t메모 시작"),
		tables: "s0/p1/t0 4x2, s0/p3/t0 1x1", sections: 1,
		res: Result{Pages: 2, Sections: 1, Paras: 4, Tables: 1, Rows: 1, Unpaired: 1},
	},
}

func pageList(s string) []int {
	var out []int
	for _, x := range strings.Split(s, ",") {
		var n int
		fmt.Sscanf(x, "%d", &n)
		out = append(out, n)
	}
	return out
}

func TestExtract(t *testing.T) {
	src := synthDoc(t)
	for _, c := range extractCases {
		t.Run(c.name, func(t *testing.T) {
			res, err := Extract(src, synthPageMap(), pageList(c.pages))
			if err != nil {
				t.Fatal(err)
			}
			doc := parse(t, res.Data)
			if got := textOf(doc); got != c.text {
				t.Errorf("text:\n%s\nwant:\n%s", got, c.text)
			}
			if got := tablesOf(doc); got != c.tables {
				t.Errorf("tables = %q, want %q", got, c.tables)
			}
			if doc.Summary.Sections != c.sections || len(doc.Summary.Memos) != c.memos {
				t.Errorf("sections %d memos %d, want %d and %d", doc.Summary.Sections, len(doc.Summary.Memos), c.sections, c.memos)
			}
			got := *res
			got.Data = nil
			// The sample's picture is not used in synthDoc.
			if got.BinFiles != 1 || got.BinBytes == 0 || got.Parts != 0 {
				t.Errorf("%d BinData files, %d bytes and %d parts removed, want 1 file only", got.BinFiles, got.BinBytes, got.Parts)
			}
			got.BinFiles, got.BinBytes = 0, 0
			if !reflect.DeepEqual(got, c.res) {
				t.Errorf("result %+v, want %+v", got, c.res)
			}
		})
	}
}

var (
	cellRe = regexp.MustCompile(`<hp:t>([^<]*)</hp:t></hp:run>(?:<hp:linesegarray><hp:lineseg [^>]*/></hp:linesegarray>)?</hp:p></hp:subList><hp:cellAddr colAddr="(\d+)" rowAddr="(\d+)"/><hp:cellSpan colSpan="1" rowSpan="(\d+)"/><hp:cellSz width="20000" height="(\d+)"/>`)
	tblRe  = regexp.MustCompile(`<hp:tbl id="101"[^>]* rowCnt="(\d+)"[^>]*><hp:sz width="40000" widthRelTo="ABSOLUTE" height="(\d+)"`)
)

// cellAddrs lists text@col,row span height for each one-paragraph cell of
// table A in document order.
func cellAddrs(sec string) string {
	if i := strings.Index(sec, `<hp:tbl id="101"`); i >= 0 {
		sec = sec[i:]
		sec = sec[:strings.Index(sec, "</hp:tbl>")]
	}
	var out []string
	for _, m := range cellRe.FindAllStringSubmatch(sec, -1) {
		out = append(out, fmt.Sprintf("%s@%s,%s/%s/%s", m[1], m[2], m[3], m[4], m[5]))
	}
	return strings.Join(out, " ")
}

// Cell addresses, spans and heights and the table size after rows go.
func TestExtractTableXML(t *testing.T) {
	src := synthDoc(t)
	tests := []struct {
		pages, cells, tbl string
	}{
		{"1", "머리 A@0,0/1/1000 머리 B@1,0/1/1000 가 1@0,1/1/1000 나 1@1,1/1/1000", "2 2000"},
		{"2", "머리 A@0,0/1/1000 머리 B@1,0/1/1000 가 1@0,1/2/2000 나 2@1,1/1/1000 나 3@1,2/1/1000 가 4@0,3/1/282 다 1@1,3/1/282", "4 3282"},
		{"3", "머리 A@0,0/1/1000 머리 B@1,0/1/1000 가 4@0,1/1/282 다 2@1,1/1/282", "2 1282"},
		{"2,3", "머리 A@0,0/1/1000 머리 B@1,0/1/1000 가 1@0,1/2/2000 나 2@1,1/1/1000 나 3@1,2/1/1000 가 4@0,3/1/1000 다 2@1,3/1/1000", "4 4000"},
	}
	for _, tt := range tests {
		res, err := Extract(src, synthPageMap(), pageList(tt.pages))
		if err != nil {
			t.Fatal(err)
		}
		_, parts := readZip(t, res.Data)
		sec := string(parts["Contents/section0.xml"])
		if got := cellAddrs(sec); got != tt.cells {
			t.Errorf("pages %s: cells\n%s\nwant\n%s", tt.pages, got, tt.cells)
		}
		m := tblRe.FindStringSubmatch(sec)
		if m == nil {
			t.Fatalf("pages %s: table A not found", tt.pages)
		}
		if got := m[1] + " " + m[2]; got != tt.tbl {
			t.Errorf("pages %s: rowCnt and height %s, want %s", tt.pages, got, tt.tbl)
		}
	}
}

// A row with a cut cell goes down to the cell margins, the merged cell over
// it to the sum of its rows and the table to the sum of the kept rows; rows
// with no cut cell keep their bytes.
func TestExtractCutRowHeights(t *testing.T) {
	ownMargin := strings.Replace(strings.Replace(cell(3, 0, 1, "라 0"), `hasMargin="0"`, `hasMargin="1"`, 1),
		`top="141" bottom="141"/></hp:tc>`, `top="200" bottom="300"/></hp:tc>`, 1)
	tbl := table("101", 4, 2,
		cell(0, 0, 1, "머리 A")+cell(0, 1, 1, "머리 B"),
		cell(1, 0, 2, "가 1")+cell(1, 1, 1, "나 0", "나 1", "나 2"),
		cell(2, 1, 1, "나 3"),
		ownMargin+cell(3, 1, 1, "라 1", "라 2"),
	)
	src := synthDocOf(t, []string{"", para(tbl)})
	pm := &PageMap{Pages: []Page{
		{Page: 1, Section: 0, Items: []Item{
			{Kind: KindPara, Para: 0},
			{Kind: KindTable, Para: 1, RowStart: 0, RowEnd: 4, Cells: []Cell{
				{Row: 1, Col: 1, ParaFirst: 0, ParaLast: 1}, {Row: 3, Col: 1, ParaFirst: 1, ParaLast: 1}}},
		}},
		{Page: 2, Section: 0, Items: []Item{
			{Kind: KindTable, Para: 1, RowStart: 1, RowEnd: 4, HeaderRows: 1, Cells: []Cell{
				{Row: 1, Col: 1, ParaFirst: 2, ParaLast: 2}, {Row: 3, Col: 1, ParaFirst: 0, ParaLast: 0}}},
		}},
	}}
	sizeRe := regexp.MustCompile(`<hp:cellAddr colAddr="(\d+)" rowAddr="(\d+)"/><hp:cellSpan colSpan="1" rowSpan="(\d+)"/><hp:cellSz width="20000" height="(\d+)"/>`)
	rowsOf := func(sec string) (string, []string) {
		sec = sec[strings.Index(sec, `<hp:tbl id="101"`):]
		sec = sec[:strings.Index(sec, "</hp:tbl>")]
		var sizes []string
		for _, m := range sizeRe.FindAllStringSubmatch(sec, -1) {
			sizes = append(sizes, fmt.Sprintf("%s,%s/%s/%s", m[1], m[2], m[3], m[4]))
		}
		return strings.Join(sizes, " "), strings.Split(sec, "<hp:tr>")[1:]
	}
	_, in := readZip(t, src)
	_, inRows := rowsOf(string(in["Contents/section0.xml"]))

	res, err := Extract(src, pm, []int{1})
	if err != nil {
		t.Fatal(err)
	}
	_, out := readZip(t, res.Data)
	sec := string(out["Contents/section0.xml"])
	sizes, outRows := rowsOf(sec)
	if want := "0,0/1/1000 1,0/1/1000 0,1/2/1282 1,1/1/282 1,2/1/1000 0,3/1/500 1,3/1/500"; sizes != want {
		t.Errorf("cells\n%s\nwant\n%s", sizes, want)
	}
	if m := tblRe.FindStringSubmatch(sec); m == nil || m[1]+" "+m[2] != "4 2782" {
		t.Errorf("rowCnt and height %v, want 4 2782", m)
	}
	if len(outRows) != 4 {
		t.Fatalf("%d rows, want 4", len(outRows))
	}
	for _, r := range []int{0, 2} {
		if outRows[r] != inRows[r] {
			t.Errorf("row %d changed:\n%s\nwas\n%s", r, outRows[r], inRows[r])
		}
	}
	for _, r := range []int{1, 3} {
		if outRows[r] == inRows[r] {
			t.Errorf("row %d not changed", r)
		}
	}

	// A table higher than its rows keeps the ratio; one lower than its rows,
	// as Hancom Office writes some tables that run over pages, takes the
	// sum of the kept rows and is never raised.
	for _, tt := range []struct{ sz, want string }{{"8000", "5564"}, {"3000", "2782"}, {"2000", "2000"}} {
		src := synthDocOf(t, []string{"", para(strings.Replace(tbl, `height="4000" heightRelTo`, `height="`+tt.sz+`" heightRelTo`, 1))})
		res, err := Extract(src, pm, []int{1})
		if err != nil {
			t.Fatal(err)
		}
		_, out := readZip(t, res.Data)
		if m := tblRe.FindStringSubmatch(string(out["Contents/section0.xml"])); m == nil || m[2] != tt.want {
			t.Errorf("table height %s: got %v, want %s", tt.sz, m, tt.want)
		}
	}
}

// What is kept is kept byte for byte, and only moved or changed paragraphs
// lose their line layout.
func TestExtractKeepsBytes(t *testing.T) {
	src := synthDoc(t)
	_, in := readZip(t, src)
	all, err := Extract(src, synthPageMap(), []int{1, 2, 3, 4, 5})
	if err != nil {
		t.Fatal(err)
	}
	_, out := readZip(t, all.Data)
	for name, b := range in {
		switch name {
		case "Preview/PrvText.txt", "Preview/PrvImage.png", "Contents/content.hpf", "BinData/image1.png":
			continue // TestExtractLeavesNothing
		}
		if !bytes.Equal(out[name], b) {
			t.Errorf("every page: %s changed", name)
		}
	}

	res, err := Extract(src, synthPageMap(), []int{1})
	if err != nil {
		t.Fatal(err)
	}
	_, out = readZip(t, res.Data)
	sec := string(out["Contents/section0.xml"])
	orig := string(in["Contents/section0.xml"])
	p01 := orig[strings.Index(orig, "<hp:p ") : strings.Index(orig, textPara("본문 1"))+len(textPara("본문 1"))]
	if !strings.Contains(sec, p01) {
		t.Error("page 1: paragraphs 0 and 1 changed")
	}
	if strings.Count(sec, "<hp:linesegarray>") != strings.Count(p01, "<hp:linesegarray>")+4 {
		t.Errorf("page 1: %d line layouts, want those of p0, p1 and the 4 kept one-paragraph cells", strings.Count(sec, "<hp:linesegarray>"))
	}
	if _, ok := out["Contents/section1.xml"]; ok {
		t.Error("page 1: section1.xml kept")
	}
	if !bytes.Contains(out["Contents/header.xml"], []byte(`secCnt="1"`)) {
		t.Error("page 1: secCnt not 1")
	}
	if bytes.Contains(out["Contents/content.hpf"], []byte("section1")) {
		t.Error("page 1: content.hpf still lists section1")
	}

	// Page 3: the paragraphs after the cut ones lose their line layout.
	res, err = Extract(src, synthPageMap(), []int{3})
	if err != nil {
		t.Fatal(err)
	}
	_, out = readZip(t, res.Data)
	sec = string(out["Contents/section0.xml"])
	if strings.Contains(sec, textPara("본문 3")) || !strings.Contains(sec, "<hp:t>본문 3</hp:t></hp:run></hp:p>") {
		t.Error("page 3: p3 kept its line layout after cut paragraphs")
	}
	if !strings.Contains(sec, "<hp:secPr ") || !strings.Contains(sec, "<hp:colPr ") || strings.Contains(sec, "샘플 사업 계획서") {
		t.Error("page 3: first paragraph not cleared down to its section settings")
	}
	if strings.Contains(sec, `fieldBegin id="77"`) || strings.Contains(sec, "걸친 메모") {
		t.Error("page 3: memo start kept without its end")
	}

	// Page 5: section1.xml becomes section0.xml.
	res, err = Extract(src, synthPageMap(), []int{5})
	if err != nil {
		t.Fatal(err)
	}
	_, out = readZip(t, res.Data)
	if !bytes.Equal(out["Contents/section0.xml"], in["Contents/section1.xml"]) {
		t.Error("page 5: section0.xml is not the old section1.xml")
	}
	if _, ok := out["Contents/section1.xml"]; ok {
		t.Error("page 5: section1.xml kept")
	}
}

// cellXML is what the subList of the cell at col, row of table A holds.
func cellXML(t *testing.T, sec string, col, row int) string {
	t.Helper()
	sec = sec[strings.Index(sec, `<hp:tbl id="101"`):]
	sec = sec[:strings.Index(sec, "</hp:tbl>")]
	at := strings.Index(sec, fmt.Sprintf(`</hp:subList><hp:cellAddr colAddr="%d" rowAddr="%d"/>`, col, row))
	if at < 0 {
		t.Fatalf("no cell %d,%d in table A", col, row)
	}
	open := strings.LastIndex(sec[:at], "<hp:subList ")
	return sec[open+strings.Index(sec[open:], ">")+1 : at]
}

// A split cell that the chosen pages show none of keeps one emptied
// paragraph; one that another chosen page shows keeps what that page shows.
func TestExtractEmptyCell(t *testing.T) {
	src := synthDoc(t)
	emptied := `<hp:p id="0" paraPrIDRef="0" styleIDRef="0" pageBreak="0" columnBreak="0" merged="0"><hp:run charPrIDRef="0"></hp:run></hp:p>`
	tests := []struct {
		name, pages string
		cells       []Cell // r4 cells of page 3
		col         int    // cell of row 4 to look at
		want        string // its paragraphs
		cellParas   int
	}{
		{"one paragraph", "3", []Cell{{Row: 4, Col: 0, Empty: true}, {Row: 4, Col: 1, ParaFirst: 2, ParaLast: 2}},
			0, emptied, 2},
		{"three paragraphs", "3", []Cell{{Row: 4, Col: 1, Empty: true}},
			1, emptied, 2},
		{"shown whole on page 2", "2,3", []Cell{{Row: 4, Col: 0, Empty: true}, {Row: 4, Col: 1, ParaFirst: 2, ParaLast: 2}},
			0, textPara("가 4"), 0},
		{"partly shown on page 2", "2,3", []Cell{{Row: 4, Col: 1, Empty: true}},
			1, strings.Replace(textPara("다 0")+textPara("다 1"), lineseg, "", -1), 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pm := synthPageMap()
			pm.Pages[2].Items[0].Cells = tt.cells
			res, err := Extract(src, pm, pageList(tt.pages))
			if err != nil {
				t.Fatal(err)
			}
			_, out := readZip(t, res.Data)
			sec := string(out["Contents/section0.xml"])
			row := 1
			if tt.pages != "3" {
				row = 3
			}
			if got := cellXML(t, sec, tt.col, row); got != tt.want {
				t.Errorf("cell r4/c%d:\n%s\nwant\n%s", tt.col, got, tt.want)
			}
			if res.CellParas != tt.cellParas {
				t.Errorf("%d cell paragraphs removed, want %d", res.CellParas, tt.cellParas)
			}
			if got, want := tablesOf(parse(t, res.Data)), "s0/p1/t0 "; !strings.HasPrefix(got, want) {
				t.Errorf("tables = %q", got)
			}
		})
	}
}

// A tracked insertion or deletion whose other end is on a page that is not
// chosen loses the end that is kept; a pair kept whole stays.
func TestExtractTrackedPairs(t *testing.T) {
	src := synthDocOf(t, []string{"",
		para(`<hp:t>가<hp:insertBegin Id="1" TcId="1"/>넣은</hp:t>`),
		para(`<hp:t>글<hp:insertEnd Id="1" TcId="1" paraend="0"/> 다</hp:t>`),
		para(`<hp:t><hp:deleteBegin Id="2" TcId="2"/>지운</hp:t>`),
		para(`<hp:t>글<hp:deleteEnd Id="2" TcId="2" paraend="0"/> 끝</hp:t>`),
		para(`<hp:t>짝 <hp:insertBegin Id="3" TcId="1"/>안<hp:insertEnd Id="3" TcId="1" paraend="0"/></hp:t>`),
	})
	pm := &PageMap{Pages: []Page{
		{Page: 1, Section: 0, Items: []Item{{Kind: KindPara, Para: 0}, {Kind: KindPara, Para: 1}}},
		{Page: 2, Section: 0, Items: []Item{{Kind: KindPara, Para: 2}, {Kind: KindPara, Para: 3}}},
		{Page: 3, Section: 0, Items: []Item{{Kind: KindPara, Para: 4}, {Kind: KindPara, Para: 5}}},
	}}
	all, err := Extract(src, pm, []int{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	if all.Unpaired != 0 {
		t.Errorf("every page: %d unpaired", all.Unpaired)
	}

	res, err := Extract(src, pm, []int{1, 3})
	if err != nil {
		t.Fatal(err)
	}
	if res.Unpaired != 2 || res.Paras != 4 {
		t.Errorf("result %+v, want 4 paragraphs and 2 unpaired", *res)
	}
	_, out := readZip(t, res.Data)
	sec := string(out["Contents/section0.xml"])
	for _, want := range []string{
		`<hp:run charPrIDRef="0"><hp:t>가넣은</hp:t></hp:run></hp:p>`,
		`<hp:run charPrIDRef="0"><hp:t>글 끝</hp:t></hp:run></hp:p>`,
		`<hp:t>짝 <hp:insertBegin Id="3" TcId="1"/>안<hp:insertEnd Id="3" TcId="1" paraend="0"/></hp:t>`,
	} {
		if !strings.Contains(sec, want) {
			t.Errorf("section lacks %s", want)
		}
	}
	for _, gone := range []string{` Id="1"`, ` Id="2"`} {
		if strings.Contains(sec, gone) {
			t.Errorf("section keeps a mark with %s", gone)
		}
	}
	doc := parse(t, res.Data)
	if got, want := textOf(doc), lines("s0/p0\t샘플 사업 계획서", "s0/p1\t가넣은", "s0/p2\t글 끝", "s0/p3\t짝 안"); got != want {
		t.Errorf("text:\n%s\nwant:\n%s", got, want)
	}
	var changed []string
	for _, b := range doc.Blocks {
		if b.Spans != nil {
			changed = append(changed, b.Loc)
		}
	}
	if got := strings.Join(changed, " "); got != "s0/p3" {
		t.Errorf("blocks with tracked changes: %q, want s0/p3", got)
	}
}

// binDoc is the synthetic document with section 0 holding p1 "가", p2 a
// picture of image1, p3 "나" and p4 a picture of image2, and the package
// holding BinData files image1 and image2 and image3, which nothing uses.
// META-INF/manifest.xml lists image1 and image2.
func binDoc(t *testing.T) []byte {
	t.Helper()
	src, err := os.ReadFile(samplePath)
	if err != nil {
		t.Fatal(err)
	}
	_, sample := readZip(t, src)
	sec := string(sample["Contents/section0.xml"])
	at := strings.Index(sec, `binaryItemIDRef="image1"`)
	pic := sec[strings.LastIndex(sec[:at], "<hp:p ") : at+strings.Index(sec[at:], "</hp:p>")+len("</hp:p>")]
	data := synthDocOf(t, []string{"", textPara("가"), pic, textPara("나"),
		strings.Replace(pic, `binaryItemIDRef="image1"`, `binaryItemIDRef="image2"`, 1)})

	zr, parts := readZip(t, data)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	put := func(name string, data []byte, method uint16) {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range zr.File {
		b := parts[f.Name]
		switch f.Name {
		case "Contents/content.hpf":
			b = []byte(strings.Replace(string(b), `<opf:item id="section0"`,
				`<opf:item id="image2" href="BinData/image2.png" media-type="image/png" isEmbeded="1"/>`+
					`<opf:item id="image3" href="BinData/image3.png" media-type="image/png" isEmbeded="1"/><opf:item id="section0"`, 1))
		case "META-INF/manifest.xml":
			b = []byte(strings.Replace(string(b), `/>`, `><odf:file-entry odf:full-path="BinData/image1.png" odf:media-type="image/png"/>`+
				`<odf:file-entry odf:full-path="BinData/image2.png" odf:media-type="image/png"/></odf:manifest>`, 1))
		}
		put(f.Name, b, f.Method)
		if f.Name == "BinData/image1.png" {
			put("BinData/image2.png", b, zip.Deflate)
			put("BinData/image3.png", b, zip.Store)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// binNames lists the BinData files of a package, the BinData items of its
// content.hpf and the BinData entries of its META-INF/manifest.xml.
func binNames(t *testing.T, data []byte) (files, items, entries string) {
	t.Helper()
	zr, parts := readZip(t, data)
	var fs []string
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "BinData/") {
			fs = append(fs, f.Name)
		}
	}
	var is, es []string
	for _, m := range regexp.MustCompile(`<opf:item id="[^"]*" href="(BinData/[^"]*)"`).FindAllStringSubmatch(string(parts["Contents/content.hpf"]), -1) {
		is = append(is, m[1])
	}
	for _, m := range regexp.MustCompile(`full-path="(BinData/[^"]*)"`).FindAllStringSubmatch(string(parts["META-INF/manifest.xml"]), -1) {
		es = append(es, m[1])
	}
	sort.Strings(fs)
	sort.Strings(is)
	return strings.Join(fs, " "), strings.Join(is, " "), strings.Join(es, " ")
}

// sharedHref points the content.hpf item image2 of binDoc at image1's file,
// leaving BinData/image2.png an entry no item lists.
func sharedHref(t *testing.T, src []byte) []byte {
	t.Helper()
	zr, parts := readZip(t, src)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		b := parts[f.Name]
		if f.Name == "Contents/content.hpf" {
			b = []byte(strings.Replace(string(b), `id="image2" href="BinData/image2.png"`, `id="image2" href="BinData/image1.png"`, 1))
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: f.Name, Method: f.Method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// BinData items that no kept paragraph uses go from content.hpf, and the
// files no remaining item points at go with their manifest entries, listed
// or not; items still used stay.
func TestExtractBinData(t *testing.T) {
	pm := &PageMap{Pages: []Page{
		{Page: 1, Section: 0, Items: []Item{{Kind: KindPara, Para: 0}, {Kind: KindPara, Para: 1}, {Kind: KindOther, Para: 2}}},
		{Page: 2, Section: 0, Items: []Item{{Kind: KindPara, Para: 3}, {Kind: KindOther, Para: 4}}},
		{Page: 3, Section: 1, Items: []Item{{Kind: KindPara, Para: 0}, {Kind: KindPara, Para: 1}}},
	}}
	const (
		i1 = "BinData/image1.png"
		i2 = "BinData/image2.png"
		i3 = "BinData/image3.png"
	)
	plain := binDoc(t)
	shared := sharedHref(t, plain)
	tests := []struct {
		name    string
		src     []byte
		pages   string
		files   string // BinData files left in the package
		items   string // hrefs of the BinData items left in content.hpf
		entries string // BinData entries left in META-INF/manifest.xml
		removed []string
	}{
		// Nothing uses image3.
		{"every page", plain, "1,2,3", i1 + " " + i2, i1 + " " + i2, i1 + " " + i2, []string{i3}},
		{"page 2", plain, "2", i2, i2, i2, []string{i1, i3}},
		{"page 1", plain, "1", i1, i1, i1, []string{i2, i3}},
		{"page 3", plain, "3", "", "", "", []string{i1, i2, i3}},
		// One of image1's file's two items goes and the other still points
		// at the file; no item lists image2's file.
		{"shared file, page 1", shared, "1", i1, i1, i1, []string{i2, i3}},
		{"shared file, page 2", shared, "2", i1, i1, i1, []string{i2, i3}},
		// Both items go; their one file is counted once.
		{"shared file, page 3", shared, "3", "", "", "", []string{i1, i2, i3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zr, in := readZip(t, tt.src)
			size := map[string]int64{}
			for _, f := range zr.File {
				size[f.Name] = int64(f.CompressedSize64)
			}
			if size[i1] == size[i2] {
				t.Fatal("image1 and image2 have the same compressed size; the sizes would not tell them apart")
			}
			res, err := Extract(tt.src, pm, pageList(tt.pages))
			if err != nil {
				t.Fatal(err)
			}
			files, items, entries := binNames(t, res.Data)
			if files != tt.files || items != tt.items || entries != tt.entries {
				t.Errorf("files %q, content.hpf %q, manifest.xml %q; want %q, %q, %q", files, items, entries, tt.files, tt.items, tt.entries)
			}
			var want int64
			for _, name := range tt.removed {
				want += size[name]
			}
			if res.BinFiles != len(tt.removed) || res.BinBytes != want {
				t.Errorf("%d files, %d bytes removed; want %d, %d", res.BinFiles, res.BinBytes, len(tt.removed), want)
			}
			_, out := readZip(t, res.Data)
			for _, name := range []string{i1, i2, i3} {
				if b, ok := out[name]; ok && !bytes.Equal(b, in[name]) {
					t.Errorf("%s changed", name)
				}
			}
			parse(t, res.Data)
		})
	}
}

func TestExtractErrors(t *testing.T) {
	src := synthDoc(t)
	pm := synthPageMap()
	if _, err := Extract(src, pm, []int{6}); err == nil || !strings.Contains(err.Error(), "page 6: the document has 5 pages") {
		t.Errorf("page 6: %v", err)
	}
	bad := synthPageMap()
	bad.Pages[2].Items[2].Para = 3 // table B's item on p3, which has no table
	if _, err := Extract(src, bad, []int{3}); err == nil || !strings.Contains(err.Error(), "s0/p3: the page map has 1 tables in the paragraph, the document 0") {
		t.Errorf("table count: %v", err)
	}
	bad = synthPageMap()
	bad.Pages[1].Items[0].RowEnd = 9
	if _, err := Extract(src, bad, []int{2}); err == nil || !strings.Contains(err.Error(), "rows 2 to 9, the table has 5 rows") {
		t.Errorf("rows: %v", err)
	}
	bad = synthPageMap()
	bad.Pages[3].Items[1].Para = 40
	if _, err := Extract(src, bad, []int{4}); err == nil || !strings.Contains(err.Error(), "s0/p40") {
		t.Errorf("para: %v", err)
	}
}

func TestParsePageMap(t *testing.T) {
	pm, err := ParsePageMap(strings.NewReader(`{"pages": [
  {"page": 1, "section": 0, "items": [
    {"kind": "para", "para": 0},
    {"kind": "para", "para": 3, "partial": true},
    {"kind": "table", "para": 4, "control": 2, "row_start": 0, "row_end": 12, "header_rows": 1,
     "cells": [{"row": 11, "col": 3, "para_first": 0, "para_last": 5}]}
  ]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	it := pm.Pages[0].Items[2]
	if !pm.Pages[0].Items[1].Partial || it.Kind != KindTable || it.Control != 2 || it.RowEnd != 12 || it.HeaderRows != 1 ||
		len(it.Cells) != 1 || it.Cells[0] != (Cell{Row: 11, Col: 3, ParaFirst: 0, ParaLast: 5}) {
		t.Errorf("parsed %+v", pm)
	}
	pm, err = ParsePageMap(strings.NewReader(`{"pages": [{"page": 1, "section": 0, "items": [
    {"kind": "table", "para": 0, "row_start": 3, "row_end": 4, "header_rows": 1,
     "cells": [{"row": 3, "col": 0, "para_first": 0, "para_last": 0, "empty": true}, {"row": 3, "col": 1, "para_first": 2, "para_last": 4}]}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := pm.Pages[0].Items[0].Cells, []Cell{{Row: 3, Col: 0, Empty: true}, {Row: 3, Col: 1, ParaFirst: 2, ParaLast: 4}}; !reflect.DeepEqual(got, want) {
		t.Errorf("cells %+v, want %+v", got, want)
	}
	if _, err := ParsePageMap(strings.NewReader(`{"pages": [{"page": 2}]}`)); err == nil {
		t.Error("page numbers not from 1: no error")
	}
}

// Every cut document is drawn by the built-in engine without an error.
func TestExtractRenders(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv(engine.EnvOffline, "1")
	t.Setenv(engine.EnvSystemFonts, "0")
	src := synthDoc(t)
	for i, c := range append(extractCases, extractCase{name: "every page", pages: "1,2,3,4,5"}) {
		res, err := Extract(src, synthPageMap(), pageList(c.pages))
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Join(tmp, fmt.Sprintf("cut%d.hwpx", i))
		if err := os.WriteFile(name, res.Data, 0o644); err != nil {
			t.Fatal(err)
		}
		pages := 0
		err = engine.Render(context.Background(), name, 48, nil, func(count int, images []engine.PageImage) error {
			pages = count
			return nil
		})
		if err != nil || pages == 0 {
			t.Errorf("%s: render: %d pages, %v", c.name, pages, err)
		}
		t.Logf("%s: %d pages", c.name, pages)
	}
}
