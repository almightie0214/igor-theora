package snapshot

import (
	"bytes"
	"context"
	"errors"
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
	args := []string{"diff-tree", "-r", "--no-commit-id", "--find-renames", "--no-ext-diff", "--no-textconv",
		from + "^{tree}", to + "^{tree}"}
	out, err := r.output(ctx, append(args, "--name-status", "-z", "--")...)
	if err != nil {
		return Diff{}, err
	}
	var diff Diff
	fields := strings.Split(string(out), "\x00")
	for len(fields) > 1 {
		if len(fields) < 3 || fields[0] == "" {
			return Diff{}, errors.New("invalid Git name-status output")
		}
		c := Change{Status: fields[0][:1], Path: fields[1]}
		fields = fields[2:]
		if c.Status == "R" {
			if len(fields) < 2 {
				return Diff{}, errors.New("missing Git rename destination")
			}
			c.OldPath, c.Path = c.Path, fields[0]
			fields = fields[1:]
		} else if c.Status == "T" {
			c.Status = "M"
		}
		diff.Changes = append(diff.Changes, c)
	}
	if maxBytes == 0 { // callers that want only the path list skip the patch run
		diff.Truncated = len(diff.Changes) > 0
		return diff, nil
	}
	patch := patchBuffer{limit: maxBytes}
	err = r.run(ctx, &patch, append(args, "-p", "--binary", "--")...)
	diff.Patch, diff.Truncated = patch.buf.Bytes(), patch.truncated
	return diff, err
}
