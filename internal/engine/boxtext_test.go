package engine

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jollaman999/why-hwp/internal/load"
	"github.com/jollaman999/why-hwp/internal/model"
)

// paraMaker writes random HWPX paragraphs with text boxes, groups, pictures,
// tables, headers, notes, memos, captions and tracked changes inside one
// another.
type paraMaker struct {
	r       *rand.Rand
	id      int  // last id used
	tracked bool // with tracked changes
}

func (m *paraMaker) next() int {
	m.id++
	return m.id
}

func (m *paraMaker) text() string { return fmt.Sprintf("<hp:t>%d.</hp:t>", m.next()) }

func (m *paraMaker) list(depth int, in string) string {
	return `<hp:subList id="" textDirection="HORIZONTAL" lineWrap="BREAK" vertAlign="TOP" linkListIDRef="0" linkListNextIDRef="0" textWidth="0" textHeight="0" hasTextRef="0" hasNumRef="0">` +
		m.paras(1+m.r.IntN(3), depth, in) + `</hp:subList>`
}

func (m *paraMaker) paras(n, depth int, in string) string {
	var b strings.Builder
	for i := range n {
		merged := 0
		if m.tracked && i > 0 && m.r.IntN(3) == 0 {
			merged = 1
		}
		fmt.Fprintf(&b, `<hp:p id="0" paraPrIDRef="0" styleIDRef="0" pageBreak="0" columnBreak="0" merged="%d"><hp:run charPrIDRef="0">`, merged)
		switch n := m.r.IntN(6); n {
		case 0: // empty
		case 1:
			b.WriteString(m.change(depth, in, m.r.IntN(2)))
		default:
			for range n {
				if m.r.IntN(4) == 0 {
					b.WriteString(m.change(depth, in, 0))
				} else {
					b.WriteString(m.item(depth, in))
				}
			}
			if m.tracked && m.r.IntN(4) == 0 {
				// A change of the break alone.
				b.WriteString(m.changeOf("", 0))
			}
		}
		b.WriteString(`</hp:run></hp:p>`)
	}
	return b.String()
}

func (m *paraMaker) change(depth int, in string, paraend int) string {
	items := m.item(depth, in)
	if m.r.IntN(2) == 0 {
		items += m.item(depth, in)
	}
	if !m.tracked {
		return items
	}
	return m.changeOf(items, paraend)
}

func (m *paraMaker) changeOf(items string, paraend int) string {
	kind, tc := "insert", 1
	if m.r.IntN(2) == 0 {
		kind, tc = "delete", 2
	}
	id := m.next()
	return fmt.Sprintf(`<hp:%sBegin Id="%d" TcId="%d"/>%s<hp:%[1]sEnd Id="%[2]d" TcId="%[3]d" paraend="%[5]d"/>`, kind, id, tc, items, paraend)
}

const shapeSize = `<hp:sz width="20000" widthRelTo="ABSOLUTE" height="5000" heightRelTo="ABSOLUTE" protect="0"/>` +
	`<hp:pos treatAsChar="1" affectLSpacing="0" flowWithText="1" allowOverlap="0" holdAnchorAndSO="0" vertRelTo="PARA" horzRelTo="PARA" vertAlign="TOP" horzAlign="LEFT" vertOffset="0" horzOffset="0"/>` +
	`<hp:outMargin left="0" right="0" top="0" bottom="0"/>`

const shapeParts = `<hp:offset x="0" y="0"/><hp:orgSz width="20000" height="5000"/><hp:curSz width="0" height="0"/><hp:flip horizontal="0" vertical="0"/>` +
	`<hp:rotationInfo angle="0" centerX="10000" centerY="2500" rotateimage="1"/><hp:renderingInfo><hc:transMatrix e1="1" e2="0" e3="0" e4="0" e5="1" e6="0"/>` +
	`<hc:scaMatrix e1="1" e2="0" e3="0" e4="0" e5="1" e6="0"/><hc:rotMatrix e1="1" e2="0" e3="0" e4="0" e5="1" e6="0"/></hp:renderingInfo>`

func (m *paraMaker) object(name, attrs string) string {
	return fmt.Sprintf(`<hp:%s id="%d" zOrder="0" numberingType="PICTURE" textWrap="TOP_AND_BOTTOM" textFlow="BOTH_SIDES" lock="0" dropcapstyle="None" %s>`, name, m.next(), attrs)
}

