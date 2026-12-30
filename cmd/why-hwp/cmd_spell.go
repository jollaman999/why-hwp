package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jollaman999/why-hwp/internal/engine"
	"github.com/jollaman999/why-hwp/internal/load"
	"github.com/jollaman999/why-hwp/internal/model"
	"github.com/jollaman999/why-hwp/internal/outfile"
	"github.com/jollaman999/why-hwp/internal/spell"
)

func init() {
	register("spell", "Find common Korean spelling and spacing mistakes", runSpell)
}

func runSpell(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("spell", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "plain", "output format: plain or json")
	view := viewFlag(fs)
	ignoreName := fs.String("ignore", "", "file of words to leave alone, such as names, one per line (# comments)")
	specName := fs.String("spec", "", "write the corrections of the errors to this file as a spec for why-hwp apply")
	force := fs.Bool("force", false, "overwrite an existing -spec file")
	timeout := fs.Duration("timeout", 10*time.Minute, "time limit for the check of -spec, including the first engine compile for an .hwp input")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: why-hwp spell [-format plain|json] [-view accepted|original|markup] [-ignore words.txt] [-spec fixes.json [-force] [-timeout 10m]] <file>")
		fmt.Fprintln(stderr)
		fmt.Fprintln(stderr, "Files may be .hwpx, .hwp, .docx, .md or .txt; md and txt are read one")
		fmt.Fprintln(stderr, "block per line with locations l1, l2, ... Code in md is skipped.")
		fmt.Fprintln(stderr)
		fmt.Fprintln(stderr, "Finds mistakes by fixed rules: wrong forms, spacing the form alone")
		fmt.Fprintln(stderr, "settles, loanwords, doubled words and marks, brackets without a pair.")
		fmt.Fprintln(stderr, "It has no dictionary and does not read sentences. It misses much that")
		fmt.Fprintln(stderr, "the spell checker of Hancom Office finds and does not replace it: no")
		fmt.Fprintln(stderr, "finding does not mean no mistake.")
		fmt.Fprintln(stderr)
		fmt.Fprintln(stderr, "Plain output is one finding per line: <loc><TAB><level><TAB><wrong> →")
		fmt.Fprintln(stderr, "<right><TAB><reason>. Level error is wrong by the norms; check is often")
		fmt.Fprintln(stderr, "wrong, or right in some names and fields, and needs a person to decide.")
		fmt.Fprintln(stderr)
		fmt.Fprintln(stderr, "-spec takes an .hwpx or .hwp file in the accepted view and holds the")
		fmt.Fprintln(stderr, "errors only, those in text boxes (#box) included. Each correction is")
		fmt.Fprintln(stderr, "checked with apply, which takes an .hwp file through the built-in engine")
		fmt.Fprintln(stderr, "first; those it would refuse are left out.")
		fmt.Fprintln(stderr, "stderr says how many errors are not in the file, which and why.")
		fmt.Fprintln(stderr)
		fmt.Fprintln(stderr, "Exit status: 0 no errors (checks allowed), 1 errors found, 2 usage error")
		fmt.Fprintln(stderr, "or a file that cannot be read or written.")
		fmt.Fprintln(stderr)
		fs.PrintDefaults()
	}
	name, code := parseFileArgs(fs, args, format, view)
	if name == "" {
		return code
	}
	if *specName != "" {
		switch strings.ToLower(filepath.Ext(name)) {
		case ".hwpx", ".hwp":
		default:
			fmt.Fprintf(stderr, "why-hwp spell: -spec: apply edits .hwpx and .hwp files only, not %s\n", name)
			return 2
		}
		if model.View(*view) != model.ViewAccepted {
			fmt.Fprintln(stderr, "why-hwp spell: -spec needs -view accepted, the text apply edits")
			return 2
		}
		if *timeout <= 0 {
			fmt.Fprintln(stderr, "why-hwp spell: -timeout must be positive")
			return 2
		}
	}
	var opt spell.Options
	if *ignoreName != "" {
		data, err := os.ReadFile(*ignoreName)
		if err == nil {
			opt.Ignore, err = spell.ParseIgnore(data)
		}
		if err != nil {
			fmt.Fprintf(stderr, "why-hwp spell: -ignore: %v\n", err)
			return 2
		}
	}
	stored, err := load.Any(name)
	var unsupported *load.UnsupportedError
	if errors.As(err, &unsupported) {
		fmt.Fprintf(stderr, "why-hwp spell: unsupported file type %q (want .hwpx, .hwp, .docx, .md or .txt)\n", unsupported.Ext)
		return 2
	}
	if err != nil {
		fmt.Fprintf(stderr, "why-hwp spell: %v\n", err)
		return 2
	}
	shown := stored.InView(model.View(*view))
	rep := spell.Document(shown, opt)
	if *specName != "" && !writeSpellSpec(name, *specName, *force, *timeout, rep, stored, shown, stderr) {
		return 2
	}
	if *format == "json" {
		if code := writeJSON(stdout, stderr, rep); code != 0 {
			return 2
		}
	} else {
		for _, f := range rep.Findings {
			right := ""
			if f.Fixed() {
				right = " → " + oneLine(f.Right)
			}
			fmt.Fprintf(stdout, "%s\t%s\t%s%s\t%s\n", f.Loc, f.Level, oneLine(f.Wrong), right, f.Why)
		}
		fmt.Fprintf(stderr, "why-hwp spell: %d errors, %d checks\n", rep.Errors, rep.Checks)
	}
	if rep.Errors > 0 {
		return 1
	}
	return 0
}

