package apply

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/jollaman999/why-hwp/internal/extract"
	"github.com/jollaman999/why-hwp/internal/model"
)

// Parts of the test documents.
const testParaOpen = `<hp:p id="0" paraPrIDRef="0" styleIDRef="0" pageBreak="0" columnBreak="0" merged="0">`

func xp(body ...string) string {
	return testParaOpen + `<hp:run charPrIDRef="0">` + strings.Join(body, "") + `</hp:run></hp:p>`
}

func xt(s string) string { return `<hp:t>` + s + `</hp:t>` }

func xlist(paras ...string) string {
	return `<hp:subList>` + strings.Join(paras, "") + `</hp:subList>`
}

func xbox(paras ...string) string {
	return `<hp:rect id="900"><hp:drawText>` + xlist(paras...) + `</hp:drawText></hp:rect>`
}

func xtable(paras ...string) string {
	return `<hp:tbl id="901" rowCnt="1" colCnt="1"><hp:tr><hp:tc>` + xlist(paras...) + `<hp:cellAddr colAddr="0" rowAddr="0"/></hp:tc></hp:tr></hp:tbl>`
}

func xmemo(id, body, on string) string {
	return `<hp:ctrl><hp:fieldBegin id="` + id + `" type="MEMO" name="">` + xlist(xp(xt(body))) + `</hp:fieldBegin></hp:ctrl>` + xt(on) +
		`<hp:ctrl><hp:fieldEnd beginIDRef="` + id + `"/></hp:ctrl>`
}

func xproof(id, on string) string {
	return `<hp:ctrl><hp:fieldBegin id="` + id + `" type="PROOFREADING_MARKS_ATTACH" name=""><hp:parameters cnt="1" name=""><hp:stringParam name="Command">$RevisionAttach;</hp:stringParam></hp:parameters></hp:fieldBegin></hp:ctrl>` +
		xt(on) + `<hp:ctrl><hp:fieldEnd beginIDRef="` + id + `"/></hp:ctrl>`
}

func xnote(paras ...string) string {
	return `<hp:ctrl><hp:footNote number="1">` + xlist(paras...) + `</hp:footNote></hp:ctrl>`
}

// withParas adds paragraphs to the end of the sample, the first at s0/p10.
func withParas(t *testing.T, paras ...string) []byte {
	t.Helper()
	src := readSample(t)
	raw := part(t, src, "Contents/section0.xml")
	i := strings.LastIndex(raw, "</hs:sec>")
	return withSection(t, src, raw[:i]+strings.Join(paras, "")+raw[i:])
}

// rejected returns the text of every block once 'changes -reject' settled
// all changes of data.
func rejected(t *testing.T, data []byte) map[string]string {
	t.Helper()
	res, err := extract.Changes(data, extract.ChangeOptions{Action: extract.RejectChanges})
	if err != nil {
		t.Fatal(err)
	}
	return texts(t, res.Data)
}

func sameTexts(t *testing.T, what string, got, want map[string]string) {
	t.Helper()
	for loc := range want {
		if g, ok := got[loc]; !ok || g != want[loc] {
			t.Errorf("%s: %s = %q (listed %v), want %q", what, loc, g, ok, want[loc])
		}
	}
	for loc := range got {
		if _, ok := want[loc]; !ok {
			t.Errorf("%s: unexpected %s %q", what, loc, got[loc])
		}
	}
}

