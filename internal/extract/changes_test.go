package extract

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

const changeAuthors = `<hh:trackChanges itemCnt="6">` +
	`<hh:trackChange type="Insert" date="2026-01-02T00:00:00Z" authorID="1" hide="0" id="1"/>` +
	`<hh:trackChange type="Delete" date="2026-01-02T00:00:00Z" authorID="1" hide="1" id="2"/>` +
	`<hh:trackChange type="Insert" date="2026-01-02T00:00:00Z" authorID="2" hide="0" id="3"/>` +
	`<hh:trackChange type="Delete" date="2026-01-02T00:00:00Z" authorID="2" hide="1" id="4"/>` +
	`<hh:trackChange type="CharShape" date="2026-01-02T00:00:00Z" authorID="2" hide="0" id="5" charshapeID="1"/>` +
	`<hh:trackChange type="ParaShape" date="2026-01-02T00:00:00Z" authorID="2" hide="0" id="6" parashapeID="1"/></hh:trackChanges>` +
	`<hh:trackChangeAuthors itemCnt="2"><hh:trackChangeAuthor name="김" mark="1" id="1"/><hh:trackChangeAuthor name="이" mark="1" id="2"/></hh:trackChangeAuthors></hh:refList>`

// marks turns the short form of a changed text into marks: {1+ text +} is
// an insertion with TcId 1, {2- text -} a deletion with TcId 2, and a
// closing ¶ before the brace takes the paragraph break.
func marks(s string) string {
	id := 0
	var open []string
	re := regexp.MustCompile(`\{(\d)([+-])|([+-])(¶?)\}`)
	return re.ReplaceAllStringFunc(s, func(m string) string {
		g := re.FindStringSubmatch(m)
		if g[1] != "" {
			id++
			kind := map[string]string{"+": "insert", "-": "delete"}[g[2]]
			ref := fmt.Sprintf(`Id="%d" TcId="%s"`, id, g[1])
			open = append(open, kind+"End "+ref)
			return `<hp:` + kind + `Begin ` + ref + `/>`
		}
		kind := map[string]string{"+": "insert", "-": "delete"}[g[3]]
		for i := len(open) - 1; i >= 0; i-- {
			if strings.HasPrefix(open[i], kind) {
				m = open[i]
				open = append(open[:i:i], open[i+1:]...)
				break
			}
		}
		return `<hp:` + m + ` paraend="` + map[bool]string{true: "1", false: "0"}[g[4] != ""] + `"/>`
	})
}

// changesDoc is synthDoc with body as its first section.
func changesDoc(t *testing.T, body ...string) []byte {
	t.Helper()
	src := synthDocOf(t, body)
	_, parts := readZip(t, src)
	header := mustReplace(t, string(parts["Contents/header.xml"]), `</hh:refList>`, changeAuthors)
	sec := marks(string(parts["Contents/section0.xml"]))
	return repack(t, src, map[string]string{"Contents/header.xml": header, "Contents/section0.xml": sec})
}

// sectionTexts lists the paragraphs of section 0. The first is the one of the
// sample with the section settings, which synthDocOf puts for the first of body.
func sectionTexts(t *testing.T, data []byte) string {
	t.Helper()
	var out []string
	for _, b := range parse(t, data).Blocks {
		if strings.HasPrefix(b.Loc, "s0/") {
			out = append(out, strings.TrimPrefix(b.Loc, "s0/")+"="+b.Text)
		}
	}
	return strings.Join(out, "|")
}

func tp(text string) string { return textPara(text) }

// numbered is a paragraph with number text in hp:switch, as Hancom Office
// writes it for the deep levels of a list.
func numbered(num, text string) string {
	return strings.Replace(tp(text), `<hp:run `, `<hp:switch><hp:default><hp:run charPrIDRef="0"><hp:t>`+num+`</hp:t></hp:run></hp:default></hp:switch><hp:run `, 1)
}

