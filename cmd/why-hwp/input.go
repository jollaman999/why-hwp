package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jollaman999/why-hwp/internal/tempdir"
)

// copyInput copies the file in to a new temporary folder of the command
// what and returns the path of the copy, which keeps the extension. A
// command that reads its input more than once works on the copy, so that a
// file replaced meanwhile does not give it two different documents.
func copyInput(what, in string) (string, func() error, error) {
	r, err := os.Open(in)
	if err != nil {
		return "", nil, err
	}
	defer r.Close()
	dir, remove, err := tempdir.New(what)
	if err != nil {
		return "", nil, err
	}
	name := filepath.Join(dir, "input"+strings.ToLower(filepath.Ext(in)))
	w, err := os.Create(name)
	if err == nil {
		_, err = io.Copy(w, r)
		if cerr := w.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		remove()
		return "", nil, err
	}
	return name, remove, nil
}

// within runs f and returns its result, or ctx's error as soon as ctx ends;
// f then goes on in the background and its result is dropped. The Go
// readers do not look at a context themselves.
func within[T any](ctx context.Context, f func() (T, error)) (T, error) {
	type result struct {
		v   T
		err error
	}
	c := make(chan result, 1)
	go func() {
		v, err := f()
		c <- result{v, err}
	}()
	select {
	case r := <-c:
		return r.v, r.err
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
}

// timeoutError returns err, or an error that names -timeout when err comes
// from ctx having run out of time.
func timeoutError(ctx context.Context, err error, limit time.Duration) error {
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("did not finish within %s (raise -timeout; the first run also compiles the engine)", limit)
	}
	return err
}
