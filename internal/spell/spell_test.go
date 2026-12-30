package spell

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jollaman999/why-hwp/internal/model"
)

func lines(t *testing.T, name string) []string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	out, err := ParseIgnore(data) // the same form: lines and # comments
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// fix puts the right forms of fs into s.
func fix(s string, fs []Finding) string {
	for i := len(fs) - 1; i >= 0; i-- {
		if fs[i].Fixed() {
			s = s[:fs[i].Start] + fs[i].Right + s[fs[i].End:]
		}
	}
	return s
}

func paras(text ...string) *model.Document {
	d := &model.Document{}
	for i, s := range text {
		d.Blocks = append(d.Blocks, model.Block{Loc: "s0/p" + string(rune('0'+i)), Kind: model.KindPara, Text: s})
	}
	return d
}

// TestRecall counts the mistakes found. No correction may be wrong, and the
// count may not fall.
func TestRecall(t *testing.T) {
	const want = 60
	found, all := 0, 0
	for _, line := range lines(t, "wrong.tsv") {
		wrong, right, ok := strings.Cut(line, "\t")
		if !ok {
			t.Fatalf("no tab in %q", line)
		}
		all++
		fs := Document(paras(wrong), Options{}).Findings
		switch got := fix(wrong, fs); {
		case got == right:
			found++
		case len(fs) == 0:
			t.Logf("missed: %s", wrong)
		default:
			t.Errorf("%q: corrected to %q, want %q", wrong, got, right)
		}
		if fs := Document(paras(right), Options{}).Findings; len(fs) > 0 {
			t.Errorf("right sentence %q: %+v", right, fs)
		}
	}
	t.Logf("found %d of %d", found, all)
	if found < want {
		t.Errorf("found %d of %d, want at least %d", found, all, want)
	}
}

func TestRightText(t *testing.T) {
	for _, s := range lines(t, "right.txt") {
		for _, f := range Document(paras(s), Options{}).Findings {
			t.Errorf("%q: %s %s %q → %q", s, f.Level, f.Rule, f.Wrong, f.Right)
		}
	}
}

// TestTables checks that every entry finds its own wrong form when nothing
// limits it, and that no right form is itself a mistake.
func TestTables(t *testing.T) {
	for i := range entries {
		e := &entries[i]
		s := e.wrong
		if e.only != "" {
			s += string([]rune(e.only)[0])
		}
		if len(e.find(s, nil)) != 1 {
			t.Errorf("%s=%s does not find itself", e.wrong, e.right)
		}
		for _, f := range Text(e.right) {
			t.Errorf("%s=%s: the right form is reported by %s (%s → %s)", e.wrong, e.right, f.Rule, f.Wrong, f.Right)
		}
	}
}

func TestOverlapAndOrder(t *testing.T) {
	fs := Text("텔레비젼을 볼때 메세지를 할수있다")
	var got []string
	for _, f := range fs {
		got = append(got, f.Wrong+"="+f.Right)
	}
	if s := strings.Join(got, ","); s != "텔레비젼=텔레비전,볼때=볼 때,메세지=메시지,할수있=할 수 있" {
		t.Error(s)
	}
}

func TestIgnore(t *testing.T) {
	d := paras("메세지허브의 메세지와 메세지")
	for _, tt := range []struct {
		ignore []string
		want   int
	}{{nil, 3}, {[]string{"메세지허브"}, 2}, {[]string{"메세지"}, 0}, {[]string{"다른 말"}, 3}} {
		if n := Document(d, Options{Ignore: tt.ignore}).Errors; n != tt.want {
			t.Errorf("ignore %q: %d errors, want %d", tt.ignore, n, tt.want)
		}
	}
	got, err := ParseIgnore([]byte("\ufeff메세지\r\n\n# 주석\n 버젼 \n"))
	if err != nil || strings.Join(got, ",") != "메세지,버젼" {
		t.Errorf("%q, %v", got, err)
	}
	if _, err := ParseIgnore([]byte{0xb8, 0xde}); err == nil {
		t.Error("CP949 list read")
	}
}

func TestBrackets(t *testing.T) {
	for _, tt := range []struct {
		text []string
		want string // block:bracket
	}{
		{[]string{"가(나)다"}, ""},
		{[]string{"가(나 다라마"}, "0:("},
		{[]string{"가나다라) 마"}, "0:)"},
		{[]string{"금액(정부 지원금,", "지방 지원금 천원)"}, ""},
		{[]string{"가(나", "", "", "", "", "", "", "다라마)"}, "0:(,7:)"},
		{[]string{"1) 가 2) 나 a) 다 ii) 라"}, ""},
		{[]string{"（가나) ｢다라」"}, ""},
		{[]string{"if (x {"}, ""},
	} {
		var got []string
		for i, fs := range bracketFindings(tt.text) {
			for _, f := range fs {
				got = append(got, string(rune('0'+i))+":"+f.Wrong)
			}
		}
		if s := strings.Join(got, ","); s != tt.want {
			t.Errorf("%q: %q, want %q", tt.text, s, tt.want)
		}
	}
}