func TestChanges(t *testing.T) {
	const keep = "그대로"
	for _, tt := range []struct {
		name           string
		body           []string
		accept, reject string
	}{
		{"text", []string{tp(keep), tp("가{1+나+}다{2-라-}마")}, "p0=샘플 사업 계획서|p1=가나다마", "p0=샘플 사업 계획서|p1=가다라마"},
		{"inserted and deleted", []string{tp(keep), tp("가{1+나{2-다-}+}{2-라-}")}, "p0=샘플 사업 계획서|p1=가나", "p0=샘플 사업 계획서|p1=가라"},
		{"across paragraphs", []string{tp(keep), tp("가{2-나"), tp("다"), tp("라-}마")}, "p0=샘플 사업 계획서|p1=가마", "p0=샘플 사업 계획서|p1=가나|p2=다|p3=라마"},
		{"whole paragraph", []string{tp(keep), tp("{2-가-¶}"), tp("나"), tp("{1+다+¶}"), tp("라")}, "p0=샘플 사업 계획서|p1=나|p2=다|p3=라", "p0=샘플 사업 계획서|p1=가|p2=나|p3=라"},
		{"last paragraph", []string{tp(keep), tp("가"), tp("{2-나-¶}")}, "p0=샘플 사업 계획서|p1=가|p2=", "p0=샘플 사업 계획서|p1=가|p2=나"},
		{"table deleted", []string{tp(keep), para(`<hp:t>{2-</hp:t>` + table("9", 1, 1, cell(0, 0, 1, "칸")) + `<hp:t>-¶}</hp:t>`), tp("나")}, "p0=샘플 사업 계획서|p1=나", "p0=샘플 사업 계획서|p1=|p1/t0/r0/c0=칸|p2=나"},
		{"in a cell", []string{tp(keep), para(table("9", 1, 1, cell(0, 0, 1, "{2-가-¶}", "나{1+다+}", "{2-라-¶}")))}, "p0=샘플 사업 계획서|p1=|p1/t0/r0/c0/p0=나다|p1/t0/r0/c0/p1=", "p0=샘플 사업 계획서|p1=|p1/t0/r0/c0/p0=가|p1/t0/r0/c0/p1=나|p1/t0/r0/c0/p2=라"},
		{"break alone", []string{tp(keep), tp("{2-가{1++}-}"), tp("나")}, "p0=샘플 사업 계획서|p1=|p2=나", "p0=샘플 사업 계획서|p1=가나"},
		{"number text", []string{tp(keep), numbered("{2-1. -}", "{2-가-¶}"), numbered("1. ", "{1+나+}다"), tp("{1+라+¶}")}, "p0=샘플 사업 계획서|p1=1. 나다|p2=라", "p0=샘플 사업 계획서|p1=1. 가|p2=1. 다|p3="},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := changesDoc(t, tt.body...)
			for _, a := range []struct {
				act  ChangeAction
				want string
			}{{AcceptChanges, tt.accept}, {RejectChanges, tt.reject}} {
				res, err := Changes(src, ChangeOptions{Action: a.act})
				if err != nil {
					t.Fatal(err)
				}
				if got := sectionTexts(t, res.Data); got != a.want {
					t.Errorf("action %d: %s\nwant %s", a.act, got, a.want)
				}
				_, parts := readZip(t, res.Data)
				for name, b := range parts {
					if regexp.MustCompile(`TcId|(insert|delete)(Begin|End)|trackChange `).Match(b) {
						t.Errorf("action %d: %s still has tracked changes", a.act, name)
					}
				}
				if res.Left != 0 || res.Texts == 0 {
					t.Errorf("action %d: Texts %d, Left %d", a.act, res.Texts, res.Left)
				}
			}
		})
	}
}

