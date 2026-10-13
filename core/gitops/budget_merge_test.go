package gitops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func budgetText(core, pkg, cmd int) string {
	return fmt.Sprintf("{\n  \"core_lines\": %d,\n  \"core_package_lines\": %d,\n  \"cmd_theora_lines\": %d,\n  \"core_packages\": 12,\n  \"sqlite_tables\": 9\n}\n", core, pkg, cmd)
}

func budgetBranches(t *testing.T, ours, theirs string, other bool) (*Repo, string, string, string, string) {
	r, dir, _ := repository(t)
	put(t, dir, "theora.budget.json", budgetText(100, 50, 30))
	gitTest(t, dir, "add", "theora.budget.json")
	gitTest(t, dir, "commit", "-qm", "Base budget")
	base := gitTest(t, dir, "rev-parse", "HEAD")
	path := taskTree(t, r, dir, base)
	put(t, path, "theora.budget.json", theirs)
	if other {
		put(t, path, "file", "candidate\n")
	}
	candidate := capture(t, r, path, 1)
	put(t, dir, "theora.budget.json", ours)
	if other {
		put(t, dir, "file", "head\n")
	}
	gitTest(t, dir, "add", "-A")
	gitTest(t, dir, "commit", "-qm", "Raise head budget")
	head := gitTest(t, dir, "rev-parse", "HEAD")
	return r, dir, path, head, candidate
}

func budgetIntegration(t *testing.T, r *Repo) string {
	path, err := r.PrepareIntegration(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMergeResolvesBudgetConflictByMax(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, ours, theirs, want string
	}{
		{"different_keys", budgetText(120, 50, 30), budgetText(100, 70, 30), budgetText(120, 70, 30)},
		{"same_key", budgetText(120, 50, 40), budgetText(150, 70, 30), budgetText(150, 70, 40)},
		{"ours_order", "{\n  \"sqlite_tables\": 9,\n  \"core_packages\": 12,\n  \"cmd_theora_lines\": 30,\n  \"core_package_lines\": 50,\n  \"core_lines\": 120\n}\n", budgetText(150, 70, 40), "{\n  \"sqlite_tables\": 9,\n  \"core_packages\": 12,\n  \"cmd_theora_lines\": 40,\n  \"core_package_lines\": 70,\n  \"core_lines\": 150\n}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r, dir, _, head, candidate := budgetBranches(t, tc.ours, tc.theirs, false)
			path := budgetIntegration(t, r)
			merged, err := r.Merge(context.Background(), path, head, candidate)
			if err != nil {
				t.Fatal(err)
			}
			if parents := gitTest(t, path, "show", "-s", "--format=%P", merged); parents != head+" "+candidate {
				t.Fatal(parents)
			}
			data, err := r.FileAt(context.Background(), merged, "theora.budget.json")
			if err != nil || string(data) != tc.want {
				t.Fatalf("budget: %s, %v", data, err)
			}
			keys, left, _ := parseMergeBudget([]byte(tc.ours))
			_, right, _ := parseMergeBudget([]byte(tc.theirs))
			wantMessage := "Merge task candidate\n\n"
			for _, key := range keys {
				wantMessage += fmt.Sprintf("budget: max(%s %d, %d)\n", key, left[key], right[key])
			}
			if msg := gitTest(t, path, "show", "-s", "--format=%B", merged); msg != strings.TrimSpace(wantMessage) {
				t.Fatal(msg)
			}
			if gitTest(t, dir, "rev-parse", "HEAD") != head || gitTest(t, path, "status", "--porcelain") != "" {
				t.Fatal("merge advanced head or left a dirty tree")
			}
		})
	}
}

func TestMergeBudgetConflictWithOtherFilesStillConflicts(t *testing.T) {
	t.Parallel()
	r, _, _, head, candidate := budgetBranches(t, budgetText(120, 50, 30), budgetText(150, 70, 30), true)
	path := budgetIntegration(t, r)
	_, err := r.Merge(context.Background(), path, head, candidate)
	var conflict *ErrMergeConflict
	if !errors.As(err, &conflict) || !reflect.DeepEqual(conflict.Files, []string{"file"}) {
		t.Fatalf("conflict: %v", err)
	}
	if gitTest(t, path, "status", "--porcelain") != "" || gitTest(t, path, "rev-parse", "HEAD") != head {
		t.Fatal("merge did not abort cleanly")
	}
	if _, err := r.run(context.Background(), path, nil, nil, "rev-parse", "--verify", "MERGE_HEAD"); err == nil {
		t.Fatal("merge still pending")
	}
}

