package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jollaman999/why-hwp/internal/engine"
	"github.com/jollaman999/why-hwp/internal/extract"
)

// samplePageMap is a page map of the sample laid out on two pages, the
// table in s0/p4 split after its row 1 with its header row repeated.
func samplePageMap(ctx context.Context, in string) (*extract.PageMap, error) {
	para := func(n int) extract.Item { return extract.Item{Kind: extract.KindPara, Para: n} }
	return &extract.PageMap{Pages: []extract.Page{
		{Page: 1, Items: []extract.Item{para(0), para(1), para(2), para(3),
			{Kind: extract.KindTable, Para: 4, RowStart: 0, RowEnd: 2, HeaderRows: 1}}},
		{Page: 2, Items: []extract.Item{{Kind: extract.KindTable, Para: 4, RowStart: 2, RowEnd: 3, HeaderRows: 1},
			para(5), para(6), para(7), para(8), para(9)}},
	}}, nil
}

func usePageMap(t *testing.T, f func(context.Context, string) (*extract.PageMap, error)) {
	old := pageMap
	pageMap = f
	t.Cleanup(func() { pageMap = old })
}

const samplePage2Text = "s0/p0\t\n" +
	"s0/p1\t\n" +
	"s0/p1/t0/r0/c0\t항목\ns0/p1/t0/r0/c1\t내용\ns0/p1/t0/r0/c2\t담당\n" +
	"s0/p1/t0/r1/c0\t시제품 개발\ns0/p1/t0/r1/c1\t핵심 기능 구현\ns0/p1/t0/r1/c2\t(A/B)\n" +
	"s0/p2\t\n" +
	"s0/p3\t3. 기대 효과\n" +
	"s0/p4\t문서 구조를 프로그램이 읽을 수 있다 (가).\n" +
	"s0/p5\t그림 1. 가짜 도형\n" +
	"s0/p6\t\n"

// extract writes the chosen page of the sample; text and info read it as
// expected and the built-in engine draws it.
func TestExtractCommand(t *testing.T) {
	tmp := engineEnv(t)
	usePageMap(t, samplePageMap)
	dir := t.TempDir()
	out := filepath.Join(dir, "page2.hwpx")
	stdout, _ := runOK(t, "extract", "-pages", "2", "-o", out, sampleHWPX)
	if want := out + ": 1 of 2 pages, 1 sections, 6 paragraphs, 1 tables cut (1 rows removed), 0 cell paragraphs removed\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	text, _ := runOK(t, "text", out)
	if text != samplePage2Text {
		t.Errorf("text:\n%s\nwant:\n%s", text, samplePage2Text)
	}
	info, _ := runOK(t, "info", out)
	for _, want := range []string{"sections       1\n", "paragraphs     7\n", "  s0/p1/t0\t2x3\n", "  s0/p4\t가짜 메모: 표현을 다듬을 것\twhy-hwp, 2026-11-11T04:56:45Z\n", "  s0/p6\timage1\n"} {
		if !strings.Contains(info, want) {
			t.Errorf("info lacks %q:\n%s", want, info)
		}
	}
	png := t.TempDir()
	stdout, _ = runOK(t, "render", "-dpi", "48", "-o", png, out)
	if !strings.HasPrefix(stdout, filepath.Join(png, "page2-p001.png")+": page 1, ") {
		t.Errorf("render: %q", stdout)
	}

	code, _, msg := runCode("extract", "-pages", "2", "-o", out, sampleHWPX)
	if code != 2 || !strings.Contains(msg, "already exists (use -force to overwrite)") {
		t.Errorf("existing output: exit %d, stderr %q", code, msg)
	}
	code, _, msg = runCode("extract", "-pages", "3", "-o", filepath.Join(dir, "p3.hwpx"), sampleHWPX)
	if code != 1 || !strings.Contains(msg, "page 3: the document has 2 pages") {
		t.Errorf("-pages 3: exit %d, stderr %q", code, msg)
	}
	if _, err := os.Stat(filepath.Join(dir, "p3.hwpx")); err == nil {
		t.Error("-pages 3: output written")
	}
	code, _, msg = runCode("extract", "-o", filepath.Join(dir, "x.hwpx"), sampleHWPX)
	if code != 2 || !strings.Contains(msg, "-pages and -o are required") {
		t.Errorf("no -pages: exit %d, stderr %q", code, msg)
	}
	code, _, msg = runCode("extract", "-pages", "1", "-o", filepath.Join(dir, "x.hwp"), sampleHWPX)
	if code != 2 || !strings.Contains(msg, "output must be a .hwpx file") {
		t.Errorf(".hwp output: exit %d, stderr %q", code, msg)
	}
	assertEmptyDir(t, tmp)
}

