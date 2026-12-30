package apply

import (
	"regexp"
	"strings"
	"testing"

	"github.com/jollaman999/why-hwp/internal/model"
)

func proofList(t *testing.T, data []byte) string {
	t.Helper()
	var got []string
	for _, m := range parse(t, data).Summary.ProofMarks {
		got = append(got, m.Loc+" "+m.Kind+" "+m.Text+">"+m.Insert)
	}
	return strings.Join(got, "|")
}

func mark(kind, find, text string) Op {
	o := Op{Op: "proof_mark", Loc: "s0/p2", Mark: kind, Find: find}
	if text != "" {
		o.Text = &text
	}
	return o
}

// The fields are written as documents saved by Hancom Office 2020 hold
// them; only the ids differ.
func TestProofMarkXML(t *testing.T) {
	src := readSample(t)
	res := applyOps(t, src, true, mark("space", "이 문서는", ""), mark("join", "용으로 만", ""))
	x := regexp.MustCompile(`(id|beginIDRef)="\d+"`).ReplaceAllString(paraXML(t, res.Data, "s0/p2"), `$1="N"`)
	for _, want := range []string{
		`<hp:t>이 문서는</hp:t><hp:ctrl><hp:fieldBegin id="N" type="PROOFREADING_MARKS_SIGN" name="" editable="0" dirty="0" zorder="-1" fieldid="N">` +
			`<hp:parameters cnt="2" name=""><hp:integerParam name="Prop">0</hp:integerParam><hp:stringParam name="Command">$RevisionSign;1;</hp:stringParam></hp:parameters>` +
			`</hp:fieldBegin></hp:ctrl><hp:ctrl><hp:fieldEnd beginIDRef="N" fieldid="N"/></hp:ctrl><hp:t> why-hwp 시험</hp:t>`,
		`type="PROOFREADING_MARKS_ATTACH" name="" editable="0" dirty="1" zorder="`,
		`<hp:stringParam name="Command">$RevisionAttach;</hp:stringParam></hp:parameters></hp:fieldBegin></hp:ctrl><hp:t>용으로 만</hp:t><hp:ctrl><hp:fieldEnd beginIDRef="N" fieldid="N"/></hp:ctrl><hp:t>든 가짜`,
	} {
		if !strings.Contains(x, want) {
			t.Errorf("XML\n%s\nwant part\n%s", x, want)
		}
	}
	x = paraXML(t, res.Data, "s0/p2")
	if strings.Count(x, `fieldid="628320615"`) != 2 || strings.Count(x, `fieldid="623192673"`) != 2 {
		t.Errorf("field ids: %s", x)
	}
	if strings.Contains(x, "linesegarray") {
		t.Error("the line layout cache is left")
	}
	if res.ProofAdded != 2 || res.Inserted != 0 || res.Deleted != 0 || strings.Contains(part(t, res.Data, headerName), "trackChange ") {
		t.Errorf("result %+v", res)
	}
}

func TestProofMark(t *testing.T) {
	src := readSample(t)
	before := texts(t, src)["s0/p2"]
	for _, track := range []bool{true, false} {
		res := applyOps(t, src, track,
			mark("space", "이 문서는", ""), mark("replace", "가짜", `모의: a<b?`), mark("insert", "문서다.", "(참고)"),
			mark("delete", "실제 ", ""), mark("punct", "없다", ","),
			Op{Op: "replace", Loc: "s0/p2", Find: "가짜 문서", With: str("시험 문서")})
		if got, want := texts(t, res.Data)["s0/p2"], strings.Replace(before, "가짜 문서", "시험 문서", 1); got != want {
			t.Errorf("track=%v text %q, want %q", track, got, want)
		}
		want := "s0/p2 space >|s0/p2 replace >모의: a<b?|s0/p2 insert >(참고)|s0/p2 delete 실제 >|s0/p2 punct >,"
		if got := proofList(t, res.Data); got != want {
			t.Errorf("track=%v marks\n%s\nwant\n%s", track, got, want)
		}
		if track && viewTexts(t, res.Data, model.ViewOriginal)["s0/p2"] != before {
			t.Errorf("original view %q", viewTexts(t, res.Data, model.ViewOriginal)["s0/p2"])
		}

		// Deleting the marks leaves the text.
		one := applyOps(t, res.Data, track, Op{Op: "delete_proof_mark", Loc: "s0/p2", Mark: "insert"})
		if got := proofList(t, one.Data); strings.Contains(got, "insert") || strings.Count(got, "|") != 3 || one.ProofDeleted != 1 {
			t.Errorf("after deleting one: %s", got)
		}
		all := applyOps(t, res.Data, false, Op{Op: "delete_proof_mark", All: true})
		if got := proofList(t, all.Data); got != "" || all.ProofDeleted != 5 {
			t.Errorf("after deleting all (%d): %s", all.ProofDeleted, got)
		}
		if x := paraXML(t, all.Data, "s0/p2"); strings.Contains(x, "field") {
			t.Errorf("fields left: %s", x)
		}
		if got := texts(t, all.Data)["s0/p2"]; got != texts(t, res.Data)["s0/p2"] {
			t.Errorf("text after deleting all: %q", got)
		}
	}

	res := applyOps(t, src, true, Op{Op: "proof_mark", Loc: "s0/p2", Mark: "space", Find: "문서", All: true})
	if res.ProofAdded != 2 {
		t.Errorf("all: %d marks", res.ProofAdded)
	}
	// The memo of s0/p7 starts and ends between runs of text.
	res = applyOps(t, src, true, Op{Op: "delete_memo", Loc: "s0/p7"}, Op{Op: "proof_mark", Loc: "s0/p7", Mark: "delete", Find: "읽을 수 있다 (가)"})
	if got := proofList(t, res.Data); got != "s0/p7 delete 읽을 수 있다 (가)>" {
		t.Errorf("across text nodes: %s", got)
	}
}

