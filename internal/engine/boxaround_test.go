package engine

import (
	"fmt"
	"image/png"
	"os"
	"regexp"
	"strings"
	"testing"
)

// boxDoc writes the body of a section in which every paragraph can have the
// lines Hancom Office stored, or none, as after an edit.
type boxDoc struct{ b strings.Builder }

const noLines = -1

func storedLines(vertpos ...int) string {
	if len(vertpos) == 0 || vertpos[0] == noLines {
		return ""
	}
	var b strings.Builder
	b.WriteString("<hp:linesegarray>")
	for i, v := range vertpos {
		fmt.Fprintf(&b, `<hp:lineseg textpos="%d" vertpos="%d" vertsize="1000" textheight="1000" baseline="850" spacing="600" horzpos="0" horzsize="42520" flags="393216"/>`, i*lineChars, v)
	}
	return b.String() + "</hp:linesegarray>"
}

// lineChars wide characters fill a line of the sample's body.
const lineChars = 42

func (d *boxDoc) para(content string, vertpos ...int) {
	d.b.WriteString(strings.TrimSuffix(para("0", content), "</hp:p>") + storedLines(vertpos...) + "</hp:p>")
}

func (d *boxDoc) text(vertpos ...int) { d.para(boxText, vertpos...) }

const boxText = `<hp:t>가나다라마바사</hp:t>`

// table adds a table as wide as the text, one line a row. The rows from the
// second to the one before edited+2 are new ones without stored lines; apply
// drops the line of the table's paragraph too when it adds rows.
func (d *boxDoc) table(rows, edited, height int, vertpos ...int) {
	m := &paraMaker{}
	x := m.object("tbl", fmt.Sprintf(`pageBreak="CELL" repeatHeader="1" rowCnt="%d" colCnt="1" cellSpacing="0" borderFillIDRef="3" noAdjust="0"`, rows)) +
		fmt.Sprintf(`<hp:sz width="42520" widthRelTo="ABSOLUTE" height="%d" heightRelTo="ABSOLUTE" protect="0"/>`, height) + parPos(0) + margins(0) +
		`<hp:inMargin left="510" right="510" top="141" bottom="141"/>`
	for r := range rows {
		at := 0
		if r > 0 && r <= edited {
			at = noLines
		}
		x += `<hp:tr><hp:tc name="" header="0" hasMargin="0" protect="0" editable="0" dirty="0" borderFillIDRef="3">` + listStart +
			strings.TrimSuffix(para("0", boxText), "</hp:p>") + storedLines(at) + "</hp:p>" + listEnd +
			fmt.Sprintf(`<hp:cellAddr colAddr="0" rowAddr="%d"/><hp:cellSpan colSpan="1" rowSpan="1"/><hp:cellSz width="42520" height="282"/><hp:cellMargin left="510" right="510" top="141" bottom="141"/></hp:tc></hp:tr>`, r)
	}
	d.para(x+`</hp:tbl>`, vertpos...)
}

func parPos(offset int) string {
	return fmt.Sprintf(`<hp:pos treatAsChar="0" affectLSpacing="0" flowWithText="1" allowOverlap="0" holdAnchorAndSO="0" vertRelTo="PARA" horzRelTo="PARA" vertAlign="TOP" horzAlign="LEFT" vertOffset="%d" horzOffset="0"/>`, offset)
}

func margins(v int) string {
	return fmt.Sprintf(`<hp:outMargin left="0" right="0" top="%[1]d" bottom="%[1]d"/>`, v)
}

const boxHeight = 6000

// picture stands right of the text column's first 60 points, which lineTops
// looks at, and takes pictureRoom with its margins.
const (
	pictureRoom = 5300
	picture     = `<hp:pic id="7002" zOrder="2" numberingType="PICTURE" textWrap="TOP_AND_BOTTOM" textFlow="BOTH_SIDES" lock="0" dropcapstyle="None" href="" groupLevel="0" instid="7002" reverse="0">` +
		`<hp:offset x="0" y="0"/><hp:orgSz width="7200" height="3600"/><hp:curSz width="7200" height="3600"/><hp:flip horizontal="0" vertical="0"/><hp:rotationInfo angle="0" centerX="3600" centerY="1800" rotateimage="0"/>` +
		`<hp:renderingInfo><hc:transMatrix e1="1" e2="0" e3="0" e4="0" e5="1" e6="0"/><hc:scaMatrix e1="1" e2="0" e3="0" e4="0" e5="1" e6="0"/><hc:rotMatrix e1="1" e2="0" e3="0" e4="0" e5="1" e6="0"/></hp:renderingInfo>` +
		`<hc:img binaryItemIDRef="image1" bright="0" contrast="0" effect="REAL_PIC" alpha="0"/>` +
		`<hp:imgRect><hc:pt0 x="0" y="0"/><hc:pt1 x="7200" y="0"/><hc:pt2 x="7200" y="3600"/><hc:pt3 x="0" y="3600"/></hp:imgRect><hp:imgClip left="0" right="0" top="0" bottom="0"/><hp:inMargin left="0" right="0" top="0" bottom="0"/>` +
		`<hp:sz width="7200" widthRelTo="ABSOLUTE" height="3600" heightRelTo="ABSOLUTE" protect="0"/>` +
		`<hp:pos treatAsChar="0" affectLSpacing="0" flowWithText="1" allowOverlap="0" holdAnchorAndSO="0" vertRelTo="PARA" horzRelTo="PARA" vertAlign="TOP" horzAlign="LEFT" vertOffset="0" horzOffset="20000"/>` +
		`<hp:outMargin left="0" right="0" top="850" bottom="850"/></hp:pic>`
)

