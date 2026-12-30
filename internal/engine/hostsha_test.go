package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"testing"

	"github.com/tetratelabs/wazero/experimental/wazerotest"
)

func TestHostSHA256(t *testing.T) {
	mem := wazerotest.NewFixedMemory(wazerotest.PageSize)
	m := wazerotest.NewModule(mem)
	copy(mem.Bytes, "font filetail")
	for _, c := range []struct {
		name       string
		size, tail uint32
		want       string
	}{
		{"two pieces", 9, 4, "font filetail"},
		{"no tail", 9, 0, "font file"},
		{"nothing", 0, 0, ""},
	} {
		hostSHA256(context.Background(), m, 0, c.size, 9, c.tail, 100)
		want := sha256.Sum256([]byte(c.want))
		if got := mem.Bytes[100:132]; !bytes.Equal(got, want[:]) {
			t.Errorf("%s: got %x, want %x", c.name, got, want)
		}
	}
}

func TestHostSHA256OutOfRange(t *testing.T) {
	m := wazerotest.NewModule(wazerotest.NewFixedMemory(wazerotest.PageSize))
	const end = wazerotest.PageSize
	for _, c := range []struct {
		name                  string
		data, size, tail, out uint32
	}{
		{"data", end - 1, 2, 0, 0},
		{"tail", 0, 1, end, 0},
		{"result", 0, 1, 0, end - 31},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s past the end of the memory: no panic", c.name)
				}
			}()
			hostSHA256(context.Background(), m, c.data, c.size, c.tail, 1, c.out)
		}()
	}
}
