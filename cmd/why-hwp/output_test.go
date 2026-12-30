package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

type fullDisk struct{}

func (fullDisk) Write([]byte) (int, error) { return 0, errors.New("no space left on device") }

// Output that could not be written must not end as a success.
func TestOutputWriteFailure(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want int
	}{
		{[]string{"version"}, 1},
		{[]string{"help"}, 1},
		{[]string{"text", "../../testdata/sample.hwpx"}, 1},
		{[]string{"info", "../../testdata/sample.hwpx"}, 1},
		{[]string{"verify", "../../testdata/sample.hwpx"}, 2},
		{[]string{"spell", "-format", "json", "../../testdata/sample.hwpx"}, 2},
	} {
		var stderr bytes.Buffer
		if got := run(tt.args, fullDisk{}, &stderr); got != tt.want || !strings.Contains(stderr.String(), "no space left") {
			t.Errorf("run(%q) = %d, want %d; stderr %q", tt.args, got, tt.want, stderr.String())
		}
	}
}
