package apply

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// Spec is the edit list read from JSON. Every loc in it names a block of
// the input document as 'why-hwp text' prints it, so earlier operations do
// not shift the numbers seen by later ones. A cell with several paragraphs
// is printed as one block per paragraph (.../c2/p0, .../c2/p1); the bare
// cell loc still names its first paragraph.
//
// A text-box block (loc ending in "#box") is addressed by paragraph:
// s0/p12#box/p1 is the second paragraph of the text boxes anchored in s0/p12,
// counted as 'why-hwp text' prints them, one per line, those of a text box
// inside another before the paragraph that holds it; a forced line break in a
// paragraph does not start a new one. The bare s0/p12#box names the only
// paragraph; with several, only replace takes it and looks for find in all
// of them. The ops for text (set_text, replace, insert_after, insert_before,
// delete) and delete_proof_mark work in text boxes, the others refuse them.
// delete_proof_mark takes the bare s0/p12#box for all that is in the boxes.
type Spec struct {
	Ops []Op `json:"ops"`
}

// Op is one edit. Which fields are used depends on Op:
//
//	set_text       loc, text            replace all text of a paragraph or cell
//	replace        loc, find, with, all replace part of the text of a paragraph
//	insert_after   loc, paras           add paragraphs after loc
//	insert_before  loc, paras           add paragraphs before loc
//	delete         loc                  delete a paragraph
//	delete_memo    loc, find            delete a memo anchored in the paragraph
//	                                    at loc; find picks one of several by
//	                                    its text
//	add_memo       loc, text, find|reply_to
//	                                    add a memo on the text find of the
//	                                    paragraph at loc, or on all its text;
//	                                    or a reply to the memo there whose
//	                                    text has reply_to
//	image          after|loc, src, width_mm, like
//	                                    add a PNG as an inline picture, in a new
//	                                    paragraph after 'after' or at the end of 'loc'
//	insert_row     loc, count|rows, where
//	                                    add table rows below the row at loc
//	                                    (.../t0/r1), or above it with where
//	                                    "above": count empty rows, or one
//	                                    row per entry of rows, each a list of
//	                                    the texts of its new cells
//	proof_mark     loc, mark, find, text, all
//	                                    add a proofreading mark: right after
//	                                    find (space, insert, punct) or over it
//	                                    (join, delete, replace); text is what
//	                                    insert, punct and replace put there
//	delete_proof_mark  loc|all, mark, find
//	                                    delete a proofreading mark that starts
//	                                    at loc, or every one with all, those in
//	                                    text boxes, notes and headers included
//
// set_text, insert_after and insert_before also take char_shape, a loc
// whose character shape the new text gets instead of the usual one.
type Op struct {
	Op        string     `json:"op"`
	Loc       string     `json:"loc,omitempty"`
	After     string     `json:"after,omitempty"`
	Text      *string    `json:"text,omitempty"`
	Find      string     `json:"find,omitempty"`
	With      *string    `json:"with,omitempty"`
	All       bool       `json:"all,omitempty"`
	Paras     []NewPara  `json:"paras,omitempty"`
	ReplyTo   string     `json:"reply_to,omitempty"`
	Like      string     `json:"like,omitempty"`
	CharShape string     `json:"char_shape,omitempty"`
	Src       string     `json:"src,omitempty"`
	WidthMM   float64    `json:"width_mm,omitempty"`
	Count     int        `json:"count,omitempty"`
	Rows      [][]string `json:"rows,omitempty"`
	Where     string     `json:"where,omitempty"`
	Mark      string     `json:"mark,omitempty"`
}

// Values of where, the side of the row insert_row adds to.
const (
	whereAbove = "above"
	whereBelow = "below" // the default
)

// maxRows caps the rows one insert_row adds, so a typo in count does not
// build a huge document.
const maxRows = 1000

// NewPara is one paragraph added by insert_after or insert_before. Like
// names an existing paragraph whose paragraph, style and character shapes
// are copied; without it the shapes of the op's loc are used.
type NewPara struct {
	Text string `json:"text"`
	Like string `json:"like,omitempty"`
}

// ParseSpec reads a JSON spec. Unknown fields are rejected so a typo does
// not silently drop an edit.
func ParseSpec(r io.Reader) (*Spec, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var s Spec
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("spec: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("spec: more text after the JSON object; put every op in one \"ops\" list")
	}
	if len(s.Ops) == 0 {
		return nil, fmt.Errorf("spec: no ops")
	}
	for i := range s.Ops {
		if err := s.Ops[i].check(); err != nil {
			return nil, fmt.Errorf("spec: %s: %w", s.Ops[i].label(i), err)
		}
	}
	return &s, nil
}

