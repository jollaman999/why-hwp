package hwp

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/jollaman999/why-hwp/internal/hwpx"
	"github.com/jollaman999/why-hwp/internal/limits"
	"github.com/jollaman999/why-hwp/internal/model"
)

const (
	sampleHWP  = "../../testdata/sample.hwp"
	sampleHWPX = "../../testdata/sample.hwpx"
)

// The two samples are the same document saved by Hwp in both formats, so
// everything except the binary item naming must agree.
func TestSampleMatchesHWPX(t *testing.T) {
	got, err := Read(sampleHWP)
	if err != nil {
		t.Fatal(err)
	}
	want, err := hwpx.Read(sampleHWPX)
	if err != nil {
		t.Fatal(err)
	}
	if got.Format != "hwp" || got.Summary.Format != "hwp" {
		t.Errorf("format = %q / %q", got.Format, got.Summary.Format)
	}
	if !reflect.DeepEqual(got.Blocks, want.Blocks) {
		t.Errorf("blocks differ\n got %+v\nwant %+v", got.Blocks, want.Blocks)
	}

	g, w := got.Summary, want.Summary
	for _, c := range []struct {
		name      string
		got, want any
	}{
		{"sections", g.Sections, w.Sections},
		{"paragraphs", g.Paragraphs, w.Paragraphs},
		{"tables", g.Tables, w.Tables},
		{"memos", g.Memos, w.Memos},
		{"owner marks", g.OwnerMarks, w.OwnerMarks},
		{"track changes", g.TrackChanges, w.TrackChanges},
		{"change authors", g.ChangeAuthors, w.ChangeAuthors},
		{"para shapes", g.ParaShapes, w.ParaShapes},
		{"char shapes", g.CharShapes, w.CharShapes},
		{"styles", g.Styles, w.Styles},
		{"pictures", len(g.Pictures), len(w.Pictures)},
		{"bin data", len(g.BinData), len(w.BinData)},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s = %+v, want %+v", c.name, c.got, c.want)
		}
	}
	if len(g.Pictures) == 1 && len(g.BinData) == 1 {
		p, b := g.Pictures[0], g.BinData[0]
		if p.Loc != w.Pictures[0].Loc || p.Ref != b.ID {
			t.Errorf("picture = %+v, bin data = %+v", p, b)
		}
		if b.Path != "BinData/BIN0001.PNG" || b.MediaType != "image/png" || b.Size != w.BinData[0].Size {
			t.Errorf("bin data = %+v, want size %d", b, w.BinData[0].Size)
		}
	}
}

// patchHeader returns the sample with FileHeader bytes changed in place.
// The FileHeader stream is stored contiguously, so the file stays a valid
// compound file.
func patchHeader(t *testing.T, f func(fh []byte)) []byte {
	t.Helper()
	b, err := os.ReadFile(sampleHWP)
	if err != nil {
		t.Fatal(err)
	}
	i := bytes.Index(b, []byte("HWP Document File"))
	if i < 0 {
		t.Fatal("signature not found in sample")
	}
	f(b[i : i+256])
	return b
}

func TestRejects(t *testing.T) {
	setProp := func(bit uint32) func([]byte) {
		return func(fh []byte) {
			p := binary.LittleEndian.Uint32(fh[36:])
			binary.LittleEndian.PutUint32(fh[36:], p|bit)
		}
	}
	sample, err := os.ReadFile(sampleHWP)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		data []byte
		want error
	}{
		{"password", patchHeader(t, setProp(propPassword)), ErrEncrypted},
		{"drm", patchHeader(t, setProp(propDRM)), ErrEncrypted},
		{"distribution", patchHeader(t, setProp(propDistribution)), ErrDistribution},
		{"bad signature", patchHeader(t, func(fh []byte) { copy(fh, "XWP") }), ErrNotHWP},
		{"version 4", patchHeader(t, func(fh []byte) { fh[35] = 4 }), ErrNotHWP},
		{"hwp 3", append([]byte("HWP Document File V3.00 \x1a\x01\x02\x03\x04\x05"), make([]byte, 512)...), ErrNotHWP},
		{"not cfb", bytes.Repeat([]byte("not a document "), 64), ErrNotHWP},
		{"zip", append([]byte("PK\x03\x04"), make([]byte, 512)...), ErrNotHWP},
		{"empty", nil, ErrNotHWP},
	} {
		_, err := Parse(bytes.NewReader(tc.data))
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}

	// A truncated file must fail with an error, not panic or succeed.
	if _, err := Parse(bytes.NewReader(sample[:len(sample)/2])); err == nil {
		t.Error("truncated: no error")
	}
}

