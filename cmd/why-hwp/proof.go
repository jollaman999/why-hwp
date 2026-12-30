package main

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"

	"github.com/jollaman999/why-hwp/internal/hwp"
	"github.com/jollaman999/why-hwp/internal/hwpx"
	"github.com/jollaman999/why-hwp/internal/model"
)

// printProofMarks writes the proofreading marks part of info: one line per
// mark with its loc, kind, the part of the paragraph it is in when that is not
// the text, the text it covers and the text it carries.
func printProofMarks(w io.Writer, marks []model.ProofMark) {
	fmt.Fprintf(w, "proof marks    %d\n", len(marks))
	for _, m := range marks {
		kind := oneLine(m.Kind)
		if m.Kind == "sign" {
			kind += " " + oneLine(m.Command)
		}
		if m.In != "" {
			kind += " (" + m.In + ")"
		}
		line := fmt.Sprintf("  %s\t%s\t%s", m.Loc, kind, oneLine(m.Text))
		if m.Insert != "" {
			line += " -> " + oneLine(m.Insert)
		}
		fmt.Fprintln(w, line)
	}
}

// proofLoss returns how many of the proofreading marks counted in in, by
// type, out does not have, and how many in has.
func proofLoss(in, out map[string]int) (lost, total int) {
	for typ, n := range in {
		total += n
		lost += max(0, n-out[typ])
	}
	return lost, total
}

// warnProofLoss warns on stderr when a converted document has fewer
// proofreading marks than the one it was made from. Unlike tracked changes,
// a mark does not change what the text says, so the output is kept.
func warnProofLoss(stderr io.Writer, cmd, name string, in, out map[string]int) {
	if lost, total := proofLoss(in, out); lost > 0 {
		fmt.Fprintf(stderr, "why-hwp %s: warning: %s: %d of %d proofreading marks were lost in the conversion; the text they mark is kept (why-hwp info lists the marks of the input)\n", cmd, name, lost, total)
	}
}

// checkProofMarks warns when the converted file out lost proofreading marks
// of in. A file the readers cannot open is not checked: such a document
// (HWP 3.0, distribution) has no marks info can list either.
func checkProofMarks(ctx context.Context, stderr io.Writer, name, in, out string) {
	want, err := within(ctx, func() (map[string]int, error) { return proofCounts(in) })
	if err != nil || len(want) == 0 {
		return
	}
	got, err := within(ctx, func() (map[string]int, error) { return proofCounts(out) })
	if err != nil {
		fmt.Fprintf(stderr, "why-hwp convert: warning: %s: cannot check the output for lost proofreading marks: %v\n", name, err)
		return
	}
	warnProofLoss(stderr, "convert", name, want, got)
}

// proofCounts counts the proofreading marks in name, an HWPX package or an
// HWP file whatever its extension.
func proofCounts(name string) (map[string]int, error) {
	if zr, err := zip.OpenReader(name); err == nil {
		defer zr.Close()
		doc, err := hwpx.Parse(&zr.Reader)
		if err != nil {
			return nil, err
		}
		return doc.ProofCounts, nil
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	doc, err := hwp.Parse(f)
	if err != nil {
		return nil, err
	}
	return doc.ProofCounts, nil
}

// proofSummary is the part of the apply summary on proofreading marks.
func proofSummary(added, deleted int) string {
	s := ""
	for _, x := range []struct {
		n    int
		what string
	}{{added, "added"}, {deleted, "deleted"}} {
		switch {
		case x.n == 1:
			s += ", 1 proofreading mark " + x.what
		case x.n > 1:
			s += fmt.Sprintf(", %d proofreading marks %s", x.n, x.what)
		}
	}
	return s
}
