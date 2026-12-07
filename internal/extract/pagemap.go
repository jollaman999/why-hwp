package extract

import (
	"encoding/json"
	"fmt"
	"io"
)

// PageMap lists what each page of a document holds, as the engine's
// pagemap command prints it.
type PageMap struct {
	Pages []Page `json:"pages"`
}

// Page is one page: the section it is in and the items laid out on it.
type Page struct {
	Page    int    `json:"page"` // 1-based, as render numbers pages
	Section int    `json:"section"`
	Items   []Item `json:"items"`
}

// Item is one thing on a page. Para is the body paragraph number of the
// section, the N of the loc sS/pN that 'why-hwp text' prints.
type Item struct {
	Kind    string `json:"kind"` // "para", "table" or "other"
	Para    int    `json:"para"`
	Partial bool   `json:"partial,omitempty"`

	// Table items only. Control is the engine's control number of the
	// table in its paragraph. Rows RowStart to RowEnd (not included) are on
	// the page, and the first HeaderRows rows are repeated on it.
	Control    int    `json:"control,omitempty"`
	RowStart   int    `json:"row_start,omitempty"`
	RowEnd     int    `json:"row_end,omitempty"`
	HeaderRows int    `json:"header_rows,omitempty"`
	Cells      []Cell `json:"cells,omitempty"`
}

// Cell is a table cell whose content is split between pages: on this page
// only its paragraphs ParaFirst to ParaLast (both included) are shown.
// Row and Col are the cell's address in the table. Empty means the page
// shows no line of the cell; ParaFirst and ParaLast then mean nothing.
type Cell struct {
	Row       int  `json:"row"`
	Col       int  `json:"col"`
	ParaFirst int  `json:"para_first"`
	ParaLast  int  `json:"para_last"`
	Empty     bool `json:"empty,omitempty"`
}

// Item kinds.
const (
	KindPara  = "para"
	KindTable = "table"
	KindOther = "other"
)

// ParsePageMap reads a page map in the JSON form of the engine's pagemap
// command.
func ParsePageMap(r io.Reader) (*PageMap, error) {
	var pm PageMap
	if err := json.NewDecoder(r).Decode(&pm); err != nil {
		return nil, fmt.Errorf("page map: %w", err)
	}
	if err := pm.check(); err != nil {
		return nil, err
	}
	return &pm, nil
}
