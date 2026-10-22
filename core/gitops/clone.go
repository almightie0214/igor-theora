package gitops

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
)

// Git creates the target itself, so clone must run in its existing parent.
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

// Keep addresses and Git stderr out of errors: they can carry credentials.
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
