package main

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// unsafeRune reports whether a terminal may act on r rather than show it:
// the C0 and C1 control characters but tab and line breaks, and the
// characters that change the writing direction of the text after them.
// Text from a document must not reach the terminal with them in it.
func unsafeRune(r rune) bool {
	switch {
	case r == '\t', r == '\n', r == '\r':
		return false
	case r < 0x20, r >= 0x7f && r <= 0x9f:
		return true
	}
	return r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069
}

// escapeUnsafe writes the unsafe characters of s as \u009b and the like,
// which is also how JSON writes them.
func escapeUnsafe(s string) string {
	if strings.IndexFunc(s, unsafeRune) < 0 {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if unsafeRune(r) {
			fmt.Fprintf(&b, `\u%04x`, r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// lineEscaper keeps one block on one line in plain output.
var lineEscaper = strings.NewReplacer("\r", `\r`, "\n", `\n`, "\t", `\t`)

// oneLine returns text of a document for a line of plain output.
func oneLine(s string) string { return escapeUnsafe(lineEscaper.Replace(s)) }

// safeWriter passes text on to w with its unsafe characters escaped. Each
// Write must hold whole characters, as those of fmt.Fprint do.
type safeWriter struct{ w io.Writer }

func (s safeWriter) Write(b []byte) (int, error) {
	if !utf8.Valid(b) {
		return s.w.Write(b)
	}
	if _, err := io.WriteString(s.w, escapeUnsafe(string(b))); err != nil {
		return 0, err
	}
	return len(b), nil
}
