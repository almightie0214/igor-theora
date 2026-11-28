package gitops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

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

// MigrateNumericRefs moves checked-out worktrees, local theora/* task branches and
// refs/theora-compare/* refs from v3 slugs to canonical G-<n>/T-<m> names.
func (r *Repo) MigrateNumericRefs(ctx context.Context, mapGoal func(string) (string, bool), mapTask func(goal, task string) (string, bool)) error {
	if mapGoal == nil || mapTask == nil {
		return errors.New("migrate refs requires goal and task mappers")
	}
	worktrees, movedBranches, err := r.planWorktreeMigrations(ctx, mapGoal, mapTask)
	if err != nil {
		return err
	}
	branches, err := r.planBranchMigrations(ctx, movedBranches, mapGoal, mapTask)
	if err != nil {
		return err
	}
	compares, err := r.planCompareMigrations(ctx, mapGoal, mapTask)
	if err != nil {
		return err
	}
	if err := r.applyWorktreeMigrations(ctx, worktrees); err != nil {
		return err
	}
	for _, b := range branches {
		if _, err := r.run(ctx, r.path, nil, nil, "branch", "-m", "--", b.oldBranch, b.newBranch); err != nil {
			return fmt.Errorf("rename branch %s to %s: %w", b.oldBranch, b.newBranch, err)
		}
	}
	for _, c := range compares {
		if _, err := r.run(ctx, r.path, nil, nil, "update-ref", "--no-deref", c.newRef, c.oid); err != nil {
			return fmt.Errorf("create compare ref %s: %w", c.newRef, err)
		}
		if _, err := r.run(ctx, r.path, nil, nil, "update-ref", "--no-deref", "-d", c.oldRef, c.oid); err != nil {
			return fmt.Errorf("delete old compare ref %s: %w", c.oldRef, err)
		}
	}
	return nil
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

func (r *Repo) applyWorktreeMigrations(ctx context.Context, plan []worktreeMigration) error {
	for _, m := range plan {
		if m.oldBranch != m.newBranch {
			if _, err := r.run(ctx, r.path, nil, nil, "branch", "-m", "--", m.oldBranch, m.newBranch); err != nil {
				return fmt.Errorf("rename worktree branch %s to %s: %w", m.oldBranch, m.newBranch, err)
			}
		}
		if !samePath(m.oldPath, m.newPath) {
			if err := r.MoveWorktree(ctx, m.oldPath, m.newPath); err != nil {
				return fmt.Errorf("move worktree %s to %s: %w", m.oldPath, m.newPath, err)
			}
			if err := r.RemoveOwner(m.oldPath); err != nil {
				return fmt.Errorf("remove old worktree owner %s: %w", m.oldPath, err)
			}
		}
		if err := r.WriteOwner(m.newPath, m.newBranch); err != nil {
			return fmt.Errorf("write worktree owner %s: %w", m.newPath, err)
		}
	}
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
