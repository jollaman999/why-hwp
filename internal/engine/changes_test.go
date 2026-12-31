package engine

import (
	"archive/zip"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jollaman999/why-hwp/internal/load"
	"github.com/jollaman999/why-hwp/internal/model"
)

const (
	listStart = `<hp:subList id="" textDirection="HORIZONTAL" lineWrap="BREAK" vertAlign="TOP" linkListIDRef="0" linkListNextIDRef="0" textWidth="0" textHeight="0" hasTextRef="0" hasNumRef="0">`
	listEnd   = `</hp:subList>`
)

func para(merged, content string) string {
	return `<hp:p id="0" paraPrIDRef="0" styleIDRef="0" pageBreak="0" columnBreak="0" merged="` + merged + `"><hp:run charPrIDRef="0">` + content + `</hp:run></hp:p>`
}

// Tracked changes written in less usual ways are the same changes after a
// conversion to HWP and back.
func TestChangesFromHWP(t *testing.T) {
	needEngine(t)
	offline(t)
	box := (&paraMaker{}).object("rect", `href="" groupLevel="0" instid="1" ratio="0"`) + shapeParts +
		`<hp:drawText lastWidth="20000" name="" editable="0">` + listStart +
		para("0", `<hp:t><hp:deleteBegin Id="1" TcId="2"/>abc<hp:deleteEnd Id="1" TcId="2" paraend="1"/></hp:t>`) +
		listEnd + `<hp:textMargin left="283" right="283" top="283" bottom="283"/></hp:drawText>` +
		`<hc:pt0 x="0" y="0"/><hc:pt1 x="20000" y="0"/><hc:pt2 x="20000" y="5000"/><hc:pt3 x="0" y="5000"/>` + shapeSize + `</hp:rect>`
	for _, tc := range []struct{ name, body, original, accepted string }{
		{"the end of a change repeated",
			para("0", `<hp:t>a<hp:insertBegin Id="2" TcId="1"/>b<hp:insertEnd Id="2" TcId="1" paraend="0"/><hp:deleteBegin Id="1" TcId="2"/>c<hp:deleteEnd Id="1" TcId="2" paraend="0"/></hp:t></hp:run><hp:run charPrIDRef="1"><hp:t><hp:insertEnd Id="2" TcId="1" paraend="0"/><hp:deleteEnd Id="1" TcId="2" paraend="0"/>de</hp:t>`),
			"acde", "abde"},
		{"a deletion of a field end alone",
			para("0", `<hp:t>a</hp:t><hp:ctrl><hp:fieldBegin id="901" type="HYPERLINK" name="" editable="0" dirty="1" zorder="-1" fieldid="627272811"><hp:parameters cnt="1" name=""><hp:stringParam name="Command">http\://x.kr;1;0;0;</hp:stringParam></hp:parameters></hp:fieldBegin></hp:ctrl>`+
				`<hp:t>b<hp:deleteBegin Id="1" TcId="2"/></hp:t><hp:ctrl><hp:fieldEnd beginIDRef="901" fieldid="627272811"/></hp:ctrl><hp:t><hp:deleteEnd Id="1" TcId="2" paraend="0"/>c</hp:t>`),
			"abc", "abc"},
		{"merged as a word",
			para("0", `<hp:t>a<hp:deleteBegin Id="1" TcId="2"/>b<hp:deleteEnd Id="1" TcId="2" paraend="0"/><hp:deleteBegin Id="2" TcId="2"/>c<hp:deleteEnd Id="2" TcId="2" paraend="0"/></hp:t>`) +
				para("true", `<hp:t>d</hp:t>`),
			"abc|d", "ad"},
		{"the only paragraph of a text box deleted", para("0", box+`<hp:t>e</hp:t>`), "e|abc", "e"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, dir := testCtx(t), t.TempDir()
			h, back := filepath.Join(dir, "a.hwp"), filepath.Join(dir, "back.hwpx")
			x := editSampleParts(t, map[string]func(string) string{
				"Contents/section0.xml": func(s string) string {
					return strings.Replace(s, "</hs:sec>", tc.body+para("0", `<hp:t>END</hp:t>`)+"</hs:sec>", 1)
				},
				// Hancom Office sets hide for deletions it does not show.
				"Contents/header.xml": func(s string) string {
					return strings.Replace(s, "</hh:refList>", `<hh:trackChanges itemCnt="2"><hh:trackChange type="Insert" date="2026-01-02T03:04:00Z" authorID="1" hide="0" id="1"/>`+
						`<hh:trackChange type="Delete" date="2026-01-02T03:04:00Z" authorID="1" hide="1" id="2"/></hh:trackChanges><hh:trackChangeAuthors itemCnt="1"><hh:trackChangeAuthor name="a" mark="1" id="1"/></hh:trackChangeAuthors></hh:refList>`, 1)
				},
			})
			if err := Convert(ctx, x, h, "hwp"); err != nil {
				t.Fatal(err)
			}
			if err := Convert(ctx, h, back, "hwpx"); err != nil {
				t.Fatal(err)
			}
			want := map[model.View]string{model.ViewOriginal: tc.original, model.ViewAccepted: tc.accepted}
			var markup []string
			changes := 0
			for _, name := range []string{x, h, back} {
				d, err := load.Document(name)
				if err != nil {
					t.Fatal(err)
				}
				for v, w := range want {
					var got []string
					for _, b := range d.InView(v).Blocks {
						if b.Text != "" {
							got = append(got, b.Text)
						}
					}
					// The last line of the sample is "그림 1. 가짜 도형".
					if s := strings.Join(got, "|"); !strings.HasSuffix(s, "도형|"+w+"|END") {
						t.Errorf("%s, %s view: %s, want it to end with %s|END", filepath.Base(name), v, s, w)
					}
				}
				m := viewLines(d, model.ViewMarkup)
				if markup == nil {
					markup, changes = m, d.Summary.TrackChanges
				} else if n := d.Summary.TrackChanges; n != changes {
					t.Errorf("%s: %d changes, want %d", filepath.Base(name), n, changes)
				} else if !reflect.DeepEqual(m, markup) {
					t.Errorf("%s, markup view: %s", filepath.Base(name), firstDiff(markup, m))
				}
			}
		})
	}
}

