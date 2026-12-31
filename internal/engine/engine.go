// Package engine runs the embedded why-hwp-engine WebAssembly module (rhwp
// and resvg built for wasm32-wasip1) with wazero, so conversion and SVG
// rendering need no external program.
//
// A call whose ctx ends returns at once, but the engine run it started goes
// on to its end in the background, using CPU until then; a long-lived
// process that times calls out may see that load pile up.
package engine

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jollaman999/why-hwp/internal/filelock"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/tetratelabs/wazero/sys"
)

// engineGz is the gzip-compressed engine module.
//
//go:embed engine.wasm.gz
var engineGz []byte

// engineSum is the SHA-256 of engineGz, the compressed file as committed,
// in sha256sum format ("<hex>  engine.wasm.gz"); only the first field is
// read. The decompressed module is covered by the gzip CRC-32.
//
//go:embed engine.wasm.gz.sha256
var engineSum string

// Exit codes of the engine module.
const (
	exitOK    = 0
	exitFail  = 1
	exitUsage = 2
)

// engine is a compiled module ready to be instantiated any number of
// times, concurrently.
type engine struct {
	rt  wazero.Runtime
	mod wazero.CompiledModule
}

// userCacheDir is the root of the compilation and font caches. Tests point
// it at a temporary directory.
var userCacheDir = os.UserCacheDir

// loader compiles the engine once, in the background, so that a caller
// whose ctx ends first can return while the compilation goes on and fills
// the compilation cache for the next caller.
type loader struct {
	compile func() (*engine, error)
	once    sync.Once
	done    chan struct{}
	e       *engine
	err     error
}

func newLoader(compile func() (*engine, error)) *loader {
	return &loader{compile: compile, done: make(chan struct{})}
}

// get starts the compilation on first use and waits for it or for ctx,
// whichever comes first. Every caller gets the result of the same single
// compilation.
func (l *loader) get(ctx context.Context) (*engine, error) {
	l.once.Do(func() {
		go func() {
			defer close(l.done)
			l.e, l.err = l.compile()
		}()
	})
	select {
	case <-l.done:
		return l.e, l.err
	case <-ctx.Done():
		select {
		case <-l.done:
			return l.e, l.err
		default:
		}
		return nil, fmt.Errorf("engine: compile: %w", ctx.Err())
	}
}

// compileEmbedded unpacks and compiles the embedded module.
func compileEmbedded() (*engine, error) {
	wasm, err := unpack(engineGz, engineSum)
	if err != nil {
		return nil, err
	}
	return compileCached(context.Background(), wasm, compileCacheRoot(), cacheKey(engineSum))
}

// compileCached compiles wasm with the compilation cache root/key. It first
// sets the modification time of root/key to now, marking the directory as in
// use so that removeOldCaches in a process of another build leaves it alone
// while this compile runs. Once the compile has succeeded and left its entry
// there, the caches of other builds in root are deleted. root "" compiles
// without a cache.
func compileCached(ctx context.Context, wasm []byte, root, key string) (*engine, error) {
	dir := ""
	if root != "" {
		dir = filepath.Join(root, key)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			dir = ""
		} else {
			now := time.Now()
			os.Chtimes(dir, now, now)
			removeStaleTemp(dir, now)
		}
	}
	if dir != "" && !hasCacheEntry(dir) {
		// Processes started together on an empty cache would each compile;
		// the others wait here and then read the entry of the first. A lock
		// that cannot be had costs only that.
		lctx, cancel := context.WithTimeout(ctx, compileLockWait)
		if unlock, err := filelock.Lock(lctx, filepath.Join(dir, "lock")); err == nil {
			defer unlock()
		}
		cancel()
	}
	e, err := newEngine(ctx, wasm, dir)
	if err != nil && dir != "" {
		// wazero reports a damaged cache entry, and one it cannot write, as
		// a failed compile, and would do so on every run. The cache only
		// saves time: drop what it holds and compile without it.
		cerr := err
		if e, err = newEngine(ctx, wasm, ""); err != nil {
			return nil, err
		}
		removeEntries(dir)
		Warn(fmt.Sprintf("the engine's compile cache %s cannot be used, so the engine was compiled without it: %v", dir, cerr))
		return e, nil
	}
	if err != nil {
		return nil, err
	}
	if dir != "" && hasCacheEntry(dir) {
		removeOldCaches(root, key, time.Now())
	}
	return e, nil
}

var engineLoader = newLoader(compileEmbedded)

