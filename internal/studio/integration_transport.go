package studio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// transportIntegrationObjects streams a self-contained pack through local child
// pipes. No remote resolution, fetch, credentials, refspec or ref write occurs.
// A kept, fsynced pack survives GC before checkout/publication. Interrupted packs
// confer no authority; a repeated request only verifies/transports objects again.
func transportIntegrationObjects(ctx context.Context, source, destination, commit string) error {
	if !exactGitOID(commit) {
		return errors.New("exact transport commit required")
	}
	for _, repo := range []string{source, destination} {
		if err := validateIntegrationObjectStore(ctx, repo); err != nil {
			return err
		}
	}
	if err := validateIntegrationClosure(ctx, source, commit, ""); err != nil {
		return err
	}
	if source == destination {
		return nil
	}
	read, write, err := os.Pipe()
	if err != nil {
		return err
	}
	defer read.Close()
	defer write.Close()
	pack := newWorktreeGitCommand(ctx, source, "pack-objects", "--stdout", "--revs", "--no-reuse-delta", "--no-reuse-object")
	pack.Stdin = strings.NewReader(commit + "\n")
	pack.Stdout = write
	var packError, indexError, output bytes.Buffer
	pack.Stderr = &packError
	index := newWorktreeGitCommand(ctx, destination, "-c", "core.fsync=pack", "-c", "core.fsyncMethod=fsync", "index-pack", "--stdin", "--strict", "--keep=Studio local integration objects")
	index.Stdin, index.Stdout, index.Stderr = read, &output, &indexError
	if err = index.Start(); err != nil {
		return err
	}
	read.Close()
	if err = pack.Start(); err != nil {
		write.Close()
		return errors.Join(err, index.Wait())
	}
	packErr := pack.Wait()
	write.Close()
	indexErr := index.Wait()
	if err = errors.Join(packErr, indexErr); err != nil {
		return fmt.Errorf("local object transport: %w: %s %s", err, &packError, &indexError)
	}
	return validateIntegrationClosure(ctx, destination, commit, "")
}

func validateIntegrationObjectStore(ctx context.Context, repo string) error {
	common, err := gitPhysicalPath(ctx, repo, "--git-common-dir")
	if err != nil {
		return err
	}
	objects := filepath.Join(common, "objects")
	physical, err := physicalDirectory(objects)
	if err != nil || physical != objects {
		return errors.New("physical local object directory required")
	}
	packDir := filepath.Join(objects, "pack")
	physical, err = physicalDirectory(packDir)
	if err != nil || physical != packDir {
		return errors.New("physical local pack directory required")
	}
	// A local pack must not rely on another store or promise a future network read.
	for _, name := range []string{"shallow", "objects/info/alternates", "objects/info/http-alternates"} {
		if _, err = os.Lstat(filepath.Join(common, name)); !errors.Is(err, os.ErrNotExist) {
			return errors.New("integration requires complete independent local object store")
		}
	}
	matches, err := filepath.Glob(filepath.Join(common, "objects", "pack", "*.promisor"))
	if err != nil || len(matches) != 0 {
		return errors.New("promisor object store not supported")
	}
	return nil
}

func validateIntegrationClosure(ctx context.Context, repo, commit, expectedTree string) error {
	kind, err := worktreeCommand(ctx, repo, "cat-file", "-t", commit)
	if err != nil || kind != "commit" {
		return errors.New("exact integration commit unavailable")
	}
	tree, err := worktreeCommand(ctx, repo, "rev-parse", "--verify", commit+"^{tree}")
	if err != nil {
		return err
	}
	if expectedTree != "" && tree != expectedTree {
		return errors.New("integration exact tree mismatch")
	}
	_, err = worktreeCommand(ctx, repo, "rev-list", "--objects", "--missing=error", commit)
	return err
}
