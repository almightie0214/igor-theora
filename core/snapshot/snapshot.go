package snapshot

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

type inventory struct {
	files     map[string]entry
	dirs      []string // parents before children
	protected []string // excluded or base-ignored roots pruned by the walk
	remove    []string // non-directory entries to unlink during restore
	// stamps, when set, carries blob IDs over from the previous scan of an unchanged file.
	stamps *StatCache
}

func content(path, mode string) (io.ReadCloser, int64, error) {
	if mode == "120000" {
		target, err := os.Readlink(path)
		return io.NopCloser(strings.NewReader(target)), int64(len(target)), err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, info.Size(), nil
}

func (r *Repo) scan(ctx context.Context, restoring map[string]entry) (inventory, error) {
	inv := inventory{files: make(map[string]entry)}
	err := r.scanInto(ctx, &inv, restoring) // before reading inv: the scan appends to its slices
	return inv, err
}

func (r *Repo) scanInto(ctx context.Context, inv *inventory, restoring map[string]entry) error {
	files, types, err := r.walk(ctx, inv)
	if err != nil {
		return err
	}
	skip, err := r.ignored(ctx, files, false)
	if err != nil {
		return err
	}
	var unread []unreadFile
	for _, name := range inv.keep(files, skip) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, keep := restoring[name]; restoring != nil && !keep {
			// Unlink extra entries without opening them, including FIFOs and sockets.
			inv.remove = append(inv.remove, name)
			continue
		}
		f := unreadFile{name: name, path: filepath.Join(r.work, filepath.FromSlash(name))}
		if read, err := inv.scanFile(&f, types[name], restoring != nil); err != nil {
			return err
		} else if read {
			unread = append(unread, f)
		}
	}
	return inv.read(ctx, unread)
}

// walk reads the work directory one depth at a time, so the new directories of
// a depth are ignore-checked in one Git call and an ignored one is never read.
// It records directories and protected roots and returns the other entries.
func (r *Repo) walk(ctx context.Context, inv *inventory) ([]string, map[string]fs.DirEntry, error) {
	if info, err := os.Lstat(r.work); err != nil || !info.IsDir() {
		return nil, nil, cmp.Or(err, fmt.Errorf("work directory was replaced: %s", r.work))
	}
	var files []string
	types := make(map[string]fs.DirEntry)
	for level := []string{"."}; len(level) > 0; {
		var dirs []string
		for _, dir := range level {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			entries, err := os.ReadDir(filepath.Join(r.work, filepath.FromSlash(dir)))
			if err != nil {
				return nil, nil, err
			}
			if r.held != nil && apart(dir, entries, r.held) {
				r.excludes[pathKey(dir)] = true
				inv.protected = append(inv.protected, dir)
				continue
			}
			if dir != "." {
				inv.dirs = append(inv.dirs, dir)
			}
			for _, d := range entries {
				name := path.Join(dir, d.Name())
				switch {
				case r.Excluded(name):
					inv.protected = append(inv.protected, name)
				case d.IsDir():
					dirs = append(dirs, name)
				default:
					files = append(files, name)
					types[name] = d
				}
			}
		}
		skip, err := r.ignored(ctx, dirs, true)
		if err != nil {
			return nil, nil, err
		}
		level = inv.keep(dirs, skip)
	}
	return files, types, nil
}

// keep protects the skipped names, leaving them in place, and returns the rest.
func (inv *inventory) keep(names []string, skip map[string]bool) []string {
	return slices.DeleteFunc(names, func(name string) bool {
		if skip[name] {
			inv.protected = append(inv.protected, name)
		}
		return skip[name]
	})
}

// unreadFile is a file of which only its content is not known yet.
type unreadFile struct {
	name, path, mode string
	info             fs.FileInfo
}

// scanFile tells whether the file is to be read.
func (inv *inventory) scanFile(f *unreadFile, d fs.DirEntry, restoring bool) (read bool, err error) {
	if f.info, err = d.Info(); err != nil {
		return false, gone(f.name, err)
	}
	f.mode = "100644"
	switch mode := f.info.Mode(); {
	case mode&os.ModeSymlink != 0:
		f.mode = "120000"
	case !mode.IsRegular():
		if restoring {
			inv.remove = append(inv.remove, f.name)
			return false, nil
		}
		return false, fmt.Errorf("unsupported file type at %q: %s", f.name, mode)
	case mode.Perm()&0100 != 0:
		f.mode = "100755"
	}
	id, known := inv.stamps.known(f.name, f.mode, f.info)
	if known {
		inv.files[f.name] = entry{f.mode, id}
	}
	return !known, nil
}

// readers is how many files are read at once. Windows Defender holds a file that Git just checked out for some milliseconds
// when it is first opened: 4,000 of them took 13.2 seconds one after another, and 1.4 with eight at once.
const readers = 8

