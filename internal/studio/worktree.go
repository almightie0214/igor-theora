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
	Project, Goal, Task, WorkUnit, RunID string
	Epoch                                int64
	ClaimToken                           string
}

type WorktreeCommand struct {
	Origin        WorktreeOrigin
	GitRepository string
	Root          string
	BaseCommit    string
}

// WorktreeLeasePort is trusted Bridge composition, never model input. Validate
// must check a current Flow workspace lease for this origin and exact physical
// path, including unknown-effect quarantine. Ownership is NOT write authority.
// The caller keeps that lease alive throughout allocation and subsequent use.
// No production dispatch is wired until Flow's physical-resource lease exists.
type WorktreeLeasePort struct {
	Validate func(context.Context, WorktreeOrigin, string) error
}

// WorktreeReceipt is immutable local ownership evidence. BaseCommit is exact;
// WorktreeBranchRef is a full ref. GitDir and the locked Git registration bind the receipt
// to this checkout rather than any directory later placed at the same path.
type WorktreeReceipt struct {
	Origin            WorktreeOrigin
	GitRepository     string
	CommonDir         string
	Path              string
	BaseCommit        string
	WorktreeBranchRef string
	Owner             string
	GitDir            string
}

// AllocateWorktree allocates once per repository/Flow Run lineage. It never
// resets, removes, prunes, force-adds or adopts an existing checkout. An interrupted
// allocation stays reserved and fails closed for explicit reconciliation; a
// complete receipt can be reopened without modifying dirty or untracked files.
// Git effects are outside DB transactions and no Flow tables are accessed.
// GitRepository and Root are operator-approved local paths, not model input. Root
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
	path, err := worktreeAddPath(expected)
	if err != nil {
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
	if _, err = worktreeCommand(ctx, expected.GitRepository, "worktree", "add", "--lock", "--reason", expected.Owner, "-b", expected.WorktreeBranchRef[len("refs/heads/"):], "--", path, expected.BaseCommit); err != nil {
		return WorktreeReceipt{}, err
	}
	return sealWorktreeAllocation(ctx, expected, port)
}

func planWorktree(ctx context.Context, c WorktreeCommand) (WorktreeReceipt, string, error) {
	r := WorktreeReceipt{Origin: c.Origin, BaseCommit: c.BaseCommit}
	if !validWorktreeOrigin(c.Origin) {
		return r, "", errors.New("invalid worktree lineage")
	}
	if !exactGitOID(c.BaseCommit) {
		return r, "", errors.New("exact base commit required")
	}
	repo, err := physicalDirectory(c.GitRepository)
	if err != nil {
		return r, "", err
	}
	r.GitRepository, err = gitPhysicalPath(ctx, repo, "--show-toplevel")
	if err != nil {
		return r, "", err
	}
	r.CommonDir, err = gitPhysicalPath(ctx, repo, "--git-common-dir")
	if err != nil {
		return r, "", err
	}
	base, err := worktreeCommand(ctx, repo, "rev-parse", "--verify", c.BaseCommit+"^{commit}")
	if err != nil {
		return r, "", err
	}
	if base != c.BaseCommit {
		return r, "", errors.New("base must name an exact commit")
	}
	root, err := physicalDirectory(c.Root)
	if err != nil {
		return r, "", err
	}
	// Only stable Run identity selects the slot: changing base/claim cannot allocate
	// a second checkout for the same Run. Full equality is checked on reopen.
	r.Owner = worktreeOwner(r.CommonDir, c.Origin)
	slot := filepath.Join(root, r.Owner)
	r.Path = filepath.Join(slot, "source")
	r.WorktreeBranchRef = "refs/heads/studio/" + r.Owner
	return r, slot, nil
}

func worktreeOwner(common string, o WorktreeOrigin) string {
	identity, _ := json.Marshal([]string{common, o.Project, o.Goal, o.Task, o.WorkUnit, o.RunID})
	return fmt.Sprintf("studio-worktree-%x", sha256.Sum256(identity))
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

// Allocation and operation recovery authenticate the same owner identity.
func validWorktreeOrigin(o WorktreeOrigin) bool {
	for _, value := range []string{o.Project, o.Goal, o.Task, o.RunID, o.ClaimToken} {
		if !validKey(value) {
			return false
		}
	}
	return validIdentityText(o.WorkUnit) && o.Epoch > 0
}
