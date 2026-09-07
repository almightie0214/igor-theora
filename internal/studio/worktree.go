package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// WorktreeOrigin fixes the Flow claim lineage, not a Studio scheduling decision.
// A later Run gets a new allocation; it cannot take ownership by changing a token.
type WorktreeOrigin struct {
	Project, Goal, Task, Node, RunID string
	Epoch                            int64
	ClaimToken                       string
}

type WorktreeCommand struct {
	Origin                 WorktreeOrigin
	Repository, Root, Base string
}

// WorktreeLeasePort is trusted Bridge composition, never model input. Validate
// must check a current Flow workspace lease for this origin and exact physical
// path, including unknown-effect quarantine. Ownership is NOT write authority.
// The caller keeps that lease alive throughout allocation and subsequent use.
// No production dispatch is wired until Flow's physical-resource lease exists.
type WorktreeLeasePort struct {
	Validate func(context.Context, WorktreeOrigin, string) error
}

// WorktreeReceipt is immutable local ownership evidence. Base is an exact commit;
// Branch is a full ref. GitDir and the locked Git registration bind the receipt
// to this checkout rather than any directory later placed at the same path.
type WorktreeReceipt struct {
	Origin                                                   WorktreeOrigin
	Repository, CommonDir, Path, Base, Branch, Owner, GitDir string
}

// AllocateWorktree allocates once per repository/Flow Run lineage. It never
// resets, removes, prunes, force-adds or adopts an existing checkout. An interrupted
// allocation stays reserved and fails closed for explicit reconciliation; a
// complete receipt can be reopened without modifying dirty or untracked files.
// Git effects are outside DB transactions and no Flow tables are accessed.
// Repository and Root are operator-approved local paths, not model input. Root
// must be private to Studio; this boundary does not sandbox hostile filesystem
// writers or repository-configured checkout filters.
func AllocateWorktree(ctx context.Context, c WorktreeCommand, port WorktreeLeasePort) (WorktreeReceipt, error) {
	expected, slot, err := planWorktree(ctx, c)
	if err != nil {
		return WorktreeReceipt{}, err
	}
	if port.Validate == nil {
		return WorktreeReceipt{}, errors.New("Flow workspace lease required")
	}
	if err = port.Validate(ctx, c.Origin, expected.Path); err != nil {
		return WorktreeReceipt{}, err
	}
	if err = os.Mkdir(slot, 0700); errors.Is(err, os.ErrExist) {
		return reopenWorktree(ctx, slot, expected)
	}
	if err != nil {
		return WorktreeReceipt{}, err
	}
	// Persist intent before Git mutation. Partial writes are never valid receipts.
	if err = writeWorktreeRecord(filepath.Join(slot, "intent.json"), expected); err != nil {
		return WorktreeReceipt{}, err
	}
	if _, err = worktreeCommand(ctx, expected.Repository, "worktree", "add", "--lock", "--reason", expected.Owner, "-b", expected.Branch[len("refs/heads/"):], "--", expected.Path, expected.Base); err != nil {
		return WorktreeReceipt{}, err
	}
	expected.GitDir, err = gitPhysicalPath(ctx, expected.Path, "--absolute-git-dir")
	if err != nil {
		return WorktreeReceipt{}, err
	}
	if err = validateOwnedWorktree(ctx, expected); err != nil {
		return WorktreeReceipt{}, err
	}
	if err = writeWorktreeRecord(filepath.Join(slot, "receipt.json"), expected); err != nil {
		return WorktreeReceipt{}, err
	}
	return expected, nil
}

func planWorktree(ctx context.Context, c WorktreeCommand) (WorktreeReceipt, string, error) {
	r := WorktreeReceipt{Origin: c.Origin, Base: c.Base}
	for _, value := range []string{c.Origin.Project, c.Origin.Goal, c.Origin.Task, c.Origin.Node, c.Origin.RunID, c.Origin.ClaimToken} {
		if !validKey(value) {
			return r, "", errors.New("invalid worktree lineage")
		}
	}
	if c.Origin.Epoch <= 0 || !exactGitOID(c.Base) {
		return r, "", errors.New("exact base and claim epoch required")
	}
	repo, err := physicalDirectory(c.Repository)
	if err != nil {
		return r, "", err
	}
	r.Repository, err = gitPhysicalPath(ctx, repo, "--show-toplevel")
	if err != nil {
		return r, "", err
	}
	r.CommonDir, err = gitPhysicalPath(ctx, repo, "--git-common-dir")
	if err != nil {
		return r, "", err
	}
	base, err := worktreeCommand(ctx, repo, "rev-parse", "--verify", c.Base+"^{commit}")
	if err != nil {
		return r, "", err
	}
	if base != c.Base {
		return r, "", errors.New("base must name an exact commit")
	}
	root, err := physicalDirectory(c.Root)
	if err != nil {
		return r, "", err
	}
	// Only stable Run identity selects the slot: changing base/claim cannot allocate
	// a second checkout for the same Run. Full equality is checked on reopen.
	identity, _ := json.Marshal([]string{r.CommonDir, c.Origin.Project, c.Origin.Goal, c.Origin.Task, c.Origin.Node, c.Origin.RunID})
	r.Owner = fmt.Sprintf("studio-worktree-%x", sha256.Sum256(identity))
	slot := filepath.Join(root, r.Owner)
	r.Path = filepath.Join(slot, "source")
	r.Branch = "refs/heads/studio/" + r.Owner
	return r, slot, nil
}

func reopenWorktree(ctx context.Context, slot string, expected WorktreeReceipt) (WorktreeReceipt, error) {
	actual, err := physicalDirectory(slot)
	if err != nil || actual != slot {
		return WorktreeReceipt{}, errors.New("worktree allocation directory replaced")
	}
	var receipt WorktreeReceipt
	data, err := os.ReadFile(filepath.Join(slot, "receipt.json"))
	if err != nil {
		return receipt, fmt.Errorf("worktree allocation incomplete; reconciliation required: %w", err)
	}
	if err = json.Unmarshal(data, &receipt); err != nil {
		return WorktreeReceipt{}, err
	}
	expected.GitDir = receipt.GitDir
	if receipt != expected || receipt.GitDir == "" {
		return WorktreeReceipt{}, ErrConflict
	}
	if err = validateOwnedWorktree(ctx, receipt); err != nil {
		return WorktreeReceipt{}, err
	}
	return receipt, nil
}

func writeWorktreeRecord(path string, receipt WorktreeReceipt) error {
	data, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	return errors.Join(err, f.Sync(), f.Close())
}
