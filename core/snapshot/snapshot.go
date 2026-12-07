package snapshot

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type inventory struct {
	files     map[string]entry
	dirs      []string // parents before children
	protected []string // roots pruned by the walk
	remove    []string // non-directory entries to unlink during restore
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
	buf := make([]byte, 64<<10)
	err := filepath.WalkDir(r.work, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == r.work {
			if !d.IsDir() {
				return fmt.Errorf("work directory was replaced: %s", path)
			}
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(r.work, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if r.Excluded(name) {
			inv.protected = append(inv.protected, name)
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			inv.dirs = append(inv.dirs, name)
			return nil
		}
		if _, keep := restoring[name]; restoring != nil && !keep {
			// Unlink extra entries without opening them, including FIFOs and sockets.
			inv.remove = append(inv.remove, name)
			return nil
		}
		return inv.scanFile(path, name, d, restoring != nil, buf)
	})
	return inv, err
}

func (inv *inventory) scanFile(path, name string, d fs.DirEntry, restoring bool, buf []byte) error {
	info, err := d.Info()
	if err != nil {
		return err
	}
	mode := "100644"
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		mode = "120000"
	case !info.Mode().IsRegular():
		if restoring {
			inv.remove = append(inv.remove, name)
			return nil
		}
		return fmt.Errorf("unsupported file type at %q: %s", name, info.Mode())
	case info.Mode().Perm()&0100 != 0:
		mode = "100755"
	}
	f, size, err := content(path, mode)
	if err != nil {
		return err
	}
	h := sha1.New() // Git SHA-1 blob identity includes the header.
	fmt.Fprintf(h, "blob %d\x00", size)
	n, err := io.CopyBuffer(h, struct{ io.Reader }{f}, buf)
	f.Close()
	if err != nil {
		return err
	}
	if n != size {
		return fmt.Errorf("file changed during snapshot: %q", name)
	}
	inv.files[name] = entry{mode, hex.EncodeToString(h.Sum(nil))}
	return nil
}

// Snapshot records regular files, executable bits and symlink targets. Empty
// directories have no Git representation. Identical consecutive trees share an ID.
func (r *Repo) Snapshot(ctx context.Context) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	parent, err := r.Tip(ctx)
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
	w := bufio.NewWriter(in)
	err = r.writeCommit(w, parent, previous, inv.files)
	in.Close()
	waitErr := cmd.Wait()
	if err != nil || waitErr != nil {
		return "", fmt.Errorf("import snapshot: %w: %s", errors.Join(err, waitErr), stderr.String())
	}
	id := strings.TrimSpace(stdout.String())
	return id, checkID(id)
}

// A counted data block and a C-quoted pathname keep file bytes and names out
// of the fast-import command language. --done prevents a partial publication.
var quotePath = strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n", "\r", "\\r", "\t", "\\t")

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
			return err
		}
		fmt.Fprintf(w, "M %s inline \"%s\"\ndata %d\n", e.mode, quotePath.Replace(name), n)
		_, err = io.CopyN(w, f, n)
		f.Close()
		if err != nil {
			return err
		}
		w.WriteByte('\n')
	}
	w.WriteString("\nget-mark :1\ndone\n")
	return w.Flush()
}

// Tip returns the last committed snapshot, or an empty ID before the first snapshot.
func (r *Repo) Tip(ctx context.Context) (string, error) {
	out, err := r.output(ctx, "rev-parse", "--verify", "--quiet", r.ref)
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 {
		return "", nil
	}
	return strings.TrimSpace(string(out)), err
}
