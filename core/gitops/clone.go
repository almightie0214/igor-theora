package gitops

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
)

// CloneBoundary returns the Repo a clone of target runs through. Git creates
// the target itself, so the command runs in its parent directory and this Repo
// names a path that may not exist yet.
func CloneBoundary(target string) (*Repo, error) {
	path, err := filepath.Abs(target)
	if err != nil {
		return nil, err
	}
	executable, err := gitExecutable()
	if err != nil {
		return nil, err
	}
	return &Repo{path: filepath.Dir(path), executable: executable, refs: &refNames{valid: map[string]bool{}}}, nil
}

// Clone fetches a remote address into target. Neither the address nor Git's
// stderr is repeated in the returned error, only the classified cause: an
// address can carry a credential.
func (r *Repo) Clone(ctx context.Context, address, target string) error {
	if address == "" || strings.HasPrefix(address, "-") || strings.HasPrefix(address, "+") {
		return errors.New("clone address is empty or starts with an option")
	}
	path, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	_, err = r.run(ctx, r.path, nil, nil, "clone", "--", address, path)
	return err
}
