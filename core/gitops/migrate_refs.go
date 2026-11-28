package gitops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
)

type migrateHooks struct {
	beforeApply func() error
	writeOwner  func(path, branch string) error
}

type worktreeMigration struct {
	oldPath, newPath     string
	oldBranch, newBranch string
}

type branchMigration struct {
	oldBranch, newBranch string
}

type compareRefMigration struct {
	oldRef, newRef, oid string
}

type wikiRefDrop struct {
	ref, oid string
}

// RefMigration tracks applied Git worktree and ref migrations so a caller can
// roll them back in reverse order if a later migration stage fails.
type RefMigration struct {
	undo []func(context.Context) error
}

// Rollback reverts every applied Git mutation in reverse order.
func (m *RefMigration) Rollback(ctx context.Context) error {
	if m == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	} else {
		ctx = context.WithoutCancel(ctx)
	}
	var err error
	for i := len(m.undo) - 1; i >= 0; i-- {
		err = errors.Join(err, m.undo[i](ctx))
	}
	m.undo = nil
	return err
}

func (m *RefMigration) addUndo(fn func(context.Context) error) {
	m.undo = append(m.undo, fn)
}

// MigrateNumericRefs moves checked-out worktrees, local theora/* task branches,
// refs/theora-compare/* refs, and drops unpublished refs/theora-wiki/* refs.
// Any mid-flight error rolls back already applied Git changes before returning.
func (r *Repo) MigrateNumericRefs(ctx context.Context, mapGoal func(string) (string, bool), mapTask func(goal, task string) (string, bool), dropWikiRuns []int64) (*RefMigration, error) {
	return r.migrateNumericRefs(ctx, mapGoal, mapTask, dropWikiRuns, migrateHooks{})
}

func (r *Repo) migrateNumericRefs(ctx context.Context, mapGoal func(string) (string, bool), mapTask func(goal, task string) (string, bool), dropWikiRuns []int64, hooks migrateHooks) (*RefMigration, error) {
	if mapGoal == nil || mapTask == nil {
		return nil, errors.New("migrate refs requires goal and task mappers")
	}
	worktrees, movedBranches, err := r.planWorktreeMigrations(ctx, mapGoal, mapTask)
	if err != nil {
		return nil, err
	}
	branches, err := r.planBranchMigrations(ctx, movedBranches, mapGoal, mapTask)
	if err != nil {
		return nil, err
	}
	compares, err := r.planCompareMigrations(ctx, mapGoal, mapTask)
	if err != nil {
		return nil, err
	}
	wikis, err := r.planWikiDrops(ctx, dropWikiRuns)
	if err != nil {
		return nil, err
	}
	if hooks.beforeApply != nil {
		if err := hooks.beforeApply(); err != nil {
			return nil, err
		}
	}
	mig := &RefMigration{}
	if err := r.applyWorktreeMigrations(ctx, worktrees, mig, hooks.writeOwner); err != nil {
		return nil, errors.Join(err, mig.Rollback(ctx))
	}
	if err := r.applyBranchMigrations(ctx, branches, mig); err != nil {
		return nil, errors.Join(err, mig.Rollback(ctx))
	}
	if err := r.applyRefTransaction(ctx, compares, wikis, mig); err != nil {
		return nil, errors.Join(err, mig.Rollback(ctx))
	}
	return mig, nil
}

