package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jollaman999/why-hwp/internal/apply"
	"github.com/jollaman999/why-hwp/internal/engine"
	"github.com/jollaman999/why-hwp/internal/hwp"
	"github.com/jollaman999/why-hwp/internal/hwpx"
	"github.com/jollaman999/why-hwp/internal/limits"
	"github.com/jollaman999/why-hwp/internal/model"
	"github.com/jollaman999/why-hwp/internal/outfile"
)

func init() {
	register("apply", "Apply edits as tracked changes", runApply)
}

func runApply(args []string, stdout, stderr io.Writer) int {
	fset := newFlagSet("apply", flag.ContinueOnError)
	fset.SetOutput(stderr)
	specPath := fset.String("spec", "", "JSON edit spec (required)")
	out := fset.String("o", "", "output .hwpx path (required)")
	author := fset.String("author", "", "author name of tracked changes and memos (required unless -no-track without add_memo)")
	date := fset.String("date", "", "time of tracked changes and memos, RFC 3339 (default: now)")
	noTrack := fset.Bool("no-track", false, "edit without recording tracked changes")
	force := fset.Bool("force", false, "overwrite an existing output file")
	timeout := fset.Duration("timeout", 10*time.Minute, "time limit, including the first engine compile for an .hwp input")
	fset.Usage = func() {
		fmt.Fprintln(stderr, "Usage: why-hwp apply -spec spec.json -o out.hwpx [-author NAME] [-date RFC3339] [-no-track] [-timeout 10m] [-force] <in.hwpx|in.hwp>")
		fmt.Fprintln(stderr)
		fmt.Fprintln(stderr, "Applies the ops in the spec to a copy of the document. Locations are the")
		fmt.Fprintln(stderr, "ones 'why-hwp text' prints for the input; ops do not renumber each other.")
		fmt.Fprintln(stderr, "A cell with several paragraphs is addressed by paragraph (.../c2/p1), as")
		fmt.Fprintln(stderr, "text prints it; the bare cell loc names its first paragraph.")
		fmt.Fprintln(stderr, "Text in text boxes is addressed by paragraph too: s0/p12#box/p0 is the")
		fmt.Fprintln(stderr, "first paragraph text prints for s0/p12#box, /p1 the next. A forced line")
		fmt.Fprintln(stderr, "break inside a paragraph is printed as \\n as well but does not start a new")
		fmt.Fprintln(stderr, "number; an error for a wrong number lists the paragraphs. s0/p12#box alone")
		fmt.Fprintln(stderr, "will do when there is one paragraph, and for replace, which then looks for")
		fmt.Fprintln(stderr, "find in all of them. The paragraphs of a text box inside another come before")
		fmt.Fprintln(stderr, "the one that holds it, which can be edited but not deleted.")
		fmt.Fprintln(stderr, "set_text, replace, insert_after, insert_before, delete")
		fmt.Fprintln(stderr, "and delete_proof_mark work there; memos, pictures, new proofreading marks")
		fmt.Fprintln(stderr, "and tables in a text box do not.")
		fmt.Fprintln(stderr, "Ops: set_text, replace, insert_after, insert_before, delete, delete_memo,")
		fmt.Fprintln(stderr, "add_memo, image, insert_row. Memos are added and deleted, and table rows")
		fmt.Fprintln(stderr, "added, without a tracked change. add_memo needs")
		fmt.Fprintln(stderr, "-author, with -no-track too. insert_row {loc, count or rows, where} adds")
		fmt.Fprintln(stderr, "rows below the row at loc, or above it with \"where\": \"above\". It fills the")
		fmt.Fprintln(stderr, "new cells from its rows, since later ops cannot address rows the input")
		fmt.Fprintln(stderr, "lacks.")
		fmt.Fprintln(stderr, "proof_mark {loc, mark, find, text, all} puts a proofreading mark on the")
		fmt.Fprintln(stderr, "text and leaves the text as it is: mark is space, insert or punct (right")
		fmt.Fprintln(stderr, "after find), or join, delete or replace (over find); insert, punct and")
		fmt.Fprintln(stderr, "replace take text. delete_proof_mark {loc, mark, find, all} deletes")
		fmt.Fprintln(stderr, "marks, those of the whole document with all and no loc, text boxes, notes,")
		fmt.Fprintln(stderr, "headers and memos included. Neither is a tracked change.")
		fmt.Fprintln(stderr, "Image paths in the spec are relative to the spec file.")
		fmt.Fprintln(stderr, "An .hwp input is converted to HWPX with the built-in engine first; the")
		fmt.Fprintln(stderr, "conversion can lose parts of the document, so check the output with")
		fmt.Fprintln(stderr, "'why-hwp verify -orig in.hwp out.hwpx'.")
		fmt.Fprintln(stderr, "An output with fewer tracked changes than the input has plus the ones")
		fmt.Fprintln(stderr, "the edit adds is not written and apply exits with status 1.")
		fmt.Fprintln(stderr)
		fset.PrintDefaults()
	}
	if err := fset.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fset.NArg() != 1 {
		fset.Usage()
		return 2
	}
	in := fset.Arg(0)
	fail := func(code int, format string, a ...any) int {
		fmt.Fprintf(stderr, "why-hwp apply: "+format+"\n", a...)
		return code
	}
	isHWP := false
	switch strings.ToLower(filepath.Ext(in)) {
	case ".hwpx":
	case ".hwp":
		isHWP = true
	default:
		return fail(2, "unsupported input %q (want .hwpx or .hwp)", filepath.Ext(in))
	}
	if *specPath == "" || *out == "" {
		return fail(2, "-spec and -o are required")
	}
	if *timeout <= 0 {
		return fail(2, "-timeout must be positive")
	}
	if strings.ToLower(filepath.Ext(*out)) != ".hwpx" {
		return fail(2, "output must be a .hwpx file: %s", *out)
	}
	if !*noTrack && strings.TrimSpace(*author) == "" {
		return fail(2, "-author is required to record tracked changes (or use -no-track)")
	}
	when := time.Now()
	if *date != "" {
		t, err := time.Parse(time.RFC3339, *date)
		if err != nil {
			return fail(2, "-date: %v", err)
		}
		when = t
	}
	if same, err := samePath(in, *out); err != nil {
		return fail(1, "%v", err)
	} else if same {
		return fail(2, "output %s is the input file; write to a new file", *out)
	}
	if _, err := os.Stat(*out); err == nil && !*force {
		return fail(2, "%s already exists (use -force to overwrite)", *out)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fail(1, "%v", err)
	}

	f, err := os.Open(*specPath)
	if err != nil {
		return fail(1, "%v", err)
	}
	spec, err := apply.ParseSpec(f)
	f.Close()
	if err != nil {
		return fail(2, "%s: %v", *specPath, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	src := in
	var orig *model.Document
	if isHWP {
		cp, remove, err := copyInput("apply", in)
		if err != nil {
			return fail(1, "%v", err)
		}
		defer remove()
		if orig, err = within(ctx, func() (*model.Document, error) { return hwp.Read(cp) }); err != nil {
			return fail(1, "%s: %v", in, timeoutError(ctx, err, *timeout))
		}
		src = filepath.Join(filepath.Dir(cp), "converted.hwpx")
		if err := engine.Convert(ctx, cp, src, "hwpx"); err != nil {
			return fail(1, "%s: convert to HWPX: %v", in, timeoutError(ctx, err, *timeout))
		}
		fmt.Fprintf(stderr, "why-hwp apply: converted %s to HWPX with the built-in engine; the conversion can lose parts of the document, check the result with why-hwp verify -orig %s %s\n", in, in, *out)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return fail(1, "%v", err)
	}
	res, err := within(ctx, func() (*apply.Result, error) {
		return apply.Apply(data, spec, apply.Options{
			Track:   !*noTrack,
			Author:  *author,
			Date:    when,
			BaseDir: filepath.Dir(*specPath),
		})
	})
	if err != nil {
		return fail(1, "%s: %v", in, timeoutError(ctx, err, *timeout))
	}
	pre, err := parseHWPX(data)
	if err != nil {
		return fail(1, "%s: %v", in, err)
	}
	converted := -1
	if orig == nil {
		orig = pre
	} else {
		converted = pre.Summary.TrackChanges
		warnProofLoss(stderr, "apply", in, orig.ProofCounts, pre.ProofCounts)
	}
	edited, err := parseHWPX(res.Data)
	if err != nil {
		return fail(1, "%s: count tracked changes in the output: %v", in, err)
	}
	inIDs, err := trackChangeIDs(data)
	if err != nil {
		return fail(1, "%s: count tracked changes: %v", in, err)
	}
	outIDs, err := trackChangeIDs(res.Data)
	if err != nil {
		return fail(1, "%s: count tracked changes in the output: %v", in, err)
	}
	added, err := marksOf(res.Data, newIDs(inIDs, outIDs))
	if err != nil {
		return fail(1, "%s: count tracked changes in the output: %v", in, err)
	}
	if err := editTrackChangeLoss(orig.Summary.TrackChanges, added, edited.Summary.TrackChanges, converted); err != nil {
		return fail(1, "%s: %v", in, err)
	}
	if err := outfile.Write(*out, res.Data, *force); err != nil {
		return fail(1, "%v", err)
	}
	mode := "untracked"
	if !*noTrack {
		mode = fmt.Sprintf("tracked as %q (author id %s)", *author, res.AuthorID)
	}
	untracked := ""
	switch {
	case res.MemosAdded == 1:
		untracked = ", 1 memo added without tracking"
	case res.MemosAdded > 1:
		untracked = fmt.Sprintf(", %d memos added without tracking", res.MemosAdded)
	}
	switch {
	case res.Memos == 1:
		untracked += ", 1 memo deleted without tracking"
	case res.Memos > 1:
		untracked += fmt.Sprintf(", %d memos deleted without tracking", res.Memos)
	}
	switch {
	case res.Rows == 1:
		untracked += ", 1 table row added without tracking"
	case res.Rows > 1:
		untracked += fmt.Sprintf(", %d table rows added without tracking", res.Rows)
	}
	untracked += proofSummary(res.ProofAdded, res.ProofDeleted)
	fmt.Fprintf(stdout, "%s: %d ops, %d insertions, %d deletions, %d images%s, %s\n",
		*out, res.Ops, res.Inserted, res.Deleted, res.Images, untracked, mode)
	return 0
}

// samePath reports whether a and b name the same file. b may not exist.
func samePath(a, b string) (bool, error) {
	sa, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	sb, err := os.Stat(b)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return os.SameFile(sa, sb), nil
}

// editTrackChangeLoss fails when an edited output has fewer tracked changes
// than the input had plus the ones the edit added. converted is the count
// in the HWPX copy of an .hwp input, or -1 for an .hwpx input.
func editTrackChangeLoss(in, added, out, converted int) error {
	if out >= in+added {
		return nil
	}
	msg := fmt.Sprintf("tracked changes lost: expected %d (%d in the input + %d added by this edit), the output has %d",
		in+added, in, added, out)
	if converted >= 0 && converted < in {
		msg += fmt.Sprintf("; the conversion to HWPX kept %d of the %d", converted, in)
	}
	return errors.New(msg + "; the output is not kept")
}

// trackChangeIDs lists the ids of the tracked-change entries in the header
// of an HWPX package held in memory, the entries change marks point to.
func trackChangeIDs(pkg []byte) ([]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(pkg), int64(len(pkg)))
	if err != nil {
		return nil, err
	}
	f, err := zr.Open("Contents/header.xml")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var ids []string
	dec := xml.NewDecoder(f)
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return ids, nil
		}
		if err != nil {
			return nil, fmt.Errorf("Contents/header.xml: %w", err)
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "trackChange" {
			id := ""
			for _, a := range se.Attr {
				if a.Name.Local == "id" {
					id = a.Value
				}
			}
			ids = append(ids, id)
		}
	}
}

// newIDs lists the ids in out that are not in in, each id in in matching
// one in out.
func newIDs(in, out []string) []string {
	left := map[string]int{}
	for _, id := range in {
		left[id]++
	}
	var ids []string
	for _, id := range out {
		if left[id] > 0 {
			left[id]--
			continue
		}
		ids = append(ids, id)
	}
	return ids
}

// marksOf counts the tracked changes in the sections of an HWPX package
// held in memory whose markers point to one of the header entries ids, as
// the HWPX reader counts them.
func marksOf(pkg []byte, ids []string) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	zr, err := zip.NewReader(bytes.NewReader(pkg), int64(len(pkg)))
	if err != nil {
		return 0, err
	}
	n := 0
	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, "Contents/section") || !strings.HasSuffix(f.Name, ".xml") {
			continue
		}
		rc, err := limits.Open(f)
		if err != nil {
			return 0, err
		}
		m, err := hwpx.ChangeMarks(rc, want)
		rc.Close()
		if err != nil {
			return 0, fmt.Errorf("%s: %w", f.Name, err)
		}
		n += m
	}
	return n, nil
}

// parseHWPX reads an HWPX package held in memory.
func parseHWPX(data []byte) (*model.Document, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	return hwpx.Parse(zr)
}