// get returns the process-wide engine, compiling it on first use. A done
// ctx returns ctx's error without waiting for the compilation to finish.
func get(ctx context.Context) (*engine, error) {
	return engineLoader.get(ctx)
}

// unpack checks gz against the sha256sum line sum and decompresses it.
func unpack(gz []byte, sum string) ([]byte, error) {
	if len(gz) == 0 {
		return nil, errors.New("engine: embedded engine.wasm.gz is empty")
	}
	if err := verifySHA256(gz, sum); err != nil {
		return nil, fmt.Errorf("engine: engine.wasm.gz: %w", err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, fmt.Errorf("engine: engine.wasm.gz: %w", err)
	}
	wasm, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("engine: engine.wasm.gz: %w", err)
	}
	return wasm, nil
}

// verifySHA256 compares the SHA-256 of data with the first field of sum.
func verifySHA256(data []byte, sum string) error {
	fields := strings.Fields(sum)
	if len(fields) == 0 {
		return errors.New("checksum file is empty")
	}
	want := strings.ToLower(fields[0])
	if _, err := hex.DecodeString(want); err != nil || len(want) != 2*sha256.Size {
		return fmt.Errorf("checksum %q is not a SHA-256 hex digest", fields[0])
	}
	h := sha256.Sum256(data)
	if got := hex.EncodeToString(h[:]); got != want {
		return fmt.Errorf("SHA-256 %s does not match checksum %s", got, want)
	}
	return nil
}

// compileCacheRoot returns the root of the wazero compilation caches,
// why-hwp/wazero in the user cache folder, or "" when there is no user cache
// folder. Each engine build has its own directory in it, named by cacheKey.
func compileCacheRoot() string {
	base, err := userCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(base, "why-hwp", "wazero")
}

// cacheKey names the compilation cache directory of one engine build: the
// first 16 hex digits of the SHA-256 of the engine checksum sum, the wazero
// version and runtimeOptions. A new engine, a new wazero or new compile
// options get a new directory, so every other directory beside it belongs
// to another build.
func cacheKey(sum string) string {
	var id string
	if fields := strings.Fields(sum); len(fields) > 0 {
		id = strings.ToLower(fields[0])
	}
	h := sha256.Sum256([]byte(id + "\x00" + wazeroVersion() + "\x00" + runtimeOptions))
	return hex.EncodeToString(h[:8])
}

// wazeroVersion returns the version of the wazero module this program was
// built with, or "" when the build information has none.
func wazeroVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, dep := range info.Deps {
		if dep.Path != "github.com/tetratelabs/wazero" {
			continue
		}
		if dep.Replace != nil {
			dep = dep.Replace
		}
		return dep.Path + "@" + dep.Version + " " + dep.Sum
	}
	return ""
}

// compileLockWait is how long a process waits for another one that compiles
// the engine before it compiles on its own.
const compileLockWait = 5 * time.Minute

// removeEntries deletes what wazero wrote to the cache directory dir. Errors
// are ignored.
func removeEntries(dir string) {
	ents, _ := os.ReadDir(dir)
	for _, ent := range ents {
		if ent.IsDir() {
			os.RemoveAll(filepath.Join(dir, ent.Name()))
		}
	}
}

// hasCacheEntry reports whether dir holds a finished cache entry: a regular
// file, not a "*.tmp" one, in one of its direct subdirectories (wazero writes
// to dir/wazero-<version>-<arch>-<os>/<hex>).
func hasCacheEntry(dir string) bool {
	subs, _ := os.ReadDir(dir)
	for _, sub := range subs {
		if !sub.IsDir() {
			continue
		}
		ents, _ := os.ReadDir(filepath.Join(dir, sub.Name()))
		for _, ent := range ents {
			if ent.Type().IsRegular() && !strings.HasSuffix(ent.Name(), ".tmp") {
				return true
			}
		}
	}
	return false
}

// removeOldCaches deletes everything in root, the compilation cache root,
// except the directory keep: the caches of other engine builds and the
// wazero-<version>-<arch>-<os> directories that older releases wrote straight
// into root. Symbolic links are removed, not followed. An entry modified
// within staleTempAge is left alone, since a process of another build may be
// compiling into it: compileCached marks its directory in use by setting its
// modification time when it starts, and a compile is assumed to take less
// than staleTempAge. A directory or file holding a "*.tmp" file younger than
// staleTempAge is left alone too, since another process may be writing it
// (releases before the in-use mark write only that). Errors are ignored.
//
// Another release may still be reading an entry deleted here: Linux and
// macOS keep an open file readable after it is deleted, Windows may refuse
// the deletion, and either way that release only compiles again next time.
func removeOldCaches(root, keep string, now time.Time) {
	ents, _ := os.ReadDir(root)
	for _, ent := range ents {
		if ent.Name() == keep {
			continue
		}
		p := filepath.Join(root, ent.Name())
		if ent.Type()&os.ModeSymlink == 0 && (recentlyModified(ent, now) || hasFreshTemp(p, now)) {
			continue
		}
		if ent.IsDir() {
			os.RemoveAll(p)
		} else {
			os.Remove(p)
		}
	}
}

