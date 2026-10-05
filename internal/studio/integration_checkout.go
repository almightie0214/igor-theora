package studio

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func validateIntegrationCheckoutFence(target IntegrationGitTarget) error {
	_, err := os.Lstat(integrationCheckoutFencePath(target))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return fmt.Errorf("publication blocked by checkout registration or an unsettled checkout fence: %w", errors.Join(ErrConflict, err))
}

// Git creates linked checkout registrations beneath <common-dir>/worktrees.
// An exclusive regular file at that path excludes both existing registrations
// and concurrent worktree attachment while the target ref transaction runs.
// A crash leaves the intent-bearing file in place; never steal a stale fence.
func acquireIntegrationCheckoutFence(c PublishIntegrationCommand) (func() error, error) {
	path := integrationCheckoutFencePath(c.IntegrationGitTarget)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, fmt.Errorf("acquire integration checkout fence: %w", err)
	}
	info, statErr := f.Stat()
	a := c.Admission
	identity := struct{ Intent, Reservation, RunID, Head, Commit string }{a.Intent, a.Reservation, a.Origin.RunID, a.Head, a.Commit}
	writeErr := json.NewEncoder(f).Encode(identity)
	syncErr := f.Sync()
	closeErr := f.Close()
	if err := errors.Join(statErr, writeErr, syncErr, closeErr); err != nil {
		return nil, fmt.Errorf("checkout fence requires reconciliation: %w", err)
	}
	return func() error {
		current, err := os.Lstat(path)
		if err != nil || !os.SameFile(info, current) {
			return errors.New("integration checkout fence changed; requires reconciliation")
		}
		return os.Remove(path)
	}, nil
}

// A normal project keeps its linked task worktrees. The owner fence serializes
// publication; Git itself locks HEAD when preparing its current branch update.
// Bare stores retain the existing fence against any attached checkout.
func integrationCheckoutFencePath(target IntegrationGitTarget) string {
	if info, err := os.Stat(filepath.Join(target.GitRepository, ".git")); err == nil && info.IsDir() {
		return filepath.Join(target.GitRepository, ".git", "theora-integration.lock")
	}
	return filepath.Join(target.GitRepository, "worktrees")
}
