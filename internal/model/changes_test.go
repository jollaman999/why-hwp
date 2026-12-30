package model

import (
	"reflect"
	"testing"
	"time"
)

func TestChangeTally(t *testing.T) {
	var c ChangeTally
	c.Add("B", "2026-02-01T00:00:00Z", false)
	c.Add("A", "", true)
	c.Add("B", "2026-01-01T00:00:00Z", true)
	c.Add("B", "2026-03-01T00:00:00Z", false)
	want := []ChangeAuthor{
		{Author: "B", Insertions: 2, Deletions: 1, First: "2026-01-01T00:00:00Z", Last: "2026-03-01T00:00:00Z"},
		{Author: "A", Deletions: 1},
	}
	if !reflect.DeepEqual(c.Authors, want) {
		t.Errorf("got %+v, want %+v", c.Authors, want)
	}
}

func TestFiletime(t *testing.T) {
	// The memo of testdata/sample.hwp: 13:56:45 at +09:00.
	const ticks = 31289753<<32 | 221092112
	if got := FiletimeDate(ticks); got != "2026-11-11T04:56:45Z" {
		t.Errorf("FiletimeDate = %s", got)
	}
	at := time.Date(2026, 11, 11, 13, 56, 45, 601000000, time.FixedZone("", 9*3600))
	if got := Filetime(at); FiletimeDate(got) != "2026-11-11T04:56:45Z" || got/1e6 != ticks/1000000 {
		t.Errorf("Filetime = %d, want about %d", got, uint64(ticks))
	}
	for ticks, want := range map[uint64]string{0: "", 1: "1601-01-01T00:00:00Z", 1 << 63: "", 2650467743999999999: "9999-12-31T23:59:59Z"} {
		if got := FiletimeDate(ticks); got != want {
			t.Errorf("FiletimeDate(%d) = %q, want %q", ticks, got, want)
		}
	}
}