// recentlyModified reports whether ent was modified not longer than
// staleTempAge before now.
func recentlyModified(ent fs.DirEntry, now time.Time) bool {
	info, err := ent.Info()
	return err == nil && now.Sub(info.ModTime()) <= staleTempAge
}

// hasFreshTemp reports whether p is, or is a directory holding, a "*.tmp"
// regular file not older than staleTempAge. Symbolic links are not followed.
func hasFreshTemp(p string, now time.Time) bool {
	fresh := false
	filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
		if err != nil || fresh {
			return nil
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(d.Name(), ".tmp") {
			return nil
		}
		if info, err := d.Info(); err == nil && now.Sub(info.ModTime()) <= staleTempAge {
			fresh = true
			return filepath.SkipAll
		}
		return nil
	})
	return fresh
}

// staleTempAge is how old a "*.tmp" file in the compilation cache must be
// before removeStaleTemp deletes it, and how long ago the cache directory of
// another build must have been marked in use before removeOldCaches deletes
// it. Younger ones may still be written by another process; a compile is
// assumed to take less than this.
const staleTempAge = time.Hour

// removeStaleTemp deletes "*.tmp" regular files older than staleTempAge in
// dir and in its direct subdirectories (wazero writes its cache entries to
// dir/wazero-<version>-<arch>-<os>/ through a temporary file and a rename,
// and a process that exits mid-write leaves the temporary file behind).
// Errors are ignored.
func removeStaleTemp(dir string, now time.Time) {
	dirs := []string{dir}
	ents, _ := os.ReadDir(dir)
	for _, ent := range ents {
		if ent.IsDir() {
			dirs = append(dirs, filepath.Join(dir, ent.Name()))
		}
	}
	for _, d := range dirs {
		ents, _ := os.ReadDir(d)
		for _, ent := range ents {
			if !ent.Type().IsRegular() || !strings.HasSuffix(ent.Name(), ".tmp") {
				continue
			}
			info, err := ent.Info()
			if err != nil || now.Sub(info.ModTime()) <= staleTempAge {
				continue
			}
			os.Remove(filepath.Join(d, ent.Name()))
		}
	}
}

// runtimeOptions names the runtime options that change the compiled code,
// for cacheKey. wazero keys its cache entries on them too, but in the same
// directory, so an entry compiled with other options would stay behind.
const runtimeOptions = "close-on-context-done=false"

// maxCompileWorkers bounds the threads that compile the engine. Each holds
// what it compiles in memory: eight take about 0.9 GB together, one 0.4 GB.
const maxCompileWorkers = 8

// newEngine compiles wasm once. cacheDir "" disables the compilation cache.
//
// WithCloseOnContextDone is left off: with it, wazero v1.12.0 compiles a
// call out of the native code into Go at every loop header
// (frontend/lower.go, handled at call_engine.go ExitCodeCheckModuleExitCode)
// to see whether the module was closed, which made a long pdf conversion
// about four times slower. Callers time runs out with detach instead.
func newEngine(ctx context.Context, wasm []byte, cacheDir string) (*engine, error) {
	cfg := wazero.NewRuntimeConfig()
	if cacheDir != "" {
		if cache, err := wazero.NewCompilationCacheWithDir(cacheDir); err == nil {
			cfg = cfg.WithCompilationCache(cache)
		}
	}
	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		rt.Close(ctx)
		return nil, fmt.Errorf("engine: wasi: %w", err)
	}
	if _, err := rt.NewHostModuleBuilder("why_hwp").
		NewFunctionBuilder().WithFunc(hostSHA256).Export("sha256").
		Instantiate(ctx); err != nil {
		rt.Close(ctx)
		return nil, fmt.Errorf("engine: host functions: %w", err)
	}
	mod, err := rt.CompileModule(experimental.WithCompilationWorkers(ctx, min(runtime.GOMAXPROCS(0), maxCompileWorkers)), wasm)
	if err != nil {
		rt.Close(ctx)
		return nil, fmt.Errorf("engine: compile: %w", err)
	}
	return &engine{rt: rt, mod: mod}, nil
}

