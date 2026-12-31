package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A text box is drawn as tall as its text, as Hancom Office grows it when it
// opens the document, whether the text has no stored lines (an edit) or the
// grown height is only in hp:curSz (a file Hancom Office saved). A box whose
// size is protected and one its text fits keep their height.
func TestRenderGrowsTextBox(t *testing.T) {
	const (
		width, height = 20000, 4000 // HWPUNIT, 1/7200 inch
		dpi           = 72
		slack         = 400 // the width of the line
	)
	lines := func(n int) string { // stored lines 1600 apart, each 1000 tall
		var b strings.Builder
		b.WriteString("<hp:linesegarray>")
		for i := range n {
			fmt.Fprintf(&b, `<hp:lineseg textpos="%d" vertpos="%d" vertsize="1000" textheight="1000" baseline="850" spacing="600" horzpos="0" horzsize="%d" flags="393216"/>`, i*2, i*1600, width)
		}
		return b.String() + "</hp:linesegarray>"
	}
	text := strings.Repeat("가 ", 200)
	for _, tc := range []struct {
		name        string
		cur         int
		protect     int
		text, lines string
		min, max    int // height drawn, HWPUNIT
	}{
		{"edited", height, 0, text, "", 3 * height, 20 * height},
		{"grown by Hancom Office", 9000, 0, "가 가 가 가 가 가", lines(6), 9000, 9000},
		{"protected", height, 1, text, "", height, height},
		{"fits", height, 0, "가", "", height, height},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rect := fmt.Sprintf(`<hp:run charPrIDRef="0"><hp:rect id="7001" zOrder="1" numberingType="PICTURE" textWrap="TOP_AND_BOTTOM" textFlow="BOTH_SIDES" lock="0" dropcapstyle="None" href="" groupLevel="0" instid="7001" ratio="0">`+
				`<hp:offset x="0" y="0"/><hp:orgSz width="%[1]d" height="%[2]d"/><hp:curSz width="%[1]d" height="%[3]d"/><hp:flip horizontal="0" vertical="0"/><hp:rotationInfo angle="0" centerX="%[4]d" centerY="%[5]d" rotateimage="0"/>`+
				`<hp:renderingInfo><hc:transMatrix e1="1" e2="0" e3="0" e4="0" e5="1" e6="0"/><hc:scaMatrix e1="1" e2="0" e3="0" e4="0" e5="%[6]g" e6="0"/><hc:rotMatrix e1="1" e2="0" e3="0" e4="0" e5="1" e6="0"/></hp:renderingInfo>`+
				`<hp:lineShape color="#FF0000" width="283" style="SOLID" endCap="FLAT" headStyle="NORMAL" tailStyle="NORMAL" headfill="1" tailfill="1" headSz="MEDIUM_MEDIUM" tailSz="MEDIUM_MEDIUM" outlineStyle="NORMAL" alpha="0"/>`+
				`<hp:drawText lastWidth="%[1]d" name="" editable="0"><hp:subList id="" textDirection="HORIZONTAL" lineWrap="BREAK" vertAlign="TOP" linkListIDRef="0" linkListNextIDRef="0" textWidth="0" textHeight="0" hasTextRef="0" hasNumRef="0">`+
				`<hp:p id="0" paraPrIDRef="0" styleIDRef="0" pageBreak="0" columnBreak="0" merged="0"><hp:run charPrIDRef="0"><hp:t>%[7]s</hp:t></hp:run>%[8]s</hp:p></hp:subList><hp:textMargin left="0" right="0" top="0" bottom="0"/></hp:drawText>`+
				`<hc:pt0 x="0" y="0"/><hc:pt1 x="%[1]d" y="0"/><hc:pt2 x="%[1]d" y="%[2]d"/><hc:pt3 x="0" y="%[2]d"/>`+
				`<hp:sz width="%[1]d" widthRelTo="ABSOLUTE" height="%[2]d" heightRelTo="ABSOLUTE" protect="%[9]d"/><hp:pos treatAsChar="0" affectLSpacing="0" flowWithText="0" allowOverlap="1" holdAnchorAndSO="0" vertRelTo="PAPER" horzRelTo="PAPER" vertAlign="TOP" horzAlign="LEFT" vertOffset="7200" horzOffset="7200"/><hp:outMargin left="0" right="0" top="0" bottom="0"/></hp:rect></hp:run>`,
				width, height, tc.cur, width/2, tc.cur/2, float64(tc.cur)/height, tc.text, tc.lines, tc.protect)
			name := filepath.Join(t.TempDir(), "box.hwpx")
			addRun(t, "../../testdata/sample.hwpx", name, rect)
			got := 0
			err := Render(context.Background(), name, dpi, []int{1}, func(_ int, images []PageImage) error {
				f, err := os.Open(images[0].Path)
				if err != nil {
					return err
				}
				defer f.Close()
				img, err := png.Decode(f)
				if err != nil {
					return err
				}
				// The left edge of the box is red.
				top, bottom := -1, -1
				for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
					for x := dpi - 2; x <= dpi+2; x++ {
						if r, g, b, _ := img.At(x, y).RGBA(); r > 0xc000 && g < 0x8000 && b < 0x8000 {
							if top < 0 {
								top = y
							}
							bottom = y
						}
					}
				}
				got = (bottom - top) * 7200 / dpi
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if got < tc.min-slack || got > tc.max+slack {
				t.Errorf("box drawn %d tall, want %d to %d", got, tc.min, tc.max)
			}
		})
	}
}

