package model

import "testing"

func TestNewProofMark(t *testing.T) {
	for _, c := range []struct{ typ, command, kind, insert string }{
		{"SIGN", `$RevisionSign;1;`, "space", ""},
		{"SIGN", `$RevisionSign?.;14;`, "punct", "."},
		{"SIGN", `$RevisionSign?\:;15;`, "insert", ":"},
		{"SIGN", `$RevisionSign;2;`, "sign", ""},
		{"SIGN", ``, "sign", ""},
		{"ATTACH", `$RevisionAttach;`, "join", ""},
		{"DELETE", `$RevisionDelete;`, "delete", ""},
		{"SIMPLECHANGE", `$RevisionSimpleChange?가\;나;`, "replace", "가;나"},
		{"SIMPLECHANGE", `$RevisionSimpleChange?가\`, "replace", `가\`},
		{"LINE", `$RevisionLine;`, "line", ""},
		{"TRANSFER", `$RevisionTransfer`, "transfer", ""},
	} {
		m := NewProofMark("s0/p1", c.typ, c.command)
		if m.Kind != c.kind || m.Insert != c.insert || m.Loc != "s0/p1" {
			t.Errorf("%s %s = %+v, want kind %q insert %q", c.typ, c.command, m, c.kind, c.insert)
		}
	}
}

// What ProofField writes reads back as the same mark.
func TestProofField(t *testing.T) {
	for _, kind := range []string{ProofSpace, ProofInsert, ProofPunct, ProofJoin, ProofDelete, ProofReplace} {
		insert := ""
		if kind == ProofInsert || kind == ProofPunct || kind == ProofReplace {
			insert = `a:b;c?d#e\f`
		}
		typ, command, ok := ProofField(kind, insert)
		if !ok || ProofType(command) != typ {
			t.Errorf("%s: type %q, command %q names %q", kind, typ, command, ProofType(command))
		}
		if m := NewProofMark("", typ, command); m.Kind != kind || m.Insert != insert {
			t.Errorf("%s: read back as %+v", kind, m)
		}
	}
	if _, _, ok := ProofField("line", ""); ok {
		t.Error("ProofField writes a line mark")
	}
	if ProofType("$RevisionLineExtra;") != "" || ProofType("MEMO/1") != "" {
		t.Error("ProofType names a type for another command")
	}
}

func TestSpansFrom(t *testing.T) {
	var s Spans
	s.Add("가나", 0)
	s.Add("bc", Deleted)
	s.Add("de", 0)
	for n, want := range map[int]string{0: "가나[-bc-]de", 3: "나[-bc-]de", 6: "[-bc-]de", 7: "[-c-]de", 10: ""} {
		if got := s.From(n).Text(ViewMarkup); got != want {
			t.Errorf("From(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestMarkPlace(t *testing.T) {
	p := MarkPlace{Loc: "s0/p1"}
	for _, c := range []struct{ got, want MarkPlace }{
		{p.Box(), MarkPlace{"s0/p1#box", ""}},
		{p.Box().Box(), MarkPlace{"s0/p1#box", ""}},
		{p.Box().Enter(InFootnote), MarkPlace{"s0/p1#box", "footnote"}},
		{p.Enter(InHeader), MarkPlace{"s0/p1", "header"}},
		{p.Enter(InHeader).Box().Enter(InCaption), MarkPlace{"s0/p1", "header"}},
	} {
		if c.got != c.want {
			t.Errorf("%+v, want %+v", c.got, c.want)
		}
	}
}
