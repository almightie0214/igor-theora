package snapshot

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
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

// WorkFiles lists the work directory as Snapshot would record it, without writing objects.
func (r *Repo) WorkFiles(ctx context.Context) (map[string]File, error) {
	inv, err := r.scan(ctx, nil)
	return files(inv.files), err
}

// ReadBlobs reads blobs from an existing store in one Git process.
func ReadBlobs(ctx context.Context, dir string, ids []string) (map[string][]byte, error) {
	out := make(map[string][]byte, len(ids))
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
			header, err := br.ReadString('\n')
			if err != nil {
				return err
			}
			f := strings.Fields(header)
			if len(f) != 3 || f[1] != "blob" {
				return fmt.Errorf("스냅샷 객체를 읽을 수 없음: %s", strings.TrimSpace(header))
			}
			size, err := strconv.Atoi(f[2])
			if err != nil {
				return err
			}
			data := make([]byte, size+1) // the trailing newline after each object
			if _, err := io.ReadFull(br, data); err != nil {
				return err
			}
			out[f[0]] = data[:size]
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