// Each op on a text-box paragraph gives the text it says, tracked or not.
// Tracked, the original view and a rejected copy have the text of the input.
func TestTextBoxOps(t *testing.T) {
	src := withParas(t,
		xp(xbox(xp(xt("가 첫째")), xp(xt("나 둘째")), xp(xt("다 셋째"))), xt("닻")),
		xp(xtable(xp(xt("칸")), xp(xbox(xp(xt("칸 상자")), xp(xt("칸 상자 끝"))))), `<hp:t/>`),
		xp(xtable(xp(xbox(xp(xt("홑칸 상자"))), xt("홑칸"))), `<hp:t/>`),
	)
	const box, cell = "s0/p10#box", "s0/p11/t0/r0/c0/p1#box"
	before := texts(t, src)
	if before[box] != "가 첫째\n나 둘째\n다 셋째" || before[cell] != "칸 상자\n칸 상자 끝" || before["s0/p12/t0/r0/c0#box"] != "홑칸 상자" {
		t.Fatalf("input: %q", before)
	}
	para := func(s ...string) (ps []NewPara) {
		for _, x := range s {
			ps = append(ps, NewPara{Text: x})
		}
		return
	}
	for _, c := range []struct {
		name string
		ops  []Op
		loc  string
		want string
	}{
		{"set_text", []Op{{Op: "set_text", Loc: box + "/p1", Text: str("새 글")}}, box, "가 첫째\n새 글\n다 셋째"},
		{"set_text empty", []Op{{Op: "set_text", Loc: box + "/p1", Text: str("")}}, box, "가 첫째\n\n다 셋째"},
		{"set_text char_shape", []Op{{Op: "set_text", Loc: box + "/p0", Text: str("새 글"), CharShape: "s0/p0"}}, box, "새 글\n나 둘째\n다 셋째"},
		{"replace", []Op{{Op: "replace", Loc: box + "/p2", Find: "셋", With: str("세")}}, box, "가 첫째\n나 둘째\n다 세째"},
		{"replace in all", []Op{{Op: "replace", Loc: box, Find: "나 둘", With: str("나 두")}}, box, "가 첫째\n나 두째\n다 셋째"},
		{"replace all", []Op{{Op: "replace", Loc: box, Find: "째", With: str("번"), All: true}}, box, "가 첫번\n나 둘번\n다 셋번"},
		{"insert_after", []Op{{Op: "insert_after", Loc: box + "/p0", Paras: para("ㄱ", "ㄴ")}}, box, "가 첫째\nㄱ\nㄴ\n나 둘째\n다 셋째"},
		{"insert_after last", []Op{{Op: "insert_after", Loc: box + "/p2", Paras: para("ㄱ", "ㄴ")}}, box, "가 첫째\n나 둘째\n다 셋째\nㄱ\nㄴ"},
		{"insert_before", []Op{{Op: "insert_before", Loc: box + "/p0", Paras: para("ㄱ")}}, box, "ㄱ\n가 첫째\n나 둘째\n다 셋째"},
		{"delete first", []Op{{Op: "delete", Loc: box + "/p0"}}, box, "나 둘째\n다 셋째"},
		{"delete last", []Op{{Op: "delete", Loc: box + "/p2"}}, box, "가 첫째\n나 둘째"},
		{"insert_after and delete last", []Op{
			{Op: "insert_after", Loc: box + "/p1", Paras: para("ㄱ", "ㄴ")},
			{Op: "delete", Loc: box + "/p2"},
			{Op: "insert_after", Loc: box + "/p2", Paras: para("ㄷ")},
		}, box, "가 첫째\n나 둘째\nㄱ\nㄴ\nㄷ"},
		{"several", []Op{
			{Op: "delete", Loc: box + "/p1"},
			{Op: "insert_before", Loc: box + "/p1", Paras: para("ㄱ")},
			{Op: "set_text", Loc: box + "/p2", Text: str("끝")},
			{Op: "replace", Loc: box, Find: "첫", With: str("맨 첫")},
		}, box, "가 맨 첫째\nㄱ\n끝"},
		{"in a cell", []Op{{Op: "replace", Loc: cell + "/p0", Find: "상자", With: str("네모")}}, cell, "칸 네모\n칸 상자 끝"},
		{"only paragraph", []Op{{Op: "set_text", Loc: "s0/p12/t0/r0/c0#box", Text: str("바뀜")}}, "s0/p12/t0/r0/c0#box", "바뀜"},
		{"cell by paragraph", []Op{{Op: "insert_after", Loc: "s0/p12/t0/r0/c0/p0#box/p0", Paras: para("더")}}, "s0/p12/t0/r0/c0#box", "홑칸 상자\n더"},
		{"with its anchor", []Op{
			{Op: "replace", Loc: "s0/p10", Find: "닻", With: str("닻")},
			{Op: "set_text", Loc: box + "/p0", Text: str("새")},
		}, box, "새\n나 둘째\n다 셋째"},
	} {
		want := map[string]string{}
		for k, v := range before {
			want[k] = v
		}
		want[c.loc] = c.want
		sameTexts(t, c.name+" untracked", texts(t, applyOps(t, src, false, c.ops...).Data), want)
		res := applyOps(t, src, true, c.ops...)
		sameTexts(t, c.name+" accepted", viewTexts(t, res.Data, model.ViewAccepted), want)
		sameTexts(t, c.name+" original", viewTexts(t, res.Data, model.ViewOriginal), before)
		sameTexts(t, c.name+" rejected", rejected(t, res.Data), before)
	}
}

