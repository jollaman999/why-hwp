package main

import (
	"bytes"
	"testing"
)

func TestEscapeUnsafe(t *testing.T) {
	for in, want := range map[string]string{
		"표 1\t(가)\r\n":             "표 1\t(가)\r\n",
		"a\x1b]0;x\x07b\x7f":       `a\u001b]0;x\u0007b\u007f`,
		"\u009b31m\u202e거꾸로\u2069": `\u009b31m\u202e거꾸로\u2069`,
	} {
		if got := escapeUnsafe(in); got != want {
			t.Errorf("escapeUnsafe(%q) = %q, want %q", in, got, want)
		}
		var buf bytes.Buffer
		if n, err := (safeWriter{&buf}).Write([]byte(in)); n != len(in) || err != nil || buf.String() != want {
			t.Errorf("Write(%q) = %d, %v, wrote %q", in, n, err, buf.String())
		}
	}
}