func (r *Repo) planWorktreeMigrations(ctx context.Context, mapGoal func(string) (string, bool), mapTask func(string, string) (string, bool)) ([]worktreeMigration, map[string]bool, error) {
	trees, err := r.checkouts(ctx)
	if err != nil {
		return nil, nil, err
	}
	allBranches, err := r.listShortRefs(ctx, "refs/heads/theora/")
	if err != nil {
		return nil, nil, err
	}
	root := filepath.Join(r.path, ".theora", "worktrees")
	var plan []worktreeMigration
	moved := map[string]bool{}
	targets := map[string]bool{}
	targetBranches := map[string]bool{}
	for _, tree := range trees {
		if tree.branch == "" || !samePath(filepath.Dir(tree.path), root) {
			continue
		}
		oldBranch := strings.TrimPrefix(tree.branch, "refs/heads/")
		oldGoal, oldTask, attempt, ok := parseMigrationTaskBranch(oldBranch)
		if !ok {
			continue
		}
		newGoal, ok1 := mapGoal(oldGoal)
		newTask, ok2 := mapTask(oldGoal, oldTask)
		if !ok1 || !ok2 {
			continue
		}
		newBranch := fmt.Sprintf("theora/%s/%s/a%s", newGoal, newTask, attempt)
		if !validTaskBranch(newBranch) {
			return nil, nil, fmt.Errorf("invalid target task branch %q", newBranch)
		}
		newPath, err := r.treePath(filepath.Join(root, fmt.Sprintf("%s--%s--a%s", newGoal, newTask, attempt)))
		if err != nil {
			return nil, nil, err
		}
		if oldBranch == newBranch && samePath(tree.path, newPath) {
			continue
		}
		if err := checkWorktreeTarget(tree.path, newPath, oldBranch, newBranch, allBranches, targets, targetBranches); err != nil {
			return nil, nil, err
		}
		plan = append(plan, worktreeMigration{oldPath: tree.path, newPath: newPath, oldBranch: oldBranch, newBranch: newBranch})
		moved[oldBranch] = true
		targets[strings.ToLower(filepath.Clean(newPath))] = true
		targetBranches[newBranch] = true
	}
	return plan, moved, nil
}

func checkWorktreeTarget(oldPath, newPath, oldBranch, newBranch string, existing, targets, targetBranches map[string]bool) error {
	if !samePath(oldPath, newPath) {
		if _, err := os.Lstat(newPath); !os.IsNotExist(err) {
			return fmt.Errorf("target worktree path already exists: %s", newPath)
		}
		if _, err := os.Lstat(newPath + ".owner"); !os.IsNotExist(err) {
			return fmt.Errorf("target worktree owner file already exists: %s.owner", newPath)
		}
		key := strings.ToLower(filepath.Clean(newPath))
		if targets[key] {
			return fmt.Errorf("duplicate target worktree path: %s", newPath)
		}
	}
	if oldBranch != newBranch {
		if existing[newBranch] || targetBranches[newBranch] {
			return fmt.Errorf("target task branch already exists: %s", newBranch)
		}
	}
	return nil
}

func (r *Repo) planBranchMigrations(ctx context.Context, moved map[string]bool, mapGoal func(string) (string, bool), mapTask func(string, string) (string, bool)) ([]branchMigration, error) {
	existing, err := r.listShortRefs(ctx, "refs/heads/theora/")
	if err != nil {
		return nil, err
	}
	var plan []branchMigration
	targets := map[string]bool{}
	for oldBranch := range existing {
		if moved[oldBranch] {
			continue
		}
		oldGoal, oldTask, attempt, ok := parseMigrationTaskBranch(oldBranch)
		if !ok {
			continue
		}
		newGoal, ok1 := mapGoal(oldGoal)
		newTask, ok2 := mapTask(oldGoal, oldTask)
		if !ok1 || !ok2 {
			continue
		}
		newBranch := fmt.Sprintf("theora/%s/%s/a%s", newGoal, newTask, attempt)
		if !validTaskBranch(newBranch) {
			return nil, fmt.Errorf("invalid target task branch %q", newBranch)
		}
		if newBranch == oldBranch {
			continue
		}
		if existing[newBranch] || targets[newBranch] {
			return nil, fmt.Errorf("target task branch already exists: %s", newBranch)
		}
		targets[newBranch] = true
		plan = append(plan, branchMigration{oldBranch: oldBranch, newBranch: newBranch})
	}
	return plan, nil
}