func TestReadRecords(t *testing.T) {
	hdr := func(tag, level, size int) []byte {
		return binary.LittleEndian.AppendUint32(nil, uint32(tag|level<<10|size<<20))
	}
	var b []byte
	b = append(b, hdr(tagParaHeader, 0, 2)...)
	b = append(b, 1, 2)
	b = append(b, hdr(tagParaText, 1, 0xfff)...)
	b = binary.LittleEndian.AppendUint32(b, 5000)
	b = append(b, make([]byte, 5000)...)
	recs, err := readRecords(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 || recs[0].tag != tagParaHeader || len(recs[0].data) != 2 ||
		recs[1].tag != tagParaText || recs[1].level != 1 || len(recs[1].data) != 5000 {
		t.Fatalf("records = %+v", recs)
	}
	roots := buildTree(recs)
	if len(roots) != 1 || len(roots[0].kids) != 1 {
		t.Errorf("tree: %d roots", len(roots))
	}

	for _, bad := range [][]byte{
		{1, 2},
		hdr(tagParaText, 0, 10),
		hdr(tagParaText, 0, 0xfff),
	} {
		if _, err := readRecords(bad); err == nil {
			t.Errorf("readRecords(% x): no error", bad)
		}
	}
}

func TestParaText(t *testing.T) {
	u := []uint16{'A', 9, 0, 0, 0, 0, 0, 0, 9, 'B', 10, 'C', 24, 30, 'D'}
	u = append(u, 3, 0x6d65, 0x2525, 0, 0, 0, 0, 3) // memo field start
	u = append(u, 'E', 4, 0, 0, 0, 0, 0, 0, 4, 0xd83d, 0xde00, 13)
	var data []byte
	for _, c := range u {
		data = binary.LittleEndian.AppendUint16(data, c)
	}
	field := []byte{0x6b, 0x6e, 0x75, 0x25}
	field = append(field, make([]byte, 5)...)
	field = append(field, 0, 0)       // empty command
	field = append(field, 0, 0, 0, 0) // id
	field = append(field, 7, 0, 0, 0) // memo number
	para := &node{record: record{tag: tagParaHeader}, kids: []*node{
		{record: record{tag: tagParaText, level: 1, data: data}},
		{record: record{tag: tagCtrlHeader, level: 1, data: field}},
	}}
	w := &walker{doc: &model.Document{}}
	if got := w.para(para, nil, "s0/p0", "s0/p0#box"); got.spans.Text(model.ViewAccepted) != "A\tB\nC- DE\U0001F600" || got.box != nil || got.spans.Changed() {
		t.Errorf("para = %+v", got)
	}
	if len(w.memoAnchors) != 1 || w.memoAnchors[0].num != 7 || w.doc.Summary.Memos[0].Loc != "s0/p0" {
		t.Errorf("memo anchors = %+v, memos = %+v", w.memoAnchors, w.doc.Summary.Memos)
	}
	if got, brk := plainText(para, nil, 0, nil); got.Text(model.ViewMarkup) != "A\tB\nC- DE\U0001F600" || brk != 0 {
		t.Errorf("plainText = %q, %v", got.Text(model.ViewMarkup), brk)
	}
}

// textPara builds a paragraph record tree from UTF-16 units and the
// control records its extended characters point at.
func textPara(u []uint16, ctrls ...*node) *node {
	var data []byte
	for _, c := range u {
		data = binary.LittleEndian.AppendUint16(data, c)
	}
	kids := []*node{{record: record{tag: tagParaText, data: data}}}
	return &node{record: record{tag: tagParaHeader}, kids: append(kids, ctrls...)}
}

func units(s string) []uint16 {
	var u []uint16
	for _, r := range s {
		u = append(u, uint16(r))
	}
	return append(u, 13)
}

// A field end character closes the field started last, in the same
// paragraph, a later one or a later section; a memo whose field no end
// closes is open.
func TestMemoFieldEnds(t *testing.T) {
	memoCtrl := func(num uint32) *node {
		d := binary.LittleEndian.AppendUint32(nil, fieldMemo)
		d = append(d, make([]byte, 5)...)
		d = append(d, 0, 0, 0, 0, 0, 0)
		d = binary.LittleEndian.AppendUint32(d, num)
		return &node{record: record{tag: tagCtrlHeader, data: d}}
	}
	clk := ctrlID("%clk")
	clkCtrl := &node{record: record{tag: tagCtrlHeader, data: binary.LittleEndian.AppendUint32(nil, clk)}}
	memo := []uint16{3, uint16(fieldMemo), uint16(fieldMemo >> 16), 0, 0, 0, 0, 3}
	other := []uint16{3, uint16(clk), uint16(clk >> 16), 0, 0, 0, 0, 3}
	end := []uint16{4, 0, 0, 0, 0, 0, 0, 4}
	cat := func(parts ...[]uint16) []uint16 {
		var u []uint16
		for _, p := range parts {
			u = append(u, p...)
		}
		return append(u, 13)
	}
	w := &walker{doc: &model.Document{}}
	w.section(0, []*node{
		textPara(cat(end, memo, []uint16{'a'}, other, end, end), memoCtrl(1), clkCtrl),
		textPara(cat(memo, []uint16{'b'}), memoCtrl(2)),
		textPara(cat([]uint16{'b'}, end)),
		textPara(cat(memo, other, end), memoCtrl(3), clkCtrl),
		textPara(cat(memo), memoCtrl(4)),
	})
	w.section(1, []*node{textPara(cat([]uint16{'d'}, end))})

	var got []model.MemoEnd
	for _, m := range w.doc.Summary.Memos {
		got = append(got, m.End)
	}
	want := []model.MemoEnd{model.MemoEndFound, model.MemoEndFound, model.MemoEndMissing, model.MemoEndFound}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("memo ends = %v, want %v", got, want)
	}
	if len(w.openFields) != 1 || w.openFields[0] != 2 {
		t.Errorf("open fields = %v, want the third memo", w.openFields)
	}
}