// Changing a paragraph that holds an inner text box, or the ones around it,
// leaves that box and its text.
func TestTextBoxInner(t *testing.T) {
	inner := xbox(xp(xt("속")), xp())
	src := withParas(t, xp(xbox(xp(xt("가")), xp(xt("앞"), inner, xt("뒤")), xp(xt("끝"))), xt("닻")))
	const box = "s0/p10#box"
	before := texts(t, src)
	if before[box] != "가\n속\n\n앞뒤\n끝" {
		t.Fatalf("input: %q", before[box])
	}
	x := []NewPara{{Text: "새"}}
	for _, c := range []struct {
		ops  []Op
		want string
	}{
		{[]Op{{Op: "set_text", Loc: box + "/p3", Text: str("새")}}, "가\n속\n\n새\n끝"},
		{[]Op{{Op: "set_text", Loc: box + "/p3", Text: str("")}}, "가\n속\n\n\n끝"},
		{[]Op{{Op: "replace", Loc: box + "/p3", Find: "앞뒤", With: str("새")}}, "가\n속\n\n새\n끝"},
		{[]Op{{Op: "set_text", Loc: box + "/p1", Text: str("새")}}, "가\n새\n\n앞뒤\n끝"},
		{[]Op{{Op: "set_text", Loc: box + "/p2", Text: str("새")}}, "가\n속\n새\n앞뒤\n끝"},
		{[]Op{{Op: "delete", Loc: box + "/p1"}}, "가\n\n앞뒤\n끝"},
		{[]Op{{Op: "delete", Loc: box + "/p2"}}, "가\n속\n앞뒤\n끝"},
		{[]Op{{Op: "delete", Loc: box + "/p0"}}, "속\n\n앞뒤\n끝"},
		{[]Op{{Op: "delete", Loc: box + "/p4"}}, "가\n속\n\n앞뒤"},
		{[]Op{{Op: "insert_after", Loc: box + "/p2", Paras: x}}, "가\n속\n\n새\n앞뒤\n끝"},
		{[]Op{{Op: "insert_before", Loc: box + "/p3", Paras: x}}, "가\n새\n속\n\n앞뒤\n끝"},
		{[]Op{{Op: "insert_after", Loc: box + "/p3", Paras: x}}, "가\n속\n\n앞뒤\n새\n끝"},
		{[]Op{{Op: "set_text", Loc: "s0/p10", Text: str("닻")}}, before[box]},
	} {
		name := fmt.Sprintf("%s %s", c.ops[0].Op, c.ops[0].Loc)
		want := map[string]string{}
		for k, v := range before {
			want[k] = v
		}
		want[box] = c.want
		res := applyOps(t, src, false, c.ops...)
		sameTexts(t, name+" untracked", texts(t, res.Data), want)
		if strings.HasSuffix(c.ops[0].Loc, "/p3") && !strings.Contains(part(t, res.Data, "Contents/section0.xml"), inner) {
			t.Errorf("%s changes the inner text box", name)
		}
		res = applyOps(t, src, true, c.ops...)
		sameTexts(t, name+" accepted", viewTexts(t, res.Data, model.ViewAccepted), want)
		sameTexts(t, name+" original", viewTexts(t, res.Data, model.ViewOriginal), before)
		sameTexts(t, name+" rejected", rejected(t, res.Data), before)
	}
}

