package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/jollaman999/why-hwp/internal/load"
	"github.com/jollaman999/why-hwp/internal/model"
)

func TestParsePageMap(t *testing.T) {
	m, err := parsePageMap([]byte(`{"pages":[{"page":1,"section":0,"items":[{"kind":"para","para":0},{"kind":"para","para":3,"partial":true},{"kind":"table","para":4,"control":0,"row_start":0,"row_end":12,"header_rows":0,"cells":[{"row":11,"col":3,"para_first":0,"para_last":5},{"row":11,"col":4,"para_first":0,"para_last":0,"empty":true}]}]},{"page":2,"section":1,"items":[{"kind":"table","para":4,"control":1,"row_start":11,"row_end":20,"header_rows":1,"cells":[]},{"kind":"other","para":7}]}]}` + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := &PageMapResult{Pages: []PageMapPage{
		{Page: 1, Section: 0, Items: []PageMapItem{
			{Kind: "para", Para: 0},
			{Kind: "para", Para: 3, Partial: true},
			{Kind: "table", Para: 4, RowEnd: 12, Cells: []PageMapCell{{Row: 11, Col: 3, ParaFirst: 0, ParaLast: 5}, {Row: 11, Col: 4, Empty: true}}},
		}},
		{Page: 2, Section: 1, Items: []PageMapItem{
			{Kind: "table", Para: 4, Control: 1, RowStart: 11, RowEnd: 20, HeaderRows: 1, Cells: []PageMapCell{}},
			{Kind: "other", Para: 7},
		}},
	}}
	if !reflect.DeepEqual(m, want) {
		t.Errorf("got %+v\nwant %+v", m, want)
	}
	for _, bad := range []string{
		`not json`,
		`{"pages":[]}`,
		`{"pages":[{"page":2,"section":0,"items":[]}]}`,
		`{"pages":[{"page":1,"section":0,"items":[{"kind":"shape","para":1}]}]}`,
		`{"pages":[{"page":1,"section":0,"items":[{"kind":"para","para":-1}]}]}`,
		`{"pages":[{"page":1,"section":0,"items":[{"kind":"table","para":1,"row_start":3,"row_end":3}]}]}`,
		`{"pages":[{"page":1,"section":0,"items":[{"kind":"table","para":1,"row_start":1,"row_end":3,"header_rows":2}]}]}`,
		`{"pages":[{"page":1,"section":0,"items":[{"kind":"table","para":1,"row_end":3,"cells":[{"row":0,"col":0,"para_first":2,"para_last":1}]}]}]}`,
		`{"pages":[{"page":1,"section":0,"items":[{"kind":"table","para":1,"row_end":3,"cells":[{"row":0,"col":0,"para_first":0,"para_last":2,"empty":true}]}]}]}`,
	} {
		if _, err := parsePageMap([]byte(bad)); err == nil {
			t.Errorf("parsePageMap(%s) succeeded", bad)
		}
	}
}

// PageMap asks the engine with the fonts mounted as for Render.
func TestPageMapArgs(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv(EnvOffline, "1")
	t.Setenv(EnvSystemFonts, "0")
	t.Setenv(EnvFontDirs, t.TempDir())
	rec := &pageMapRunner{}
	old := loadRunner
	loadRunner = func(context.Context) (runner, error) { return rec, nil }
	defer func() { loadRunner = old }()

	in := filepath.Join(t.TempDir(), "doc.HWPX")
	if err := os.WriteFile(in, []byte("doc"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := PageMap(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Pages) != 1 || len(m.Pages[0].Items) != 1 || m.Pages[0].Items[0].Para != 2 {
		t.Errorf("got %+v", m)
	}
	if want := "pagemap --in /in/input.hwpx"; rec.args != want {
		t.Errorf("engine args %q, want %q", rec.args, want)
	}
	if !rec.fonts {
		t.Error("pagemap ran without the font cache mounted")
	}
}

type pageMapRunner struct {
	args  string
	fonts bool
}

func (r *pageMapRunner) run(_ context.Context, args []string, mounts []mount) ([]byte, error) {
	if args[0] == "font-plan" {
		return []byte("[]"), nil
	}
	r.args = strings.Join(args, " ")
	for _, m := range mounts {
		if m.guest == "/fonts" {
			r.fonts = true
		}
	}
	return []byte(`{"pages":[{"page":1,"section":0,"items":[{"kind":"para","para":2}]}]}`), nil
}

// The page map of the samples names the paragraphs 'why-hwp text' names and
// has as many pages as Render draws.
func TestPageMapEngine(t *testing.T) {
	needEngine(t)
	t.Setenv(EnvOffline, "1")
	ctx := testCtx(t)
	for _, name := range []string{"sample.hwp", "sample.hwpx"} {
		src := filepath.Join("..", "..", "testdata", name)
		m := pageMapAndCount(t, ctx, src)
		if b, err := json.Marshal(m); err == nil {
			t.Logf("%s: %s", name, b)
		}
		doc, err := load.Document(src)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[int]bool{}
		for _, p := range m.Pages {
			for _, it := range p.Items {
				seen[it.Para] = true
				if it.Kind == "table" && !hasLoc(doc, fmt.Sprintf("s%d/p%d/t%d/", p.Section, it.Para, it.Control)) {
					t.Errorf("%s: page %d: table p%d/t%d is not a table of the document", name, p.Page, it.Para, it.Control)
				}
			}
		}
		for i := 0; i < doc.Summary.Paragraphs; i++ {
			if !seen[i] {
				t.Errorf("%s: paragraph %d is on no page", name, i)
			}
		}
		if len(seen) != doc.Summary.Paragraphs {
			t.Errorf("%s: %d paragraphs in the page map, %d in the document", name, len(seen), doc.Summary.Paragraphs)
		}
	}
}

// A table that runs over several pages: its rows follow on from page to
// page, the header row repeats, and the long cell's paragraphs follow on.
func TestPageMapSplitTable(t *testing.T) {
	needEngine(t)
	t.Setenv(EnvOffline, "1")
	ctx := testCtx(t)
	src := filepath.Join(t.TempDir(), "long.hwpx")
	makeLongTable(t, filepath.Join("..", "..", "testdata", "sample.hwpx"), src, 40, 20, 60)
	doc, err := load.Document(src)
	if err != nil {
		t.Fatal(err)
	}
	if !hasLoc(doc, "s0/p4/t0/r20/c1/p59") {
		t.Fatal("the long cell is not in the document")
	}
	m := pageMapAndCount(t, ctx, src)

	var parts []PageMapItem
	var long []PageMapCell
	var rest []PageMapItem
	for _, p := range m.Pages {
		for _, it := range p.Items {
			if it.Kind != "table" {
				continue
			}
			if it.Para != 4 || it.Control != 0 {
				t.Errorf("page %d: table p%d/t%d", p.Page, it.Para, it.Control)
			}
			parts = append(parts, it)
			if it.RowStart == 20 {
				rest = append(rest, it)
			}
			for _, c := range it.Cells {
				if c.Row == 20 && c.Col == 1 {
					long = append(long, c)
				}
			}
			t.Logf("page %d: rows %d-%d, %d header rows, cut cells %+v", p.Page, it.RowStart, it.RowEnd, it.HeaderRows, it.Cells)
		}
	}
	if len(parts) < 2 {
		t.Fatalf("the table is on %d pages", len(parts))
	}
	if parts[0].RowStart != 0 || parts[len(parts)-1].RowEnd != 41 {
		t.Errorf("rows %d-%d overall, want 0-41", parts[0].RowStart, parts[len(parts)-1].RowEnd)
	}
	for i := 1; i < len(parts); i++ {
		prev, cur := parts[i-1], parts[i]
		if cur.RowStart != prev.RowEnd && cur.RowStart != prev.RowEnd-1 {
			t.Errorf("part %d starts at row %d after rows %d-%d", i, cur.RowStart, prev.RowStart, prev.RowEnd)
		}
		if cur.HeaderRows != 1 {
			t.Errorf("part %d repeats %d header rows, want 1", i, cur.HeaderRows)
		}
	}
	if parts[0].HeaderRows != 0 {
		t.Errorf("first part repeats %d header rows", parts[0].HeaderRows)
	}
	// Row 20 runs over a page. Its short cells are drawn whole before the
	// break, so on the page that takes the rest of row 20 they show nothing.
	if len(rest) != 1 {
		t.Fatalf("%d parts start at row 20, want 1", len(rest))
	}
	empty := map[int]bool{}
	for _, c := range rest[0].Cells {
		if c.Row == 20 && c.Empty {
			empty[c.Col] = true
		}
	}
	if !empty[0] || empty[1] || !empty[2] {
		t.Errorf("empty cells of row 20 on the page it continues on: %v, want columns 0 and 2", empty)
	}
	for _, c := range long {
		if c.Empty {
			t.Errorf("the long cell is empty on a page: %+v", c)
		}
	}
	if len(long) < 2 {
		t.Fatalf("the long cell is cut on %d pages", len(long))
	}
	if long[0].ParaFirst != 0 || long[len(long)-1].ParaLast != 59 {
		t.Errorf("long cell paragraphs %d-%d overall, want 0-59", long[0].ParaFirst, long[len(long)-1].ParaLast)
	}
	for i := 1; i < len(long); i++ {
		prev, cur := long[i-1], long[i]
		if cur.ParaFirst != prev.ParaLast && cur.ParaFirst != prev.ParaLast+1 {
			t.Errorf("long cell part %d starts at paragraph %d after %d-%d", i, cur.ParaFirst, prev.ParaFirst, prev.ParaLast)
		}
	}
}

// pageMapAndCount returns the page map of src after checking that it has
// the pages Render draws.
func pageMapAndCount(t *testing.T, ctx context.Context, src string) *PageMapResult {
	t.Helper()
	m, err := PageMap(ctx, src)
	if err != nil {
		t.Fatalf("PageMap(%s): %v", src, err)
	}
	var count int
	if err := Render(ctx, src, 10, []int{1}, func(n int, _ []PageImage) error {
		count = n
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(m.Pages) != count {
		t.Errorf("%s: %d pages in the page map, Render draws %d", src, len(m.Pages), count)
	}
	return m
}

// hasLoc reports whether a block of doc is at loc or inside it.
func hasLoc(doc *model.Document, loc string) bool {
	for _, b := range doc.Blocks {
		if b.Loc == loc || strings.HasPrefix(b.Loc, strings.TrimSuffix(loc, "/")+"/") {
			return true
		}
	}
	return false
}

// makeLongTable writes to dst the HWPX src with the rows below the first of
// its first table replaced by rows copies of the second row, the first row
// made a repeated header, and the second cell of row longRow holding paras
// paragraphs "long 0", "long 1", ...
func makeLongTable(t *testing.T, src, dst string, rows, longRow, paras int) {
	t.Helper()
	zr, err := zip.OpenReader(src)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == "Contents/section0.xml" {
			data = []byte(longTableXML(t, string(data), rows, longRow, paras))
		}
		h := f.FileHeader
		w, err := zw.CreateHeader(&h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func longTableXML(t *testing.T, sec string, rows, longRow, paras int) string {
	t.Helper()
	start := strings.Index(sec, "<hp:tbl ")
	end := strings.Index(sec, "</hp:tbl>")
	if start < 0 || end < start {
		t.Fatal("no table in the section")
	}
	tbl := sec[start:end]
	trs := regexp.MustCompile(`(?s)<hp:tr>.*?</hp:tr>`).FindAllString(tbl, -1)
	if len(trs) < 2 {
		t.Fatal("the table has fewer than two rows")
	}
	head := strings.ReplaceAll(trs[0], `header="0"`, `header="1"`)
	para := regexp.MustCompile(`(?s)<hp:p id="0".*?</hp:p>`).FindString(trs[1])
	text := regexp.MustCompile(`(?s)<hp:t>.*?</hp:t>`)
	rowAddr := regexp.MustCompile(`rowAddr="\d+"`)
	out := []string{head}
	for r := 1; r <= rows; r++ {
		row := rowAddr.ReplaceAllString(trs[1], fmt.Sprintf(`rowAddr="%d"`, r))
		if r == longRow {
			tcs := regexp.MustCompile(`(?s)<hp:tc .*?</hp:tc>`).FindAllString(row, -1)
			c := tcs[1]
			open := strings.Index(c, "<hp:subList")
			open += strings.Index(c[open:], ">") + 1
			close := strings.Index(c, "</hp:subList>")
			var ps strings.Builder
			for i := 0; i < paras; i++ {
				ps.WriteString(text.ReplaceAllLiteralString(para, fmt.Sprintf("<hp:t>long %d</hp:t>", i)))
			}
			row = strings.Replace(row, c, c[:open]+ps.String()+c[close:], 1)
		}
		out = append(out, row)
	}
	first := strings.Index(tbl, "<hp:tr>")
	last := strings.LastIndex(tbl, "</hp:tr>") + len("</hp:tr>")
	tbl = tbl[:first] + strings.Join(out, "") + tbl[last:]
	tbl = regexp.MustCompile(`rowCnt="\d+"`).ReplaceAllString(tbl, fmt.Sprintf(`rowCnt="%d"`, rows+1))
	return sec[:start] + tbl + sec[end:]
}
