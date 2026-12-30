// Package filelock makes processes take turns with a lock on a file. The
// system releases the lock of a process that ends, however it ends.
package filelock

import (
	"context"
	"os"
	"time"
)

// Lock takes the lock on the file at path, creating the file when it is
// missing, and waits for the process holding it until ctx ends. The file is
// left in place by unlock: deleting it could split the lock in two.
func Lock(ctx context.Context, path string) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		ok, err := tryLock(f)
		if err != nil {
			f.Close()
			return nil, err
		}
		if ok {
			return func() { f.Close() }, nil
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}
