//go:build unix && (amd64 || arm64)

package engine

import (
	"syscall"

	"github.com/tetratelabs/wazero/experimental"
)

type mapped64 struct {
	b    []byte // the reserved address space
	open uint64 // how much of it can be used
}

func reserve(max uint64) experimental.LinearMemory {
	b, err := syscall.Mmap(-1, 0, int(max), syscall.PROT_NONE, syscall.MAP_PRIVATE|syscall.MAP_ANON)
	if err != nil {
		return nil
	}
	return &mapped64{b: b}
}

func (m *mapped64) Reallocate(size uint64) []byte {
	if size > uint64(len(m.b)) {
		return nil
	}
	if size > m.open {
		open := min((size+commitStep-1)/commitStep*commitStep, uint64(len(m.b)))
		if err := syscall.Mprotect(m.b[:open], syscall.PROT_READ|syscall.PROT_WRITE); err != nil {
			return nil
		}
		m.open = open
	}
	return m.b[:size:size]
}

func (m *mapped64) Free() {
	if m.b != nil {
		syscall.Munmap(m.b)
		m.b = nil
	}
}