// The bodies of memos in captions and in hidden comments are kept by a
// conversion to HWP.
func TestMemosInCaptionsFromHWP(t *testing.T) {
	needEngine(t)
	offline(t)
	memo := func(id, text string) string {
		return `<hp:ctrl><hp:fieldBegin id="` + id + `" type="MEMO" name="" editable="1" dirty="1" zorder="1" fieldid="623209829"><hp:parameters cnt="3" name=""><hp:integerParam name="Prop">0</hp:integerParam>` +
			`<hp:stringParam name="Command">MEMO/65535/` + id + `/221092112/31289753/a/\;;</hp:stringParam><hp:integerParam name="Number">` + id + `</hp:integerParam></hp:parameters>` +
			listStart + para("0", `<hp:t>`+text+`</hp:t>`) + listEnd + `</hp:fieldBegin></hp:ctrl><hp:t>x</hp:t><hp:ctrl><hp:fieldEnd beginIDRef="` + id + `" fieldid="623209829"/></hp:ctrl>`
	}
	caption := func(id, text string) string {
		return `<hp:caption side="BOTTOM" fullSz="0" width="8504" gap="850" lastWidth="20000">` + listStart + para("0", memo(id, text)) + listEnd + `</hp:caption>`
	}
	m := &paraMaker{}
	rect := m.object("rect", `href="" groupLevel="0" instid="1" ratio="0"`) + shapeParts +
		`<hc:pt0 x="0" y="0"/><hc:pt1 x="20000" y="0"/><hc:pt2 x="20000" y="5000"/><hc:pt3 x="0" y="5000"/>` + shapeSize + caption("901", "memo of a shape") + `</hp:rect>`
	table := m.object("tbl", `pageBreak="CELL" repeatHeader="1" rowCnt="1" colCnt="1" cellSpacing="0" borderFillIDRef="3" noAdjust="0"`) + shapeSize + caption("902", "memo of a table") +
		`<hp:inMargin left="510" right="510" top="141" bottom="141"/><hp:tr><hp:tc name="" header="0" hasMargin="0" protect="0" editable="0" dirty="0" borderFillIDRef="3">` + listStart + para("0", "") + listEnd +
		`<hp:cellAddr colAddr="0" rowAddr="0"/><hp:cellSpan colSpan="1" rowSpan="1"/><hp:cellSz width="20000" height="282"/><hp:cellMargin left="510" right="510" top="141" bottom="141"/></hp:tc></hp:tr></hp:tbl>`
	equation := m.object("equation", `version="Equation Version 60" baseLine="85" textColor="#000000" baseUnit="1000" lineMode="CHAR" font="HYhwpEQ"`) + shapeSize + caption("903", "memo of an equation") + `<hp:script>a</hp:script></hp:equation>`
	comment := `<hp:ctrl><hp:hiddenComment>` + listStart + para("0", memo("904", "memo of a comment")) + listEnd + `</hp:hiddenComment></hp:ctrl>`

	ctx, dir := testCtx(t), t.TempDir()
	x, h, back := filepath.Join(dir, "a.hwpx"), filepath.Join(dir, "a.hwp"), filepath.Join(dir, "back.hwpx")
	withParas(t, filepath.Join("..", "..", "testdata", "sample.hwpx"), x, para("0", rect)+para("0", table)+para("0", equation)+para("0", comment))
	if err := Convert(ctx, x, h, "hwp"); err != nil {
		t.Fatal(err)
	}
	if err := Convert(ctx, h, back, "hwpx"); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(back)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	f, err := zr.Open("Contents/section0.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, of := range []string{"a shape", "a table", "an equation", "a comment"} {
		if !strings.Contains(string(b), "memo of "+of) {
			t.Errorf("the memo of %s is lost", of)
		}
	}
}