// A memo whose field end is in a tracked deletion goes when the deletion
// is accepted, so its text in the accepted view is empty.
func TestMemoFieldEndDeleted(t *testing.T) {
	memoCtrl := func(num uint32) *node {
		d := binary.LittleEndian.AppendUint32(nil, fieldMemo)
		d = append(d, make([]byte, 5)...)
		d = append(d, 0, 0, 0, 0, 0, 0)
		d = binary.LittleEndian.AppendUint32(d, num)
		return &node{record: record{tag: tagCtrlHeader, data: d}}
	}
	memo := []uint16{3, uint16(fieldMemo), uint16(fieldMemo >> 16), 0, 0, 0, 0, 3}
	end := []uint16{4, 0, 0, 0, 0, 0, 0, 4}
	endPara := append(append([]uint16{}, end...), units("x")...)
	w := &walker{doc: &model.Document{}}
	w.section(0, []*node{
		textPara(append(append([]uint16{}, memo...), units("a")...), memoCtrl(1)),
		trackedPara(endPara, [][3]uint32{{rangeDelete, 0, uint32(len(endPara))}}),
		textPara(append(append([]uint16{}, memo...), units("b")...), memoCtrl(2)),
		trackedPara(endPara, [][3]uint32{{rangeDelete, 8, 9}}),
	})
	w.memoBodies = []memoBody{
		{num: 1, paras: []*node{textPara(units("gone"))}},
		{num: 2, paras: []*node{textPara(units("kept"))}},
	}
	w.pairMemos()
	want := []model.Memo{
		{Loc: "s0/p0", Text: "", End: model.MemoEndFound},
		{Loc: "s0/p2", Text: "kept", End: model.MemoEndFound},
	}
	if !reflect.DeepEqual(w.doc.Summary.Memos, want) {
		t.Errorf("memos = %+v, want %+v", w.doc.Summary.Memos, want)
	}
}