func (inv *inventory) read(ctx context.Context, files []unreadFile) (err error) {
	var mu sync.Mutex // of files, inv and err
	var wg sync.WaitGroup
	for range min(readers, len(files)) {
		wg.Go(func() {
			buf := make([]byte, 64<<10)
			mu.Lock()
			defer mu.Unlock()
			for err == nil && len(files) > 0 {
				f := files[0]
				files = files[1:]
				mu.Unlock()
				id, failed := f.blobID(ctx, buf)
				mu.Lock()
				if failed != nil {
					err = cmp.Or(err, failed)
					return
				}
				inv.files[f.name] = entry{f.mode, id}
				inv.stamps.record(f.name, f.mode, f.info, id)
			}
		})
	}
	wg.Wait()
	return err
}

func (f unreadFile) blobID(ctx context.Context, buf []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	r, size, err := content(f.path, f.mode)
	if err != nil {
		return "", gone(f.name, err)
	}
	h := newBlob(size)
	n, err := io.CopyBuffer(h, struct{ io.Reader }{r}, buf)
	r.Close()
	if err != nil {
		return "", err
	}
	if n != size {
		return "", Changed{[]string{f.name}}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// newBlob begins the hash that names a file in Git.
func newBlob(size int64) hash.Hash {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", size)
	return h
}

// UpdateFile keeps a worker's temporary file and rename out of concurrent
// snapshots. The callback must not call back into the repository.
func (r *Repo) UpdateFile(update func() error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return update()
}

// Snapshot records regular files, executable bits and symlink targets. Empty
// directories have no Git representation. Identical consecutive trees share an ID.
// Once the export base is set, paths its ignore rules skip are not recorded,
// except copied local files and files tracked in the base.
func (r *Repo) Snapshot(ctx context.Context) (result string, err error) {
	release, err := r.HoldObjects(ctx)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, release()) }()
	r.mu.Lock()
	defer r.mu.Unlock()

	parent, err := r.tip(ctx)
	if err != nil {
		return "", err
	}
	var previous map[string]entry
	if parent != "" {
		previous, err = r.tree(ctx, parent)
		if err != nil {
			return "", err
		}
	}
	inv, err := r.scan(ctx, nil)
	if err != nil {
		return "", err
	}
	if parent != "" && maps.Equal(inv.files, previous) {
		return parent, nil
	}
	cmd := r.command(ctx, "fast-import", "--quiet", "--done")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	// Until the import reports, the ref may or may not have moved.
	r.known.setTip("", false)
	w := bufio.NewWriter(in)
	err = r.writeCommit(w, parent, previous, inv.files)
	in.Close()
	waitErr := cmd.Wait()
	if err != nil || waitErr != nil {
		return "", fmt.Errorf("import snapshot: %w: %s", errors.Join(err, waitErr), stderr.String())
	}
	id := strings.TrimSpace(stdout.String())
	if err := checkID(id); err != nil {
		return "", err
	}
	r.known.setTip(id, true)
	r.known.keepTree(id, inv.files)
	return id, nil
}

// A counted data block and a C-quoted pathname keep file bytes and names out
// of the fast-import command language. --done prevents a partial publication.
var quotePath = strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n", "\r", "\\r", "\t", "\\t")

// writeCommit reads the files once more. It corrects those that changed since they were listed.
func (r *Repo) writeCommit(w *bufio.Writer, parent string, previous, files map[string]entry) error {
	fmt.Fprintf(w, "commit %s\nmark :1\ncommitter Theora <snapshot@localhost> %d +0000\ndata 8\nsnapshot\n", r.ref, time.Now().Unix())
	if parent != "" {
		fmt.Fprintf(w, "from %s\n", parent)
	}
	for name := range previous {
		if _, ok := files[name]; !ok {
			fmt.Fprintf(w, "D \"%s\"\n", quotePath.Replace(name))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		e := files[name]
		if previous[name] == e {
			continue
		}
		f, n, err := content(filepath.Join(r.work, filepath.FromSlash(name)), e.mode)
		if err != nil {
			return gone(name, err)
		}
		fmt.Fprintf(w, "M %s inline \"%s\"\ndata %d\n", e.mode, quotePath.Replace(name), n)
		h := newBlob(n)
		_, err = io.CopyN(io.MultiWriter(w, h), f, n)
		f.Close()
		if err == io.EOF {
			return Changed{[]string{name}}
		}
		if err != nil {
			return err
		}
		files[name] = entry{e.mode, hex.EncodeToString(h.Sum(nil))}
		w.WriteByte('\n')
	}
	w.WriteString("\nget-mark :1\ndone\n")
	return w.Flush()
}

// Tip returns the last committed snapshot, or an empty ID before the first snapshot.
func (r *Repo) Tip(ctx context.Context) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.tip(ctx)
}

// tip reads the remembered tip, or the ref. The caller holds r.mu, so no
// snapshot moves the ref between the read and the record.
func (r *Repo) tip(ctx context.Context) (string, error) {
	if tip, ok := r.known.currentTip(); ok {
		return tip, nil
	}
	out, err := r.output(ctx, "rev-parse", "--verify", "--quiet", r.ref)
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 {
		r.known.setTip("", true)
		return "", nil
	}
	if err != nil {
		return "", err
	}
	tip := strings.TrimSpace(string(out))
	r.known.setTip(tip, true)
	return tip, nil
}
