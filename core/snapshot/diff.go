package snapshot

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
)

type Change struct {
	Status  string // A, M, D or R (a file type change is M)
	Path    string
	OldPath string // source of a rename
}

type Diff struct {
	Changes   []Change
	Patch     []byte
	Truncated bool
}

type patchBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *patchBuffer) Write(p []byte) (int, error) {
	n := min(len(p), b.limit-b.buf.Len())
	b.truncated = b.truncated || n < len(p)
	b.buf.Write(p[:n])
	return len(p), nil
}

// Diff returns every changed path and at most maxBytes of the raw Git patch.
func (r *Repo) Diff(ctx context.Context, from, to string, maxBytes int) (Diff, error) {
	if err := checkID(from); err != nil {
		return Diff{}, err
	}
	if err := checkID(to); err != nil {
		return Diff{}, err
	}
	if maxBytes < 0 {
		return Diff{}, errors.New("negative patch size")
	}
	args := []string{"diff-tree", "-r", "--no-commit-id", "--find-renames", "--no-ext-diff", "--no-textconv", "-z"}
	trees := []string{from + "^{tree}", to + "^{tree}", "--"}
	var diff Diff
	if maxBytes == 0 { // callers that want only the path list skip the patch
		changes, ok := r.known.changes(from, to)
		if !ok {
			out, err := r.output(ctx, slices.Concat(args, []string{"--raw"}, trees)...)
			if err != nil {
				return Diff{}, err
			}
			if changes, err = rawChanges(out); err != nil {
				return Diff{}, err
			}
			r.known.keepChanges(from, to, changes)
		}
		diff.Changes, diff.Truncated = changes, len(changes) > 0
		return diff, nil
	}
	out := rawThenPatch{patch: patchBuffer{limit: maxBytes}}
	if err := r.run(ctx, &out, slices.Concat(args, []string{"--patch-with-raw", "--binary"}, trees)...); err != nil {
		return Diff{}, err
	}
	changes, err := rawChanges(out.raw.Bytes())
	if err != nil {
		return Diff{}, err
	}
	r.known.keepChanges(from, to, changes)
	return Diff{Changes: changes, Patch: out.patch.buf.Bytes(), Truncated: out.patch.truncated}, nil
}

// rawThenPatch splits --patch-with-raw -z output: the NUL-separated raw
// fields, which are never empty, end with an empty one before the patch.
type rawThenPatch struct {
	raw   bytes.Buffer
	patch patchBuffer
	split bool
}

func (w *rawThenPatch) Write(p []byte) (int, error) {
	n := len(p)
	if !w.split {
		seen := max(w.raw.Len()-1, 0)
		w.raw.Write(p)
		i := bytes.Index(w.raw.Bytes()[seen:], []byte{0, 0})
		if i < 0 {
			return n, nil
		}
		i += seen
		p = bytes.Clone(w.raw.Bytes()[i+2:])
		w.raw.Truncate(i + 1)
		w.split = true
	}
	w.patch.Write(p)
	return n, nil
}

// rawChanges reads diff --raw -z records: ":modes ids STATUS", the path and,
// for a rename, the destination.
func rawChanges(out []byte) ([]Change, error) {
	var changes []Change
	fields := strings.Split(string(out), "\x00")
	for len(fields) > 1 {
		header := fields[0]
		if !strings.HasPrefix(header, ":") || len(fields) < 3 {
			return nil, errors.New("invalid Git raw diff output")
		}
		status := header[strings.LastIndexByte(header, ' ')+1:]
		c := Change{Status: status[:1], Path: fields[1]}
		fields = fields[2:]
		if c.Status == "R" {
			if len(fields) < 2 {
				return nil, errors.New("missing Git rename destination")
			}
			c.OldPath, c.Path = c.Path, fields[0]
			fields = fields[1:]
		} else if c.Status == "T" {
			c.Status = "M"
		}
		changes = append(changes, c)
	}
	return changes, nil
}