func (r *Repo) planCompareMigrations(ctx context.Context, mapGoal func(string) (string, bool), mapTask func(string, string) (string, bool)) ([]compareRefMigration, error) {
	refs, err := r.listRefOIDs(ctx, "refs/theora-compare/")
	if err != nil {
		return nil, err
	}
	var plan []compareRefMigration
	targets := map[string]bool{}
	for oldRef, oid := range refs {
		rest := strings.TrimPrefix(oldRef, "refs/theora-compare/")
		parts := strings.Split(rest, "/")
		if len(parts) != 2 {
			continue
		}
		newGoal, ok1 := mapGoal(parts[0])
		newTask, ok2 := mapTask(parts[0], parts[1])
		if !ok1 || !ok2 {
			continue
		}
		if !validGoalID(newGoal) || !validTaskID(newTask) {
			return nil, fmt.Errorf("invalid target compare ref %s/%s", newGoal, newTask)
		}
		newRef := "refs/theora-compare/" + newGoal + "/" + newTask
		if newRef == oldRef {
			continue
		}
		if _, exists := refs[newRef]; exists || targets[newRef] {
			return nil, fmt.Errorf("target compare ref already exists: %s", newRef)
		}
		targets[newRef] = true
		plan = append(plan, compareRefMigration{oldRef: oldRef, newRef: newRef, oid: oid})
	}
	return plan, nil
}

func (r *Repo) planWikiDrops(ctx context.Context, runIDs []int64) ([]wikiRefDrop, error) {
	if len(runIDs) == 0 {
		return nil, nil
	}
	refs, err := r.listRefOIDs(ctx, "refs/theora-wiki/")
	if err != nil {
		return nil, err
	}
	seen := map[int64]bool{}
	var drops []wikiRefDrop
	for _, runID := range runIDs {
		if runID < 1 {
			return nil, fmt.Errorf("wiki release requires positive run id, got %d", runID)
		}
		if seen[runID] {
			continue
		}
		seen[runID] = true
		ref := "refs/theora-wiki/" + strconv.FormatInt(runID, 10)
		if oid, ok := refs[ref]; ok {
			drops = append(drops, wikiRefDrop{ref: ref, oid: oid})
		}
	}
	return drops, nil
}