func TestProofMarkErrors(t *testing.T) {
	src := memoDoc(t)
	twice := applyOps(t, src, true, mark("space", "이 문서는", ""), mark("space", "가짜", "")).Data
	for _, c := range []struct {
		src  []byte
		ops  []Op
		want string
	}{
		{src, []Op{mark("space", "없는 글", "")}, "not found"},
		{src, []Op{mark("space", "문서", "")}, "occurs 2 times"},
		{src, []Op{mark("delete", "서는 why", "")}, "holds the start of a field"},
		{src, []Op{mark("delete", "hwp 시험", "")}, "holds the end of a field"},
		{src, []Op{mark("delete", "가짜 문서", ""), mark("join", "짜 문", "")}, "overlaps"},
		{src, []Op{{Op: "set_text", Loc: "s0/p2", Text: str("x")}, mark("space", "x", "")}, "already changed by set_text"},
		{src, []Op{mark("space", "이 문서는", ""), {Op: "set_text", Loc: "s0/p2", Text: str("x")}}, "already changed"},
		{src, []Op{{Op: "delete_proof_mark", Loc: "s0/p2"}}, "holds no such"},
		{twice, []Op{{Op: "delete_proof_mark", Loc: "s0/p2"}}, "2 proofreading marks match"},
		{twice, []Op{{Op: "delete_proof_mark", Loc: "s0/p2", Mark: "join"}}, "no such proofreading mark; its marks"},
	} {
		if err := runErr(t, c.src, true, c.ops...); !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.ops, err, c.want)
		}
	}
	// A mark around a whole memo range is fine.
	if got := proofList(t, applyOps(t, src, true, mark("delete", "서는 why-hwp 시", "")).Data); got != "s0/p2 delete 서는 why-hwp 시>" {
		t.Errorf("around a memo: %s", got)
	}

	for spec, want := range map[string]string{
		`{"op":"proof_mark","loc":"s0/p1","mark":"space"}`:                              "find is required",
		`{"op":"proof_mark","loc":"s0/p1","mark":"newline","find":"a"}`:                 "mark must be",
		`{"op":"proof_mark","loc":"s0/p1","mark":"space","find":"a","text":"b"}`:        "carries no text",
		`{"op":"proof_mark","loc":"s0/p1","mark":"replace","find":"a"}`:                 "text is required",
		`{"op":"proof_mark","loc":"s0/p1","mark":"insert","find":"a","text":"b\nc"}`:    "one line",
		`{"op":"proof_mark","loc":"s0/p1","mark":"punct","find":"a","text":"bc"}`:       "one character",
		`{"op":"proof_mark","mark":"space","find":"a"}`:                                 "loc is required",
		`{"op":"delete_proof_mark"}`:                                                    "loc is required",
		`{"op":"delete_proof_mark","loc":"s0/p1","text":"a"}`:                           "text is only",
		`{"op":"delete","loc":"s0/p1","mark":"space"}`:                                  "mark is only",
		`{"op":"proof_mark","loc":"s0/p1","mark":"insert","find":"a","text":"b\u0001"}`: "control character",
	} {
		if _, err := ParseSpec(strings.NewReader(`{"ops":[` + spec + `]}`)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", spec, err, want)
		}
	}
}

// An untracked delete may not take one end of a mark over two paragraphs.
func TestDeleteSplitsProofMark(t *testing.T) {
	marked := applyOps(t, readSample(t), true, mark("delete", "없다.", "")).Data
	raw := part(t, marked, "Contents/section0.xml")
	end := regexp.MustCompile(`<hp:ctrl><hp:fieldEnd beginIDRef="\d+" fieldid="623192676"/></hp:ctrl>`).FindString(raw)
	p3 := `<hp:run charPrIDRef="0"><hp:t>2. 추진 일정 및 담당</hp:t>`
	if end == "" || !strings.Contains(raw, p3) {
		t.Fatal("anchor not found")
	}
	raw = strings.Replace(strings.Replace(raw, end, "", 1), p3, p3+end, 1)
	src := withSection(t, marked, raw)
	for loc, want := range map[string]string{"s0/p2": "start of a proofreading mark", "s0/p3": "end of a proofreading mark of s0/p2"} {
		if err := runErr(t, src, false, Op{Op: "delete", Loc: loc}); !strings.Contains(err.Error(), want) {
			t.Errorf("delete %s: %v", loc, err)
		}
		res := applyOps(t, src, false, Op{Op: "delete_proof_mark", All: true}, Op{Op: "delete", Loc: loc})
		if x := part(t, res.Data, "Contents/section0.xml"); strings.Contains(x, "623192676") {
			t.Errorf("delete %s after delete_proof_mark leaves a field end", loc)
		}
	}
}
