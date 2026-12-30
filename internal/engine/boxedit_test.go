package engine

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jollaman999/why-hwp/internal/apply"
	"github.com/jollaman999/why-hwp/internal/load"
	"github.com/jollaman999/why-hwp/internal/model"
)

var wordRe = regexp.MustCompile(`\d+\.`)

// boxWords returns the words of a text box that no change deletes, with the
// number of the line each is in, and the number of lines. The words of
// paraMaker are all different and it writes no line breaks, so a line is a
// paragraph, one that a change deletes included.
func boxWords(b model.Block) (words []string, line []int, lines int) {
	spans := b.Spans
	if spans == nil {
		spans = model.Spans{{Text: b.Text}}
	}
	for _, s := range spans {
		for i, part := range strings.Split(s.Text, "\n") {
			if i > 0 {
				lines++
			}
			if s.Change&model.Deleted != 0 {
				continue
			}
			for _, w := range wordRe.FindAllString(part, -1) {
				words, line = append(words, w), append(line, lines)
			}
		}
	}
	return words, line, lines + 1
}

// The number of a line of a text box, as read from an HWPX or an HWP file, is
// the one apply finds its paragraph under, in the package the engine makes of
// the HWP file too. Replacing words in every other paragraph changes those
// and nothing else in the document.
func TestBoxNumbersFromHWP(t *testing.T) {
	needEngine(t)
	offline(t)
	ctx := testCtx(t)
	dir := t.TempDir()
	x, h, conv, out := filepath.Join(dir, "a.hwpx"), filepath.Join(dir, "a.hwp"), filepath.Join(dir, "conv.hwpx"), filepath.Join(dir, "out.hwpx")
	for seed := range uint64(2) {
		m := &paraMaker{r: rand.New(rand.NewPCG(seed, 5)), tracked: seed%2 == 1, plain: true}
		withParas(t, filepath.Join("..", "..", "testdata", "sample.hwpx"), x, m.paras(150, 2, ""))
		if err := Convert(ctx, x, h, "hwp"); err != nil {
			t.Fatal(err)
		}
		if err := Convert(ctx, h, conv, "hwpx"); err != nil {
			t.Fatal(err)
		}
		for _, f := range []struct{ read, edit string }{{x, x}, {h, conv}} {
			name := fmt.Sprintf("seed %d, %s", seed, filepath.Base(f.read))
			d, err := load.Document(f.read)
			if err != nil {
				t.Fatal(err)
			}
			src, err := os.ReadFile(f.edit)
			if err != nil {
				t.Fatal(err)
			}
			var ops []apply.Op
			var past apply.Spec
			var count []string
			edited := map[string]bool{}
			boxes, inner := 0, 0
			for _, b := range d.Blocks {
				if b.Kind != model.KindBox {
					continue
				}
				boxes++
				words, line, lines := boxWords(b)
				inner = max(inner, lines)
				for i, w := range words {
					if line[i]%2 != boxes%2 {
						continue
					}
					with := "new" + w
					ops = append(ops, apply.Op{Op: "replace", Loc: fmt.Sprintf("%s/p%d", b.Loc, line[i]), Find: w, With: &with})
					edited[b.Loc+"\n"+w] = true
				}
				past.Ops = append(past.Ops, apply.Op{Op: "replace", Loc: fmt.Sprintf("%s/p%d", b.Loc, lines), Find: "x", With: &b.Loc})
				count = append(count, fmt.Sprintf("the text boxes have %d paragraphs", lines))
			}
			// The number after the last line is one too many.
			errs, err := apply.CheckReplace(src, &past)
			if err != nil {
				t.Fatal(err)
			}
			for i, err := range errs {
				if err == nil || !strings.Contains(err.Error(), count[i]) {
					t.Errorf("%s: want %q, apply says %v", name, count[i], err)
				}
			}
			if boxes < 30 || len(ops) < 60 || inner < 5 {
				t.Errorf("%s: only %d text box lines, %d edits, %d paragraphs in one", name, boxes, len(ops), inner)
			}
			res, err := apply.Apply(src, &apply.Spec{Ops: ops}, apply.Options{})
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if err := os.WriteFile(out, res.Data, 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := load.Document(out)
			if err != nil {
				t.Fatal(err)
			}
			want := d.InView(model.ViewAccepted)
			for i := range want.Blocks {
				b := &want.Blocks[i]
				if b.Kind == model.KindBox {
					b.Text = wordRe.ReplaceAllStringFunc(b.Text, func(w string) string {
						if edited[b.Loc+"\n"+w] {
							return "new" + w
						}
						return w
					})
					b.Spans = nil
				}
			}
			if a, b := viewLines(want, model.ViewAccepted), viewLines(got, model.ViewAccepted); strings.Join(a, "\n") != strings.Join(b, "\n") {
				t.Errorf("%s: want and got: %s", name, firstDiff(a, b))
			}
		}
	}
}
