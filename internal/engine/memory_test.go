package engine

import (
	"runtime/debug"
	"testing"

	"github.com/tetratelabs/wazero/experimental"
)

func TestMemory(t *testing.T) {
	const page, max = 65536, 1 << 32
	mems := map[string]experimental.LinearMemory{"heap": &heapMemory{}}
	if m := reserve(max); m != nil {
		mems["reserved"] = m
		if m.Reallocate(max+page) != nil {
			t.Error("reserved: grew past its largest size")
		}
	}
	for name, m := range mems {
		b := m.Reallocate(page)
		if len(b) != page {
			t.Fatalf("%s: %d bytes", name, len(b))
		}
		b[page-1] = 7
		b = m.Reallocate(3 * commitStep)
		if len(b) != 3*commitStep || b[page-1] != 7 || b[page] != 0 || b[len(b)-1] != 0 {
			t.Errorf("%s: contents lost or not zero after growing", name)
		}
		b[len(b)-1] = 1
		m.Free()
		m.Free()
	}
}

func TestHoldGC(t *testing.T) {
	old := debug.SetGCPercent(73)
	defer debug.SetGCPercent(old)
	a, b := holdGC(), holdGC()
	a()
	if got := debug.SetGCPercent(-1); got != -1 {
		t.Errorf("collection on at %d%% while a run goes on", got)
	}
	b()
	if got := debug.SetGCPercent(73); got != 73 {
		t.Errorf("GC percent %d after the last run, want 73", got)
	}
}