func (o *Op) label(i int) string {
	return fmt.Sprintf("op %d (%s)", i, o.Op)
}

func (o *Op) check() error {
	need := func(ok bool, what string) error {
		if !ok {
			return fmt.Errorf("%s is required", what)
		}
		return nil
	}
	var err error
	switch o.Op {
	case "set_text":
		if err = need(o.Loc != "", "loc"); err == nil {
			if err = need(o.Text != nil, "text"); err == nil {
				err = checkText(*o.Text)
			}
		}
	case "replace":
		if err = need(o.Loc != "", "loc"); err == nil {
			if err = need(o.Find != "", "find"); err == nil {
				if err = need(o.With != nil, "with"); err == nil {
					err = checkText(*o.With)
				}
			}
		}
	case "insert_after", "insert_before":
		if err = need(o.Loc != "", "loc"); err == nil {
			err = need(len(o.Paras) > 0, "paras")
		}
		for _, p := range o.Paras {
			if err == nil {
				err = checkText(p.Text)
			}
		}
	case "delete", "delete_memo":
		err = need(o.Loc != "", "loc")
	case "add_memo":
		switch {
		case o.Loc == "":
			err = fmt.Errorf("loc is required")
		case o.Text == nil || strings.TrimSpace(*o.Text) == "":
			err = fmt.Errorf("text is required")
		case o.Find != "" && o.ReplyTo != "":
			err = fmt.Errorf("give find or reply_to, not both")
		default:
			err = checkText(*o.Text)
		}
	case "image":
		switch {
		case (o.After == "") == (o.Loc == ""):
			err = fmt.Errorf("exactly one of after and loc is required")
		case o.Src == "":
			err = fmt.Errorf("src is required")
		case !(o.WidthMM > 0):
			err = fmt.Errorf("width_mm must be positive")
		}
	case "insert_row":
		switch {
		case o.Loc == "":
			err = fmt.Errorf("loc is required")
		case o.Count != 0 && len(o.Rows) > 0:
			err = fmt.Errorf("give count or rows, not both")
		case o.Count == 0 && len(o.Rows) == 0:
			err = fmt.Errorf("count or rows is required")
		case o.Count < 0 || o.Count > maxRows || len(o.Rows) > maxRows:
			err = fmt.Errorf("an insert_row adds 1 to %d rows", maxRows)
		case o.Where != "" && o.Where != whereAbove && o.Where != whereBelow:
			err = fmt.Errorf("where must be above or below, not %q", o.Where)
		}
		for _, r := range o.Rows {
			for _, s := range r {
				if err == nil {
					err = checkText(s)
				}
			}
		}
	case "proof_mark", "delete_proof_mark":
		err = o.checkProof()
	case "":
		err = fmt.Errorf("op is required")
	default:
		err = fmt.Errorf("unknown op (want set_text, replace, insert_after, insert_before, delete, add_memo, delete_memo, image, insert_row, proof_mark or delete_proof_mark)")
	}
	if err == nil && o.Op != "insert_row" && (o.Count != 0 || o.Rows != nil) {
		err = fmt.Errorf("count and rows are only for insert_row")
	}
	if err == nil && o.Op != "insert_row" && o.Where != "" {
		err = fmt.Errorf("where is only for insert_row")
	}
	if err == nil && o.Op != "add_memo" && o.ReplyTo != "" {
		err = fmt.Errorf("reply_to is only for add_memo")
	}
	if err == nil && o.Mark != "" && o.Op != "proof_mark" && o.Op != "delete_proof_mark" {
		err = fmt.Errorf("mark is only for proof_mark and delete_proof_mark")
	}
	if err == nil && o.CharShape != "" {
		switch o.Op {
		case "set_text", "insert_after", "insert_before":
		default:
			err = fmt.Errorf("char_shape is only for set_text, insert_after and insert_before")
		}
	}
	return err
}

// checkText rejects control characters other than tab and line break,
// which have no HWPX text form.
func checkText(s string) error {
	for _, r := range s {
		if r < 0x20 && r != '\t' && r != '\n' {
			return fmt.Errorf("text has control character %U (only \\t and \\n are allowed)", r)
		}
	}
	return nil
}