// A cell with one paragraph is one block; a cell with more is one block
// per paragraph. Text-box text is a block of its own after its anchor.
func TestCellParagraphsAndTextBox(t *testing.T) {
	gso := binary.LittleEndian.AppendUint32(nil, ctrlShape)
	box := &node{record: record{tag: tagCtrlHeader, data: gso}, kids: []*node{
		{record: record{tag: tagShapeComp}, kids: []*node{
			{record: record{tag: tagListHeader}},
			textPara(units("box one")),
			textPara(units("box two")),
		}},
	}}
	anchor := append([]uint16{'A', 11, 0, 0, 0, 0, 0, 0, 11}, units("B")...)
	addr := func(row, col uint16) *node {
		d := make([]byte, 12)
		binary.LittleEndian.PutUint16(d[8:], col)
		binary.LittleEndian.PutUint16(d[10:], row)
		return &node{record: record{tag: tagListHeader, data: d}}
	}
	w := &walker{doc: &model.Document{}}
	w.section(0, []*node{textPara(anchor, box)})
	w.cell(addr(0, 0), []*node{textPara(units("")), textPara(units("second")), textPara(anchor, box)}, "s0/p1/t0")
	w.cell(addr(0, 1), []*node{textPara(anchor, box)}, "s0/p1/t0")

	var got []string
	for _, b := range w.doc.Blocks {
		got = append(got, string(b.Kind)+" "+b.Loc+" "+b.Text)
	}
	want := []string{
		"para s0/p0 AB",
		"box s0/p0#box box one\nbox two",
		"cell s0/p1/t0/r0/c0/p0 ",
		"cell s0/p1/t0/r0/c0/p1 second",
		"cell s0/p1/t0/r0/c0/p2 AB",
		"box s0/p1/t0/r0/c0/p2#box box one\nbox two",
		"cell s0/p1/t0/r0/c1 AB",
		"box s0/p1/t0/r0/c1#box box one\nbox two",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("blocks:\n got %q\nwant %q", got, want)
	}
}

// trackedPara builds a paragraph whose header gives its character count
// and whose range tags are kind, start, end triples.
func trackedPara(u []uint16, tags [][3]uint32, ctrls ...*node) *node {
	n := textPara(u, ctrls...)
	n.data = binary.LittleEndian.AppendUint32(nil, uint32(len(u)))
	var rt []byte
	for _, tg := range tags {
		rt = binary.LittleEndian.AppendUint32(rt, tg[1])
		rt = binary.LittleEndian.AppendUint32(rt, tg[2])
		rt = binary.LittleEndian.AppendUint32(rt, tg[0]<<24|1)
	}
	n.kids = append(n.kids, &node{record: record{tag: tagParaRangeTag, data: rt}})
	return n
}

// Insertion and deletion range tags become spans. The break is taken only
// by a paragraph's one change range that ends at its character count, as
// the HWPX export marks it, and a table inside a change passes it on to
// its cells.
func TestTrackedChanges(t *testing.T) {
	tbl := &node{record: record{tag: tagCtrlHeader, data: binary.LittleEndian.AppendUint32(nil, ctrlTable)}, kids: []*node{
		{record: record{tag: tagTable, data: make([]byte, 8)}},
		{record: record{tag: tagListHeader, data: make([]byte, 12)}},
		textPara(units("cell")),
	}}
	anchor := append([]uint16{11, 0, 0, 0, 0, 0, 0, 11}, units("")...)
	w := &walker{doc: &model.Document{}}
	w.section(0, []*node{
		trackedPara(units("ABCD"), [][3]uint32{{rangeDelete, 2, 5}, {rangeInsert, 0, 2}}),
		trackedPara(units("EF"), [][3]uint32{{rangeDelete, 0, 3}}),
		trackedPara(units("GH"), [][3]uint32{{rangeInsert, 2, 3}, {0x12, 0, 3}}),
		trackedPara(anchor, [][3]uint32{{rangeDelete, 0, 9}}, tbl),
		trackedPara(units("IJ"), nil),
	})
	if !w.doc.Tracked {
		t.Error("document not marked tracked")
	}
	type blk struct {
		loc, text, markup string
		brk, whole        model.Change
	}
	var got []blk
	for _, b := range w.doc.Blocks {
		got = append(got, blk{b.Loc, b.Text, b.Spans.Text(model.ViewMarkup), b.Break, b.Whole})
	}
	want := []blk{
		{"s0/p0", "AB", "[+AB+][-CD-]", 0, 0},
		{"s0/p1", "", "[-EF-]", model.Deleted, model.Deleted},
		{"s0/p2", "GH", "", model.Inserted, 0},
		{"s0/p3", "", "", model.Deleted, model.Deleted},
		{"s0/p3/t0/r0/c0", "", "[-cell-]", model.Deleted, model.Deleted},
		{"s0/p4", "IJ", "", 0, 0},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("blocks:\n got %+v\nwant %+v", got, want)
	}

	var view []string
	for _, b := range w.doc.InView(model.ViewAccepted).Blocks {
		view = append(view, b.Loc+" "+b.Text)
	}
	if want := []string{"s0/p0 AB", "s0/p2 GH", "s0/p3/t0/r0/c0 ", "s0/p4 IJ"}; !reflect.DeepEqual(view, want) {
		t.Errorf("accepted view = %q, want %q", view, want)
	}
}

