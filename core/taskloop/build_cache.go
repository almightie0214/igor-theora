package taskloop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// The seed is private to one execution and one verified base. A changed
// checkout, a restart or an earlier definition pass without files starts cold.
type buildSeed struct {
	base    string
	entries []buildEntry
}

type buildEntry struct {
	name   string
	size   int64
	digest [sha256.Size]byte
}

var goCacheFile = regexp.MustCompile("^[0-9a-f]{64}-[ad]$")

// Collect only Go's action indices and content-addressed data. Never keep
// module directories, worker state, links or files from candidate runs.
func (r *run) keepBuild(cache string) {
	dir := filepath.Join(cache, "go-build")
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	entries, err := indexBuild(root)
	root.Close()
	if err != nil || len(entries) == 0 {
		return
	}
	if os.Rename(dir, filepath.Join(filepath.Dir(r.work), "base-build")) == nil {
		r.buildSeed = &buildSeed{r.base, entries}
	}
}

func indexBuild(root *os.Root) ([]buildEntry, error) {
	var entries []buildEntry
	var total int64
	err := fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != "." && len(path) != 2 {
				return fs.SkipDir
			}
			return nil
		}
		name := d.Name()
		if !d.Type().IsRegular() || !goCacheFile.MatchString(name) || path != name[:2]+"/"+name {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		if total > 2<<30 || len(entries) >= 32768 {
			return errors.New("build cache exceeds reuse budget")
		}
		entry := buildEntry{name: filepath.FromSlash(path), size: info.Size()}
		if name[65] == 'd' {
			_, err = hex.Decode(entry.digest[:], []byte(name[:64]))
		} else {
			if info.Size() > 512 {
				return nil
			}
			var b []byte
			b, err = root.ReadFile(entry.name)
			entry.digest = sha256.Sum256(b)
		}
		entries = append(entries, entry)
		return err
	})
	return entries, err
}

// Go keys builds by their module source paths. Recreate the same empty
// directory for sequential checks. Review workers always have their own cache.
func (r *run) checkCache(ctx context.Context, readOnly bool) (string, error) {
	parent := filepath.Dir(r.work)
	if readOnly {
		return os.MkdirTemp(parent, "cache-")
	}
	cache := filepath.Join(parent, "gate-cache")
	if err := os.Mkdir(cache, 0700); err != nil {
		return "", err
	}
	seed := r.buildSeed
	if seed == nil || seed.base != r.base {
		return cache, nil
	}
	dest := filepath.Join(cache, "go-build")
	if err := seed.restore(ctx, filepath.Join(parent, "base-build"), dest); err != nil {
		r.buildSeed = nil
		fmt.Fprintln(r.opts.Progress, "빌드 캐시 재사용 생략", err)
		if cleanup := fileio.RemoveAll(dest); cleanup != nil || ctx.Err() != nil {
			return "", errors.Join(err, cleanup, fileio.RemoveAll(cache))
		}
	}
	return cache, nil
}

func (seed *buildSeed) restore(ctx context.Context, dir, dest string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var fail sync.Once
	for n := range 6 {
		wg.Go(func() {
			buf := make([]byte, 128<<10)
			for i := n; i < len(seed.entries) && ctx.Err() == nil; i += 6 {
				if e := seed.entries[i].copy(root, dest, buf); e != nil {
					fail.Do(func() { err = e; cancel() })
					return
				}
			}
		})
	}
	wg.Wait()
	if err != nil || ctx.Err() != nil {
		return errors.Join(err, ctx.Err())
	}
	// This is the same expiration marker used by go clean -testcache.
	// A cache hit can avoid compilation but must never stand in for test execution.
	return os.WriteFile(filepath.Join(dest, "testexpire.txt"), fmt.Appendf(nil, "%d\n", time.Now().UnixNano()), 0600)
}

func (entry buildEntry) copy(root *os.Root, dest string, buf []byte) error {
	source, err := root.Open(entry.name)
	if err != nil {
		return err
	}
	defer source.Close()
	name := filepath.Join(dest, entry.name)
	if err = os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.CopyBuffer(io.MultiWriter(file, h), io.LimitReader(source, entry.size+1), buf)
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	if n != entry.size || [sha256.Size]byte(h.Sum(nil)) != entry.digest {
		return fmt.Errorf("invalid build cache entry %s", entry.name)
	}
	return nil
}
