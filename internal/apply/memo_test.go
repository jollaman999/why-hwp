package apply

import (
	"strings"
	"testing"
	"time"

	"github.com/jollaman999/why-hwp/internal/model"
)

// memoPara is a sample paragraph of one hp:t without a memo.
const memoPara = "s0/p2"

// around returns the text of the paragraph's own hp:t with [ and ] where
// new memos start and end.
func around(x string) string {
	var b strings.Builder
	for x != "" {
		switch {
		case strings.HasPrefix(x, "<hp:fieldBegin"):
			b.WriteByte('[')
			x = x[strings.Index(x, "</hp:fieldBegin>")+len("</hp:fieldBegin>"):]
		case strings.HasPrefix(x, "<hp:fieldEnd"):
			b.WriteByte(']')
			x = x[strings.Index(x, ">")+1:]
		case strings.HasPrefix(x, "<hp:deleteBegin"):
			b.WriteString("{-")
			x = x[strings.Index(x, ">")+1:]
		case strings.HasPrefix(x, "<hp:insertBegin"):
			b.WriteString("{+")
			x = x[strings.Index(x, ">")+1:]
		case strings.HasPrefix(x, "<hp:deleteEnd"), strings.HasPrefix(x, "<hp:insertEnd"):
			b.WriteByte('}')
			x = x[strings.Index(x, ">")+1:]
		case x[0] == '<':
			x = x[strings.Index(x, ">")+1:]
		default:
			n := strings.IndexByte(x, '<')
			b.WriteString(x[:n])
			x = x[n:]
		}
	}
	return b.String()
}

func TestAddMemo(t *testing.T) {
	src := readSample(t)
	const text = "이 문서는 why-hwp 시험용으로 만든 가짜 문서다. 실제 내용은 없다."
	add := func(find, memo string) Op { return Op{Op: "add_memo", Loc: memoPara, Find: find, Text: str(memo)} }
	for _, c := range []struct {
		name  string
		track bool
		ops   []Op
		want  string
	}{
		{"whole", true, []Op{add("", "a")}, "[" + text + "]"},
		{"middle", true, []Op{add("why-hwp", "a")}, "이 문서는 [why-hwp] 시험용으로 만든 가짜 문서다. 실제 내용은 없다."},
		{"start", true, []Op{add("이 문서", "a")}, "[이 문서]는 why-hwp 시험용으로 만든 가짜 문서다. 실제 내용은 없다."},
		{"end", true, []Op{add("없다.", "a")}, "이 문서는 why-hwp 시험용으로 만든 가짜 문서다. 실제 내용은 [없다.]"},
		{"adjacent", true, []Op{add("why-hwp", "a"), add("이 문서는 ", "b"), add(" 시험용", "c")}, "[이 문서는 ][why-hwp][ 시험용]으로 만든 가짜 문서다. 실제 내용은 없다."},
		{"replace inside", true, []Op{add("why-hwp 시험용", "a"), {Op: "replace", Loc: memoPara, Find: "why-hwp", With: str("도구")}},
			"이 문서는 [{-why-hwp}{+도구} 시험용]으로 만든 가짜 문서다. 실제 내용은 없다."},
		{"replace the same", true, []Op{{Op: "replace", Loc: memoPara, Find: "why-hwp", With: str("도구")}, add("why-hwp", "a")},
			"이 문서는 [{-why-hwp}{+도구}] 시험용으로 만든 가짜 문서다. 실제 내용은 없다."},
		{"replace the same untracked", false, []Op{{Op: "replace", Loc: memoPara, Find: "why-hwp", With: str("도구")}, add("why-hwp", "a")},
			"이 문서는 [도구] 시험용으로 만든 가짜 문서다. 실제 내용은 없다."},
		{"replace across the start", true, []Op{{Op: "replace", Loc: memoPara, Find: "문서는 why", With: str("X")}, add("why-hwp", "a")},
			"이 {-문서는 }[{-why}{+X}-hwp] 시험용으로 만든 가짜 문서다. 실제 내용은 없다."},
		{"set_text", true, []Op{add("", "a"), {Op: "set_text", Loc: memoPara, Text: str("새 글")}}, "[{-" + text + "}{+새 글}]"},
		{"set_text untracked", false, []Op{{Op: "set_text", Loc: memoPara, Text: str("새 글")}, add("", "a")}, "[새 글]"},
		{"set_text with a shape", true, []Op{{Op: "set_text", Loc: memoPara, Text: str("새 글"), CharShape: "s0/p0"}, add("", "a")}, "[{-" + text + "}{+새 글}]"},
	} {
		res := applyOps(t, src, c.track, c.ops...)
		x := paraXML(t, res.Data, memoPara)
		if got := around(x); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s\n%s", c.name, got, c.want, x)
		}
		n := 0
		for _, o := range c.ops {
			if o.Op == "add_memo" {
				n++
			}
		}
		if res.MemosAdded != n || res.Memos != 0 || len(parse(t, res.Data).Summary.Memos) != n+1 {
			t.Errorf("%s: %d memos added, memos %s", c.name, res.MemosAdded, memoTexts(t, res.Data))
		}
		if strings.Contains(x, "linesegarray") {
			t.Errorf("%s: line layout kept", c.name)
		}
	}
}