// Every insertion and deletion range of a section that covers something is
// a tracked change, in a cell paragraph too. Other range tags, reversed and
// empty ranges are not, and neither is a range over only the paragraph end
// character that does not take the break.
func TestChangeMarks(t *testing.T) {
	cell := &node{record: record{tag: tagCtrlHeader}, kids: []*node{
		trackedPara(units("cell"), [][3]uint32{{rangeInsert, 0, 4}}),
	}}
	for _, tc := range []struct {
		tags [][3]uint32
		want int
	}{
		{[][3]uint32{{rangeDelete, 2, 5}, {rangeInsert, 0, 2}}, 2},
		{[][3]uint32{{rangeInsert, 2, 3}, {0x12, 0, 3}}, 1},
		{[][3]uint32{{rangeDelete, 3, 1}}, 0},
		{[][3]uint32{{rangeInsert, 2, 2}}, 0},
		{[][3]uint32{{rangeInsert, 0, 1}, {rangeDelete, 4, 5}}, 1},
		{[][3]uint32{{rangeDelete, 4, 5}}, 1},
		{nil, 0},
	} {
		if n := countMarks([]*node{trackedPara(units("ABCD"), tc.tags)}); n != tc.want {
			t.Errorf("changeMarks(%v) = %d, want %d", tc.tags, n, tc.want)
		}
	}
	all := []*node{
		trackedPara(units("ABCD"), [][3]uint32{{rangeDelete, 2, 5}, {rangeInsert, 0, 2}}),
		trackedPara(append([]uint16{11, 0, 0, 0, 0, 0, 0, 11}, units("")...), [][3]uint32{{rangeDelete, 0, 9}}, cell),
	}
	if n := countMarks(all); n != 4 {
		t.Errorf("changeMarks of a section = %d, want 4", n)
	}
	if n := countMarks(nil); n != 0 {
		t.Errorf("changeMarks(nil) = %d, want 0", n)
	}
}

func countMarks(nodes []*node) int {
	n := 0
	changeMarks(nodes, func(trackRange) { n++ })
	return n
}

// A change's author and date come from the records its range tag points to.
// The date is local time.
func TestChangeOrigin(t *testing.T) {
	old := time.Local
	time.Local = time.FixedZone("", 9*3600)
	defer func() { time.Local = old }()

	var got []uint32
	changeMarks([]*node{trackedPara(units("ABCD"), [][3]uint32{{rangeDelete, 2, 5}})}, func(r trackRange) { got = append(got, r.id) })
	if !reflect.DeepEqual(got, []uint32{1}) {
		t.Errorf("record ids = %v, want [1]", got)
	}

	change := func(author uint16, date ...uint16) []byte {
		b := binary.LittleEndian.AppendUint32(nil, rangeInsert)
		for _, v := range append(date, author) {
			b = binary.LittleEndian.AppendUint16(b, v)
		}
		return append(b, make([]byte, 10)...)
	}
	name := binary.LittleEndian.AppendUint32(nil, 2)
	for _, u := range utf16.Encode([]rune("가b")) {
		name = binary.LittleEndian.AppendUint16(name, u)
	}
	var sum model.Summary
	recs, err := readDocInfo([]record{
		{tag: tagTrackChange, data: change(1, 2017, 3, 22, 15, 11)},
		{tag: tagTrackChange, data: change(2, 2026, 2, 30, 1, 1)},
		{tag: tagTrackChange, data: change(1)[:8]},
		{tag: tagTrackChange, data: change(3, 0, 0, 0, 0, 0)},
		{tag: tagTrackAuthor, data: append(name, make([]byte, 8)...)},
		{tag: tagTrackAuthor, data: []byte{9, 0, 0, 0, 'x', 0}},
	}, nil, false, &sum)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range [][2]string{{"", ""}, {"가b", "2017-03-22T06:11:00Z"}, {"", ""}, {"", ""}, {"", ""}, {"", ""}} {
		if author, date := recs.origin(uint32(id)); author != want[0] || date != want[1] {
			t.Errorf("change %d: %q %q, want %q", id, author, date, want)
		}
	}
}