// box is a text box of its own lines, 20000 by boxHeight.
func box(offset, margin int) string {
	return fmt.Sprintf(`<hp:rect id="7001" zOrder="1" numberingType="PICTURE" textWrap="TOP_AND_BOTTOM" textFlow="BOTH_SIDES" lock="0" dropcapstyle="None" href="" groupLevel="0" instid="7001" ratio="0">`+
		`<hp:offset x="0" y="0"/><hp:orgSz width="20000" height="%[1]d"/><hp:curSz width="20000" height="%[1]d"/><hp:flip horizontal="0" vertical="0"/><hp:rotationInfo angle="0" centerX="10000" centerY="%[2]d" rotateimage="0"/>`+
		`<hp:renderingInfo><hc:transMatrix e1="1" e2="0" e3="0" e4="0" e5="1" e6="0"/><hc:scaMatrix e1="1" e2="0" e3="0" e4="0" e5="1" e6="0"/><hc:rotMatrix e1="1" e2="0" e3="0" e4="0" e5="1" e6="0"/></hp:renderingInfo>`+
		`<hp:lineShape color="#FF0000" width="283" style="SOLID" endCap="FLAT" headStyle="NORMAL" tailStyle="NORMAL" headfill="1" tailfill="1" headSz="MEDIUM_MEDIUM" tailSz="MEDIUM_MEDIUM" outlineStyle="NORMAL" alpha="0"/>`+
		`<hp:drawText lastWidth="20000" name="" editable="0">`+listStart+para("0", `<hp:t></hp:t>`)+listEnd+`<hp:textMargin left="0" right="0" top="0" bottom="0"/></hp:drawText>`+
		`<hc:pt0 x="0" y="0"/><hc:pt1 x="20000" y="0"/><hc:pt2 x="20000" y="%[1]d"/><hc:pt3 x="0" y="%[1]d"/>`+
		`<hp:sz width="20000" widthRelTo="ABSOLUTE" height="%[1]d" heightRelTo="ABSOLUTE" protect="0"/>`, boxHeight, boxHeight/2) +
		parPos(offset) + margins(margin) + `</hp:rect>`
}

// lineTops draws the document and returns where the dark parts of the first
// 60 points of the text column start, in HWPUNIT from the first of them.
func lineTops(t *testing.T, body string) []int {
	t.Helper()
	const dpi = 144
	name := editSample(t, func(s string) string {
		return s[:strings.Index(s, "<hp:linesegarray>")] + storedLines(0) + "</hp:p>" + body + "</hs:sec>"
	})
	var tops []int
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
		left := 8504 * dpi / 7200
		dark := false
		for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
			found := false
			for x := left + 14; x < left+120 && !found; x++ {
				r, _, _, _ := img.At(x, y).RGBA()
				found = r < 0x6000
			}
			if found && !dark {
				tops = append(tops, y*7200/dpi)
			}
			dark = found
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(tops) == 0 {
		t.Fatal("no text drawn")
	}
	first := tops[0]
	for i := range tops {
		tops[i] -= first
	}
	return tops
}

func sameTops(got, want []int) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if d := got[i] - want[i]; d < -150 || d > 150 {
			return false
		}
	}
	return true
}

var storedLinesPart = regexp.MustCompile(`<hp:linesegarray>.*?</hp:linesegarray>`)

