package extract

import (
	"archive/zip"
	"bytes"
	"regexp"
	"strings"
	"testing"
)

// entry is a part of a package written by repack.
type entry struct{ name, data string }

// repack writes src with some parts replaced and others added at the end.
func repack(t *testing.T, src []byte, replace map[string]string, add ...entry) []byte {
	t.Helper()
	zr, parts := readZip(t, src)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	put := func(name, data string, method uint16) {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range zr.File {
		data, ok := replace[f.Name]
		if !ok {
			data = string(parts[f.Name])
		}
		put(f.Name, data, f.Method)
	}
	for _, e := range add {
		put(e.name, e.data, zip.Deflate)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// mustReplace replaces the first old in s, which must have it.
func mustReplace(t *testing.T, s, old, new string) string {
	t.Helper()
	if !strings.Contains(s, old) {
		t.Fatalf("no %q to replace", old)
	}
	return strings.Replace(s, old, new, 1)
}

func chartPara(n string) string {
	return para(`<hp:chart id="9` + n + `" chartIDRef="Chart/chart` + n + `.xml"/>`)
}

func trackedPara(id, text string) string {
	return para(`<hp:t><hp:insertBegin Id="` + id + `" TcId="` + id + `"/>` + text + `<hp:insertEnd Id="` + id + `" TcId="` + id + `" paraend="0"/></hp:t>`)
}

// leakDoc is a two-section document with a page in each and one more page
// in the first. Everything of page 1 and page 3 says SECRET, wherever a
// package can hold it, and everything of page 2 says PUBLIC.
func leakDoc(t *testing.T) ([]byte, *PageMap) {
	t.Helper()
	src := synthDocOf(t, []string{"",
		textPara("SECRET 1쪽"), chartPara("1"), trackedPara("1", "SECRET 추적"),
		textPara("PUBLIC 2쪽"), chartPara("2"), trackedPara("2", "PUBLIC 추적"),
		para(`<hp:ctrl><hp:fieldBegin id="51" type="MEMO" fieldid="51"/></hp:ctrl><hp:ctrl><hp:fieldEnd beginIDRef="51" fieldid="51"/></hp:ctrl>`),
		para(`<hp:ctrl><hp:fieldBegin id="52" type="MEMO" fieldid="52"/></hp:ctrl><hp:ctrl><hp:fieldEnd beginIDRef="52" fieldid="52"/></hp:ctrl>`),
	})
	_, parts := readZip(t, src)
	part := func(name string) string { return string(parts[name]) }

	sec0 := mustReplace(t, part("Contents/section0.xml"), `</hp:secPr>`, `<hp:masterPage idRef="masterpage0"/></hp:secPr>`)
	sec1 := part("Contents/section1.xml")
	at := strings.Index(sec1, "<hp:p ")
	if at < 0 {
		t.Fatal("section1.xml has no paragraph")
	}
	sec1 = sec1[:at] + para(`<hp:secPr id=""><hp:masterPage idRef="masterpage1"/></hp:secPr>`) + sec1[at:]

	header := part("Contents/header.xml")
	fill := func(id, img string) string {
		return `<hh:borderFill id="` + id + `"><hc:fillBrush><hc:imgBrush mode="TILE"><hc:img binaryItemIDRef="` + img + `"/></hc:imgBrush></hc:fillBrush></hh:borderFill>`
	}
	header = mustReplace(t, header, `</hh:borderFills>`, fill("901", "back1")+fill("902", "back2")+`</hh:borderFills>`)
	sec0 = mustReplace(t, sec0, `chartIDRef="Chart/chart1.xml"`, `chartIDRef="Chart/chart1.xml" borderFillIDRef="901"`)
	sec0 = mustReplace(t, sec0, `chartIDRef="Chart/chart2.xml"`, `chartIDRef="Chart/chart2.xml" borderFillIDRef="902"`)
	header = mustReplace(t, header, `</hh:refList>`, `<hh:trackChanges itemCnt="2">`+
		`<hh:trackChange type="Insert" date="2026-01-02T00:00:00Z" authorID="1" hide="0" id="1"/>`+
		`<hh:trackChange type="Insert" date="2026-01-02T00:00:00Z" authorID="2" hide="0" id="2"/></hh:trackChanges>`+
		`<hh:trackChangeAuthors itemCnt="2"><hh:trackChangeAuthor name="SECRET 사람" mark="1" id="1"/>`+
		`<hh:trackChangeAuthor name="PUBLIC 사람" mark="1" id="2"/></hh:trackChangeAuthors></hh:refList>`)

	hpf := part("Contents/content.hpf")
	hpf = regexp.MustCompile(`<opf:title>[^<]*</opf:title>`).ReplaceAllString(hpf, `<opf:title>SECRET 1쪽</opf:title>`)
	hpf = mustReplace(t, hpf, `<opf:meta name="subject" content="text"/>`, `<opf:meta name="subject" content="text">SECRET 주제</opf:meta>`)
	hpf = mustReplace(t, hpf, `<opf:meta name="keyword" content="text"/>`, `<opf:meta name="keyword" content="text">PUBLIC 2쪽</opf:meta>`)
	hpf = mustReplace(t, hpf, `</opf:manifest>`,
		`<opf:item id="back1" href="BinData/back1.png" media-type="image/png" isEmbeded="1"/>`+
			`<opf:item id="back2" href="BinData/back2.png" media-type="image/png" isEmbeded="1"/>`+
			`<opf:item id="link1" href="C:\SECRET\link.png" media-type="image/png" isEmbeded="0"/>`+
			`<opf:item id="masterpage0" href="Contents/masterpage0.xml" media-type="application/xml"/>`+
			`<opf:item id="masterpage1" href="Contents/masterpage1.xml" media-type="application/xml"/>`+
			`<opf:item id="memoextended" href="Contents/memoExtended.xml" media-type="application/xml"/>`+
			`<opf:item id="history" href="DocHistory/HistoryLastDoc.xml" media-type="application/xml"/>`+
			`<opf:item id="sourcesc" href="Scripts/sourceScripts.js" media-type="application/x-javascript"/></opf:manifest>`)
	hpf = mustReplace(t, hpf, `</opf:spine>`, `<opf:itemref idref="history"/><opf:itemref idref="sourcesc"/></opf:spine>`)

	rdf := mustReplace(t, part("META-INF/container.rdf"), `</rdf:RDF>`,
		`<rdf:Description rdf:about=""><ns0:hasPart xmlns:ns0="http://www.hancom.co.kr/hwpml/2016/meta/pkg#" rdf:resource="Contents/section1.xml"/></rdf:Description>`+
			`<rdf:Description rdf:about="Contents/section1.xml"><rdf:type rdf:resource="http://www.hancom.co.kr/hwpml/2016/meta/pkg#SectionFile"/></rdf:Description></rdf:RDF>`)
	container := mustReplace(t, part("META-INF/container.xml"), `</ocf:rootfiles>`,
		`<ocf:rootfile full-path="Preview/PrvImage.png" media-type="image/png"/></ocf:rootfiles>`)
	manifest := mustReplace(t, part("META-INF/manifest.xml"), `/>`,
		`><odf:file-entry odf:full-path="DocHistory/HistoryLastDoc.xml"/><odf:file-entry odf:full-path="Contents/section1.xml"/></odf:manifest>`)

	master := func(text string) string {
		return `<?xml version="1.0" encoding="UTF-8" standalone="yes" ?><masterPage xmlns:hp="http://www.hancom.co.kr/hwpml/2011/paragraph">` + textPara(text) + `</masterPage>`
	}
	src = repack(t, src, map[string]string{
		"Contents/section0.xml":  sec0,
		"Contents/section1.xml":  strings.ReplaceAll(sec1, "<hp:t>", "<hp:t>SECRET "),
		"Contents/header.xml":    header,
		"Contents/content.hpf":   hpf,
		"META-INF/container.rdf": rdf,
		"META-INF/container.xml": container,
		"META-INF/manifest.xml":  manifest,
		"Preview/PrvText.txt":    "SECRET 1쪽\r\nPUBLIC 2쪽",
		"Preview/PrvImage.png":   "SECRET 미리보기",
	},
		entry{"BinData/back1.png", "SECRET 배경"},
		entry{"BinData/back2.png", "PUBLIC 배경"},
		entry{"BinData/orphan.png", "SECRET 고아"},
		entry{"Chart/chart1.xml", "<c>SECRET</c>"},
		entry{"Chart/chart2.xml", "<c>PUBLIC</c>"},
		entry{"Chart/chart3.xml", "<c>SECRET</c>"},
		entry{"Contents/masterpage0.xml", master("PUBLIC 바탕쪽")},
		entry{"Contents/masterpage1.xml", master("SECRET 바탕쪽")},
		entry{"Contents/memoExtended.xml", `<he:memosEx xmlns:he="http://www.hancom.co.kr/hwpml/2021/extended"><he:memo id="51" parentId="99"/><he:memo id="52" parentId="51"/></he:memosEx>`},
		entry{"Contents/section7.xml", "<s>SECRET</s>"},
		entry{"DocHistory/HistoryLastDoc.xml", "<h>SECRET</h>"},
		entry{"Scripts/sourceScripts.js", "PUBLIC()"},
		entry{"Custom/unknown.bin", "SECRET"},
	)
	pm := &PageMap{Pages: []Page{
		{Page: 1, Section: 0, Items: []Item{{Kind: KindPara, Para: 0}, {Kind: KindPara, Para: 1}, {Kind: KindOther, Para: 2}, {Kind: KindPara, Para: 3}}},
		{Page: 2, Section: 0, Items: []Item{{Kind: KindPara, Para: 4}, {Kind: KindOther, Para: 5}, {Kind: KindPara, Para: 6}, {Kind: KindPara, Para: 7}, {Kind: KindPara, Para: 8}}},
		{Page: 3, Section: 1, Items: []Item{{Kind: KindPara, Para: 0}, {Kind: KindPara, Para: 1}}},
	}}
	return src, pm
}

// No part of the package holds anything of a page that is not chosen, and
// what the chosen page uses is all there.
func TestExtractLeavesNothing(t *testing.T) {
	src, pm := leakDoc(t)
	_, in := readZip(t, src)
	res, err := Extract(src, pm, []int{2})
	if err != nil {
		t.Fatal(err)
	}
	zr, out := readZip(t, res.Data)
	for _, f := range zr.File {
		if strings.Contains(f.Name, "SECRET") || bytes.Contains(out[f.Name], []byte("SECRET")) {
			t.Errorf("%s holds text of a page not chosen:\n%s", f.Name, out[f.Name])
		}
	}
	for _, name := range []string{"BinData/back2.png", "Chart/chart2.xml", "Contents/masterpage0.xml", "Scripts/sourceScripts.js", "settings.xml", "version.xml"} {
		if b, ok := out[name]; !ok || !bytes.Equal(b, in[name]) {
			t.Errorf("%s: missing or changed", name)
		}
	}
	if got := string(out["Preview/PrvText.txt"]); got != "\r\n" {
		t.Errorf("preview text %q", got)
	}

	hpf := string(out["Contents/content.hpf"])
	if !strings.Contains(hpf, `>PUBLIC 2쪽</opf:meta>`) || !strings.Contains(hpf, `<opf:title></opf:title>`) {
		t.Errorf("content.hpf: keywords on the page gone, or title not empty:\n%s", hpf)
	}
	// Every list names only parts that are there.
	for list, re := range map[string]string{
		"Contents/content.hpf":   `<opf:item [^>]*href="([^"]*)"`,
		"META-INF/container.xml": `full-path="([^"]*)"`,
		"META-INF/manifest.xml":  `full-path="([^"]*)"`,
		"META-INF/container.rdf": `(?:resource|about)="((?:Contents|Preview)/[^"]*)"`,
	} {
		for _, m := range regexp.MustCompile(re).FindAllStringSubmatch(string(out[list]), -1) {
			if _, ok := out[m[1]]; !ok {
				t.Errorf("%s lists %s, which is not in the package", list, m[1])
			}
		}
	}
	for _, m := range regexp.MustCompile(`<opf:itemref idref="([^"]*)"`).FindAllStringSubmatch(hpf, -1) {
		if !strings.Contains(hpf, `<opf:item id="`+m[1]+`"`) {
			t.Errorf("the spine names %s, which is not an item", m[1])
		}
	}

	// The one tracked change left is number 1, by author number 1.
	header := string(out["Contents/header.xml"])
	want := `<hh:trackChanges itemCnt="1"><hh:trackChange type="Insert" date="2026-01-02T00:00:00Z" authorID="1" hide="0" id="1"/></hh:trackChanges>` +
		`<hh:trackChangeAuthors itemCnt="1"><hh:trackChangeAuthor name="PUBLIC 사람" mark="1" id="1"/></hh:trackChangeAuthors>`
	if !strings.Contains(header, want) {
		t.Errorf("header.xml tracked changes: %s", header[strings.Index(header, "<hh:trackChanges"):])
	}
	if sec := string(out["Contents/section0.xml"]); !strings.Contains(sec, `<hp:insertBegin Id="2" TcId="1"/>PUBLIC 추적<hp:insertEnd Id="2" TcId="1" paraend="0"/>`) {
		t.Errorf("section0.xml: tracked change not renumbered:\n%s", sec)
	}
	if !strings.Contains(header, `<hh:borderFill id="901"></hh:borderFill>`) {
		t.Error("header.xml: border fill 901 not kept without its picture")
	}
	if got := string(out["Contents/memoExtended.xml"]); strings.Contains(got, `"99"`) || !strings.Contains(got, `<he:memo id="52" parentId="51"/>`) {
		t.Errorf("memo replies: %s", got)
	}
	if res.BinFiles != 5 || res.Parts != 4 {
		t.Errorf("%d BinData and Chart files and %d parts removed, want 5 and 4", res.BinFiles, res.Parts)
	}

	// Page 3 alone: its section is section0.xml and the lists say so, and
	// no tracked change is left.
	if res, err = Extract(src, pm, []int{3}); err != nil {
		t.Fatal(err)
	}
	_, out = readZip(t, res.Data)
	for name, b := range out {
		if bytes.Contains(b, []byte("PUBLIC")) && name != "Scripts/sourceScripts.js" {
			t.Errorf("page 3: %s holds text of page 2", name)
		}
		if bytes.Contains(b, []byte("section1.xml")) {
			t.Errorf("page 3: %s names section1.xml", name)
		}
	}
	if bytes.Contains(out["Contents/header.xml"], []byte("<hh:trackChange")) {
		t.Error("page 3: tracked changes left in header.xml")
	}
	if out["Contents/memoExtended.xml"] != nil || out["Contents/masterpage1.xml"] == nil {
		t.Error("page 3: memo replies kept or its master page gone")
	}
	if !bytes.Contains(out["META-INF/manifest.xml"], []byte(`odf:full-path="Contents/section0.xml"`)) {
		t.Errorf("page 3: manifest.xml: %s", out["META-INF/manifest.xml"])
	}
}

// A tracked change that header.xml does not list keeps the others from
// being renumbered, so that none takes its number.
func TestExtractUnlistedTrack(t *testing.T) {
	src, pm := leakDoc(t)
	_, in := readZip(t, src)
	sec := strings.ReplaceAll(string(in["Contents/section0.xml"]), "PUBLIC 2쪽", `<hp:insertBegin Id="8" TcId="1000"/>PUBLIC 2쪽<hp:insertEnd Id="8" TcId="1000" paraend="0"/>`)
	res, err := Extract(repack(t, src, map[string]string{"Contents/section0.xml": sec}), pm, []int{2})
	if err != nil {
		t.Fatal(err)
	}
	_, out := readZip(t, res.Data)
	if h := string(out["Contents/header.xml"]); !strings.Contains(h, `itemCnt="1"><hh:trackChange type="Insert" date="2026-01-02T00:00:00Z" authorID="1" hide="0" id="2"/>`) {
		t.Errorf("header.xml: %s", h[strings.Index(h, "<hh:trackChanges"):])
	}
	if !bytes.Contains(out["Contents/section0.xml"], []byte(`TcId="2"/>PUBLIC 추적`)) {
		t.Error("section0.xml: tracked change renumbered")
	}
}
