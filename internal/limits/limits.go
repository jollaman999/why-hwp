// Package limits bounds what the readers take from one file, so that a small
// crafted document cannot use up the memory of the machine.
package limits

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	// Part is the most bytes read from one part of a document: a zip entry,
	// or a compound file stream before or after it is inflated. The built-in
	// engine has the same limit.
	Part = 256 << 20
	// Total is the most bytes of markup read from one document, pictures and
	// other embedded files not counted.
	Total = 512 << 20
	// Blocks is the most paragraphs a document may have.
	Blocks = 1 << 20
	// Records is the most data records of one HWP stream.
	Records = 4 << 20
	// Covered is the most bytes of text the proofreading marks of a document
	// may cover together. Marks may lie over one another, so a few kilobytes
	// could otherwise ask for many copies of a long paragraph.
	Covered = 64 << 20
)

// ErrTooLarge is wrapped by every error for a document over a limit.
var ErrTooLarge = errors.New("document too large")

// ErrBlocks is the error for a document with more than Blocks paragraphs.
var ErrBlocks = fmt.Errorf("%w: over %d paragraphs", ErrTooLarge, Blocks)

// ErrCovered is the error for a document whose proofreading marks cover more
// than Covered bytes.
var ErrCovered = fmt.Errorf("%w: its proofreading marks cover over %d bytes", ErrTooLarge, int64(Covered))

// ReadAll reads r to its end and fails when it holds more than max bytes.
func ReadAll(r io.Reader, max int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, fmt.Errorf("%w: over %d bytes", ErrTooLarge, max)
	}
	return b, nil
}

// Open opens a zip entry of at most Part bytes. The zip reader fails when an
// entry inflates to more than its declared size, so checking that is enough.
func Open(f *zip.File) (io.ReadCloser, error) {
	if f.UncompressedSize64 > Part {
		return nil, fmt.Errorf("%w: %d bytes, over %d", ErrTooLarge, f.UncompressedSize64, int64(Part))
	}
	return f.Open()
}

// CheckZip fails when the XML parts of a package together inflate to more
// than Total bytes.
func CheckZip(zr *zip.Reader) error {
	left := uint64(Total)
	for _, f := range zr.File {
		switch {
		case strings.HasSuffix(f.Name, ".xml"), strings.HasSuffix(f.Name, ".hpf"), strings.HasSuffix(f.Name, ".rels"):
		default:
			continue
		}
		if f.UncompressedSize64 > left {
			return fmt.Errorf("%w: its XML is over %d bytes", ErrTooLarge, int64(Total))
		}
		left -= f.UncompressedSize64
	}
	return nil
}
