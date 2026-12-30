package xmldepth

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"
)

func nested(n int) string {
	return strings.Repeat("<a>", n) + strings.Repeat("</a>", n)
}

func TestTokenLimit(t *testing.T) {
	read := func(s string) error {
		d := NewDecoder(strings.NewReader(s))
		for {
			if _, err := d.Token(); err != nil {
				return err
			}
		}
	}
	if err := read(nested(Max)); err != io.EOF {
		t.Errorf("depth %d: %v", Max, err)
	}
	if err := read(nested(Max + 1)); !errors.Is(err, ErrTooDeep) {
		t.Errorf("depth %d: %v, want ErrTooDeep", Max+1, err)
	}
	if err := read("<r>" + strings.Repeat("<a/>", 3*Max) + "</r>"); err != io.EOF {
		t.Errorf("siblings: %v", err)
	}
}

func TestSkip(t *testing.T) {
	d := NewDecoder(strings.NewReader("<r><a><b/><b>x</b></a><c/></r>"))
	for i := 0; i < 2; i++ {
		if _, err := d.Token(); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Skip(); err != nil {
		t.Fatal(err)
	}
	tok, err := d.Token()
	if se, ok := tok.(xml.StartElement); err != nil || !ok || se.Name.Local != "c" {
		t.Fatalf("after Skip: %v, %v", tok, err)
	}

	d = NewDecoder(strings.NewReader("<r>" + nested(Max)))
	if _, err := d.Token(); err != nil {
		t.Fatal(err)
	}
	if err := d.Skip(); !errors.Is(err, ErrTooDeep) {
		t.Fatalf("Skip over deep XML: %v, want ErrTooDeep", err)
	}
}