func TestMarkdown(t *testing.T) {
	d := paras("`메세지` 와 ``메세지`` 와 [메세지](메세지(메세지).md) <메세지>", "```", "메세지", "```", "메세지")
	d.Format = "md"
	r := Document(d, Options{})
	if r.Errors != 2 || r.Findings[0].Loc != "s0/p0" || r.Findings[0].Wrong != "메세지" || r.Findings[1].Loc != "s0/p4" {
		t.Errorf("%+v", r)
	}
	d.Format = "txt"
	if n := Document(d, Options{}).Errors; n != 8 {
		t.Errorf("txt: %d errors, want 8", n)
	}
}

func TestSpec(t *testing.T) {
	for _, tt := range []struct{ text, want string }{
		{"메세지와 버젼", "메세지=메시지;버젼=버전"},
		{"메세지, 메세지, 메세지", "메세지=메시지*"},
		// 되서울 is not a mistake, so 되서 needs the text next to it.
		{"되서 되서울 되서", "되서 =돼서 ; 되서= 돼서"},
		{"빈칸 되서되서울", ""},
	} {
		d := paras(tt.text)
		spec, left := Spec(Document(d, Options{}), d, d)
		var got []string
		for _, op := range spec.Ops {
			s := op.Find + "=" + *op.With
			if op.All {
				s += "*"
			}
			got = append(got, s)
		}
		if s := strings.Join(got, ";"); s != tt.want || len(left) > 0 {
			t.Errorf("%q: %q, want %q; left %v", tt.text, s, tt.want, left)
		}
	}
}

func TestSpecLeaves(t *testing.T) {
	d := paras("메세지", "메세지", "메세지 ,")
	d.Blocks[1].Loc += model.BoxSuffix
	shown := paras("메세지", "메세지", "메세지 , 버젼") // the view joined p2 with p3
	shown.Blocks[1].Loc += model.BoxSuffix
	spec, left := Spec(Document(shown, Options{}), d, shown)
	if len(spec.Ops) != 2 || spec.Ops[0].Loc != "s0/p0" || spec.Ops[1].Loc != "s0/p1#box" || len(left) != 2 {
		t.Errorf("ops %+v, left %+v", spec.Ops, left)
	}
}

// The paragraphs of a text box are corrected with ops for the whole box,
// whose find stays within one paragraph. A box with a deleted paragraph
// break is left out: its text runs over the break.
func TestSpecTextBox(t *testing.T) {
	d := paras("되서 되서울\n메세지 메세지\n되서")
	d.Blocks[0].Loc += model.BoxSuffix
	d.Blocks[0].Kind = model.KindBox
	spec, left := Spec(Document(d, Options{}), d, d)
	var got []string
	for _, op := range spec.Ops {
		if op.Loc != "s0/p0#box" {
			t.Errorf("loc %s", op.Loc)
		}
		got = append(got, fmt.Sprintf("%s=%s %v", op.Find, *op.With, op.All))
	}
	if s := strings.Join(got, ";"); s != "되서 =돼서  false;메세지=메시지 true" || len(left) != 1 || left[0].Start != strings.LastIndex(d.Blocks[0].Text, "되서") {
		t.Errorf("ops %q, left %+v", s, left)
	}

	d.Blocks[0].Spans = model.Spans{{Text: "되서 되서울"}, {Text: "\n", Change: model.Deleted}, {Text: "메세지"}}
	d.Blocks[0].Text = "되서 되서울메세지"
	if spec, left := Spec(Document(d, Options{}), d, d); len(spec.Ops) != 0 || len(left) != 2 {
		t.Errorf("joined: ops %+v, left %+v", spec.Ops, left)
	}
}

// 률 goes after a consonant other than ㄴ.
func TestRateNouns(t *testing.T) {
	for _, n := range strings.Split(rateNouns, "|") {
		r := []rune(n)
		if f := final(r[len(r)-1]); f == finalNone || f == finalNieun {
			t.Errorf("%s takes 율", n)
		}
	}
}

// A corrected text holds no mistake the rules find.
func TestCorrectedText(t *testing.T) {
	for _, line := range append(lines(t, "wrong.tsv"), "입력될때 까지", "할수 밖에 없을때까지", "것 뿐 만", "안되있는것") {
		s, _, _ := strings.Cut(line, "\t")
		fixed := fix(s, Text(s))
		for _, f := range Text(fixed) {
			if f.Fixed() {
				t.Errorf("%q: corrected to %q, which has %s → %s", s, fixed, f.Wrong, f.Right)
			}
		}
	}
}