// Numbers count the paragraphs as stored, as other locs do: one a tracked
// change deletes keeps its number.
func TestTextBoxNumbersStored(t *testing.T) {
	src := withParas(t, xp(xbox(xp(xt("가")), xp(xt("나")), xp(xt("다"))), xt("닻")))
	del := applyOps(t, src, true, Op{Op: "delete", Loc: "s0/p10#box/p0"})
	if got := viewTexts(t, del.Data, model.ViewMarkup)["s0/p10#box"]; got != "[-가\n-]나\n다" {
		t.Fatalf("markup = %q", got)
	}
	res := applyOps(t, del.Data, true, Op{Op: "set_text", Loc: "s0/p10#box/p1", Text: str("새")})
	if got := texts(t, res.Data)["s0/p10#box"]; got != "새\n다" {
		t.Errorf("accepted = %q", got)
	}
}

// An edit touches the bytes of its paragraph only, and drops the cached line
// layout of that paragraph and no other.
func TestTextBoxBytes(t *testing.T) {
	ls := `<hp:linesegarray><hp:lineseg textpos="0"/></hp:linesegarray>`
	withLS := func(p string) string { return strings.TrimSuffix(p, "</hp:p>") + ls + "</hp:p>" }
	a, b, c := withLS(xp(xt("가"))), withLS(xp(xt("나"))), withLS(xp(xt("다")))
	src := withParas(t, withLS(xp(xbox(a, b, c), xt("닻"))))
	res := applyOps(t, src, false, Op{Op: "set_text", Loc: "s0/p10#box/p1", Text: str("새")})
	want := strings.Replace(part(t, src, "Contents/section0.xml"), b, xp(xt("새")), 1)
	if got := part(t, res.Data, "Contents/section0.xml"); got != want {
		t.Errorf("section:\n%s\nwant\n%s", got, want)
	}
}

