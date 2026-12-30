package engine

import (
	"path/filepath"
	"testing"

	"github.com/jollaman999/why-hwp/internal/load"
)

// The hyphen element gives the same text in the HWPX file, in the HWP file
// made from it and in the HWPX file made from that, whichever way it is
// spelled in the first.
func TestHyphenConverted(t *testing.T) {
	needEngine(t)
	offline(t)
	ctx := testCtx(t)
	dir := t.TempDir()
	x, h, back := filepath.Join(dir, "a.hwpx"), filepath.Join(dir, "a.hwp"), filepath.Join(dir, "back.hwpx")
	const want = "가-나-다"
	for _, name := range []string{"hypen", "hyphen"} {
		withParas(t, filepath.Join("..", "..", "testdata", "sample.hwpx"), x,
			`<hp:p id="0" paraPrIDRef="0" styleIDRef="0"><hp:run charPrIDRef="0"><hp:t>가<hp:`+name+`/>나-다</hp:t></hp:run></hp:p>`)
		if err := Convert(ctx, x, h, "hwp"); err != nil {
			t.Fatal(err)
		}
		if err := Convert(ctx, h, back, "hwpx"); err != nil {
			t.Fatal(err)
		}
		for _, file := range []string{x, h, back} {
			d, err := load.Document(file)
			if err != nil {
				t.Fatal(err)
			}
			if got := d.Blocks[len(d.Blocks)-1].Text; got != want {
				t.Errorf("hp:%s, %s: %q, want %q", name, filepath.Base(file), got, want)
			}
		}
	}
}