// A box that takes the room of the lines it stands on is drawn above the text
// of its paragraph, whether the lines are stored (Hancom Office leaves a gap
// before them) or not, also when it grows.
func TestRenderTextBelowBox(t *testing.T) {
	needEngine(t)
	const (
		width, height = 20000, 4000 // HWPUNIT, 1/7200 inch
		dpi           = 72
	)
	line := func(vertpos int) string {
		return fmt.Sprintf(`<hp:linesegarray><hp:lineseg textpos="0" vertpos="%d" vertsize="1000" textheight="1000" baseline="850" spacing="600" horzpos="0" horzsize="42520" flags="393216"/></hp:linesegarray>`, vertpos)
	}
	for _, tc := range []struct {
		name, text string
		stored     bool
		min, max   int // height drawn, HWPUNIT
	}{
		{"stored", "", true, height, height},
		{"stored, grown", strings.Repeat("　 ", 100), true, 2 * height, 20 * height},
		{"not stored", "", false, height, height},
		{"not stored, grown", strings.Repeat("　 ", 100), false, 2 * height, 20 * height},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			at := func(vertpos int) string {
				if tc.stored {
					return line(vertpos)
				}
				return ""
			}
			box := fmt.Sprintf(`<hp:rect id="7001" zOrder="1" numberingType="PICTURE" textWrap="TOP_AND_BOTTOM" textFlow="BOTH_SIDES" lock="0" dropcapstyle="None" href="" groupLevel="0" instid="7001" ratio="0">`+
				`<hp:offset x="0" y="0"/><hp:orgSz width="%[1]d" height="%[2]d"/><hp:curSz width="%[1]d" height="%[2]d"/><hp:flip horizontal="0" vertical="0"/><hp:rotationInfo angle="0" centerX="%[3]d" centerY="%[4]d" rotateimage="0"/>`+
				`<hp:renderingInfo><hc:transMatrix e1="1" e2="0" e3="0" e4="0" e5="1" e6="0"/><hc:scaMatrix e1="1" e2="0" e3="0" e4="0" e5="1" e6="0"/><hc:rotMatrix e1="1" e2="0" e3="0" e4="0" e5="1" e6="0"/></hp:renderingInfo>`+
				`<hp:lineShape color="#FF0000" width="283" style="SOLID" endCap="FLAT" headStyle="NORMAL" tailStyle="NORMAL" headfill="1" tailfill="1" headSz="MEDIUM_MEDIUM" tailSz="MEDIUM_MEDIUM" outlineStyle="NORMAL" alpha="0"/>`+
				`<hp:drawText lastWidth="%[1]d" name="" editable="0">`+listStart+para("0", `<hp:t>%[5]s</hp:t>`)+listEnd+`<hp:textMargin left="0" right="0" top="0" bottom="0"/></hp:drawText>`+
				`<hc:pt0 x="0" y="0"/><hc:pt1 x="%[1]d" y="0"/><hc:pt2 x="%[1]d" y="%[2]d"/><hc:pt3 x="0" y="%[2]d"/>`+
				`<hp:sz width="%[1]d" widthRelTo="ABSOLUTE" height="%[2]d" heightRelTo="ABSOLUTE" protect="0"/><hp:pos treatAsChar="0" affectLSpacing="0" flowWithText="1" allowOverlap="0" holdAnchorAndSO="0" vertRelTo="PARA" horzRelTo="COLUMN" vertAlign="TOP" horzAlign="LEFT" vertOffset="0" horzOffset="0"/><hp:outMargin left="0" right="0" top="0" bottom="0"/></hp:rect>`,
				width, height, width/2, height/2, tc.text)
			withLine := func(p string, vertpos int) string {
				return strings.TrimSuffix(p, "</hp:p>") + at(vertpos) + "</hp:p>"
			}
			name := editSample(t, func(s string) string {
				first := s[:strings.Index(s, "<hp:linesegarray>")] + at(0) + "</hp:p>"
				return first + withLine(para("0", `<hp:t>가나다라마바사</hp:t>`+box), 1600+height) +
					withLine(para("0", `<hp:t>가나다라마바사</hp:t>`), 3200+height) + "</hs:sec>"
			})
			top, bottom, over, below := -1, -1, 0, 0
			err := Render(testCtx(t), name, dpi, []int{1}, func(_ int, images []PageImage) error {
				f, err := os.Open(images[0].Path)
				if err != nil {
					return err
				}
				defer f.Close()
				img, err := png.Decode(f)
				if err != nil {
					return err
				}
				// The body starts 8504 from the left. The box is red, the text black.
				left := 8504 * dpi / 7200
				for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
					for x := left - 2; x <= left+2; x++ {
						if r, g, b, _ := img.At(x, y).RGBA(); r > 0xc000 && g < 0x8000 && b < 0x8000 {
							if top < 0 {
								top = y
							}
							bottom = y
						}
					}
				}
				for y := top + 3; y < img.Bounds().Max.Y; y++ {
					for x := left + 4; x < left+60; x++ {
						if r, _, _, _ := img.At(x, y).RGBA(); r < 0x6000 {
							if y < bottom-2 {
								over++
							} else {
								below++
							}
						}
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := (bottom - top) * 7200 / dpi; top < 0 || got < tc.min-400 || got > tc.max+400 {
				t.Errorf("box drawn %d tall, want %d to %d", got, tc.min, tc.max)
			}
			if over > 0 || below == 0 {
				t.Errorf("%d dark points in the box and %d below it, want none in the box", over, below)
			}
		})
	}
}

// addRun copies the HWPX file src to dst with run added to the first
// paragraph of its first section.
func addRun(t *testing.T, src, dst, run string) {
	t.Helper()
	zr, err := zip.OpenReader(src)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, e := range zr.File {
		if e.Name != "Contents/section0.xml" {
			if err := zw.Copy(e); err != nil {
				t.Fatal(err)
			}
			continue
		}
		r, err := e.Open()
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		_, err = b.ReadFrom(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		w, err := zw.Create(e.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(strings.Replace(b.String(), "</hp:run>", "</hp:run>"+run, 1))); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}
