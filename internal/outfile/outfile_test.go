package outfile

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// onlyFiles fails when dir holds anything but names, such as a temporary
// file left behind.
func onlyFiles(t *testing.T, dir string, names ...string) {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range ents {
		got = append(got, e.Name())
	}
	if strings.Join(got, " ") != strings.Join(names, " ") {
		t.Errorf("folder holds %q, want %q", got, names)
	}
}

func TestWriteExisting(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "a")
	if err := Write(name, []byte("one"), false); err != nil {
		t.Fatal(err)
	}
	if err := Write(name, []byte("two"), false); !errors.Is(err, ErrExist) {
		t.Fatalf("second write: %v, want ErrExist", err)
	}
	if got := read(t, name); got != "one" {
		t.Fatalf("content %q after a refused write", got)
	}
	if err := Write(name, []byte("three"), true); err != nil {
		t.Fatal(err)
	}
	if got := read(t, name); got != "three" {
		t.Fatalf("content %q after a forced write", got)
	}
	onlyFiles(t, dir, "a")
}

// The file appears while the output is still being produced, as when two
// programs write the same name.
func TestCreatedMeanwhile(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "a")
	err := write(name, false, func(w io.Writer) error {
		if err := os.WriteFile(name, []byte("other"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := w.Write([]byte("mine"))
		return err
	})
	if !errors.Is(err, ErrExist) {
		t.Fatalf("err = %v, want ErrExist", err)
	}
	if got := read(t, name); got != "other" {
		t.Fatalf("content %q, the other program's file was replaced", got)
	}
	onlyFiles(t, dir, "a")
}

func TestConcurrentWritersOneWins(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "a")
	const n = 16
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = Write(name, []byte(strings.Repeat(string(rune('a'+i)), 1000)), false)
		}()
	}
	wg.Wait()
	winner := -1
	for i, err := range errs {
		if err == nil {
			if winner >= 0 {
				t.Fatalf("writers %d and %d both succeeded", winner, i)
			}
			winner = i
		} else if !errors.Is(err, ErrExist) {
			t.Errorf("writer %d: %v", i, err)
		}
	}
	if winner < 0 {
		t.Fatal("no writer succeeded")
	}
	if got := read(t, name); got != strings.Repeat(string(rune('a'+winner)), 1000) {
		t.Errorf("content is not the winner's")
	}
	onlyFiles(t, dir, "a")
}

// With force the writers replace each other's file and all succeed. Windows
// refuses a rename while another one of the same name is under way.
func TestConcurrentForcedWriters(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "out.txt")
	var wg sync.WaitGroup
	errs := make([]error, 16)
	for i := range errs {
		wg.Go(func() {
			for range 20 {
				if err := Write(name, []byte(strings.Repeat(string(rune('a'+i)), 1000)), true); err != nil {
					errs[i] = err
				}
			}
		})
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("writer %d: %v", i, err)
		}
	}
	if got := read(t, name); len(got) != 1000 || strings.Trim(got, got[:1]) != "" {
		t.Errorf("mixed or cut output of %d bytes", len(got))
	}
	onlyFiles(t, dir, "out.txt")
}

func TestFailedWriteKeepsOld(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "a")
	if err := Write(name, []byte("old"), false); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	err := Copy(name, io.MultiReader(strings.NewReader("half"), errReader{boom}), true)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if got := read(t, name); got != "old" {
		t.Fatalf("content %q after a failed write", got)
	}
	onlyFiles(t, dir, "a")
}

type errReader struct{ err error }

func (r errReader) Read([]byte) (int, error) { return 0, r.err }

func TestForceKeepsModeAndLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes and symbolic links")
	}
	dir := t.TempDir()
	name, link := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if err := os.WriteFile(name, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a", link); err != nil {
		t.Fatal(err)
	}
	if err := Write(link, []byte("new"), true); err != nil {
		t.Fatal(err)
	}
	if got := read(t, name); got != "new" {
		t.Errorf("link target holds %q", got)
	}
	st, err := os.Lstat(name)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o640 {
		t.Errorf("mode %v, want 0640", st.Mode())
	}
	if st, err := os.Lstat(link); err != nil || st.Mode()&fs.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v %v", st.Mode(), err)
	}
}