// writeSpellSpec writes the spec that corrects the errors of rep, found in
// the file in, to name and tells how many it holds and which it leaves out.
// Without any no file is written, since apply refuses a spec without
// operations.
func writeSpellSpec(in, name string, force bool, timeout time.Duration, rep *spell.Report, stored, shown *model.Document, stderr io.Writer) bool {
	fail := func(err error) bool {
		fmt.Fprintf(stderr, "why-hwp spell: -spec: %v\n", err)
		return false
	}
	spec, left := spell.Spec(rep, stored, shown)
	var refused []spell.Refused
	if len(spec.Ops) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		src, err := applyInput(ctx, in)
		if err == nil {
			refused, err = within(ctx, func() ([]spell.Refused, error) { return spec.Check(src) })
		}
		if err != nil {
			return fail(fmt.Errorf("%s: %w", in, timeoutError(ctx, err, timeout)))
		}
	}
	if len(spec.Ops) > 0 {
		data, err := json.MarshalIndent(spec, "", "  ")
		if err == nil {
			err = outfile.Write(name, append(data, '\n'), force)
		}
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stderr, "why-hwp spell: %s: corrects %d of %d errors\n", name, rep.Errors-len(left)-len(refused), rep.Errors)
	} else {
		fmt.Fprintf(stderr, "why-hwp spell: %s: not written, nothing for apply to correct\n", name)
	}

	unknown := 0
	for _, f := range left {
		if !f.Fixed() {
			unknown++
		}
	}
	var counts []string
	for _, c := range []struct {
		n   int
		why string
	}{
		{len(refused), "apply refuses"},
		{unknown, "without a known correction"},
		{len(left) - unknown, "whose text does not occur once in one paragraph"},
	} {
		if c.n > 0 {
			counts = append(counts, fmt.Sprintf("%d %s", c.n, c.why))
		}
	}
	if len(counts) > 0 {
		fmt.Fprintf(stderr, "why-hwp spell: %d errors not in %s: %s\n", len(left)+len(refused), name, strings.Join(counts, ", "))
	}
	leftOut := func(f spell.Finding, why string) {
		fmt.Fprintf(stderr, "why-hwp spell: not in %s: %s %s (%s)\n", name, f.Loc, oneLine(f.Wrong), why)
	}
	for _, f := range refused {
		leftOut(f.Finding, "apply: "+oneLine(f.Err.Error()))
	}
	for _, f := range left {
		why := "no text around it that occurs once"
		switch {
		case !f.Fixed():
			why = "no correction known"
		case strings.HasSuffix(f.Loc, model.BoxSuffix):
			why = "no text around it that occurs once in one paragraph of the text box"
		}
		leftOut(f, why)
	}
	return true
}

// applyInput returns the HWPX package apply edits for the file in: the file
// itself, or what the built-in engine converts an .hwp file to.
func applyInput(ctx context.Context, in string) ([]byte, error) {
	if strings.ToLower(filepath.Ext(in)) != ".hwp" {
		return os.ReadFile(in)
	}
	cp, remove, err := copyInput("spell", in)
	if err != nil {
		return nil, err
	}
	defer remove()
	out := filepath.Join(filepath.Dir(cp), "converted.hwpx")
	if err := engine.Convert(ctx, cp, out, "hwpx"); err != nil {
		return nil, fmt.Errorf("convert to HWPX: %w", err)
	}
	return os.ReadFile(out)
}
