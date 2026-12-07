package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// PageMapResult is what each page of a document holds, as Render lays it out.
type PageMapResult struct {
	Pages []PageMapPage `json:"pages"`
}

// PageMapPage is one page. Page is 1-based, as in Render; Section is the
// section whose body the page shows.
type PageMapPage struct {
	Page    int           `json:"page"`
	Section int           `json:"section"`
	Items   []PageMapItem `json:"items"`
}

// PageMapItem is a body paragraph of the section on a page. Para is its
// number in the section, as in the s<section>/p<para> locations of
// 'why-hwp text'.
//
// Kind "para": the paragraph, Partial when only some of its lines are on
// the page. Kind "table": rows RowStart (included) to RowEnd (excluded) of
// table Control of the paragraph, with HeaderRows leading rows repeated
// above them; Cells are the cells whose content is cut on this page. Kind
// "other": a drawing object or another item anchored in the paragraph.
type PageMapItem struct {
	Kind       string        `json:"kind"`
	Para       int           `json:"para"`
	Partial    bool          `json:"partial,omitempty"`
	Control    int           `json:"control,omitempty"`
	RowStart   int           `json:"row_start,omitempty"`
	RowEnd     int           `json:"row_end,omitempty"`
	HeaderRows int           `json:"header_rows,omitempty"`
	Cells      []PageMapCell `json:"cells,omitempty"`
}

// PageMapCell gives the cell paragraphs ParaFirst to ParaLast (both
// included) of the cell at Row, Col as those on the page. A paragraph with
// only some lines on the page is included. Empty means no line of the cell
// is on the page; ParaFirst and ParaLast are then 0 and mean nothing.
type PageMapCell struct {
	Row       int  `json:"row"`
	Col       int  `json:"col"`
	ParaFirst int  `json:"para_first"`
	ParaLast  int  `json:"para_last"`
	Empty     bool `json:"empty,omitempty"`
}

// PageMap returns what each page of the document at in holds. Fonts are
// handled as in Render, so the pages are the pages Render draws. A done ctx
// returns at once, as in Convert.
func PageMap(ctx context.Context, in string) (*PageMapResult, error) {
	e, err := loadRunner(ctx)
	if err != nil {
		return nil, err
	}
	work, err := newWorkDir("in", "dl")
	if err != nil {
		return nil, err
	}
	r, err := detach(ctx, "pagemap", func() (mapped, error) {
		return pageMapIn(ctx, e, work, in)
	}, func(m mapped) error {
		if msg := m.miss.warning(); msg != "" {
			Warn(msg)
		}
		return nil
	}, func() { os.RemoveAll(work) })
	if err != nil {
		return nil, err
	}
	return r.pages, nil
}

// mapped is what pageMapIn hands to PageMap.
type mapped struct {
	pages *PageMapResult
	miss  missingFonts
}

// pageMapIn does the work of PageMap inside the work directory work.
func pageMapIn(ctx context.Context, e runner, work, in string) (mapped, error) {
	inName := "input" + strings.ToLower(filepath.Ext(in))
	if err := copyFile(in, filepath.Join(work, "in", inName)); err != nil {
		return mapped{}, err
	}
	guestIn := "/in/" + inName
	miss, fonts, err := drawingFonts(ctx, e, work, guestIn)
	if err != nil {
		return mapped{}, err
	}
	fontMu.RLock()
	out, err := e.run(ctx, []string{"pagemap", "--in", guestIn}, append([]mount{
		{host: filepath.Join(work, "in"), guest: "/in", readOnly: true},
	}, fonts...))
	fontMu.RUnlock()
	if err != nil {
		return mapped{}, err
	}
	m, err := parsePageMap(out)
	return mapped{pages: m, miss: miss}, err
}

// parsePageMap reads the engine's pagemap report and checks that its pages
// are numbered from 1 in order and that every range is well formed.
func parsePageMap(b []byte) (*PageMapResult, error) {
	var m PageMapResult
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("engine pagemap: bad report %q: %w", b, err)
	}
	if len(m.Pages) == 0 {
		return nil, fmt.Errorf("engine pagemap: no pages in report %q", b)
	}
	for i, p := range m.Pages {
		if p.Page != i+1 || p.Section < 0 {
			return nil, fmt.Errorf("engine pagemap: page %d (section %d) at position %d", p.Page, p.Section, i+1)
		}
		for _, it := range p.Items {
			if err := checkPageMapItem(it); err != nil {
				return nil, fmt.Errorf("engine pagemap: page %d: %w", p.Page, err)
			}
		}
	}
	return &m, nil
}

func checkPageMapItem(it PageMapItem) error {
	if it.Para < 0 {
		return fmt.Errorf("paragraph %d", it.Para)
	}
	switch it.Kind {
	case "para", "other":
		return nil
	case "table":
	default:
		return fmt.Errorf("unknown item kind %q", it.Kind)
	}
	if it.Control < 0 || it.RowStart < 0 || it.RowEnd <= it.RowStart || it.HeaderRows < 0 || it.HeaderRows > it.RowStart {
		return fmt.Errorf("table p%d/t%d: rows %d-%d, %d header rows", it.Para, it.Control, it.RowStart, it.RowEnd, it.HeaderRows)
	}
	for _, c := range it.Cells {
		if c.Row < 0 || c.Col < 0 || c.ParaFirst < 0 || c.ParaLast < c.ParaFirst || c.Empty && c.ParaLast != 0 {
			return fmt.Errorf("table p%d/t%d: cell r%d/c%d paragraphs %d-%d", it.Para, it.Control, c.Row, c.Col, c.ParaFirst, c.ParaLast)
		}
	}
	return nil
}