func TestTextBoxErrors(t *testing.T) {
	src := withParas(t,
		xp(xbox(xp(xt("같은 글")), xp(xt("같은 말<hp:lineBreak/>둘째 줄"))), xt("닻")), // p10
		xp(xt("상자 없음")), // p11
		xp(xbox(xp(xmemo("71", "메모 글", "메모 자리")), xp(xtable(xp(xt("칸 글"))), xt("표 문단")), xp(xt("앞"), xbox(xp(xt("속"))), xt("뒤")))), // p12
		xp(xbox(testParaOpen+`<hp:run charPrIDRef="0"/></hp:p>`), `<hp:t/>`),                                                       // p13
		xp(xbox(xp(xt("하나"))), `<hp:t/>`),             // p14
		xp(xtable(xp(xt("ㄱ"))+xp(xbox(xp(xt("ㄴ")))))), // p15
		xp(xbox(xp(xt("겉"), xp(xt("안")))), xt("닻")),   // p16, malformed
		xp(xbox(xp(xt("가"))+xt("떠돎")), xt("닻")),       // p17, the same
	)
	for loc, want := range map[string]string{
		"s0/p12#box": "메모 자리\n표 문단\n속\n앞뒤", "s0/p16#box": "겉안\n", "s0/p17#box": "가\n떠돎",
	} {
		if got := texts(t, src)[loc]; got != want {
			t.Fatalf("%s = %q, want %q", loc, got, want)
		}
	}
	set := func(loc string) []Op { return []Op{{Op: "set_text", Loc: loc, Text: str("x")}} }
	ins := []NewPara{{Text: "x"}}
	for _, c := range []struct {
		ops  []Op
		want string
	}{
		{set("s0/p10#box"), `s0/p10#box has 2 paragraphs; address one as s0/p10#box/pN: p0 "같은 글", p1 "같은 말\n둘째 줄"`},
		{[]Op{{Op: "insert_after", Loc: "s0/p10#box", Paras: ins}}, "has 2 paragraphs"},
		{[]Op{{Op: "insert_before", Loc: "s0/p10#box", Paras: ins}}, "has 2 paragraphs"},
		{[]Op{{Op: "delete", Loc: "s0/p10#box"}}, "has 2 paragraphs"},
		{set("s0/p10#box/p2"), "the text boxes have 2 paragraphs"},
		{set("s0/p10#box/p99999999999999999999"), "the text boxes have 2 paragraphs"},
		{set("s0/p10#box/x"), "bad loc"},
		{set("s0/p10#box#box"), "bad loc"},
		{set("s0/p99#box/p0"), "not found"},
		{set("s0/p11#box/p0"), "no text box with text"},
		{set("s0/p13#box/p0"), "no text box with text"},
		{set("s0/p15/t0/r0/c0#box/p0"), "address the text boxes of one as s0/p15/t0/r0/c0/pN#box"},
		{[]Op{{Op: "replace", Loc: "s0/p10#box", Find: "같은", With: str("x")}}, "occurs 2 times (in s0/p10#box/p0, s0/p10#box/p1)"},
		{[]Op{{Op: "replace", Loc: "s0/p10#box", Find: "글\n같은", With: str("x")}}, "not found in any one paragraph"},
		{[]Op{{Op: "replace", Loc: "s0/p10", Find: "같은 글", With: str("x")}}, `not found in "닻"`},
		{set("s0/p12#box/p4"), "the text boxes have 4 paragraphs"},
		{set("s0/p16#box/p0"), "is a paragraph inside another"},
		{set("s0/p16#box/p1"), "shares its line"},
		{set("s0/p17#box/p1"), "is text outside any paragraph"},
		{[]Op{{Op: "replace", Loc: "s0/p16#box", Find: "안", With: str("x")}}, "occurs in s0/p16#box/p0, which is a paragraph inside another"},
		{[]Op{{Op: "replace", Loc: "s0/p12#box", Find: "메모 글", With: str("x")}}, "not found in any one paragraph"},
		{set("s0/p12#box/p1/t0/r0/c0"), "in a table in a text box"},
		{[]Op{{Op: "insert_row", Loc: "s0/p12#box/p1/t0/r0", Count: 1}}, "cannot add table rows"},
		{[]Op{{Op: "delete", Loc: "s0/p12#box/p3"}}, "holds a text box"},
		{[]Op{{Op: "delete", Loc: "s0/p12#box/p1"}}, "holds a table"},
		{[]Op{{Op: "delete_memo", Loc: "s0/p12#box/p0"}}, "cannot delete memos"},
		{[]Op{{Op: "add_memo", Loc: "s0/p14#box", Text: str("x")}}, "cannot add memos"},
		{[]Op{{Op: "image", Loc: "s0/p14#box", Src: "figure.png", WidthMM: 10}}, "cannot add pictures"},
		{[]Op{{Op: "image", After: "s0/p14#box/p0", Src: "figure.png", WidthMM: 10}}, "cannot add pictures"},
		{[]Op{{Op: "proof_mark", Loc: "s0/p14#box", Mark: "space", Find: "하"}}, "cannot add proofreading marks"},
		{append(set("s0/p14#box/p0"), Op{Op: "delete", Loc: "s0/p14"}), "another op changes s0/p14#box/p0"},
		{append([]Op{{Op: "delete", Loc: "s0/p14"}}, set("s0/p14#box/p0")...), "another op deletes s0/p14"},
		{[]Op{{Op: "delete", Loc: "s0/p14"}, {Op: "replace", Loc: "s0/p14#box", Find: "하", With: str("x")}}, "another op deletes s0/p14"},
		{append(set("s0/p14#box/p0"), Op{Op: "replace", Loc: "s0/p14#box", Find: "하", With: str("x")}), "already changed by set_text"},
	} {
		for _, track := range []bool{false, true} {
			if err := runErr(t, src, track, c.ops...); !strings.Contains(err.Error(), c.want) {
				t.Errorf("track=%v %+v:\n got %v\nwant %s", track, c.ops, err, c.want)
			}
		}
	}
	if err := runErr(t, src, false, Op{Op: "delete", Loc: "s0/p14#box"}); !strings.Contains(err.Error(), "only paragraph of its text box") {
		t.Errorf("only paragraph: %v", err)
	}
}