// Hancom Office marks a paragraph merged when a deletion takes the break
// before it, also where no mark has paraend="1".
func TestChangesMerged(t *testing.T) {
	second := strings.Replace(tp("나"), `merged="0"`, `merged="1"`, 1)
	src := changesDoc(t, tp("그대로"), tp("{2-지움-}{1+가+}{2--}"), second)
	res, err := Changes(src, ChangeOptions{Action: AcceptChanges})
	if err != nil {
		t.Fatal(err)
	}
	if got := sectionTexts(t, res.Data); got != "p0=샘플 사업 계획서|p1=가나" {
		t.Errorf("accepted: %s", got)
	}
	res, err = Changes(src, ChangeOptions{Action: RejectChanges})
	if err != nil {
		t.Fatal(err)
	}
	if got := sectionTexts(t, res.Data); got != "p0=샘플 사업 계획서|p1=지움|p2=나" {
		t.Errorf("rejected: %s", got)
	}
	_, parts := readZip(t, res.Data)
	if strings.Contains(string(parts["Contents/section0.xml"]), `merged="1"`) {
		t.Error("a paragraph is still merged")
	}
}

// Joining paragraphs that hold text boxes inside a text box moves the lines
// text prints for these, which is no loss of text.
func TestChangesNestedBoxes(t *testing.T) {
	box := func(paras ...string) string {
		return `<hp:rect><hp:drawText><hp:subList>` + strings.Join(paras, "") + `</hp:subList></hp:drawText></hp:rect>`
	}
	run := func(before, inner, after string) string {
		return para(`<hp:t>` + before + `</hp:t>` + box(tp(inner)) + `<hp:t>` + after + `</hp:t>`)
	}
	src := changesDoc(t, tp("그대로"), para(box(run("가", "속1", "나{2-다-¶}"), run("라", "속2", "마"))))
	for act, want := range map[ChangeAction]string{
		AcceptChanges: "p0=샘플 사업 계획서|p1=|p1#box=속1\n속2\n가나라마",
		RejectChanges: "p0=샘플 사업 계획서|p1=|p1#box=속1\n가나다\n속2\n라마",
	} {
		res, err := Changes(src, ChangeOptions{Action: act})
		if err != nil {
			t.Fatal(err)
		}
		if got := sectionTexts(t, res.Data); got != want {
			t.Errorf("action %d: %q\nwant %q", act, got, want)
		}
	}
}

func TestChangesShapes(t *testing.T) {
	shaped := strings.Replace(strings.Replace(tp("가"), `paraPrIDRef="0"`, `paraPrIDRef="2" paraTcId="6"`, 1), `charPrIDRef="0"`, `charPrIDRef="2" charTcId="5"`, 1)
	src := changesDoc(t, tp("그대로"), shaped)
	for act, want := range map[ChangeAction][]string{
		AcceptChanges: {`paraPrIDRef="2" styleIDRef`, `<hp:run charPrIDRef="2">`},
		RejectChanges: {`paraPrIDRef="1" styleIDRef`, `<hp:run charPrIDRef="1">`},
	} {
		res, err := Changes(src, ChangeOptions{Action: act})
		if err != nil {
			t.Fatal(err)
		}
		_, parts := readZip(t, res.Data)
		for _, w := range want {
			if !strings.Contains(string(parts["Contents/section0.xml"]), w) {
				t.Errorf("action %d: no %s", act, w)
			}
		}
		if res.Shapes != 2 {
			t.Errorf("action %d: Shapes = %d", act, res.Shapes)
		}
	}
	bad := repackHeader(t, src, `charshapeID="1"`, `charshapeID="99999"`)
	if _, err := Changes(bad, ChangeOptions{Action: RejectChanges}); err == nil || !strings.Contains(err.Error(), "cannot be rejected") {
		t.Errorf("unknown old shape: %v", err)
	}
}

func repackHeader(t *testing.T, src []byte, old, new string) []byte {
	t.Helper()
	_, parts := readZip(t, src)
	return repack(t, src, map[string]string{"Contents/header.xml": mustReplace(t, string(parts["Contents/header.xml"]), old, new)})
}

