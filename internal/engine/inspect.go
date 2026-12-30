package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

// InspectResult is what Inspect finds in a document beside its body text.
type InspectResult struct {
	Notes        []Note        `json:"notes"`
	Personal     []Personal    `json:"personal"`
	Hidden       []HiddenText  `json:"hidden"`
	Instructions []Instruction `json:"instructions"`
}

// Note is text outside the body. Kind is "header", "footer", "footnote",
// "endnote", "caption" or "comment" (a hidden comment). Section and Para are
// the top-level paragraph that holds it, as in the s<section>/p<para>
// locations of 'why-hwp text'.
type Note struct {
	Kind    string `json:"kind"`
	Section int    `json:"section"`
	Para    int    `json:"para"`
	Text    string `json:"text"`
}

// Personal is a piece of personal data. Kind is "ssn" (resident registration
// number), "card", "phone" or "email"; Scope is "body" (table cells and text
// boxes included) or the kind of the note it is in. Text is masked.
type Personal struct {
	Kind    string `json:"kind"`
	Section int    `json:"section"`
	Para    int    `json:"para"`
	Scope   string `json:"scope"`
	Text    string `json:"text"`
}

// HiddenText is text a reader of the page cannot see. Kind is
// "same_as_background", "near_invisible" or "zero_size". Text is cut when
// long; Chars is the full length.
type HiddenText struct {
	Kind    string  `json:"kind"`
	Section int     `json:"section"`
	Para    int     `json:"para"`
	Text    string  `json:"text"`
	Chars   int     `json:"chars"`
	Color   string  `json:"color"`
	SizePt  float64 `json:"size_pt"`
}

// Instruction is text that reads like an instruction to a program that
// processes the document. Scope tells where it is ("body", "tableCell",
// "header", ...), Matched is the part that gave it away.
type Instruction struct {
	Kind       string `json:"kind"`
	Confidence string `json:"confidence"`
	Section    int    `json:"section"`
	Para       int    `json:"para"`
	Scope      string `json:"scope"`
	Text       string `json:"text"`
	Matched    string `json:"matched"`
}

// Inspect looks through the document at in (.hwp or .hwpx). It needs no
// fonts. A done ctx returns at once, as in Convert.
func Inspect(ctx context.Context, in string) (*InspectResult, error) {
	e, err := loadRunner(ctx)
	if err != nil {
		return nil, err
	}
	work, remove, err := newWorkDir("in")
	if err != nil {
		return nil, err
	}
	return detach(ctx, "inspect", func() (*InspectResult, error) {
		inName := "input" + strings.ToLower(filepath.Ext(in))
		if err := copyInput(in, filepath.Join(work, "in", inName)); err != nil {
			return nil, err
		}
		out, err := e.run(ctx, []string{"inspect", "--in", "/in/" + inName}, []mount{
			{host: filepath.Join(work, "in"), guest: "/in", readOnly: true},
		})
		if err != nil {
			return nil, err
		}
		return parseInspect(out)
	}, func(*InspectResult) error { return nil }, remove)
}

// parseInspect reads the engine's inspect report. The lists must all be
// there: a report without one must not read as "nothing found".
func parseInspect(b []byte) (*InspectResult, error) {
	var r InspectResult
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("engine inspect: bad report: %w", err)
	}
	if r.Notes == nil || r.Personal == nil || r.Hidden == nil || r.Instructions == nil {
		return nil, fmt.Errorf("engine inspect: incomplete report")
	}
	return &r, nil
}
