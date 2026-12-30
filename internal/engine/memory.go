package engine

import (
	"runtime/debug"
	"sync"

	"github.com/tetratelabs/wazero/experimental"
)

// newMemory allocates the memory of a module run outside the Go heap.
//
// By default wazero keeps it in a Go slice that is copied to a new one each
// time the module grows it: a run that needs 1 GiB held up to twice that,
// and the garbage collector went over all of it. Here address space for the
// largest size is reserved once and only what the module grew to is backed
// by memory, which goes back to the system when the run ends.
func newMemory(_, max uint64) experimental.LinearMemory {
	if m := reserve(max); m != nil {
		return m
	}
	return &heapMemory{}
}

// commitStep is the unit reserved address space is made usable in, so that
// a module that grows by single pages does not cost a system call each time.
const commitStep = 16 << 20

// heapMemory is a memory in a Go slice, for a system where address space
// cannot be reserved.
type heapMemory struct{ b []byte }

func (m *heapMemory) Reallocate(size uint64) []byte {
	if n := uint64(len(m.b)); size > n {
		m.b = append(m.b, make([]byte, size-n)...)
	}
	return m.b[:size]
}

func (m *heapMemory) Free() { m.b = nil }

var gcHold struct {
	sync.Mutex
	runs    int
	percent int
	limit   int64
}

// heapLimit is the size of the Go heap from which it is collected during a
// run after all.
const heapLimit = 1 << 30

// holdGC puts garbage collection off until the last run in progress ends
// and calls the function it returned. A collection has to stop every
// goroutine for a moment, which the native code of a module does not notice
// until it calls the host; till then the whole process stands still, the
// timer of a caller's deadline included. The memory of the module is not in
// the Go heap, so little piles up.
func holdGC() (release func()) {
	gcHold.Lock()
	defer gcHold.Unlock()
	if gcHold.runs++; gcHold.runs == 1 {
		gcHold.limit = debug.SetMemoryLimit(heapLimit)
		gcHold.percent = debug.SetGCPercent(-1)
	}
	return func() {
		gcHold.Lock()
		defer gcHold.Unlock()
		if gcHold.runs--; gcHold.runs == 0 {
			debug.SetGCPercent(gcHold.percent)
			debug.SetMemoryLimit(gcHold.limit)
		}
	}
}
