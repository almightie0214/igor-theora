package conversation

import (
	"bytes"
	"context"
	"path"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
)

// indexEntry is a file as Git keeps it, in a commit or staged for the next. It is empty when the file is not there.
type indexEntry struct {
	Mode string `json:"mode,omitempty"`
	Blob string `json:"blob,omitempty"`
}

// projectIndex is what is staged in a project. Git names its files from the top of the repository, which the project
// may be a folder of.
type projectIndex struct{ top, prefix string }

func openIndex(project string) (projectIndex, error) {
	top, err := gitTop(project)
	if err != nil {
		return projectIndex{}, err
	}
	prefix, err := filepath.Rel(top, project)
	return projectIndex{top, filepath.ToSlash(prefix)}, err
}

func (x projectIndex) name(file string) string { return path.Join(x.prefix, file) }

// entry reads what is staged of a file.
func (x projectIndex) entry(ctx context.Context, file string) (indexEntry, error) {
	out, err := readProjectGit(ctx, x.top, nil, "--literal-pathspecs", "ls-files", "--stage", "-z", "--", x.name(file))
	head, _, ok := strings.Cut(string(out), "\t")
	if err != nil || !ok {
		return indexEntry{}, err
	}
	parts := strings.Split(head, " ") // the mode, the blob and which side of a conflict it is
	if len(parts) != 3 || parts[2] != "0" {
		return indexEntry{}, errConflict
	}
	return indexEntry{parts[0], parts[1]}, nil
}

var errConflict = lang.Errorf("충돌이 남은 파일입니다. 충돌을 먼저 푸세요")

// put stages a file as an entry tells it.
func (x projectIndex) put(ctx context.Context, file string, e indexEntry) error {
	line := e.Mode + " " + e.Blob
	if e == (indexEntry{}) {
		line = "0 " + strings.Repeat("0", 40)
	}
	_, err := readProjectGit(ctx, x.top, bytes.NewBufferString(line+"\t"+x.name(file)+"\x00"), "update-index", "-z", "--index-info")
	return err
}

// apply stages a patch, or takes it back out. It reports false when what is staged has no place for it.
func (x projectIndex) apply(ctx context.Context, patch string, back bool) (bool, error) {
	args := []string{"-c", "apply.ignoreWhitespace=no", "apply", "--cached", "--whitespace=nowarn"}
	if back {
		args = append(args, "--reverse")
	}
	if _, err := readProjectGit(ctx, x.top, bytes.NewBufferString(patch), append(args, "--check", "-")...); err != nil {
		return false, ctx.Err()
	}
	_, err := readProjectGit(ctx, x.top, bytes.NewBufferString(patch), append(args, "-")...)
	return err == nil, err
}

// hunkPatch writes one hunk of a file for git apply.
func (x projectIndex) hunkPatch(s fileSides, hunk int) string {
	hunks, _ := linediff.Write(s.lines, hunkLines, 0)
	name := x.name(s.Path)
	text := strings.Split("\n"+strings.TrimSuffix(hunks, "\n"), "\n@@")[hunk+1]
	return "diff --git a/" + name + " b/" + name + "\n--- a/" + name + "\t\n+++ b/" + name + "\t\n@@" + text + "\n"
}

// unstage takes a change that a person discards out of what is staged too: the next commit would bring it back.
// The record tells what was there.
func (x projectIndex) unstage(ctx context.Context, s fileSides, hunk *int, record *undoFile) error {
	staged, err := x.entry(ctx, s.Path)
	if err != nil || staged == *s.staged {
		return err
	}
	if hunk == nil {
		if err := x.put(ctx, s.Path, *s.staged); err != nil {
			return err
		}
		record.Staged, record.LeftStaged = &staged, *s.staged
		return nil
	}
	if done, err := x.apply(ctx, x.hunkPatch(s, *hunk), true); err != nil || !done {
		return err
	}
	record.Staged = &staged
	record.LeftStaged, err = x.entry(ctx, s.Path)
	return err
}

// restage puts back what unstage took out, unless something else was staged since.
func (x projectIndex) restage(ctx context.Context, file string, record undoFile) error {
	now, err := x.entry(ctx, file)
	if err != nil || now != record.LeftStaged {
		return err
	}
	if blob := record.Staged.Blob; blob != "" {
		// Git throws away what nothing names after a while.
		if _, err := readProjectGit(ctx, x.top, nil, "cat-file", "-e", blob); err != nil {
			return ctx.Err()
		}
	}
	return x.put(ctx, file, *record.Staged)
}