func TestChangesChosen(t *testing.T) {
	src := changesDoc(t, tp("그대로"), tp("{1+가+}{3+나+}"), tp("{2-다-}{4-라-}마"))
	for _, tt := range []struct {
		opt  ChangeOptions
		want string
		left int
	}{
		{ChangeOptions{Action: AcceptChanges, Author: "김"}, "p0=샘플 사업 계획서|p1=가나|p2=마", 2},
		{ChangeOptions{Action: RejectChanges, Author: "이"}, "p0=샘플 사업 계획서|p1=가|p2=라마", 2},
		{ChangeOptions{Action: RejectChanges, Locs: []string{"s0/p1"}}, "p0=샘플 사업 계획서|p1=|p2=마", 2},
	} {
		res, err := Changes(src, tt.opt)
		if err != nil {
			t.Fatal(err)
		}
		if got := sectionTexts(t, res.Data); got != tt.want || res.Left != tt.left {
			t.Errorf("%+v: %s, %d left; want %s, %d", tt.opt, got, res.Left, tt.want, tt.left)
		}
	}
	_, in := readZip(t, src)
	res, err := Changes(src, ChangeOptions{Action: AcceptChanges, Locs: []string{"s0/p1"}})
	if err != nil {
		t.Fatal(err)
	}
	_, out := readZip(t, res.Data)
	last := in["Contents/section0.xml"][bytes.Index(in["Contents/section0.xml"], []byte(`<hp:deleteBegin`)):]
	last = regexp.MustCompile(`TcId="\d"`).ReplaceAll(last[:bytes.Index(last, []byte(`</hp:p>`))], nil)
	if !bytes.Contains(regexp.MustCompile(`TcId="\d"`).ReplaceAll(out["Contents/section0.xml"], nil), last) {
		t.Error("a paragraph that was not chosen changed")
	}
	for want, opt := range map[string]ChangeOptions{
		"the authors are":           {Action: AcceptChanges, Author: "박"},
		"no such location":          {Action: AcceptChanges, Locs: []string{"s0/p77"}},
		"no tracked change to":      {Action: AcceptChanges, Locs: []string{"s0/p0"}},
		"the document has no memos": {DeleteMemos: true},
	} {
		if _, err := Changes(src, opt); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: error %v, want %q", opt, err, want)
		}
	}
	split := changesDoc(t, tp("그대로"), tp("가{2-나"), tp("다-}라"))
	if _, err := Changes(split, ChangeOptions{Action: AcceptChanges, Locs: []string{"s0/p1"}}); err == nil || !strings.Contains(err.Error(), "name both") {
		t.Errorf("range over two paragraphs: %v", err)
	}
	open := changesDoc(t, tp("그대로"), tp("가{2-나"))
	if _, err := Changes(open, ChangeOptions{Action: AcceptChanges}); err == nil || !strings.Contains(err.Error(), "no end mark") {
		t.Errorf("open range: %v", err)
	}
	if _, err := Changes(synthDoc(t), ChangeOptions{Action: AcceptChanges}); err == nil {
		t.Error("a document without changes: no error")
	}
}

func TestChangesMemos(t *testing.T) {
	src := changesDoc(t, tp("그대로"), para(memoBegin("51", "메모 글")+`<hp:t>가{1+나+}</hp:t>`+memoEnd("51")))
	src = repack(t, src, nil, entry{"DocHistory/HistoryLastDoc.xml", "<h>메모 글</h>"})
	res, err := Changes(src, ChangeOptions{DeleteMemos: true})
	if err != nil {
		t.Fatal(err)
	}
	_, parts := readZip(t, res.Data)
	for name, b := range parts {
		if bytes.Contains(b, []byte("메모 글")) {
			t.Errorf("%s holds the memo text", name)
		}
	}
	if d := parse(t, res.Data); res.Memos != 1 || len(d.Summary.Memos) != 0 || res.Left != 1 || res.History != 1 {
		t.Errorf("Memos %d (%d left in the document), Left %d, History %d", res.Memos, len(d.Summary.Memos), res.Left, res.History)
	}
	if got := sectionTexts(t, res.Data); got != "p0=샘플 사업 계획서|p1=가나" {
		t.Errorf("text: %s", got)
	}
}

func TestChangesNotHWPX(t *testing.T) {
	b, err := os.ReadFile("changes_test.go")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Changes(b, ChangeOptions{Action: AcceptChanges}); err == nil {
		t.Error("no error for a file that is not a zip")
	}
}