// Deleted marks: those of the body, of text boxes and tables in them, of
// notes and of memos. An id used again in a box is another mark.
// Marks with the same id, one after another, each keep their own end.
func TestDeleteProofSameID(t *testing.T) {
	src := withParas(t, xp(xproof("7", "가")), xp(xproof("7", "나")))
	for _, track := range []bool{false, true} {
		res := applyOps(t, src, track, Op{Op: "delete_proof_mark", All: true})
		if sec := part(t, res.Data, "Contents/section0.xml"); strings.Contains(sec, `beginIDRef="7"`) || strings.Contains(sec, "PROOFREADING") {
			t.Errorf("track=%v: all: marks left", track)
		}
		res = applyOps(t, src, track, Op{Op: "delete_proof_mark", Loc: "s0/p10"})
		if x := paraXML(t, res.Data, "s0/p10"); strings.Contains(x, "field") {
			t.Errorf("track=%v: s0/p10: %s", track, x)
		}
		if got, want := paraXML(t, res.Data, "s0/p11"), paraXML(t, src, "s0/p11"); got != want {
			t.Errorf("track=%v: s0/p11: %s, want %s", track, got, want)
		}
	}
}

func TestDeleteProofEverywhere(t *testing.T) {
	src := withParas(t,
		xp(xproof("81", "본문"), xbox(xp(xproof("81", "상자"), xt(" 글")), xp(xtable(xp(xproof("82", "표")))))),
		xp(xnote(xp(xproof("83", "각주"))), xmemo("90", "메모", "자리"), xt("글")),
		xp(strings.Replace(xmemo("91", "x", "자리"), xt("x"), xproof("84", "메모 안"), 1)),
	)
	before := texts(t, src)
	count := func(data []byte) (n int) {
		for _, k := range parse(t, data).ProofCounts {
			n += k
		}
		return
	}
	if n := count(src); n != 5 {
		t.Fatalf("input has %d marks", n)
	}
	for _, track := range []bool{false, true} {
		res := applyOps(t, src, track, Op{Op: "delete_proof_mark", All: true})
		if res.ProofDeleted != 5 || count(res.Data) != 0 || strings.Contains(part(t, res.Data, "Contents/section0.xml"), `beginIDRef="8`) {
			t.Errorf("all: %d deleted, %d left", res.ProofDeleted, count(res.Data))
		}
		sameTexts(t, "all", texts(t, res.Data), before)

		res = applyOps(t, src, track, Op{Op: "delete_proof_mark", Loc: "s0/p10#box/p0"})
		if sec := part(t, res.Data, "Contents/section0.xml"); res.ProofDeleted != 1 || strings.Count(sec, `id="81"`) != 1 || strings.Count(sec, `beginIDRef="81"`) != 1 {
			t.Errorf("one: %d deleted", res.ProofDeleted)
		}
		if got := proofList(t, res.Data); got != "s0/p10 join 본문>|s0/p10#box join 표>|s0/p11 join 각주>|s0/p12 join 메모 안>" {
			t.Errorf("marks after deleting the one in the box: %s", got)
		}

		// The loc info lists takes in the table in the box and not the body.
		res = applyOps(t, src, track, Op{Op: "delete_proof_mark", Loc: "s0/p10#box", All: true})
		if got := proofList(t, res.Data); got != "s0/p10 join 본문>|s0/p11 join 각주>|s0/p12 join 메모 안>" {
			t.Errorf("marks after deleting those in the box: %s", got)
		}
		if err := runErr(t, src, track, Op{Op: "delete_proof_mark", Loc: "s0/p11"}); !strings.Contains(err.Error(), "in its notes") {
			t.Errorf("mark in a note: %v", err)
		}
	}
	// The objects that hold the marks go in the same spec.
	for _, ops := range [][]Op{
		{{Op: "delete_proof_mark", All: true}, {Op: "delete_memo", Loc: "s0/p12"}, {Op: "delete", Loc: "s0/p10"}},
		{{Op: "delete", Loc: "s0/p10"}, {Op: "delete_memo", Loc: "s0/p12"}, {Op: "delete_proof_mark", All: true}},
	} {
		if res := applyOps(t, src, false, ops...); count(res.Data) != 0 {
			t.Errorf("%d marks left", count(res.Data))
		}
	}
}

