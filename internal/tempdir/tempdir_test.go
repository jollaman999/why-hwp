package tempdir

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestRemoveStale checks that only the folders of New unmodified for more
// than staleAge are deleted, and that symbolic links, files and other
// names are left alone.
func TestRemoveStale(t *testing.T) {
	tmp := t.TempDir()
	now := time.Now()
	old := now.Add(-staleAge - time.Minute)
	young := now.Add(-staleAge + time.Minute)
	target := t.TempDir()
	keepFile := filepath.Join(target, "keep")
	if err := os.WriteFile(keepFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	mk := func(name string, mtime time.Time) string {
		p := filepath.Join(tmp, name)
		if err := os.MkdirAll(filepath.Join(p, "out"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mtime, mtime); err != nil {
			t.Fatal(err)
		}
		return p
	}
	var gone []string
	for _, k := range kinds {
		gone = append(gone, mk(Prefix+k+"old", old))
	}
	kept := []string{mk(Prefix+"engine-young", young), mk("other-old", old), mk(Prefix+"notes", old)}
	file := filepath.Join(tmp, Prefix+"engine-file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	kept = append(kept, file)
	link := filepath.Join(tmp, Prefix+"engine-link")
	if err := os.Symlink(target, link); err == nil {
		kept = append(kept, link)
	}

	removeStale(tmp, now)
	for _, p := range gone {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s not removed: %v", p, err)
		}
	}
	for _, p := range kept {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s removed: %v", p, err)
		}
	}
	if _, err := os.Stat(keepFile); err != nil {
		t.Errorf("file behind a symbolic link removed: %v", err)
	}
	removeStale(filepath.Join(tmp, "missing"), now)
}

func TestTracked(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("TMP", os.Getenv("TMPDIR"))
	dir, remove, err := New("apply")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "x.tmp")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	untrack := Track(file)
	removeTracked()
	for _, p := range []string{dir, file} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s left behind: %v", p, err)
		}
	}
	untrack()
	for range 2 {
		if err := remove(); err != nil {
			t.Error(err)
		}
	}
	if len(paths) != 0 {
		t.Errorf("still tracked: %v", paths)
	}
}