// A ViewText section that holds paragraph records is read instead of the
// BodyText one; anything else there falls back to BodyText.
func TestSectionStream(t *testing.T) {
	body := binary.LittleEndian.AppendUint32(nil, uint32(tagParaHeader))
	view := binary.LittleEndian.AppendUint32(nil, uint32(tagParaHeader|1<<20))
	view = append(view, 0)
	for _, tc := range []struct {
		name    string
		streams map[string][]byte
		want    []byte
	}{
		{"view text", map[string][]byte{"BodyText/Section0": body, "ViewText/Section0": view}, view},
		{"no view text", map[string][]byte{"BodyText/Section0": body}, body},
		{"not paragraphs", map[string][]byte{"BodyText/Section0": body, "ViewText/Section0": {1, 2, 3, 4, 5}}, body},
	} {
		left := int64(1 << 20)
		got, err := sectionStream(tc.streams, "BodyText/Section0", false, &left)
		if err != nil || !bytes.Equal(got, tc.want) {
			t.Errorf("%s: got % x, %v, want % x", tc.name, got, err, tc.want)
		}
	}
}

// The change at a position is the union of the ranges over it.
func TestChangesAt(t *testing.T) {
	ranges := []trackRange{{5, 9, model.Inserted, 0}, {2, 6, model.Deleted, 0}, {7, 7, model.Deleted, 0}, {8, 12, model.Inserted, 0}, {20, 21, model.Deleted, 0}}
	cs := changes{ranges: ranges, steps: changeSteps(ranges)}
	for i := range 25 {
		var want model.Change
		for _, r := range ranges {
			if uint32(i) >= r.start && uint32(i) < r.end {
				want |= r.change
			}
		}
		if got := cs.at(i); got != want {
			t.Errorf("at(%d) = %d, want %d", i, got, want)
		}
	}
}

