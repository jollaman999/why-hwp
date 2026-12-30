// Package outfile writes result files so that a reader never sees half a
// file, a failed write leaves the old file as it was, and two programs
// writing the same new file do not both report success.
package outfile

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/jollaman999/why-hwp/internal/filelock"
	"github.com/jollaman999/why-hwp/internal/tempdir"
)

// ErrExist is wrapped by the error for an output that already exists.
var ErrExist = errors.New("already exists (use -force to overwrite)")

// Write writes data to name, as Copy does.
func Write(name string, data []byte, force bool) error {
	return write(name, force, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// Copy writes what r holds to name through a temporary file beside it.
//
// Without force it fails with ErrExist when name exists, also when another
// process creates it while r is being read. With force an existing file is
// replaced but keeps its permissions, a symbolic link is followed, and
// something other than a regular file, such as a pipe, is written to
// directly.
func Copy(name string, r io.Reader, force bool) error {
	return write(name, force, func(w io.Writer) error {
		_, err := io.Copy(w, r)
		return err
	})
}

func write(name string, force bool, fill func(io.Writer) error) error {
	perm := fs.FileMode(0o644)
	keep := false
	if st, err := os.Lstat(name); err == nil {
		if !force {
			return fmt.Errorf("%s: %w", name, ErrExist)
		}
		if st.Mode()&fs.ModeSymlink != 0 {
			real, err := filepath.EvalSymlinks(name)
			if err != nil {
				return err
			}
			if st, err = os.Stat(real); err != nil {
				return err
			}
			name = real
		}
		if !st.Mode().IsRegular() {
			return direct(name, fill)
		}
		perm, keep = st.Mode().Perm(), true
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	tmp, err := createTemp(name, perm)
	if err != nil {
		// A folder this user cannot add files to can still hold a file the
		// user may write.
		if keep && errors.Is(err, fs.ErrPermission) {
			return direct(name, fill)
		}
		return err
	}
	untrack := tempdir.Track(tmp.Name())
	defer untrack()
	done := false
	defer func() {
		if !done {
			os.Remove(tmp.Name())
		}
	}()
	err = fill(tmp)
	if err == nil && keep {
		err = tmp.Chmod(perm)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if !force {
		// Take the name first: a rename would replace a file another
		// process wrote since the check above.
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%s: %w", name, ErrExist)
		}
		if err != nil {
			return err
		}
		f.Close()
	}
	if err := rename(tmp.Name(), name); err != nil {
		if !force {
			os.Remove(name)
		}
		return err
	}
	done = true
	return nil
}

// rename is os.Rename. Windows refuses it while another program has the new
// name open or is replacing it as well. So there the runs of why-hwp take turns,
// and a rename that is refused is tried again for about two seconds.
func rename(from, to string) error {
	if runtime.GOOS != "windows" {
		return os.Rename(from, to)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// Without the lock the rename still works, only not beside many others.
	if unlock, err := filelock.Lock(ctx, filepath.Join(os.TempDir(), "why-hwp-output.lock")); err == nil {
		defer unlock()
	}
	for end := time.Now().Add(2 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		err := os.Rename(from, to)
		if err == nil || time.Now().After(end) {
			return err
		}
	}
}

// createTemp creates a new file beside name. os.CreateTemp is not used
// because its files are readable by their owner only, whatever the umask.
func createTemp(name string, perm fs.FileMode) (*os.File, error) {
	for try := 0; ; try++ {
		var b [6]byte
		rand.Read(b[:])
		tmp := filepath.Join(filepath.Dir(name), "."+filepath.Base(name)+"."+hex.EncodeToString(b[:])+".tmp")
		f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm|0o200)
		if errors.Is(err, fs.ErrExist) && try < 100 {
			continue
		}
		return f, err
	}
}

func direct(name string, fill func(io.Writer) error) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	err = fill(f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}
