package snapshot

import (
	"bufio"
	"context"
	"io"
	"io/fs"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

// File is one recorded file: its Git mode and blob ID.
type File struct{ Mode, ID string }

func files(entries map[string]entry) map[string]File {
	out := make(map[string]File, len(entries))
	for name, e := range entries {
		out[name] = File{e.mode, e.oid}
	}
	return out
}

// SavedFiles lists a snapshot in an existing store without opening its work directory.
func SavedFiles(ctx context.Context, dir, id string) (map[string]File, error) {
	r, err := comparisonRepo(dir)
	if err != nil {
		return nil, err
	}
	entries, err := r.listTree(ctx, id)
	return files(entries), err
}

// StatCache remembers the blob ID of each file a scan hashed, by size, modification
// time and mode, so the next scan of the same work directory reads only changed files.
type StatCache struct {
	mu   sync.Mutex
	last map[string]stamp
	next map[string]stamp
}

type stamp struct {
	size     int64
	modified time.Time
	mode, id string
}

// A file modified this close to the scan could change again within the same
// timestamp, so it is hashed again next time (Git's racy-clean rule).
const racyWindow = 2 * time.Second

func (c *StatCache) known(name, mode string, info fs.FileInfo) (string, bool) {
	if c == nil {
		return "", false
	}
	s, ok := c.last[name]
	if !ok || s.size != info.Size() || !s.modified.Equal(info.ModTime()) || s.mode != mode {
		return "", false
	}
	c.next[name] = s
	return s.id, true
}

func (c *StatCache) record(name, mode string, info fs.FileInfo, id string) {
	if c != nil && time.Since(info.ModTime()) > racyWindow {
		c.next[name] = stamp{info.Size(), info.ModTime(), mode, id}
	}
}

// WorkFiles lists the work directory as Snapshot would record it, without writing objects.
// The cache keeps only the files this scan saw.
func (r *Repo) WorkFiles(ctx context.Context, cache *StatCache) (map[string]File, error) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.next = make(map[string]stamp, len(cache.last))
	inv := inventory{files: make(map[string]entry), stamps: cache}
	err := r.scanInto(ctx, &inv, nil)
	if err == nil {
		cache.last = cache.next
	}
	cache.next = nil
	return files(inv.files), err
}

// Blob is a stored file's content, or only its size when it is over the read limit.
type Blob struct {
	Data []byte
	Size int64
}

// ReadBlobs reads blobs from an existing store in one Git process. A blob larger
// than limit comes back with its size and no data.
func ReadBlobs(ctx context.Context, dir string, ids []string, limit int64) (map[string]Blob, error) {
	out := make(map[string]Blob, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	for _, id := range ids {
		if err := checkID(id); err != nil {
			return nil, err
		}
	}
	r, err := comparisonRepo(dir)
	if err != nil {
		return nil, err
	}
	cmd := r.command(ctx, "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(strings.Join(ids, "\n") + "\n")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	read := func() error {
		br := bufio.NewReader(stdout)
		for range ids {
			id, blob, err := readBlob(br, limit)
			if err != nil {
				return err
			}
			out[id] = blob
		}
		return nil
	}
	readErr := read()
	if readErr != nil {
		cmd.Process.Kill()
	}
	if err := cmd.Wait(); readErr == nil && err != nil {
		readErr = err
	}
	return out, readErr
}

// readBlob reads one object of `git cat-file --batch` output, keeping its data only
// when it is within limit.
func readBlob(br *bufio.Reader, limit int64) (string, Blob, error) {
	header, err := br.ReadString('\n')
	if err != nil {
		return "", Blob{}, err
	}
	f := strings.Fields(header)
	if len(f) != 3 || f[1] != "blob" {
		return "", Blob{}, lang.Errorf("스냅샷 객체를 읽을 수 없음: %s", strings.TrimSpace(header))
	}
	size, err := strconv.Atoi(f[2])
	if err != nil {
		return "", Blob{}, err
	}
	if int64(size) > limit {
		_, err := br.Discard(size + 1)
		return f[0], Blob{Size: int64(size)}, err
	}
	data := make([]byte, size+1) // the trailing newline after each object
	_, err = io.ReadFull(br, data)
	return f[0], Blob{data[:size], int64(size)}, err
}