// randomBox writes the content of a text-box paragraph with objects nested
// up to depth, every text a different one.
type randomBox struct {
	r *rand.Rand
	n int
}

func (g *randomBox) para(depth int) string {
	var b strings.Builder
	for range g.r.Intn(4) {
		g.n++
		word := fmt.Sprintf("w%d.", g.n)
		kind := g.r.Intn(12)
		if depth == 0 {
			kind %= 5
		}
		switch kind {
		case 0, 1:
			b.WriteString(xt(word))
		case 2:
			b.WriteString(xt(word + "<hp:lineBreak/>" + word))
		case 3:
			b.WriteString(`<hp:t/>`)
		case 4:
			b.WriteString(`<hp:t><hp:insertEnd Id="999" TcId="1" paraend="0"/></hp:t>`)
		case 5, 6:
			b.WriteString(xbox(g.paras(depth - 1)...))
		case 7:
			b.WriteString(xnote(g.paras(depth - 1)...))
		case 8:
			b.WriteString(xtable(g.paras(depth - 1)...))
		case 9:
			b.WriteString(xmemo(fmt.Sprint(5000+g.n), word, "on"+word))
		case 10:
			b.WriteString(`<hp:pic><hp:caption>` + xlist(g.paras(depth-1)...) + `</hp:caption></hp:pic>`)
		case 11:
			part := []string{"header", "footer", "endNote", "hiddenComment"}[g.r.Intn(4)]
			b.WriteString(`<hp:ctrl><hp:` + part + `>` + xlist(g.paras(depth-1)...) + `</hp:` + part + `></hp:ctrl>`)
		}
	}
	return xp(b.String())
}

func (g *randomBox) paras(depth int) []string {
	var out []string
	for range 1 + g.r.Intn(3) {
		out = append(out, g.para(depth))
	}
	return out
}

