package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jollaman999/why-hwp/internal/extract"
)

// An input replaced while extract works must not be cut by the page map of
// the document it replaced.
func TestExtractReadsInputOnce(t *testing.T) {
	in := filepath.Join(t.TempDir(), "in.hwpx")
	data, err := os.ReadFile(sampleHWPX)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(in, data, 0o644); err != nil {
		t.Fatal(err)
	}
	old := pageMap
	t.Cleanup(func() { pageMap = old })
	seen := ""
	pageMap = func(ctx context.Context, name string) (*extract.PageMap, error) {
		if err := os.WriteFile(in, []byte("replaced"), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if string(b) == string(data) {
			seen = name
		}
		return old(ctx, name)
	}
	runOK(t, "extract", "-pages", "1", "-o", filepath.Join(t.TempDir(), "out.hwpx"), in)
	if seen == "" {
		t.Error("the page map was not made from the document as it was at the start")
	}
	if _, err := os.Stat(filepath.Dir(seen)); !os.IsNotExist(err) {
		t.Errorf("copy left behind: %v", err)
	}
}

func TestWithin(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	block := make(chan struct{})
	defer close(block)
	_, err := within(ctx, func() (int, error) { <-block; return 1, nil })
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if msg := timeoutError(ctx, err, time.Minute).Error(); !strings.Contains(msg, "within 1m0s") {
		t.Errorf("message %q", msg)
	}
	if n, err := within(t.Context(), func() (int, error) { return 3, nil }); n != 3 || err != nil {
		t.Errorf("%d, %v", n, err)
	}
}
