package model

import "strings"

// ProofMark is one proofreading mark (교정 부호) of Hancom Office: a field
// that shows a correction on top of the text without changing the text.
type ProofMark struct {
	Loc string `json:"loc"` // paragraph the mark starts in, see MarkPlace
	// In is the part of that paragraph the mark is in when that is not its
	// text or a text box, one of the In constants.
	In   string `json:"in,omitempty"`
	Kind string `json:"kind"` // see NewProofMark
	// Text is the text the mark covers in that paragraph, in the accepted
	// view; empty for a mark that points between two characters.
	Text string `json:"text"`
	// Insert is the text the mark carries: what to insert, or what to put
	// in place of Text.
	Insert string `json:"insert,omitempty"`
	// Command is the field command as stored. It tells apart the marks of
	// kind "sign", whose number is not known to why-hwp.
	Command string `json:"command,omitempty"`
}

// The parts of a paragraph that hold text of their own and are not in the
// text of the document.
const (
	InHeader   = "header"
	InFooter   = "footer"
	InFootnote = "footnote"
	InEndnote  = "endnote"
	InCaption  = "caption"
	InComment  = "comment" // hidden comment (숨은 설명)
	InMemo     = "memo"
)

// MarkPlace is where a proofreading mark or a memo is. Loc is the location of the
// top-level or cell paragraph that holds it, followed by BoxSuffix when it is
// in a text box of that paragraph. In is set when it is in a part that the
// text leaves out. For parts inside one another only the outermost counts, so
// a place does not grow with the nesting: a caption in a header is in the
// header, and so is a text box there.
type MarkPlace struct{ Loc, In string }

// Enter returns the place of the part named in that is at p.
func (p MarkPlace) Enter(in string) MarkPlace {
	if p.In == "" {
		p.In = in
	}
	return p
}

// Box returns the place of a text box that is at p.
func (p MarkPlace) Box() MarkPlace {
	if p.In == "" && !strings.HasSuffix(p.Loc, BoxSuffix) {
		p.Loc += BoxSuffix
	}
	return p
}

// Mark is NewProofMark for a mark at p.
func (p MarkPlace) Mark(typ, command string) ProofMark {
	m := NewProofMark(p.Loc, typ, command)
	m.In = p.In
	return m
}

// SamePlace reports whether m and o are both in the text of paragraphs, both
// in text boxes or both in the same part that the text leaves out.
func (m ProofMark) SamePlace(o ProofMark) bool {
	return m.In == o.In && strings.HasSuffix(m.Loc, BoxSuffix) == strings.HasSuffix(o.Loc, BoxSuffix)
}

// ProofTypePrefix starts the hp:fieldBegin type of every proofreading mark.
const ProofTypePrefix = "PROOFREADING_MARKS_"

// The kinds of proofreading marks apply can write.
const (
	ProofSpace   = "space"   // 띄움표: a space goes here
	ProofInsert  = "insert"  // 넣음표: Insert goes here
	ProofPunct   = "punct"   // 부호 넣음표: the punctuation mark Insert goes here
	ProofJoin    = "join"    // 붙임표: Text is written without a space
	ProofDelete  = "delete"  // 지움표: Text goes
	ProofReplace = "replace" // 고침표: Insert goes in place of Text
)

// proofSign is a SIGN mark whose number has no name here.
const proofSign = "sign"

// proofCommands maps the commands that Hancom Office was seen to save to the
// type of the mark. An HWP file can name the type by the command alone.
var proofCommands = map[string]string{
	"$RevisionSign":         "SIGN",
	"$RevisionAttach":       "ATTACH",
	"$RevisionLine":         "LINE",
	"$RevisionDelete":       "DELETE",
	"$RevisionSimpleChange": "SIMPLECHANGE",
}

// ProofType returns the type (the part after ProofTypePrefix) that a field
// command names, or "".
func ProofType(command string) string {
	name, _, _ := splitCommand(command)
	return proofCommands[name]
}

// NewProofMark describes a mark of the given type and command. The kind of a
// type without a name of its own here is the type in lower case.
func NewProofMark(loc, typ, command string) ProofMark {
	_, insert, code := splitCommand(command)
	m := ProofMark{Loc: loc, Insert: insert, Command: command}
	switch typ {
	case "SIGN":
		switch code {
		case "1":
			m.Kind = ProofSpace
		case "14":
			m.Kind = ProofPunct
		case "15":
			m.Kind = ProofInsert
		default:
			m.Kind = proofSign
		}
	case "ATTACH":
		m.Kind = ProofJoin
	case "DELETE":
		m.Kind = ProofDelete
	case "SIMPLECHANGE":
		m.Kind = ProofReplace
	default:
		m.Kind = strings.ToLower(typ)
	}
	return m
}

// ProofField returns the type and the command of a mark apply can write.
// ok is false for any other kind.
func ProofField(kind, insert string) (typ, command string, ok bool) {
	switch kind {
	case ProofSpace:
		return "SIGN", "$RevisionSign;1;", true
	case ProofPunct:
		return "SIGN", "$RevisionSign?" + escapeCommand(insert) + ";14;", true
	case ProofInsert:
		return "SIGN", "$RevisionSign?" + escapeCommand(insert) + ";15;", true
	case ProofJoin:
		return "ATTACH", "$RevisionAttach;", true
	case ProofDelete:
		return "DELETE", "$RevisionDelete;", true
	case ProofReplace:
		return "SIMPLECHANGE", "$RevisionSimpleChange?" + escapeCommand(insert) + ";", true
	}
	return "", "", false
}

// splitCommand splits "$RevisionName?text;code;". A backslash in the text
// keeps the character after it from ending the text.
func splitCommand(s string) (name, text, code string) {
	i := strings.IndexAny(s, "?;")
	if i < 0 {
		return s, "", ""
	}
	name = s[:i]
	rest := s[i+1:]
	if s[i] == '?' {
		var b strings.Builder
		k := 0
		for ; k < len(rest) && rest[k] != ';'; k++ {
			if rest[k] == '\\' && k+1 < len(rest) {
				k++
			}
			b.WriteByte(rest[k])
		}
		text = b.String()
		rest = rest[min(k+1, len(rest)):]
	}
	code, _, _ = strings.Cut(rest, ";")
	return name, text, code
}

// escapeCommand puts a backslash before the characters that Hancom Office
// escapes in field commands.
func escapeCommand(s string) string {
	return strings.NewReplacer(`\`, `\\`, `:`, `\:`, `;`, `\;`, `?`, `\?`, `#`, `\#`).Replace(s)
}

// From returns what was added to s after its Len was n.
func (s Spans) From(n int) Spans {
	var out Spans
	for _, sp := range s {
		if n < len(sp.Text) {
			out.Add(sp.Text[n:], sp.Change)
			n = 0
			continue
		}
		n -= len(sp.Text)
	}
	return out
}
