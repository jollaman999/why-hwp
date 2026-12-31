// Package model is the format-independent view of a document. The hwpx,
// docx and hwp readers produce it; the text, info, apply and verify
// commands consume it.
//
// # Blocks
//
// A document is a flat list of Blocks in reading order. A Block is a
// top-level paragraph (KindPara), the text of a table cell (KindCell) or
// the text of the text boxes anchored in one paragraph (KindBox). Every
// top-level paragraph gets a Block, empty ones included, so paragraph
// numbers stay stable. A paragraph that holds a table is followed by the
// Blocks of that table's cells. A cell with one paragraph is one Block; a
// cell with more is one Block per paragraph, so every Block of a cell is
// text that apply can address. Text of tables nested in a cell is not
// repeated in the cell's Blocks but appears in the nested cells' own
// Blocks.
//
// Tab characters are "\t" and forced line breaks are "\n". Memo bodies,
// headers, footers, footnotes and picture captions are not part of the
// text. Text-box text is not part of the paragraph that anchors it: it
// follows that paragraph, and any table cells of it, as one KindBox Block
// with one line per text-box paragraph. The paragraphs of a text box inside
// another come before the paragraph that holds it (see Lines). Tables in a
// text box are left out too, and so is a text box without any text.
//
// # Locations
//
// Loc names a piece of text so a person can find it again in the editor
// and a later apply step can address it. All indexes are 0-based.
//
//	s0/p12                       section 0, top-level paragraph 12
//	s0/p3/t0/r1/c2               table 0 anchored in paragraph 3, row 1, column 2
//	s0/p3/t0/r1/c2/p1            paragraph 1 of that cell, when the cell has several
//	s0/p3/t0/r1/c2/p0/t0/r0/c1   table nested in paragraph 0 of that cell
//	s0/p12#box                   text boxes anchored in paragraph 12
//
// Rows and columns are grid addresses: a cell that spans columns keeps
// the address of its top-left grid slot. In docx a body-level table takes
// a paragraph number of its own (s0/p5/t0/...), a table nested in a cell
// takes a paragraph number of that cell, and every block is in s0.
//
// A KindBox location is the anchor's location followed by BoxSuffix. It
// names the text of all of them; apply takes one paragraph of it as
// s0/p12#box/p0, s0/p12#box/p1, ..., one number per line of the Block, where
// a forced line break inside a paragraph does not start a new number. No
// Block has such a location.
//
// # Tracked changes
//
// Readers that tell tracked insertions and deletions apart (hwpx, docx)
// keep them in Spans, Break and Whole, and Text holds the block with every
// change accepted. Document.InView turns that into the text of one View.
// Locations follow the paragraphs as stored, so a location means the same
// paragraph in every view.
package model

import (
	"regexp"
	"sort"
)

// Kind tells what a Block is.
type Kind string

const (
	KindPara Kind = "para" // top-level paragraph
	KindCell Kind = "cell" // table cell, or one paragraph of a cell that has several
	KindBox  Kind = "box"  // text of the text boxes anchored in one paragraph
)

// BoxSuffix ends the location of a KindBox block.
const BoxSuffix = "#box"

// Block is one addressable run of text.
type Block struct {
	Loc  string `json:"loc"`
	Kind Kind   `json:"kind"`
	Text string `json:"text"`

	// Tracked changes, set only on blocks that have any. Spans is the
	// block's text split by change. Break and Whole are for KindPara and
	// KindCell blocks, which are each one paragraph.
	Spans Spans  `json:"-"`
	Break Change `json:"-"` // change that covers the paragraph break
	Whole Change `json:"-"` // change that covers all of the paragraph, break included

	// Stored is set by the hwpx reader on a KindBox block with a text box
	// inside another: its text without line breaks between paragraphs, in the
	// order it is stored, which joining paragraphs does not change.
	Stored Spans `json:"-"`
}

// Document is what a reader returns.
type Document struct {
	Format  string  // "hwpx", "docx" or "hwp"
	Blocks  []Block // reading order
	Summary Summary
	Tracked bool // the reader tells tracked insertions and deletions apart

	// ProofCounts is the number of proofreading marks by type (SIGN, ATTACH,
	// ...) in the whole body. Summary.ProofMarks lists them; it leaves out
	// those that belong to no paragraph, such as the ones in a master page or
	// in a memo that no paragraph refers to, which only an hwp counts.
	ProofCounts map[string]int
}