// An .hwp input is converted to HWPX first and cut the same way.
func TestExtractHWP(t *testing.T) {
	tmp := engineEnv(t)
	usePageMap(t, samplePageMap)
	out := filepath.Join(t.TempDir(), "page2.hwpx")
	_, msg := runOK(t, "extract", "-pages", "2", "-o", out, sampleHWP)
	if !strings.Contains(msg, "converted ") {
		t.Errorf("stderr = %q, want the conversion notice", msg)
	}
	if text, _ := runOK(t, "text", out); text != samplePage2Text {
		t.Errorf("text:\n%s\nwant:\n%s", text, samplePage2Text)
	}
	// A page the document does not have fails before the conversion.
	code, _, msg := runCode("extract", "-pages", "3", "-o", filepath.Join(t.TempDir(), "p3.hwpx"), sampleHWP)
	if code != 1 || !strings.Contains(msg, "page 3: the document has 2 pages") || strings.Contains(msg, "converted ") {
		t.Errorf("-pages 3: exit %d, stderr %q", code, msg)
	}
	assertEmptyDir(t, tmp)
}

// Without a page map from the engine, extract fails and writes nothing.
func TestExtractNoPageMap(t *testing.T) {
	usePageMap(t, func(context.Context, string) (*extract.PageMap, error) {
		return nil, os.ErrNotExist
	})
	out := filepath.Join(t.TempDir(), "x.hwpx")
	code, _, msg := runCode("extract", "-pages", "1", "-o", out, sampleHWPX)
	if code != 1 || !strings.Contains(msg, "page map: file does not exist") {
		t.Errorf("exit %d, stderr %q", code, msg)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("output written")
	}
}

// The engine's page map reaches package extract field for field.
func TestEnginePageMap(t *testing.T) {
	got := enginePageMap(&engine.PageMapResult{Pages: []engine.PageMapPage{
		{Page: 1, Section: 0, Items: []engine.PageMapItem{{Kind: "para", Para: 0}, {Kind: "para", Para: 1, Partial: true}}},
		{Page: 2, Section: 1, Items: []engine.PageMapItem{
			{Kind: "table", Para: 4, Control: 2, RowStart: 3, RowEnd: 7, HeaderRows: 1, Cells: []engine.PageMapCell{
				{Row: 3, Col: 0, Empty: true}, {Row: 3, Col: 1, ParaFirst: 2, ParaLast: 5}}},
			{Kind: "other", Para: 5},
		}},
	}})
	want := &extract.PageMap{Pages: []extract.Page{
		{Page: 1, Section: 0, Items: []extract.Item{{Kind: extract.KindPara, Para: 0}, {Kind: extract.KindPara, Para: 1, Partial: true}}},
		{Page: 2, Section: 1, Items: []extract.Item{
			{Kind: extract.KindTable, Para: 4, Control: 2, RowStart: 3, RowEnd: 7, HeaderRows: 1, Cells: []extract.Cell{
				{Row: 3, Col: 0, Empty: true}, {Row: 3, Col: 1, ParaFirst: 2, ParaLast: 5}}},
			{Kind: extract.KindOther, Para: 5},
		}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}