// The new memo has the form Hancom Office writes, and reads back with its
// author and time; it is not a tracked change.
func TestAddMemoXML(t *testing.T) {
	src := readSample(t)
	old := time.Local
	time.Local = time.FixedZone("", 9*3600)
	defer func() { time.Local = old }()
	spec := &Spec{Ops: []Op{{Op: "add_memo", Loc: memoPara, Text: str("첫 줄 <&\n\n셋째")}}}
	res, err := Apply(src, spec, Options{Author: `가 & "나"`, Date: time.Date(2026, 11, 11, 4, 56, 45, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	x := paraXML(t, res.Data, memoPara)
	for _, want := range []string{
		`type="MEMO" name="" editable="1" dirty="1" zorder="2" fieldid="623209829"><hp:parameters cnt="7" name="">`,
		`/가 &amp; "나"/\;;</hp:stringParam><hp:stringParam name="ID">memo2</hp:stringParam><hp:integerParam name="Number">2</hp:integerParam>` +
			`<hp:stringParam name="Author">가 &amp; "나"</hp:stringParam><hp:stringParam name="MemoShapeIDRef">65535</hp:stringParam>` +
			`<hp:stringParam name="CreateDateTime">2026-11-11T13:56:45Z</hp:stringParam></hp:parameters>`,
		`<hp:p id="0" paraPrIDRef="11" styleIDRef="17" pageBreak="0" columnBreak="0" merged="0"><hp:run charPrIDRef="4"><hp:t>첫 줄 &lt;&amp;</hp:t></hp:run></hp:p>`,
		`<hp:run charPrIDRef="4"/></hp:p>`,
		`</hp:t><hp:ctrl><hp:fieldEnd beginIDRef="`,
		`fieldid="623209829"/></hp:ctrl><hp:t/></hp:run>`,
	} {
		if !strings.Contains(x, want) {
			t.Errorf("XML lacks %s\n%s", want, x)
		}
	}
	doc := parse(t, res.Data)
	m := doc.Summary.Memos[0]
	if m.Loc != memoPara || m.Text != "첫 줄 <&\n\n셋째" || m.Author != `가 & "나"` || m.Date != "2026-11-11T04:56:45Z" || m.End != model.MemoEndFound {
		t.Errorf("memo = %+v", m)
	}
	if doc.Summary.TrackChanges != 0 || part(t, res.Data, headerName) != part(t, src, headerName) {
		t.Error("the memo changed the header or was tracked")
	}
	if strings.Contains(part(t, res.Data, hpfName), "memoextended") {
		t.Error("a memo without replies lists memoExtended.xml")
	}

	// Deleting it again gives the text and memos of the input.
	back := applyOps(t, res.Data, false, Op{Op: "delete_memo", Loc: memoPara})
	if texts(t, back.Data)[memoPara] != texts(t, src)[memoPara] || memoTexts(t, back.Data) != sampleMemo {
		t.Errorf("after delete_memo: %s", memoTexts(t, back.Data))
	}
}

func TestAddMemoReply(t *testing.T) {
	src := readSample(t)
	reply := func(to, memo string) Op {
		return Op{Op: "add_memo", Loc: "s0/p7", ReplyTo: to, Text: str(memo)}
	}
	res := applyOps(t, src, true, reply("가짜", "답 하나"), reply("가짜", "답 둘"))
	if got := around(paraXML(t, res.Data, "s0/p7")); got != "문서 구조를 프로그램이 읽을 수 있다 [[[(가).]]]" {
		t.Errorf("replies: %s", got)
	}
	// A reply to a reply goes to the first memo, after its other replies.
	res = applyOps(t, res.Data, true, reply("하나", "답 셋"))
	if got := memoTexts(t, res.Data); got != sampleMemo+" s0/p7=답 하나 s0/p7=답 둘 s0/p7=답 셋" {
		t.Errorf("memos %s", got)
	}
	links := part(t, res.Data, memoLinksName)
	if strings.Count(links, `parentId="1244479872"`) != 3 {
		t.Errorf("links: %s", links)
	}
	x := paraXML(t, res.Data, "s0/p7")
	for _, l := range memoLinkRe.FindAllString(links, -1) {
		if strings.Count(x, `id="`+tagAttr(l, "id")+`" type="MEMO"`) != 1 {
			t.Errorf("link to a missing memo: %s", l)
		}
	}
	if n := strings.Count(part(t, res.Data, hpfName), `<opf:item id="memoextended" href="Contents/memoExtended.xml" media-type="application/xml"/>`); n != 1 {
		t.Errorf("content.hpf lists the links %d times", n)
	}

	res = applyOps(t, res.Data, true, Op{Op: "delete_memo", Loc: "s0/p7", Find: "답 둘"})
	if links := part(t, res.Data, memoLinksName); strings.Count(links, "<he:memo ") != 2 {
		t.Errorf("links after a reply is deleted: %s", links)
	}
	if err := runErr(t, src, true, reply("가짜", "x"), Op{Op: "delete_memo", Loc: "s0/p7"}); !strings.Contains(err.Error(), "deleted by another op") {
		t.Errorf("reply to a deleted memo: %v", err)
	}
}

func TestAddMemoErrors(t *testing.T) {
	src := memoDoc(t)
	add := func(loc, find string) Op { return Op{Op: "add_memo", Loc: loc, Find: find, Text: str("x")} }
	raw := part(t, readSample(t), "Contents/section0.xml")
	const mid = `why-hwp 시험용으로`
	link := withSection(t, readSample(t), strings.Replace(raw, mid,
		`</hp:t><hp:ctrl><hp:fieldBegin id="77" type="HYPERLINK" fieldid="1"/></hp:ctrl><hp:t>why-hwp 시험용</hp:t><hp:ctrl><hp:fieldEnd beginIDRef="77" fieldid="1"/></hp:ctrl><hp:t>으로`, 1))
	for _, c := range []struct {
		src  []byte
		ops  []Op
		want string
	}{
		{src, []Op{add("s0/p2", "")}, "already has a memo"},
		{src, []Op{add("s0/p2", "why")}, `already has a memo "첫째 메모"`},
		{src, []Op{add("s0/p2", "만든")}, `already has a memo "둘째 메모"`},
		{src, []Op{add("s0/p7", "프로그램"), add("s0/p7", "그램이")}, "already gets a memo by"},
		{src, []Op{add("s0/p2", "문")}, "occurs 2 times"},
		{src, []Op{add("s0/p2", "없는 글")}, "not found"},
		{src, []Op{add("s0/p3", ""), {Op: "delete", Loc: "s0/p3"}}, "deleted"},
		{link, []Op{add("s0/p2", "만든"), {Op: "replace", Loc: "s0/p2", Find: "만든 ", With: str("")}}, "removes the text"},
		{link, []Op{add("s0/p2", "만든"), {Op: "set_text", Loc: "s0/p2", Text: str("새")}}, "replaces all text"},
		{link, []Op{add("s0/p2", "문서는 why")}, "ends inside a link"},
		{link, []Op{add("s0/p2", "시험용으로")}, "starts inside a link"},
		{src, []Op{{Op: "add_memo", Loc: "s0/p1", ReplyTo: "b", Text: str("x")}}, "holds no memo"},
	} {
		if err := runErr(t, c.src, true, c.ops...); !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.ops, err, c.want)
		}
	}
	for spec, want := range map[string]string{
		`{"op":"add_memo","loc":"s0/p7","text":" \n"}`:                         "text is required",
		`{"op":"add_memo","text":"x"}`:                                         "loc is required",
		`{"op":"add_memo","loc":"s0/p7","text":"x","find":"a","reply_to":"b"}`: "not both",
		`{"op":"add_memo","loc":"s0/p7","text":"\u0001"}`:                      "",
		`{"op":"set_text","loc":"s0/p7","text":"x","reply_to":"b"}`:            "only for add_memo",
	} {
		if _, err := ParseSpec(strings.NewReader(`{"ops":[` + spec + `]}`)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", spec, err, want)
		}
	}
	if _, err := Apply(src, &Spec{Ops: []Op{add("s0/p7", "프로그램")}}, Options{Date: time.Now()}); err == nil || !strings.Contains(err.Error(), "author is required") {
		t.Errorf("no author: %v", err)
	}

	// The field ends stay nested when the text takes a whole link in.
	for find, want := range map[string]string{
		"why-hwp 시험용":     "이 문서는 [[why-hwp 시험용]]으로",
		"문서는 why-hwp 시험용": "이 [문서는 [why-hwp 시험용]]으로",
		"why-hwp 시험용으로":   "이 문서는 [[why-hwp 시험용]으로]",
		"시험":              "이 문서는 [why-hwp [시험]용]으로",
	} {
		res := applyOps(t, link, true, add("s0/p2", find))
		x := strings.Replace(paraXML(t, res.Data, "s0/p2"), `type="HYPERLINK" fieldid="1"/>`, `></hp:fieldBegin>`, 1)
		if got := around(x); !strings.HasPrefix(got, want) {
			t.Errorf("%s: %s\nwant %s", find, got, want)
		}
	}
	// A cell of one paragraph takes the memo by the loc of the cell.
	res := applyOps(t, src, true, add("s0/p4/t0/r1/c2", ""))
	if got := memoTexts(t, res.Data); !strings.Contains(got, "s0/p4/t0/r1/c2/p0=x") {
		t.Errorf("memo in a cell: %s", got)
	}
}
