package main

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/jollaman999/why-hwp/internal/model"
)

func init() {
	register("info", "Show document structure", runInfo)
}

func runInfo(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("info", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "plain", "output format: plain or json")
	view := viewFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: why-hwp info [-format plain|json] [-view accepted|original|markup] <file.hwpx|file.hwp|file.docx>")
		fmt.Fprintln(stderr)
		fmt.Fprintln(stderr, "Shows sections, paragraphs, tables, owner marks such as (A) or (A/B),")
		fmt.Fprintln(stderr, "memos with their author and date, proofreading marks, tracked changes by")
		fmt.Fprintln(stderr, "author, styles and pictures. A mark is shown with its kind (space, insert,")
		fmt.Fprintln(stderr, "punct, join, delete, replace, ...), the text it covers and, after ->, the")
		fmt.Fprintln(stderr, "text it carries. A loc ending in #box is a memo or mark in a text box;")
		fmt.Fprintln(stderr, "(header), (footer), (footnote), (endnote), (caption), (comment) or (memo)")
		fmt.Fprintln(stderr, "is one in such a part of the paragraph at the loc.")
		fmt.Fprintln(stderr, "Owner marks are counted in the text of -view (see why-hwp text -h); .hwp")
		fmt.Fprintln(stderr, "files have views too.")
		fmt.Fprintln(stderr)
		fs.PrintDefaults()
	}
	name, code := parseFileArgs(fs, args, format, view)
	if name == "" {
		return code
	}
	doc, code := loadDocument("info", name, model.View(*view), stderr)
	if doc == nil {
		return code
	}

	s := doc.Summary
	if *format == "json" {
		return writeJSON(stdout, stderr, nonNil(s))
	}

	fmt.Fprintf(stdout, "format         %s\n", s.Format)
	fmt.Fprintf(stdout, "sections       %d\n", s.Sections)
	fmt.Fprintf(stdout, "paragraphs     %d\n", s.Paragraphs)
	fmt.Fprintf(stdout, "tables         %d\n", len(s.Tables))
	for _, t := range s.Tables {
		fmt.Fprintf(stdout, "  %s\t%dx%d\n", t.Loc, t.Rows, t.Cols)
	}
	fmt.Fprintf(stdout, "owner marks    %d\n", len(s.OwnerMarks))
	for _, m := range s.OwnerMarks {
		fmt.Fprintf(stdout, "  %s\t%d\t%s\n", oneLine(m.Mark), m.Count, strings.Join(m.Locs, " "))
	}
	fmt.Fprintf(stdout, "memos          %d\n", len(s.Memos))
	for _, m := range s.Memos {
		text := oneLine(m.Text)
		if m.In != "" {
			text = "(" + m.In + ") " + text
		}
		fmt.Fprintf(stdout, "  %s\t%s%s\n", m.Loc, text, origin(m.Author, m.Date))
	}
	if s.Format == "hwpx" || s.Format == "hwp" {
		printProofMarks(stdout, s.ProofMarks)
	}
	fmt.Fprintf(stdout, "track changes  %d\n", s.TrackChanges)
	if s.TrackChanges > 0 {
		if s.View != "" {
			fmt.Fprintf(stdout, "  view\t%s\n", s.View)
		} else {
			fmt.Fprintf(stdout, "  view\tnone: %s tracked insertions and deletions are not told apart\n", s.Format)
		}
	}
	for _, a := range s.ChangeAuthors {
		dates := a.First
		if a.Last != a.First {
			dates += " to " + a.Last
		}
		name := a.Author
		if name == "" {
			name = "(no name)"
		}
		fmt.Fprintf(stdout, "  author\t%s\t%d inserted, %d deleted%s\n", oneLine(name), a.Insertions, a.Deletions, origin("", dates))
	}
	if s.Format == "hwpx" || s.Format == "hwp" {
		fmt.Fprintf(stdout, "para shapes    %d\n", s.ParaShapes)
		fmt.Fprintf(stdout, "char shapes    %d\n", s.CharShapes)
	}
	fmt.Fprintf(stdout, "styles         %d\n", len(s.Styles))
	for _, st := range s.Styles {
		name := st.Name
		if st.EngName != "" {
			name += " (" + st.EngName + ")"
		}
		fmt.Fprintf(stdout, "  %s\t%s\t%s\n", oneLine(st.ID), oneLine(st.Type), oneLine(name))
	}
	fmt.Fprintf(stdout, "pictures       %d\n", len(s.Pictures))
	for _, p := range s.Pictures {
		fmt.Fprintf(stdout, "  %s\t%s\n", p.Loc, oneLine(p.Ref))
	}
	fmt.Fprintf(stdout, "bin data       %d\n", len(s.BinData))
	for _, b := range s.BinData {
		fmt.Fprintf(stdout, "  %s\t%s\t%s\t%d bytes\n", oneLine(b.ID), oneLine(b.Path), oneLine(b.MediaType), b.Size)
	}
	return 0
}

// origin is the end of an info line that says who and when: a tab and the
// two values that are known.
func origin(author, date string) string {
	s := oneLine(author)
	if s != "" && date != "" {
		s += ", "
	}
	if s += oneLine(date); s == "" {
		return ""
	}
	return "\t" + s
}

// nonNil makes empty lists encode as [] rather than null.
func nonNil(s model.Summary) model.Summary {
	if s.Tables == nil {
		s.Tables = []model.Table{}
	}
	if s.Memos == nil {
		s.Memos = []model.Memo{}
	}
	if s.ProofMarks == nil {
		s.ProofMarks = []model.ProofMark{}
	}
	if s.Styles == nil {
		s.Styles = []model.Style{}
	}
	if s.Pictures == nil {
		s.Pictures = []model.Picture{}
	}
	if s.BinData == nil {
		s.BinData = []model.BinItem{}
	}
	if s.OwnerMarks == nil {
		s.OwnerMarks = []model.OwnerMark{}
	}
	if s.ChangeAuthors == nil {
		s.ChangeAuthors = []model.ChangeAuthor{}
	}
	return s
}