// inflatesTo returns a deflate stream of n zero bytes.
func inflatesTo(t *testing.T, n int64) []byte {
	t.Helper()
	var buf bytes.Buffer
	w, err := flate.NewWriter(&buf, flate.BestSpeed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.CopyN(w, zeros{}, n); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type zeros struct{}

func (zeros) Read(b []byte) (int, error) {
	clear(b)
	return len(b), nil
}

func TestStreamLimit(t *testing.T) {
	streams := map[string][]byte{"a": inflatesTo(t, 1<<20)}
	left := int64(3 << 19)
	if b, err := stream(streams, "a", true, &left); err != nil || len(b) != 1<<20 || left != 1<<19 {
		t.Fatalf("first read: %d bytes, %v, %d left", len(b), err, left)
	}
	if _, err := stream(streams, "a", true, &left); !errors.Is(err, limits.ErrTooLarge) {
		t.Fatalf("second read: %v, want ErrTooLarge", err)
	}
}

// Many records may name one stream; it is inflated once.
func TestBinStreamSize(t *testing.T) {
	bs := newBinStreams(map[string][]byte{"BinData/BIN0001.png": inflatesTo(t, 1<<20), "BinData/BIN0002.png": {1, 2, 3}})
	bs.left = 3 << 19
	for range 3 {
		if n := bs.size("BinData/BIN0001.png", true); n != 1<<20 {
			t.Fatalf("size = %d", n)
		}
	}
	if bs.left != 1<<19 {
		t.Errorf("%d bytes left, want one inflation taken off", bs.left)
	}
	if n := bs.size("BinData/BIN0002.png", true); n != 3 {
		t.Errorf("size of a stream that does not inflate = %d, want 3", n)
	}
}

// A directory entry whose size does not fit in the file, as when its sector
// chain runs in a circle, is refused before anything is read.
func TestStreamLongerThanFile(t *testing.T) {
	b, err := os.ReadFile(sampleHWP)
	if err != nil {
		t.Fatal(err)
	}
	name := make([]byte, 0, 32)
	for _, r := range "FileHeader" {
		name = append(name, byte(r), 0)
	}
	i := bytes.Index(b, name)
	if i < 0 {
		t.Fatal("no FileHeader entry")
	}
	binary.LittleEndian.PutUint32(b[i+120:], 0x7fffffff)
	if _, err := Parse(bytes.NewReader(b)); err == nil || !strings.Contains(err.Error(), "do not fit in the file") {
		t.Errorf("err = %v", err)
	}
}

// A paragraph with more than one change range does not say that the last
// deletion takes the break; the next paragraph, marked merged, does.
func TestMergedParagraph(t *testing.T) {
	merged := func(n *node) *node {
		n.data = append(n.data[:4:4], make([]byte, 20)...)
		n.data[22] = 1
		return n
	}
	two := [][3]uint32{{rangeInsert, 0, 1}, {rangeDelete, 1, 3}}
	for _, c := range []struct {
		name  string
		first *node
		next  *node
		want  []string
	}{
		{"merged", trackedPara(units("AB"), two), merged(trackedPara(units("C"), nil)), []string{"s0/p0 AC"}},
		{"range ends before the paragraph end", trackedPara(units("AB"), [][3]uint32{{rangeInsert, 0, 1}, {rangeDelete, 1, 2}}), merged(trackedPara(units("C"), nil)), []string{"s0/p0 AC"}},
		{"not merged", trackedPara(units("AB"), two), trackedPara(units("C"), nil), []string{"s0/p0 A", "s0/p1 C"}},
		{"text after the deletion", trackedPara(units("AB"), [][3]uint32{{rangeInsert, 1, 2}, {rangeDelete, 0, 1}}), merged(trackedPara(units("C"), nil)), []string{"s0/p0 B", "s0/p1 C"}},
		{"no deletion", trackedPara(units("AB"), nil), merged(trackedPara(units("C"), [][3]uint32{{rangeInsert, 0, 1}})), []string{"s0/p0 AB", "s0/p1 C"}},
	} {
		w := &walker{doc: &model.Document{}}
		w.section(0, []*node{c.first, c.next})
		var got []string
		for _, b := range w.doc.InView(model.ViewAccepted).Blocks {
			got = append(got, b.Loc+" "+b.Text)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if n := len(w.doc.InView(model.ViewOriginal).Blocks); n != 2 {
			t.Errorf("%s: %d blocks in the original view, want 2", c.name, n)
		}
	}
	box, _ := joinLines([]*node{trackedPara(units("AB"), two), merged(trackedPara(units("C"), nil))}, 0)
	if got := box.Text.Text(model.ViewAccepted); got != "AC" {
		t.Errorf("text box: %q", got)
	}
}

// Every insertion that ends at the character count takes the break, however
// many ranges the paragraph has.
func TestInsertedBreak(t *testing.T) {
	for _, c := range []struct {
		name   string
		ranges [][3]uint32
		want   []string
	}{
		{"break alone", [][3]uint32{{rangeDelete, 0, 1}, {rangeInsert, 2, 3}}, []string{"s0/p0 ABC"}},
		{"text and break", [][3]uint32{{rangeDelete, 0, 1}, {rangeInsert, 1, 3}}, []string{"s0/p0 AC"}},
		{"text only", [][3]uint32{{rangeDelete, 0, 1}, {rangeInsert, 1, 2}}, []string{"s0/p0 A", "s0/p1 C"}},
	} {
		w := &walker{doc: &model.Document{}}
		w.section(0, []*node{trackedPara(units("AB"), c.ranges), trackedPara(units("C"), nil)})
		var got []string
		for _, b := range w.doc.InView(model.ViewOriginal).Blocks {
			got = append(got, b.Loc+" "+b.Text)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
