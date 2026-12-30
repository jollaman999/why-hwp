//go:build windows && (amd64 || arm64)

package engine

import (
	"syscall"
	"unsafe"

	"github.com/tetratelabs/wazero/experimental"
)

var (
	kernel32     = syscall.NewLazyDLL("kernel32.dll")
	virtualAlloc = kernel32.NewProc("VirtualAlloc")
	virtualFree  = kernel32.NewProc("VirtualFree")
)

const (
	memCommit     = 0x1000
	memReserve    = 0x2000
	memRelease    = 0x8000
	pageNoAccess  = 0x01
	pageReadWrite = 0x04
)

type mapped64 struct {
	base unsafe.Pointer // the reserved address space
	max  uint64
	open uint64 // how much of it can be used
}

func reserve(max uint64) experimental.LinearMemory {
	p, _, _ := virtualAlloc.Call(0, uintptr(max), memReserve, pageNoAccess)
	if p == 0 {
		return nil
	}
	// Not Go memory: the address stays valid until VirtualFree.
	return &mapped64{base: *(*unsafe.Pointer)(unsafe.Pointer(&p)), max: max}
}

func (m *mapped64) Reallocate(size uint64) []byte {
	if size > m.max {
		return nil
	}
	if size > m.open {
		open := min((size+commitStep-1)/commitStep*commitStep, m.max)
		if p, _, _ := virtualAlloc.Call(uintptr(m.base), uintptr(open), memCommit, pageReadWrite); p == 0 {
			return nil
		}
		m.open = open
	}
	return unsafe.Slice((*byte)(m.base), size)
}

func (m *mapped64) Free() {
	if m.base != nil {
		virtualFree.Call(uintptr(m.base), 0, memRelease)
		m.base = nil
	}
}
