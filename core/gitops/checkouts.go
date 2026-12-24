package gitops

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
)

// Checkout is a folder that a repository has files in: its own, or one of git worktree.
type Checkout struct {
	Folder string
	Head   string // the commit, empty before the first
	Branch string // a full ref, empty when it is on none
}

// Checkouts lists those of a repository, also one whose folder is gone. The repository's own is the first.
func Checkouts(ctx context.Context, repo string) (list []Checkout, err error) {
	args := []string{"--no-optional-locks", "worktree", "list", "--porcelain", "-z"}
	cmd, err := ProjectCommand(ctx, repo, args...)
	if err != nil {
		return nil, err
	}
	out, err := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		err = CommandError(args, err, exit.Stderr)
	}
	for line := range strings.SplitSeq(string(out), "\x00") {
		key, value, _ := strings.Cut(line, " ")
		if key == "worktree" {
			list = append(list, Checkout{Folder: filepath.FromSlash(value)})
		} else if len(list) == 0 {
			continue
		}
		switch last := &list[len(list)-1]; key {
		case "HEAD":
			if strings.Trim(value, "0") != "" {
				last.Head = value
			}
		case "branch":
			last.Branch = value
		}
	}
	return list, err
}