func TestParseMergeBudgetRejectsInvalid(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, data string
	}{
		{"unknown_key", strings.Replace(budgetText(150, 70, 30), "\n}", ",\n  \"extra\": 1\n}", 1)},
		{"fraction", strings.Replace(budgetText(150, 70, 30), "150", "150.5", 1)},
		{"string", strings.Replace(budgetText(150, 70, 30), "150", "\"150\"", 1)},
		{"zero", strings.Replace(budgetText(150, 70, 30), "150", "0", 1)},
		{"negative", strings.Replace(budgetText(150, 70, 30), "150", "-1", 1)},
		{"null", strings.Replace(budgetText(150, 70, 30), "150", "null", 1)},
		{"duplicate_key", strings.Replace(budgetText(150, 70, 30), "\n}", ",\n  \"core_lines\": 170\n}", 1)},
		{"missing_keys", `{"core_lines":150}`},
		{"multiple_objects", budgetText(150, 70, 30) + `{}`},
		{"array", `[150,70,30,12,9]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := parseMergeBudget([]byte(tc.data)); err == nil {
				t.Fatalf("invalid budget accepted: %s", tc.data)
			}
		})
	}
}

func TestMergeBudgetInvalidLeavesConflict(t *testing.T) {
	t.Parallel()
	valid := budgetText(120, 50, 30)
	bad := strings.Replace(budgetText(150, 70, 30), "\n}", ",\n  \"extra\": 1\n}", 1)
	for _, side := range []string{"ours", "theirs"} {
		t.Run(side, func(t *testing.T) {
			ours, theirs := valid, bad
			if side == "ours" {
				ours, theirs = bad, valid
			}
			r, _, tree, head, candidate := budgetBranches(t, ours, theirs, false)
			path := budgetIntegration(t, r)
			_, err := r.Merge(context.Background(), path, head, candidate)
			var conflict *ErrMergeConflict
			if !errors.As(err, &conflict) || !reflect.DeepEqual(conflict.Files, []string{"theora.budget.json"}) {
				t.Fatalf("invalid budget accepted: %v", err)
			}
			if _, err := r.MergeHead(context.Background(), tree, head); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(filepath.Join(tree, "theora.budget.json"))
			if err != nil {
				t.Fatal(err)
			}
			if solved, err := r.ResolveBudgetConflict(context.Background(), tree); err != nil || solved {
				t.Fatalf("invalid prepare: %v %v", solved, err)
			}
			after, err := os.ReadFile(filepath.Join(tree, "theora.budget.json"))
			if err != nil || string(after) != string(before) {
				t.Fatalf("invalid budget changed: %v", err)
			}
			files, err := r.ConflictFiles(context.Background(), tree)
			if err != nil || !reflect.DeepEqual(files, []string{"theora.budget.json"}) {
				t.Fatalf("invalid budget staged: %v %v", files, err)
			}
		})
	}
}

func TestResolveBudgetConflictInWorktree(t *testing.T) {
	t.Parallel()
	r, _, tree, head, _ := budgetBranches(t, budgetText(120, 50, 40), budgetText(150, 70, 30), true)
	ctx := context.Background()
	files, err := r.MergeHead(ctx, tree, head)
	if err != nil || !containsBudget(files) {
		t.Fatalf("prepare did not conflict: %v %v", files, err)
	}
	before, err := os.ReadFile(filepath.Join(tree, "file"))
	if err != nil {
		t.Fatal(err)
	}
	if solved, err := r.ResolveBudgetConflict(ctx, tree); err != nil || !solved {
		t.Fatalf("resolve: %v %v", solved, err)
	}
	if got := gitTest(t, tree, "show", ":0:theora.budget.json"); got != strings.TrimSpace(budgetText(150, 70, 40)) {
		t.Fatal(got)
	}
	files, err = r.ConflictFiles(ctx, tree)
	if err != nil || !reflect.DeepEqual(files, []string{"file"}) || !r.PendingMerge(ctx, tree) {
		t.Fatalf("other conflict lost: %v %v", files, err)
	}
	after, err := os.ReadFile(filepath.Join(tree, "file"))
	if err != nil || string(after) != string(before) {
		t.Fatalf("other file changed: %v", err)
	}
	if solved, err := r.ResolveBudgetConflict(ctx, tree); err != nil || solved {
		t.Fatalf("second resolve: %v %v", solved, err)
	}
}

func TestCaptureBudgetMessageKeepsInputs(t *testing.T) {
	t.Parallel()
	for _, point := range []string{"before_stage", "after_stage"} {
		t.Run(point, func(t *testing.T) {
			t.Parallel()
			r, dir, tree, head, _ := budgetBranches(t, budgetText(120, 50, 30), budgetText(100, 70, 30), false)
			ctx := context.Background()
			if _, err := r.MergeHead(ctx, tree, head); err != nil {
				t.Fatal(err)
			}
			want := "budget: max(core_lines 100, 120)\nbudget: max(core_package_lines 70, 50)\nbudget: max(cmd_theora_lines 30, 30)\nbudget: max(core_packages 12, 12)\nbudget: max(sqlite_tables 9, 9)"
			if point == "before_stage" {
				if err := r.recordMergeBudget(ctx, tree, want+"\n"); err != nil {
					t.Fatal(err)
				}
			}
			if solved, err := r.ResolveBudgetConflict(ctx, tree); err != nil || !solved {
				t.Fatalf("resolve: %v %v", solved, err)
			}
			// No memory carries the note, and the original index stages are gone.
			r, err := Open(ctx, dir, "main")
			if err != nil {
				t.Fatal(err)
			}
			if solved, err := r.ResolveBudgetConflict(ctx, tree); err != nil || solved {
				t.Fatalf("staged reentry: %v %v", solved, err)
			}
			merged := capture(t, r, tree, 1)
			message := gitTest(t, tree, "show", "-s", "--format=%B", merged)
			if !strings.HasSuffix(message, want) || strings.Count(message, "budget: max(") != 5 {
				t.Fatalf("lost original inputs or duplicated notes: %s", message)
			}
		})
	}
}

func TestBudgetMessageFailureLeavesConflict(t *testing.T) {
	t.Parallel()
	r, _, tree, head, _ := budgetBranches(t, budgetText(120, 50, 30), budgetText(100, 70, 30), false)
	ctx := context.Background()
	if _, err := r.MergeHead(ctx, tree, head); err != nil {
		t.Fatal(err)
	}
	name, _, err := r.readMergeMessage(ctx, tree)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(name, 0700); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(tree, "theora.budget.json"))
	if err != nil {
		t.Fatal(err)
	}
	if solved, err := r.ResolveBudgetConflict(ctx, tree); err == nil || solved {
		t.Fatalf("resolved without durable budget note: %v %v", solved, err)
	}
	after, err := os.ReadFile(filepath.Join(tree, "theora.budget.json"))
	if err != nil || string(after) != string(before) {
		t.Fatalf("budget changed despite note failure: %s %v", after, err)
	}
	if files, err := r.ConflictFiles(ctx, tree); err != nil || !reflect.DeepEqual(files, []string{"theora.budget.json"}) {
		t.Fatalf("budget staged despite note failure: %v %v", files, err)
	}
}

// Exercise Merge's error handler, not the public worktree resolver: create the
// same pending integration merge, then inject I/O failure before auto-resolution.
func TestMergeBudgetIOFailureKeepsCause(t *testing.T) {
	t.Parallel()
	for _, point := range []string{"message_read", "budget_write"} {
		t.Run(point, func(t *testing.T) {
			t.Parallel()
			r, dir, path, head, target, cause := budgetIOFailure(t, point)
			ctx := context.Background()
			note, err := r.mergeBudgetNote(ctx, path, cause)
			var conflict *ErrMergeConflict
			if err == nil || note != "" || errors.As(err, &conflict) || !errors.Is(err, cause) {
				t.Fatalf("I/O failure became ordinary conflict: %q %v", note, err)
			}
			if point == "message_read" {
				var readErr *os.PathError
				if !errors.As(err, &readErr) || readErr.Path != target || !errors.Is(readErr, os.ErrNotExist) {
					t.Fatalf("lost message read cause: %v", err)
				}
			} else {
				var writeErr *os.LinkError
				if !errors.As(err, &writeErr) || writeErr.Op != "rename" || writeErr.New != target {
					t.Fatalf("lost budget write cause: %v", err)
				}
			}
			checkBudgetAbort(t, r, dir, path, head)
		})
	}
}

func budgetIOFailure(t *testing.T, point string) (*Repo, string, string, string, string, error) {
	r, dir, _, head, candidate := budgetBranches(t, budgetText(120, 50, 30), budgetText(150, 70, 30), true)
	path := budgetIntegration(t, r)
	ctx := context.Background()
	gitTest(t, path, "checkout", "--detach", head)
	_, cause := r.run(ctx, path, nil, nil, "-c", "user.name=Test", "-c", "user.email=test@local", "merge", "--no-ff", "--no-commit", candidate)
	if cause == nil {
		t.Fatal("expected pending merge conflict")
	}
	files, err := r.run(ctx, path, nil, nil, "diff", "--name-only", "--diff-filter=U", "-z")
	if err != nil || !reflect.DeepEqual(nulNames(files), []string{"file", "theora.budget.json"}) {
		t.Fatalf("pending conflicts: %q %v", files, err)
	}
	target, _, err := r.readMergeMessage(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if point == "budget_write" {
		target = filepath.Join(path, "theora.budget.json")
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if point == "budget_write" {
		// Rename cannot replace a directory, independent of permissions.
		if err := os.Mkdir(target, 0700); err != nil {
			t.Fatal(err)
		}
	}
	return r, dir, path, head, target, cause
}

func checkBudgetAbort(t *testing.T, r *Repo, dir, path, head string) {
	if gitTest(t, path, "status", "--porcelain") != "" || gitTest(t, path, "rev-parse", "HEAD") != head {
		t.Fatal("merge did not abort cleanly")
	}
	if _, err := r.run(context.Background(), path, nil, nil, "rev-parse", "--verify", "MERGE_HEAD"); err == nil {
		t.Fatal("merge still pending")
	}
	if gitTest(t, dir, "rev-parse", "HEAD") != head {
		t.Fatal("integration branch advanced after I/O failure")
	}
}

func TestAbortedBudgetMessageDoesNotReachCapture(t *testing.T) {
	t.Parallel()
	r, _, tree, head, _ := budgetBranches(t, budgetText(120, 50, 30), budgetText(100, 70, 30), false)
	ctx := context.Background()
	if _, err := r.MergeHead(ctx, tree, head); err != nil {
		t.Fatal(err)
	}
	if solved, err := r.ResolveBudgetConflict(ctx, tree); err != nil || !solved {
		t.Fatalf("resolve: %v %v", solved, err)
	}
	if err := r.AbortMerge(ctx, tree); err != nil {
		t.Fatal(err)
	}
	put(t, tree, "new.txt", "unrelated change\n")
	merged := capture(t, r, tree, 1)
	if message := gitTest(t, tree, "show", "-s", "--format=%B", merged); strings.Contains(message, "budget:") {
		t.Fatalf("aborted merge's note leaked: %s", message)
	}
}

func TestBudgetInterruptedWriteStaysOutsideCapture(t *testing.T) {
	t.Parallel()
	for _, data := range []string{"", "{\n  \"core_lines\": 150", budgetText(120, 70, 30)} {
		t.Run(fmt.Sprintf("bytes_%d", len(data)), func(t *testing.T) {
			t.Parallel()
			r, _, tree, head, candidate := budgetBranches(t, budgetText(120, 50, 30), budgetText(100, 70, 30), false)
			ctx := context.Background()
			if files, err := r.MergeHead(ctx, tree, head); err != nil || !containsBudget(files) {
				t.Fatalf("no pending budget merge: %v %v", files, err)
			}
			name := abandonBudgetWrite(t, r, tree, data)
			if solved, err := r.ResolveBudgetConflict(ctx, tree); err != nil || !solved {
				t.Fatalf("pending merge not resolved on reentry: %v %v", solved, err)
			}
			if files, err := r.StageFiles(ctx, tree); err != nil || !reflect.DeepEqual(files, []string{"theora.budget.json"}) {
				t.Fatalf("extra staged data: %v %v", files, err)
			}
			merged := capture(t, r, tree, 1)
			if files, err := r.ChangedFiles(ctx, candidate, merged); err != nil || !reflect.DeepEqual(files, []string{"theora.budget.json"}) {
				t.Fatalf("extra captured data: %v %v", files, err)
			}
			if got := gitTest(t, tree, "show", merged+":theora.budget.json"); got != strings.TrimSpace(budgetText(120, 70, 30)) {
				t.Fatal(got)
			}
			if parents := gitTest(t, tree, "show", "-s", "--format=%P", merged); parents != candidate+" "+head {
				t.Fatal(parents)
			}
			if abandoned, err := os.ReadFile(name); err != nil || string(abandoned) != data {
				t.Fatalf("test did not retain the interrupted write: %q %v", abandoned, err)
			}
		})
	}
}

// Use the production allocation seam and abandon it before Rename, exactly as
// an exit between CreateTemp/Write and Rename would do. No test cleanup removes it.
func abandonBudgetWrite(t *testing.T, r *Repo, tree, data string) string {
	file, err := r.newMergeBudgetFile(context.Background(), tree)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := file.WriteString(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		t.Fatal(err)
	}
	gitDir := gitTest(t, tree, "rev-parse", "--absolute-git-dir")
	if filepath.Clean(filepath.Dir(file.Name())) != filepath.Clean(gitDir) {
		t.Fatalf("temporary budget is in candidate tree: %s", file.Name())
	}
	return file.Name()
}

func TestResolveBudgetConflictRejectsWorktree(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	tree := taskTree(t, r, dir, base)
	ctx := context.Background()
	if _, err := r.ResolveBudgetConflict(ctx, dir); err == nil {
		t.Fatal("accepted an unowned worktree")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if solved, err := r.ResolveBudgetConflict(canceled, tree); err == nil || solved {
		t.Fatalf("canceled resolve: %v %v", solved, err)
	}
}

func TestResolveBudgetConflictOnlyRoot(t *testing.T) {
	t.Parallel()
	r, dir, _ := repository(t)
	name := "nested/theora.budget.json"
	put(t, dir, name, budgetText(100, 50, 30))
	gitTest(t, dir, "add", name)
	gitTest(t, dir, "commit", "-qm", "Nested base")
	base := gitTest(t, dir, "rev-parse", "HEAD")
	tree := taskTree(t, r, dir, base)
	put(t, tree, name, budgetText(150, 70, 30))
	capture(t, r, tree, 1)
	put(t, dir, name, budgetText(120, 50, 30))
	gitTest(t, dir, "add", name)
	gitTest(t, dir, "commit", "-qm", "Nested head")
	head := gitTest(t, dir, "rev-parse", "HEAD")
	ctx := context.Background()
	if files, err := r.MergeHead(ctx, tree, head); err != nil || !reflect.DeepEqual(files, []string{name}) {
		t.Fatalf("nested conflict: %v %v", files, err)
	}
	before, err := os.ReadFile(filepath.Join(tree, name))
	if err != nil {
		t.Fatal(err)
	}
	if solved, err := r.ResolveBudgetConflict(ctx, tree); err != nil || solved {
		t.Fatalf("nested budget resolved: %v %v", solved, err)
	}
	after, err := os.ReadFile(filepath.Join(tree, name))
	if err != nil || string(after) != string(before) {
		t.Fatalf("nested budget changed: %v", err)
	}
	if files, err := r.ConflictFiles(ctx, tree); err != nil || !reflect.DeepEqual(files, []string{name}) {
		t.Fatalf("nested conflict staged: %v %v", files, err)
	}
}