// Summary describes document structure for the info command. Fields that
// a format does not have stay zero (docx has no paragraph or character
// shape tables, so ParaShapes and CharShapes are 0 there).
type Summary struct {
	Format       string      `json:"format"`
	Sections     int         `json:"sections"`
	Paragraphs   int         `json:"paragraphs"` // top-level paragraphs only
	Tables       []Table     `json:"tables"`
	Memos        []Memo      `json:"memos"`        // hwpx, hwp: those in text boxes, notes, headers, footers and captions included
	ProofMarks   []ProofMark `json:"proofMarks"`   // hwpx, hwp: proofreading marks, those in text boxes, notes, headers, footers, captions and memos included
	TrackChanges int         `json:"trackChanges"` // changes marked in the text: hwpx: hp:insertBegin + hp:deleteBegin, hwp: insertion and deletion range tags, both without empty ranges; docx: w:ins + w:del
	ParaShapes   int         `json:"paraShapes"`   // hwpx: hh:paraPr entries, hwp: PARA_SHAPE records
	CharShapes   int         `json:"charShapes"`   // hwpx: hh:charPr entries, hwp: CHAR_SHAPE records
	Styles       []Style     `json:"styles"`
	Pictures     []Picture   `json:"pictures"`
	BinData      []BinItem   `json:"binData"`
	OwnerMarks   []OwnerMark `json:"ownerMarks"`

	// ChangeAuthors splits TrackChanges by author.
	ChangeAuthors []ChangeAuthor `json:"changeAuthors"`

	View View `json:"view,omitempty"` // view the text is in; empty when the reader has no views
}

// Table is one table, nested ones included.
type Table struct {
	Loc  string `json:"loc"`
	Rows int    `json:"rows"`
	Cols int    `json:"cols"`
}

// Memo is a memo (hwpx, hwp) or comment (docx). Loc is the paragraph or cell
// that holds the memo anchor, see MarkPlace; for docx it is empty. In is the
// part of that paragraph the memo is in when that is not its text or a text
// box, one of the In constants. A memo inside a memo is not listed. Author and Date are ""
// when the document does not give them. Date is as DateString writes it for
// hwp and hwpx, except that an hwpx memo without a FILETIME has its date as
// stored; docx dates are as stored.
type Memo struct {
	Loc    string  `json:"loc"`
	In     string  `json:"in,omitempty"`
	Text   string  `json:"text"`
	Author string  `json:"author,omitempty"`
	Date   string  `json:"date,omitempty"`
	End    MemoEnd `json:"-"`
}

// MemoEnd tells whether the field that anchors a memo is closed.
type MemoEnd int

const (
	MemoEndUnknown MemoEnd = iota // the reader does not track field ends (docx)
	MemoEndFound                  // hwpx: an hp:fieldEnd names the memo's hp:fieldBegin; hwp: a field end character closes its field
	MemoEndMissing                // hwpx: no hp:fieldEnd in the section names it; hwp: no field end character closes it
)

// Style is one named style.
type Style struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	EngName string `json:"engName,omitempty"`
}

// Picture is one embedded picture. Ref is the binary item id (hwpx), BIN_DATA number counted from 1 (hwp) or
// relationship id (docx) that points into BinData.
type Picture struct {
	Loc string `json:"loc"`
	Ref string `json:"ref"`
}

// BinItem is one embedded binary part (BinData/ in hwpx and hwp, word/media/ in docx).
type BinItem struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	MediaType string `json:"mediaType,omitempty"`
	Size      int64  `json:"size"`
}

// OwnerMark is a short parenthesized tag such as "(A)" or "(A/B)" that
// documents use to mark who is responsible for an item, with every place
// it occurs.
type OwnerMark struct {
	Mark  string   `json:"mark"`
	Count int      `json:"count"`
	Locs  []string `json:"locs"`
}

var ownerMarkRe = regexp.MustCompile(`\([A-Z가-힣/,\s]{1,15}\)`)

// FindOwnerMarks collects owner-mark candidates from blocks, most frequent
// first. A mark that occurs twice in one block lists that Loc twice.
func FindOwnerMarks(blocks []Block) []OwnerMark {
	idx := map[string]int{}
	var marks []OwnerMark
	for _, b := range blocks {
		for _, m := range ownerMarkRe.FindAllString(b.Text, -1) {
			i, ok := idx[m]
			if !ok {
				i = len(marks)
				idx[m] = i
				marks = append(marks, OwnerMark{Mark: m})
			}
			marks[i].Count++
			marks[i].Locs = append(marks[i].Locs, b.Loc)
		}
	}
	sort.SliceStable(marks, func(i, j int) bool {
		if marks[i].Count != marks[j].Count {
			return marks[i].Count > marks[j].Count
		}
		return marks[i].Mark < marks[j].Mark
	})
	return marks
}
