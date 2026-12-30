//go:build !(amd64 || arm64) || !(unix || windows)

package engine

import "github.com/tetratelabs/wazero/experimental"

func reserve(uint64) experimental.LinearMemory { return nil }