// hostSHA256 writes the SHA-256 of two pieces of the module's memory, joined,
// to out. The engine hashes whole font files, tens of megabytes each, to tell
// them apart; Go does that several times faster than the module can.
func hostSHA256(_ context.Context, m api.Module, data, size, tail, tailSize, out uint32) {
	h := sha256.New()
	for _, p := range [][2]uint32{{data, size}, {tail, tailSize}} {
		b, ok := m.Memory().Read(p[0], p[1])
		if !ok {
			panic("sha256: data out of range")
		}
		h.Write(b)
	}
	if !m.Memory().Write(out, h.Sum(nil)) {
		panic("sha256: out of range")
	}
}

// mount maps a host directory to a guest path. Mounts with fontPath set are
// passed to rhwp as font directories.
type mount struct {
	host, guest string
	readOnly    bool
	fontPath    bool
}

// run executes the module with args (the subcommand and its arguments) and
// returns its stdout. Exit code 1 and 2 become errors carrying the last
// stderr line. A ctx already done returns its error without starting the
// module; one that ends later does not stop the module.
func (e *engine) run(ctx context.Context, args []string, mounts []mount) ([]byte, error) {
	sub := "module"
	if len(args) > 0 {
		sub = args[0]
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("engine %s: %w", sub, err)
	}
	fs := wazero.NewFSConfig()
	var fontPath []string
	for _, m := range mounts {
		if m.fontPath {
			fontPath = append(fontPath, m.guest)
		}
		if m.readOnly {
			fs = fs.WithReadOnlyDirMount(m.host, m.guest)
		} else {
			fs = fs.WithDirMount(m.host, m.guest)
		}
	}
	var stdout, stderr bytes.Buffer
	cfg := wazero.NewModuleConfig().
		WithName("").
		WithArgs(append([]string{"why-hwp-engine"}, args...)...).
		WithEnv("HOME", "/home").
		WithEnv("RHWP_WEBFONT_OFFLINE", "1").
		WithEnv("WHY_HWP_TZ_OFFSET_MIN", strconv.Itoa(tzOffsetMin(time.Now()))).
		WithFSConfig(fs).
		WithStdout(&stdout).
		WithStderr(&stderr).
		WithSysWalltime().
		WithSysNanotime().
		WithSysNanosleep().
		WithRandSource(rand.Reader)

	if len(fontPath) > 0 {
		cfg = cfg.WithEnv(hostFontEnv, strings.Join(fontPath, ":"))
	}

	defer holdGC()()
	mod, err := e.rt.InstantiateModule(experimental.WithMemoryAllocator(ctx, experimental.MemoryAllocatorFunc(newMemory)), e.mod, cfg)
	if mod != nil {
		mod.Close(context.Background())
	}
	if err == nil {
		warnLeftOut(ctx, stderr.String())
		return stdout.Bytes(), nil
	}
	msg := lastLine(stderr.String())
	var exit *sys.ExitError
	if errors.As(err, &exit) {
		switch exit.ExitCode() {
		case exitOK:
			warnLeftOut(ctx, stderr.String())
			return stdout.Bytes(), nil
		case exitFail:
			if msg == "" {
				msg = "failed"
			}
			return nil, fmt.Errorf("engine %s: %s", sub, msg)
		case exitUsage:
			return nil, fmt.Errorf("engine %s: usage error: %s", sub, msg)
		}
		return nil, fmt.Errorf("engine %s: exit code %d: %s", sub, exit.ExitCode(), msg)
	}
	if msg != "" {
		return nil, fmt.Errorf("engine %s: %v: %s", sub, err, msg)
	}
	return nil, fmt.Errorf("engine %s: %w", sub, err)
}

// warnLeftOut passes what the module says on stderr about pictures and links
// it left out to Warn, each line once. Fonts are reported by missingFonts.
func warnLeftOut(ctx context.Context, stderr string) {
	if ctx.Err() != nil {
		return // nobody waits for this run any more
	}
	seen := map[string]bool{}
	for line := range strings.Lines(stderr) {
		msg, ok := strings.CutPrefix(strings.TrimSpace(line), "why-hwp-engine: warning: ")
		if ok && !strings.Contains(msg, "font") && !seen[msg] {
			seen[msg] = true
			Warn(msg)
		}
	}
}

// lastLine returns the last non-blank line of s, trimmed.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// tzOffsetMin returns the UTC offset of t's zone in minutes (KST is 540).
func tzOffsetMin(t time.Time) int {
	_, off := t.Zone()
	return off / 60
}
