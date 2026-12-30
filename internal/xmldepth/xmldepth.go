// Package xmldepth reads XML with a limit on how deep elements nest.
//
// The readers of this program follow nested tables and text boxes with
// recursive calls, and rename every location inside a table cell when the
// cell ends. A small file that nests millions of elements would otherwise
// overflow the stack, and one that nests thousands of tables would take
// minutes.
package xmldepth

import (
	"encoding/xml"
	"fmt"
	"io"
)

// Max is the deepest nesting Decoder accepts. A table in a table cell adds
// about six elements, so this leaves room for well over a hundred nested
// tables.
const Max = 1024

// ErrTooDeep is returned by Decoder for XML nested deeper than Max.
var ErrTooDeep = fmt.Errorf("XML elements are nested deeper than %d", Max)

// Decoder is an xml.Decoder whose Token and Skip fail with ErrTooDeep.
// The other methods of xml.Decoder that read tokens do not count.
type Decoder struct {
	*xml.Decoder
	depth int
}

// NewDecoder returns a Decoder that reads from r.
func NewDecoder(r io.Reader) *Decoder {
	return &Decoder{Decoder: xml.NewDecoder(r)}
}

// Token returns the next token as xml.Decoder.Token does.
func (d *Decoder) Token() (xml.Token, error) {
	tok, err := d.Decoder.Token()
	if err != nil {
		return tok, err
	}
	switch tok.(type) {
	case xml.StartElement:
		d.depth++
		if d.depth > Max {
			return nil, ErrTooDeep
		}
	case xml.EndElement:
		d.depth--
	}
	return tok, nil
}

// Skip reads to the end of the element whose start tag was read last.
func (d *Decoder) Skip() error {
	for want := d.depth - 1; d.depth > want; {
		if _, err := d.Token(); err != nil {
			return err
		}
	}
	return nil
}
