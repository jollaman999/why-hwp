package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/jollaman999/why-hwp/internal/engine"
)

func init() {
	register("inspect", "Show headers, footers, notes, captions, personal data and hidden text", runInspect)
}

func runInspect(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("inspect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "plain", "output format: plain or json")
	timeout := fs.Duration("timeout", 10*time.Minute, "time limit")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: why-hwp inspect [-format plain|json] [-timeout 10m] <file.hwp|file.hwpx>")
		fmt.Fprintln(stderr)
		fmt.Fprintln(stderr, "Shows what the text command leaves out and what a reader does not see:")
		fmt.Fprintln(stderr, "  notes         headers, footers, footnotes, endnotes, captions, hidden comments")
		fmt.Fprintln(stderr, "  personal      resident registration, card and phone numbers and email")
		fmt.Fprintln(stderr, "                addresses, masked")
		fmt.Fprintln(stderr, "  hidden        text in the color of its background, or under 1pt in size")
		fmt.Fprintln(stderr, "  instructions  text that reads like an instruction to an AI or a program")
		fmt.Fprintln(stderr, "Locations are those of why-hwp text: the paragraph that holds the item.")
		fmt.Fprintln(stderr, "Memos are shown by why-hwp info. The exit code is 0 whatever is found.")
		fmt.Fprintln(stderr)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return 2
	}
	if *format != "plain" && *format != "json" {
		fmt.Fprintf(stderr, "why-hwp inspect: unknown format %q (want plain or json)\n", *format)
		return 2
	}
	if *timeout <= 0 {
		fmt.Fprintln(stderr, "why-hwp inspect: -timeout must be positive")
		return 2
	}
	in := fs.Arg(0)
	switch strings.ToLower(filepath.Ext(in)) {
	case ".hwp", ".hwpx":
	default:
		fmt.Fprintf(stderr, "why-hwp inspect: %s: reads .hwp and .hwpx only\n", in)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	r, err := engine.Inspect(ctx, in)
	if err != nil {
		fmt.Fprintf(stderr, "why-hwp inspect: %s: %v\n", in, timeoutError(ctx, err, *timeout))
		return 1
	}
	if *format == "json" {
		return writeJSON(stdout, stderr, r)
	}
	printInspect(stdout, r)
	return 0
}

func printInspect(w io.Writer, r *engine.InspectResult) {
	loc := func(section, para int) string { return fmt.Sprintf("s%d/p%d", section, para) }
	fmt.Fprintf(w, "notes          %d\n", len(r.Notes))
	for _, n := range r.Notes {
		fmt.Fprintf(w, "  %s\t%s\t%s\n", loc(n.Section, n.Para), oneLine(n.Kind), oneLine(n.Text))
	}
	fmt.Fprintf(w, "personal       %d\n", len(r.Personal))
	for _, p := range r.Personal {
		fmt.Fprintf(w, "  %s\t%s (%s)\t%s\n", loc(p.Section, p.Para), oneLine(p.Kind), oneLine(p.Scope), oneLine(p.Text))
	}
	fmt.Fprintf(w, "hidden         %d\n", len(r.Hidden))
	for _, h := range r.Hidden {
		fmt.Fprintf(w, "  %s\t%s\t%s\n", loc(h.Section, h.Para), oneLine(h.Kind), oneLine(h.Text))
	}
	fmt.Fprintf(w, "instructions   %d\n", len(r.Instructions))
	for _, s := range r.Instructions {
		fmt.Fprintf(w, "  %s\t%s (%s, %s)\t%s\n", loc(s.Section, s.Para), oneLine(s.Kind), oneLine(s.Confidence), oneLine(s.Scope), oneLine(s.Text))
	}
}
