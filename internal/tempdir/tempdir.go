// Package tempdir keeps track of the temporary folders and files of this
// process, which hold copies of the user's documents, so that none stays
// behind when the process is interrupted.
package tempdir

import (
	"errors"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Prefix starts the names of the folders New creates.
const Prefix = "why-hwp-"

// staleAge is how long a folder has gone unmodified before New takes it for
// one left behind by a killed process and deletes it. New marks the folders
// of a running process as in use more often than that.
const staleAge = time.Hour

var (
	mu    sync.Mutex
	paths = map[string]bool{}
)

// Track has path deleted when the process is interrupted (see Handle). The
// caller calls untrack once it has deleted or renamed path itself.
func Track(path string) (untrack func()) {
	mu.Lock()
	defer mu.Unlock()
	paths[path] = true
	return func() {
		mu.Lock()
		defer mu.Unlock()
		delete(paths, path)
	}
}

// New creates a folder named why-hwp-<what>-* in the temporary folder, and
// deletes those that earlier runs left there. remove deletes it; it may be
// called more than once, at the same time too, and returns the error of that
// call.
func New(what string) (dir string, remove func() error, err error) {
	removeStale(os.TempDir(), time.Now())
	dir, err = os.MkdirTemp("", Prefix+what+"-")
	if err != nil {
		return "", nil, err
	}
	untrack := Track(dir)
	stop := make(chan struct{})
	go func() {
		t := time.NewTicker(staleAge / 4)
		defer t.Stop()
		for {
			select {
			case now := <-t.C:
				os.Chtimes(dir, now, now)
			case <-stop:
				return
			}
		}
	}()
	var once sync.Once
	return dir, func() error {
		once.Do(func() { close(stop) })
		err := os.RemoveAll(dir)
		if err == nil {
			untrack()
		}
		return err
	}, nil
}

// kinds are the names the folders of this and earlier releases have after
// Prefix.
var kinds = []string{"engine-", "convert-", "apply-", "extract-"}

// removeStale deletes the folders in tmp that New, in any release, created
// and that were last modified more than staleAge before now. Symbolic links
// and other files are left alone. Errors are ignored.
func removeStale(tmp string, now time.Time) {
	ents, _ := os.ReadDir(tmp)
	for _, ent := range ents {
		rest, ok := strings.CutPrefix(ent.Name(), Prefix)
		if !ok || !ent.IsDir() {
			continue
		}
		known := false
		for _, k := range kinds {
			known = known || strings.HasPrefix(rest, k)
		}
		if !known {
			continue
		}
		info, err := ent.Info()
		if err != nil || now.Sub(info.ModTime()) <= staleAge {
			continue
		}
		os.RemoveAll(filepath.Join(tmp, ent.Name()))
	}
}

// Handle makes an interrupt, a termination request or a closed terminal
// delete what Track and New hold before the process ends as it would have
// without it. A signal the process was started to ignore, as under nohup,
// stays ignored.
func Handle() {
	var sigs []os.Signal
	for _, s := range []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP} {
		if !signal.Ignored(s) {
			sigs = append(sigs, s)
		}
	}
	if len(sigs) == 0 {
		return
	}
	c := make(chan os.Signal, 1)
	signal.Notify(c, sigs...)
	go func() {
		s := <-c
		removeTracked()
		// End by the signal itself, so that a shell loop stops too.
		signal.Reset(sigs...)
		if p, err := os.FindProcess(os.Getpid()); err == nil && p.Signal(s) == nil {
			time.Sleep(time.Second)
		}
		code := 1
		if n, ok := s.(syscall.Signal); ok {
			code = 128 + int(n)
		}
		os.Exit(code)
	}()
}

// removeTracked deletes everything tracked. An engine run may still be
// writing into its folder, so a folder that fills up again is tried again.
func removeTracked() {
	mu.Lock()
	defer mu.Unlock()
	for try := 0; try < 5; try++ {
		left := false
		for p := range paths {
			os.RemoveAll(p)
			if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
				left = true
			}
		}
		if !left {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}
