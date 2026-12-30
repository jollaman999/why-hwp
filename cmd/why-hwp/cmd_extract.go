package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jollaman999/why-hwp/internal/engine"
	"github.com/jollaman999/why-hwp/internal/extract"
	"github.com/jollaman999/why-hwp/internal/outfile"
)

func init() {
	register("extract", "Copy chosen pages into a new HWPX", runExtract)
}

// pageMap returns the page map of a document as the built-in engine lays
// it out. Tests replace it.
var pageMap = func(ctx context.Context, in string) (*extract.PageMap, error) {
	m, err := engine.PageMap(ctx, in)
	if err != nil {
		return nil, err
	}
	return enginePageMap(m), nil
}

// enginePageMap is the engine's page map in the form package extract reads.
func enginePageMap(m *engine.PageMapResult) *extract.PageMap {
	pm := &extract.PageMap{Pages: make([]extract.Page, len(m.Pages))}
	for i, p := range m.Pages {
		items := make([]extract.Item, len(p.Items))
		for j, it := range p.Items {
			var cells []extract.Cell
			for _, c := range it.Cells {
				cells = append(cells, extract.Cell{Row: c.Row, Col: c.Col, ParaFirst: c.ParaFirst, ParaLast: c.ParaLast, Empty: c.Empty})
			}
			items[j] = extract.Item{Kind: it.Kind, Para: it.Para, Partial: it.Partial, Control: it.Control,
				RowStart: it.RowStart, RowEnd: it.RowEnd, HeaderRows: it.HeaderRows, Cells: cells}
		}
		pm.Pages[i] = extract.Page{Page: p.Page, Section: p.Section, Items: items}
	}
	return pm
}

func runExtract(args []string, stdout, stderr io.Writer) int {
	fset := newFlagSet("extract", flag.ContinueOnError)
	fset.SetOutput(stderr)
	pagesFlag := fset.String("pages", "", "pages to keep, such as 1-3 or 1,4,7-9 (required)")
	out := fset.String("o", "", "output .hwpx path (required)")
	timeout := fset.Duration("timeout", 10*time.Minute, "time limit for the engine, including its first compile")
	force := fset.Bool("force", false, "overwrite an existing output file")
	fset.Usage = func() {
		fmt.Fprintln(stderr, "Usage: why-hwp extract -pages 1-3,7 -o out.hwpx [-timeout 10m] [-force] <in.hwpx|in.hwp>")
		fmt.Fprintln(stderr)
		fmt.Fprintln(stderr, "Writes a copy of the document that holds only the chosen pages, numbered as")
		fmt.Fprintln(stderr, "'why-hwp render' numbers them. Paragraphs, table rows and the paragraphs of")
		fmt.Fprintln(stderr, "split cells that no chosen page shows are removed without tracked changes;")
		fmt.Fprintln(stderr, "a paragraph that starts or ends on a chosen page is kept whole. A section")
		fmt.Fprintln(stderr, "with no chosen page is removed. An .hwp input is converted to HWPX with the")
		fmt.Fprintln(stderr, "built-in engine first. The output is always .hwpx.")
		fmt.Fprintln(stderr)
		fset.PrintDefaults()
	}
	if err := fset.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fset.NArg() != 1 {
		fset.Usage()
		return 2
	}
	in := fset.Arg(0)
	fail := func(code int, format string, a ...any) int {
		fmt.Fprintf(stderr, "why-hwp extract: "+format+"\n", a...)
		return code
	}
	isHWP := false
	switch strings.ToLower(filepath.Ext(in)) {
	case ".hwpx":
	case ".hwp":
		isHWP = true
	default:
		return fail(2, "unsupported input %q (want .hwpx or .hwp)", filepath.Ext(in))
	}
	if *pagesFlag == "" || *out == "" {
		return fail(2, "-pages and -o are required")
	}
	pages, err := parsePages(*pagesFlag)
	if err != nil {
		return fail(2, "-pages: %v", err)
	}
	if strings.ToLower(filepath.Ext(*out)) != ".hwpx" {
		return fail(2, "output must be a .hwpx file: %s", *out)
	}
	if *timeout <= 0 {
		return fail(2, "-timeout must be positive")
	}
	if same, err := samePath(in, *out); err != nil {
		return fail(1, "%v", err)
	} else if same {
		return fail(2, "output %s is the input file; write to a new file", *out)
	}
	if _, err := os.Stat(*out); err == nil && !*force {
		return fail(2, "%s already exists (use -force to overwrite)", *out)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fail(1, "%v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	timedOut := func(err error) error { return timeoutError(ctx, err, *timeout) }
	src, remove, err := copyInput("extract", in)
	if err != nil {
		return fail(1, "%v", err)
	}
	defer remove()
	pm, err := pageMap(ctx, src)
	if err != nil {
		return fail(1, "%s: page map: %v", in, timedOut(err))
	}
	for _, n := range pages {
		if n > len(pm.Pages) {
			return fail(1, "%s: page %d: the document has %d pages", in, n, len(pm.Pages))
		}
	}
	if isHWP {
		conv := filepath.Join(filepath.Dir(src), "converted.hwpx")
		if err := engine.Convert(ctx, src, conv, "hwpx"); err != nil {
			return fail(1, "%s: convert to HWPX: %v", in, timedOut(err))
		}
		src = conv
		fmt.Fprintf(stderr, "why-hwp extract: converted %s to HWPX with the built-in engine; the conversion can lose parts of the document\n", in)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return fail(1, "%v", err)
	}
	res, err := within(ctx, func() (*extract.Result, error) { return extract.Extract(data, pm, pages) })
	if err != nil {
		return fail(1, "%s: %v", in, timedOut(err))
	}
	if err := outfile.Write(*out, res.Data, *force); err != nil {
		return fail(1, "%v", err)
	}
	fmt.Fprintf(stdout, "%s: %d of %d pages, %d sections, %d paragraphs, %d tables cut (%d rows removed), %d cell paragraphs removed",
		*out, res.Pages, len(pm.Pages), res.Sections, res.Paras, res.Tables, res.Rows, res.CellParas)
	if res.Unpaired > 0 {
		fmt.Fprintf(stdout, ", %d field or tracked-change ends removed with their other end", res.Unpaired)
	}
	if res.BinFiles > 0 {
		fmt.Fprintf(stdout, ", %d unused BinData files removed (%d bytes)", res.BinFiles, res.BinBytes)
	}
	if res.Parts > 0 {
		fmt.Fprintf(stdout, ", %d other package parts removed", res.Parts)
	}
	fmt.Fprintln(stdout)
	return 0
}
