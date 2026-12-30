package limits

import (
	"archive/zip"
	"errors"
	"strings"
	"testing"
)

func TestReadAll(t *testing.T) {
	if b, err := ReadAll(strings.NewReader("1234"), 4); err != nil || string(b) != "1234" {
		t.Errorf("at the limit: %q, %v", b, err)
	}
	if _, err := ReadAll(strings.NewReader("12345"), 4); !errors.Is(err, ErrTooLarge) {
		t.Errorf("over the limit: %v", err)
	}
}

func entry(name string, size uint64) *zip.File {
	return &zip.File{FileHeader: zip.FileHeader{Name: name, UncompressedSize64: size}}
}

func TestCheckZip(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files []*zip.File
		ok    bool
	}{
		{"at the limit", []*zip.File{entry("a.xml", Total/2), entry("b.xml", Total/2)}, true},
		{"over", []*zip.File{entry("a.xml", Total/2), entry("b.xml", Total/2), entry("content.hpf", 1)}, false},
		{"pictures do not count", []*zip.File{entry("a.xml", Total), entry("BinData/1.png", Total)}, true},
		{"sum past 64 bits", []*zip.File{entry("a.xml", 1<<63), entry("b.xml", 1<<63)}, false},
	} {
		if err := CheckZip(&zip.Reader{File: tc.files}); (err == nil) != tc.ok || err != nil && !errors.Is(err, ErrTooLarge) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}

func TestOpenLimit(t *testing.T) {
	if _, err := Open(entry("a.xml", Part+1)); !errors.Is(err, ErrTooLarge) {
		t.Errorf("err = %v, want ErrTooLarge", err)
	}
}
