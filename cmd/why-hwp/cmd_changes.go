package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jollaman999/why-hwp/internal/engine"
	"github.com/jollaman999/why-hwp/internal/extract"
	"github.com/jollaman999/why-hwp/internal/hwp"
	"github.com/jollaman999/why-hwp/internal/model"
	"github.com/jollaman999/why-hwp/internal/outfile"
)

func init() {
	register("changes", "Accept or reject tracked changes, delete memos", runChanges)
}

func runChanges(args []string, stdout, stderr io.Writer) int {
	fset := newFlagSet("changes", flag.ContinueOnError)
	fset.SetOutput(stderr)
	accept := fset.Bool("accept", false, "accept the changes: keep inserted text, take deleted text out")
	reject := fset.Bool("reject", false, "reject the changes: take inserted text out, keep deleted text")
	author := fset.String("author", "", "only the changes of this author")
	loc := fset.String("loc", "", "only the changes in these locations, separated by commas")
	locFile := fset.String("loc-file", "", "file with the locations, one per line; what follows a tab is ignored")
	memos := fset.Bool("delete-memos", false, "delete every memo")
	out := fset.String("o", "", "output .hwpx path (required)")
	force := fset.Bool("force", false, "overwrite an existing output file")
	timeout := fset.Duration("timeout", 10*time.Minute, "time limit, including the first engine compile for an .hwp input")
	fset.Usage = func() {
		fmt.Fprintln(stderr, "Usage: why-hwp changes -accept|-reject|-delete-memos -o out.hwpx [-author NAME] [-loc LOC,... | -loc-file FILE] [-timeout 10m] [-force] <in.hwpx|in.hwp>")
		fmt.Fprintln(stderr)
		fmt.Fprintln(stderr, "Writes a copy of the document with its tracked changes accepted or")
		fmt.Fprintln(stderr, "rejected. With -author or -loc only those changes are, and the others stay")
		fmt.Fprintln(stderr, "tracked. The text of the copy is what 'why-hwp text -view accepted' (or")
		fmt.Fprintln(stderr, "original) prints for the input; it is compared before anything is written.")
		fmt.Fprintln(stderr, "Changed character and paragraph shapes are kept or put back the same way.")
		fmt.Fprintln(stderr)
		fmt.Fprintln(stderr, "Locations are the ones 'why-hwp text -view markup' prints. One takes in")
		fmt.Fprintln(stderr, "what is inside it: a paragraph its tables and text boxes, a table its")
		fmt.Fprintln(stderr, "cells. -delete-memos deletes every memo, whatever -author and -loc say, and")
		fmt.Fprintln(stderr, "can be used with or without -accept or -reject.")
		fmt.Fprintln(stderr)
		fmt.Fprintln(stderr, "The preview and the document history (versions saved in the document) are")
		fmt.Fprintln(stderr, "left out, as they hold the text as it was.")
		fmt.Fprintln(stderr, "An .hwp input is converted to HWPX with the built-in engine first, as in")
		fmt.Fprintln(stderr, "apply.")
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
		fmt.Fprintf(stderr, "why-hwp changes: "+format+"\n", a...)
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
	opt := extract.ChangeOptions{Author: *author, DeleteMemos: *memos}
	switch {
	case *accept && *reject:
		return fail(2, "use one of -accept and -reject")
	case *accept:
		opt.Action = extract.AcceptChanges
	case *reject:
		opt.Action = extract.RejectChanges
	case !*memos:
		return fail(2, "one of -accept, -reject and -delete-memos is required")
	case *author != "" || *loc != "" || *locFile != "":
		return fail(2, "-author, -loc and -loc-file choose tracked changes; use them with -accept or -reject")
	}
	if *loc != "" && *locFile != "" {
		return fail(2, "use one of -loc and -loc-file")
	}
	if *out == "" {
		return fail(2, "-o is required")
	}
	if *timeout <= 0 {
		return fail(2, "-timeout must be positive")
	}
	if strings.ToLower(filepath.Ext(*out)) != ".hwpx" {
		return fail(2, "output must be a .hwpx file: %s", *out)
	}
	switch {
	case *loc != "":
		opt.Locs = locList(strings.Split(*loc, ","))
	case *locFile != "":
		b, err := os.ReadFile(*locFile)
		if err != nil {
			return fail(1, "%v", err)
		}
		opt.Locs = locList(strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n"))
	}
	if *loc+*locFile != "" && len(opt.Locs) == 0 {
		return fail(2, "no locations given")
	}
	for _, l := range opt.Locs {
		if strings.HasSuffix(l, model.BoxSuffix) {
			return fail(2, "%s: use %s, which takes in its text boxes", l, strings.TrimSuffix(l, model.BoxSuffix))
		}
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

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	src := in
	var orig *model.Document
	if isHWP {
		cp, remove, err := copyInput("changes", in)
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
		fmt.Fprintf(stderr, "why-hwp changes: converted %s to HWPX with the built-in engine; the conversion can lose parts of the document, compare the result with %s\n", in, in)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return fail(1, "%v", err)
	}
	if orig != nil {
		conv, err := parseHWPX(data)
		if err != nil {
			return fail(1, "%s: %v", in, err)
		}
		if a, b := orig.Summary.TrackChanges, conv.Summary.TrackChanges; b < a {
			return fail(1, "%s: the conversion to HWPX kept %d of the %d tracked changes; nothing is written", in, b, a)
		}
		if a, b := len(orig.Summary.Memos), len(conv.Summary.Memos); b < a {
			return fail(1, "%s: the conversion to HWPX kept %d of the %d memos; nothing is written", in, b, a)
		}
	}
	res, err := within(ctx, func() (*extract.ChangeResult, error) { return extract.Changes(data, opt) })
	if err != nil {
		return fail(1, "%s: %v", in, timeoutError(ctx, err, *timeout))
	}
	if err := outfile.Write(*out, res.Data, *force); err != nil {
		return fail(1, "%v", err)
	}
	if n := len(res.Joined); n > 0 {
		fmt.Fprintf(stderr, "why-hwp changes: %d paragraphs were joined to the next one as Hancom Office prints them, though 'why-hwp text -view accepted' prints them apart: %s\n", n, strings.Join(res.Joined, ", "))
	}
	var done []string
	if opt.Action != extract.KeepChanges {
		verb := "accepted"
		if opt.Action == extract.RejectChanges {
			verb = "rejected"
		}
		done = append(done, fmt.Sprintf("%d insertions and deletions and %d shape changes %s", res.Texts, res.Shapes, verb))
	}
	if opt.DeleteMemos {
		done = append(done, fmt.Sprintf("%d memos deleted", res.Memos))
	}
	if res.History > 0 {
		done = append(done, fmt.Sprintf("%d document history files left out", res.History))
	}
	fmt.Fprintf(stdout, "%s: %s; %d insertions and deletions still tracked\n", *out, strings.Join(done, ", "), res.Left)
	return 0
}

// locList returns the locations in items, each once, without the text that
// 'why-hwp text' prints after a tab.
func locList(items []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range items {
		l, _, _ = strings.Cut(l, "\t")
		if l = strings.TrimSpace(l); l != "" && !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	return out
}