// Whatever a text box holds, apply numbers its paragraphs as the reader
// prints them, and an edit of one changes its line and nothing else.
func TestTextBoxNumbersMatchReader(t *testing.T) {
	edits, printed := 0, 0
	for seed := range int64(50) {
		g := &randomBox{r: rand.New(rand.NewSource(seed))}
		src := withParas(t, xp(xbox(g.paras(3)...), xt("닻"), `<hp:container>`+xbox(g.paras(1)...)+xbox(g.paras(1)...)+`</hp:container>`))
		text, ok := texts(t, src)["s0/p10#box"]
		s, err := indexSection(0, "", []byte(part(t, src, "Contents/section0.xml")))
		if err != nil {
			t.Fatal(err)
		}
		box := s.byLoc["s0/p10"].box
		if !ok {
			if len(box) > 0 {
				t.Errorf("seed %d: %d paragraphs in a box the reader does not print", seed, len(box))
			}
			continue
		}
		printed++
		// The reader's lines, with the forced breaks taken back out.
		breaks := 0
		for _, p := range box {
			breaks += strings.Count(p.inputText(), "\n")
		}
		if got := strings.Count(text, "\n") + 1 - breaks; got != len(box) {
			t.Fatalf("seed %d: reader has %d paragraphs, index %d\n%q", seed, got, len(box), text)
		}
		at := 0
		for i, p := range box {
			if p.why != "" {
				t.Fatalf("seed %d: p%d is %s", seed, i, p.why)
			}
			own := p.inputText()
			if !strings.HasPrefix(text[at:], own) {
				t.Fatalf("seed %d: p%d is %q, reader has %q", seed, i, own, text[at:])
			}
			after := text[at+len(own):]
			if after != "" && after[0] != '\n' {
				t.Fatalf("seed %d: p%d %q is not a whole line of %q", seed, i, own, text)
			}
			if own != "" {
				edits++
				res := applyOps(t, src, seed%2 == 0, Op{Op: "replace", Loc: fmt.Sprintf("s0/p10#box/p%d", i), Find: own, With: str("새 글")})
				if got, want := texts(t, res.Data)["s0/p10#box"], text[:at]+"새 글"+after; got != want {
					t.Errorf("seed %d: p%d: %q, want %q", seed, i, got, want)
				}
			}
			at += len(own) + 1
		}
	}
	if edits < 150 || printed < 40 {
		t.Errorf("%d edits, %d boxes: the documents test too little", edits, printed)
	}
}

// Text nested past the limit of the XML reader is an error, not a crash.
func TestTextBoxDepth(t *testing.T) {
	x := xt("끝")
	for range 400 {
		x = xbox(xp(x))
	}
	raw := `<hs:sec xmlns:hs="s" xmlns:hp="` + nsParagraph + `" xmlns:hc="` + nsCore + `">` + xp(x) + `</hs:sec>`
	if _, err := indexSection(0, "", []byte(raw)); err == nil || !strings.Contains(err.Error(), "nested deeper") {
		t.Errorf("error %v", err)
	}
}

// Both spellings of the hyphen element are found as "-", and one that is not
// replaced keeps its spelling.
func TestHyphen(t *testing.T) {
	src := withParas(t,
		xp(xt("가<hp:hypen/>나 다<hp:hyphen/>라 마<hp:hypen/>바")),
		xp(xbox(xp(xt("<hp:hypen/>"))), xt("닻")),
		xp(xmemo("71", "사<hp:hypen/>아", "자리")),
	)
	before := texts(t, src)
	if before["s0/p10"] != "가-나 다-라 마-바" || before["s0/p11#box"] != "-" {
		t.Fatalf("input: %q", before)
	}
	for _, track := range []bool{false, true} {
		res := applyOps(t, src, track,
			Op{Op: "replace", Loc: "s0/p10", Find: "가-나", With: str("새")},
			Op{Op: "set_text", Loc: "s0/p11#box/p0", Text: str("글")},
			Op{Op: "delete_memo", Loc: "s0/p12", Find: "사-아"})
		got := texts(t, res.Data)
		if got["s0/p10"] != "새 다-라 마-바" || got["s0/p11#box"] != "글" || res.Memos != 1 {
			t.Errorf("track=%v: %q, %q, %d memos deleted", track, got["s0/p10"], got["s0/p11#box"], res.Memos)
		}
		if sec := part(t, res.Data, "Contents/section0.xml"); !strings.Contains(sec, " 다<hp:hyphen/>라 마<hp:hypen/>바") {
			t.Errorf("track=%v: the other hyphens changed", track)
		}
		if track {
			sameTexts(t, "rejected", rejected(t, res.Data), before)
		}
	}
}