func (r *Repo) applyWorktreeMigrations(ctx context.Context, plan []worktreeMigration, mig *RefMigration, writeOwner func(string, string) error) error {
	if writeOwner == nil {
		writeOwner = r.WriteOwner
	}
	for _, m := range plan {
		if err := r.applyOneWorktreeMigration(ctx, m, mig, writeOwner); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repo) applyOneWorktreeMigration(ctx context.Context, m worktreeMigration, mig *RefMigration, writeOwner func(string, string) error) error {
	oldPath, err := r.treePath(m.oldPath)
	if err != nil {
		return err
	}
	oldOwner, ownerErr := os.ReadFile(oldPath + ".owner")
	hadOldOwner := ownerErr == nil
	if ownerErr != nil && !os.IsNotExist(ownerErr) {
		return fmt.Errorf("read worktree owner %s: %w", oldPath, ownerErr)
	}
	if m.oldBranch != m.newBranch {
		if _, err := r.run(ctx, r.path, nil, nil, "branch", "-m", "--", m.oldBranch, m.newBranch); err != nil {
			return fmt.Errorf("rename worktree branch %s to %s: %w", m.oldBranch, m.newBranch, err)
		}
		oldB, newB := m.oldBranch, m.newBranch
		mig.addUndo(func(uCtx context.Context) error {
			_, err := r.run(uCtx, r.path, nil, nil, "branch", "-m", "--", newB, oldB)
			return err
		})
	}
	if !samePath(oldPath, m.newPath) {
		if err := r.MoveWorktree(ctx, oldPath, m.newPath); err != nil {
			return fmt.Errorf("move worktree %s to %s: %w", oldPath, m.newPath, err)
		}
		from, to := oldPath, m.newPath
		mig.addUndo(func(uCtx context.Context) error {
			return r.MoveWorktree(uCtx, to, from)
		})
	}
	// Register .owner rollback before writing so any partial target file is also cleaned up on error.
	newPath := m.newPath
	mig.addUndo(func(context.Context) error {
		if !samePath(oldPath, newPath) {
			return r.RemoveOwner(newPath)
		}
		if hadOldOwner {
			return fileio.WriteFile(oldPath+".owner", oldOwner, 0600)
		}
		return r.RemoveOwner(oldPath)
	})
	if err := writeOwner(m.newPath, m.newBranch); err != nil {
		return fmt.Errorf("write worktree owner %s: %w", m.newPath, err)
	}
	if !samePath(oldPath, m.newPath) && hadOldOwner {
		if err := r.RemoveOwner(oldPath); err != nil {
			return fmt.Errorf("remove old worktree owner %s: %w", oldPath, err)
		}
		mig.addUndo(func(context.Context) error {
			return fileio.WriteFile(oldPath+".owner", oldOwner, 0600)
		})
	}
	return nil
}

func (r *Repo) applyBranchMigrations(ctx context.Context, plan []branchMigration, mig *RefMigration) error {
	for _, b := range plan {
		if _, err := r.run(ctx, r.path, nil, nil, "branch", "-m", "--", b.oldBranch, b.newBranch); err != nil {
			return fmt.Errorf("rename branch %s to %s: %w", b.oldBranch, b.newBranch, err)
		}
		oldB, newB := b.oldBranch, b.newBranch
		mig.addUndo(func(uCtx context.Context) error {
			_, err := r.run(uCtx, r.path, nil, nil, "branch", "-m", "--", newB, oldB)
			return err
		})
	}
	return nil
}

// applyRefTransaction creates target compare refs with non-existence checks, deletes source
// compare refs conditioned on their observed OID, and drops unpublished wiki refs in one
// atomic Git ref transaction.
func (r *Repo) applyRefTransaction(ctx context.Context, compares []compareRefMigration, wikis []wikiRefDrop, mig *RefMigration) error {
	if len(compares) == 0 && len(wikis) == 0 {
		return nil
	}
	var forward, reverse strings.Builder
	for _, c := range compares {
		fmt.Fprintf(&forward, "create %s %s\ndelete %s %s\n", c.newRef, c.oid, c.oldRef, c.oid)
		fmt.Fprintf(&reverse, "create %s %s\ndelete %s %s\n", c.oldRef, c.oid, c.newRef, c.oid)
	}
	for _, w := range wikis {
		fmt.Fprintf(&forward, "delete %s %s\n", w.ref, w.oid)
		fmt.Fprintf(&reverse, "create %s %s\n", w.ref, w.oid)
	}
	if _, err := r.run(ctx, r.path, strings.NewReader(forward.String()), nil, "update-ref", "--no-deref", "--stdin"); err != nil {
		return fmt.Errorf("apply compare/wiki ref transaction: %w", err)
	}
	undoScript := reverse.String()
	mig.addUndo(func(uCtx context.Context) error {
		_, err := r.run(uCtx, r.path, strings.NewReader(undoScript), nil, "update-ref", "--no-deref", "--stdin")
		return err
	})
	return nil
}

func (r *Repo) listShortRefs(ctx context.Context, prefix string) (map[string]bool, error) {
	out, err := r.run(ctx, r.path, nil, nil, "for-each-ref", "--format=%(refname:short)", prefix)
	if err != nil {
		return nil, err
	}
	refs := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if name := strings.TrimSpace(line); name != "" {
			refs[name] = true
		}
	}
	return refs, nil
}

func (r *Repo) listRefOIDs(ctx context.Context, prefix string) (map[string]string, error) {
	out, err := r.run(ctx, r.path, nil, nil, "for-each-ref", "--format=%(refname) %(objectname)", prefix)
	if err != nil {
		return nil, err
	}
	refs := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 {
			refs[fields[0]] = fields[1]
		}
	}
	return refs, nil
}

func parseMigrationTaskBranch(branch string) (goal, task, attempt string, ok bool) {
	parts := strings.Split(branch, "/")
	if len(parts) != 4 || parts[0] != "theora" || parts[1] == "" || parts[2] == "" {
		return "", "", "", false
	}
	seq, hasA := strings.CutPrefix(parts[3], "a")
	if !hasA || !validNumericSeq(seq) {
		return "", "", "", false
	}
	return parts[1], parts[2], seq, true
}