func (m *paraMaker) box(depth int, in string, level int) string {
	return m.object("rect", fmt.Sprintf(`href="" groupLevel="%d" instid="%d" ratio="0"`, level, m.next())) + shapeParts +
		`<hp:lineShape color="#000000" width="33" style="SOLID" endCap="FLAT" headStyle="NORMAL" tailStyle="NORMAL" headfill="1" tailfill="1" headSz="MEDIUM_MEDIUM" tailSz="MEDIUM_MEDIUM" outlineStyle="NORMAL" alpha="0"/>` +
		`<hp:drawText lastWidth="20000" name="" editable="0">` + m.list(depth-1, in) + `<hp:textMargin left="283" right="283" top="283" bottom="283"/></hp:drawText>` +
		`<hc:pt0 x="0" y="0"/><hc:pt1 x="20000" y="0"/><hc:pt2 x="20000" y="5000"/><hc:pt3 x="0" y="5000"/>` + shapeSize
}

func (m *paraMaker) caption(depth int, in string) string {
	if m.r.IntN(3) > 0 {
		return ""
	}
	return `<hp:caption side="BOTTOM" fullSz="0" width="8504" gap="850" lastWidth="20000">` + m.list(depth-1, in) + `</hp:caption>`
}

// group is an hp:container without its caption and end tag.
func (m *paraMaker) group(depth int, in string, level int) string {
	s := m.object("container", fmt.Sprintf(`href="" groupLevel="%d" instid="%d"`, level, m.next())) + shapeParts
	for range 2 + m.r.IntN(2) {
		if level < 2 && m.r.IntN(4) == 0 {
			s += m.group(depth, in, level+1) + `</hp:container>`
		} else {
			s += m.box(depth, in, level+1) + `</hp:rect>`
		}
	}
	return s + shapeSize
}

func (m *paraMaker) item(depth int, in string) string {
	if depth == 0 || m.r.IntN(2) == 0 {
		return m.text()
	}
	switch k := m.r.IntN(13); k {
	case 0, 1, 2:
		return m.box(depth, in, 0) + m.caption(depth, in) + `</hp:rect>`
	case 3:
		return m.group(depth, in, 0) + m.caption(depth, in) + `</hp:container>`
	case 4, 5:
		cols := 1 + m.r.IntN(2)
		s := m.object("tbl", fmt.Sprintf(`pageBreak="CELL" repeatHeader="1" rowCnt="1" colCnt="%d" cellSpacing="0" borderFillIDRef="3" noAdjust="0"`, cols)) +
			shapeSize + m.caption(depth, in) + `<hp:inMargin left="510" right="510" top="141" bottom="141"/><hp:tr>`
		for c := range cols {
			s += `<hp:tc name="" header="0" hasMargin="0" protect="0" editable="0" dirty="0" borderFillIDRef="3">` + m.list(depth-1, in) +
				fmt.Sprintf(`<hp:cellAddr colAddr="%d" rowAddr="0"/><hp:cellSpan colSpan="1" rowSpan="1"/><hp:cellSz width="10000" height="282"/><hp:cellMargin left="510" right="510" top="141" bottom="141"/></hp:tc>`, c)
		}
		return s + `</hp:tr></hp:tbl>`
	case 6, 7:
		kind := []string{"footNote", "endNote"}[k-6]
		return fmt.Sprintf(`<hp:ctrl><hp:%s number="1" suffixChar="41" instId="%d">`, kind, m.next()) + m.list(depth-1, in) + `</hp:` + kind + `></hp:ctrl>`
	case 8:
		kind := []string{"header", "footer"}[m.r.IntN(2)]
		return fmt.Sprintf(`<hp:ctrl><hp:%s id="%d" applyPageType="BOTH">`, kind, m.next()) + m.list(depth-1, in) + `</hp:` + kind + `></hp:ctrl>`
	case 9:
		return `<hp:ctrl><hp:hiddenComment>` + m.list(depth-1, in) + `</hp:hiddenComment></hp:ctrl>`
	case 10:
		if in == "memo" {
			return m.text()
		}
		id := m.next()
		return fmt.Sprintf(`<hp:ctrl><hp:fieldBegin id="%d" type="MEMO" name="" editable="1" dirty="1" zorder="1" fieldid="623209829"><hp:parameters cnt="3" name=""><hp:integerParam name="Prop">0</hp:integerParam>`+
			`<hp:stringParam name="Command">MEMO/65535/%[1]d/221092112/31289753/a/\;;</hp:stringParam><hp:integerParam name="Number">%[1]d</hp:integerParam></hp:parameters>`, id) +
			m.list(depth-1, "memo") + `</hp:fieldBegin></hp:ctrl>` + m.text() + fmt.Sprintf(`<hp:ctrl><hp:fieldEnd beginIDRef="%d" fieldid="623209829"/></hp:ctrl>`, id)
	case 11:
		return m.object("pic", fmt.Sprintf(`href="" groupLevel="0" instid="%d" reverse="0"`, m.next())) + shapeParts +
			`<hp:imgRect><hc:pt0 x="0" y="0"/><hc:pt1 x="20000" y="0"/><hc:pt2 x="20000" y="5000"/><hc:pt3 x="0" y="5000"/></hp:imgRect><hp:imgClip left="0" right="20000" top="0" bottom="5000"/>` +
			`<hp:inMargin left="0" right="0" top="0" bottom="0"/><hp:imgDim dimwidth="20000" dimheight="5000"/><hc:img binaryItemIDRef="image1" bright="0" contrast="0" effect="REAL_PIC" alpha="0"/>` +
			shapeSize + m.caption(depth, in) + `</hp:pic>`
	}
	return m.object("equation", `version="Equation Version 60" baseLine="85" textColor="#000000" baseUnit="1000" lineMode="CHAR" font="HYhwpEQ"`) +
		shapeSize + m.caption(depth, in) + `<hp:script>a</hp:script></hp:equation>`
}