// What stands around a text box after an edit is where it is drawn when the
// document has no stored lines at all. Hancom Office 2024 printed ten edited
// documents that way: it takes no place from the lines left in them.
func TestRenderEditedAroundBox(t *testing.T) {
	needEngine(t)
	long := `<hp:t>` + strings.Repeat("가", 3*lineChars) + `</hp:t>`
	// The first paragraph, of the sample, is at 0.
	for _, tc := range []struct {
		name string
		body func(d *boxDoc)
	}{
		{"nothing edited", func(d *boxDoc) {
			d.table(2, 0, 2564, 1600)
			d.text(4164)
			d.para(boxText+box(0, 0), 5764+boxHeight)
			d.text(7364 + boxHeight)
			d.text(8964 + boxHeight)
		}},
		{"rows added", func(d *boxDoc) {
			d.table(4, 2, 2564+2*282, noLines)
			d.text(4164)
			d.para(boxText+box(0, 0), 5764+boxHeight)
			d.text(7364 + boxHeight)
			d.text(8964 + boxHeight)
		}},
		{"paragraph added", func(d *boxDoc) {
			d.text(1600)
			d.text(noLines)
			d.para(boxText+box(0, 0), 3200+boxHeight)
			d.text(4800 + boxHeight)
		}},
		{"text longer", func(d *boxDoc) {
			d.para(long, noLines)
			d.text(3200)
			d.para(boxText+box(0, 0), 4800+boxHeight)
			d.text(6400 + boxHeight)
		}},
		{"text shorter", func(d *boxDoc) {
			d.text(noLines) // had three lines
			d.text(6400)
			d.text(8000)
			d.para(boxText+box(0, 0), 9600+boxHeight)
			d.text(11200 + boxHeight)
		}},
		{"paragraph deleted", func(d *boxDoc) {
			d.text(noLines) // the one before it was at 1600
			d.text(4800)
			d.para(boxText+box(0, 0), 6400+boxHeight)
			d.text(8000 + boxHeight)
		}},
		{"lines on both sides of the box", func(d *boxDoc) {
			d.para(long+box(1600, 0), 1600, 3200+boxHeight, 4800+boxHeight)
			d.text(6400 + boxHeight)
			d.text(8000 + boxHeight)
		}},
		{"lines on both sides of the box, text shorter", func(d *boxDoc) {
			d.text(noLines) // had two lines
			d.para(long+box(1600, 0), 4800, 6400+boxHeight, 8000+boxHeight)
			d.text(9600 + boxHeight)
			d.text(11200 + boxHeight)
		}},
		{"box in an empty paragraph, rows added", func(d *boxDoc) {
			d.table(3, 1, 2564+282, noLines)
			d.text(4164)
			d.para(box(0, 0)+`<hp:t></hp:t>`, 5764)
			d.text(5764 + boxHeight)
			d.text(7364 + boxHeight)
		}},
		{"two boxes", func(d *boxDoc) {
			d.text(1600)
			d.para(boxText+box(0, 0), 3200+boxHeight)
			d.para(boxText+box(0, 0), 4800+2*boxHeight)
			d.text(6400 + 2*boxHeight)
			d.text(8000 + 2*boxHeight)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var d boxDoc
			tc.body(&d)
			body := d.b.String()
			got, want := lineTops(t, body), lineTops(t, storedLinesPart.ReplaceAllString(body, ""))
			if !sameTops(got, want) {
				t.Errorf("text at %v, want %v as without stored lines", got, want)
			}
		})
	}
}

// Where Hancom Office 2024 printed the text around a text box in documents
// without stored lines.
func TestRenderRoomOfBox(t *testing.T) {
	needEngine(t)
	two := `<hp:t>` + strings.Repeat("가", 2*lineChars) + `</hp:t>`
	for _, tc := range []struct {
		name    string
		content string
		want    []int
	}{
		{"margins", boxText + box(0, 850), []int{0, 1600 + 1700 + boxHeight, 3200 + 1700 + boxHeight}},
		{"margins, no text", box(0, 850) + `<hp:t></hp:t>`, []int{0, 1600 + 1700 + boxHeight}},
		{"below the first line", boxText + box(2400, 0), []int{0, 1600, 1600 + 2400 + boxHeight}},
		{"touching the first line", boxText + box(500, 0), []int{0, 1600 + 500 + boxHeight, 3200 + 500 + boxHeight}},
		{"between two lines", two + box(1600, 0), []int{0, 1600, 3200 + boxHeight, 4800 + boxHeight}},
		{"touching the second line", two + box(2400, 0), []int{0, 1600, 4000 + boxHeight, 5600 + boxHeight}},
		{"after a picture", picture + boxText + `</hp:run></hp:p>` + strings.TrimSuffix(para("0", boxText+box(0, 0)), `</hp:run></hp:p>`), []int{0, 1600 + pictureRoom, 3200 + pictureRoom + boxHeight, 4800 + pictureRoom + boxHeight}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var d boxDoc
			d.para(tc.content, noLines)
			d.text(noLines)
			if got := lineTops(t, storedLinesPart.ReplaceAllString(d.b.String(), "")); !sameTops(got, tc.want) {
				t.Errorf("text at %v, want %v", got, tc.want)
			}
		})
	}
}