// withParas writes a copy of the HWPX file src with body after the paragraphs
// of its first section.
func withParas(t *testing.T, src, dst, body string) {
	t.Helper()
	zr, err := zip.OpenReader(src)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		switch f.Name {
		case "Contents/section0.xml":
			b = bytes.Replace(b, []byte("</hs:sec>"), []byte(body+"</hs:sec>"), 1)
		case "Contents/header.xml":
			b = bytes.Replace(b, []byte("</hh:refList>"), []byte(`<hh:trackChanges itemCnt="2"><hh:trackChange type="Insert" date="2026-01-02T03:04:00Z" authorID="1" hide="0" id="1"/>`+
				`<hh:trackChange type="Delete" date="2026-01-02T03:04:00Z" authorID="1" hide="0" id="2"/></hh:trackChanges><hh:trackChangeAuthors itemCnt="1"><hh:trackChangeAuthor name="a" mark="1" id="1"/></hh:trackChangeAuthors></hh:refList>`), 1)
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: f.Name, Method: f.Method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Whatever is inside whatever, an HWPX document and the HWP document that the
// engine converts it to have the same text in every view and the same memos.
// So does the HWPX document converted from that one.
func TestSameTextFromHWP(t *testing.T) {
	needEngine(t)
	offline(t)
	ctx := testCtx(t)
	dir := t.TempDir()
	x, h, back := filepath.Join(dir, "a.hwpx"), filepath.Join(dir, "a.hwp"), filepath.Join(dir, "back.hwpx")
	for seed := range uint64(4) {
		m := &paraMaker{r: rand.New(rand.NewPCG(seed, 2)), tracked: seed > 0}
		withParas(t, filepath.Join("..", "..", "testdata", "sample.hwpx"), x, m.paras(150, 2, ""))
		if err := Convert(ctx, x, h, "hwp"); err != nil {
			t.Fatal(err)
		}
		if err := Convert(ctx, h, back, "hwpx"); err != nil {
			t.Fatal(err)
		}
		dx, err := load.Document(x)
		if err != nil {
			t.Fatal(err)
		}
		dh, err := load.Document(h)
		if err != nil {
			t.Fatal(err)
		}
		db, err := load.Document(back)
		if err != nil {
			t.Fatal(err)
		}
		if dh.Tracked != m.tracked {
			t.Fatalf("seed %d: tracked changes in the HWP document: %v, want %v", seed, dh.Tracked, m.tracked)
		}
		boxes, breaks := 0, 0
		for _, b := range dx.Blocks {
			if b.Kind == model.KindBox {
				boxes++
			}
			if b.Break != 0 {
				breaks++
			}
		}
		if m.tracked && breaks < 30 {
			t.Errorf("seed %d: only %d changed paragraph breaks", seed, breaks)
		}
		if boxes < 30 || len(dx.Summary.Memos) < 5 {
			t.Errorf("seed %d: only %d text box lines and %d memos", seed, boxes, len(dx.Summary.Memos))
		}
		for _, v := range model.Views {
			a := viewLines(dx, v)
			if b := viewLines(dh, v); !reflect.DeepEqual(a, b) {
				t.Errorf("seed %d, %s view: %s", seed, v, firstDiff(a, b))
			}
			if b := viewLines(db, v); !reflect.DeepEqual(a, b) {
				t.Errorf("seed %d, %s view, back in HWPX: %s", seed, v, firstDiff(a, b))
			}
		}
	}
}

func viewLines(d *model.Document, v model.View) []string {
	var out []string
	for _, b := range d.InView(v).Blocks {
		out = append(out, fmt.Sprintf("%s %q", b.Loc, b.Text))
	}
	for _, m := range d.Summary.Memos {
		out = append(out, fmt.Sprintf("memo %s %q", m.Loc, m.Text))
	}
	return out
}

func firstDiff(a, b []string) string {
	at := func(s []string, i int) string {
		if i < len(s) {
			return s[i]
		}
		return "no line"
	}
	for i := 0; ; i++ {
		if at(a, i) != at(b, i) {
			return fmt.Sprintf("line %d of %d and %d\nhwpx %s\nhwp  %s", i, len(a), len(b), at(a, i), at(b, i))
		}
	}
}
