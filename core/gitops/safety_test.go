package gitops

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestHooksAreDisabled(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	for _, name := range []string{"pre-commit", "post-merge"} {
		hook := filepath.Join(dir, ".git", "hooks", name)
		if err := os.WriteFile(hook, []byte("#!/bin/sh\necho ran > hook-ran\nexit 1\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	put(t, path, "candidate", "candidate\n")
	candidate := capture(t, r, path, 1)
	if err := r.FastForwardCheckout(context.Background(), dir, candidate, base); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "hook-ran")); !os.IsNotExist(err) {
		t.Fatalf("post-merge hook ran: %v", err)
	}
	// Diverge from the captured candidate without invoking a fixture commit hook.
	put(t, path, "second", "second\n")
	second := capture(t, r, path, 2)
	other := filepath.Join(dir, ".theora", "worktrees", "other")
	if err := r.AddWorktree(context.Background(), other, "theora/g/other/a1", candidate); err != nil {
		t.Fatal(err)
	}
	put(t, other, "other", "other\n")
	head := capture(t, r, other, 1)
	integration, err := r.PrepareIntegration(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Merge(context.Background(), integration, head, second); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(integration, "hook-ran")); !os.IsNotExist(err) {
		t.Fatalf("merge hook ran: %v", err)
	}
}

func TestNoForbiddenGitArguments(t *testing.T) {
	t.Parallel()
	// The contract bans command arguments in production, not this test's vocabulary.
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	forceCount := 0
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			value, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(value, "--force") {
				forceCount++
			}
			if forbiddenGitArgument(file, lit, value) {
				t.Errorf("%s: forbidden %q", path, value)
			}
			return true
		})
	}
	if forceCount != 1 {
		t.Fatalf("force calls: %d", forceCount)
	}
}

func forbiddenGitArgument(file *ast.File, lit *ast.BasicLit, value string) bool {
	for _, arg := range []string{"reset", "clean"} {
		if strings.Contains(value, arg) {
			return true
		}
	}
	if strings.Contains(value, "push") && (value != "push" || !(pushArgument(file, lit) || stashArgument(file, lit))) {
		return true
	}
	return strings.Contains(value, "--force") && (value != "--force" || !removalArgument(file, lit))
}

// Only the fixed, non-force publication argv is an allowed push literal.
// push -u is the Goal branch publication; it is still not a force push.
func pushArgument(file *ast.File, target *ast.BasicLit) bool {
	allowed := false
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		method, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || method.Sel.Name != "run" || len(call.Args) < 5 || call.Args[4] != target {
			return true
		}
		if pushShape(call, []string{`"push"`, `"--"`, "remote", "branch"}) || pushShape(call, []string{`"push"`, `"-u"`, `"--"`, "remote", "branch"}) {
			allowed = true
		}
		return true
	})
	return allowed
}

func pushShape(call *ast.CallExpr, want []string) bool {
	if len(call.Args) != len(want)+4 {
		return false
	}
	for i, name := range want {
		var value string
		switch arg := call.Args[i+4].(type) {
		case *ast.BasicLit:
			value = arg.Value
		case *ast.Ident:
			value = arg.Name
		}
		if i == len(want)-1 && (value == "refspec" || value == "branch") && name == "branch" {
			continue
		}
		if value != name {
			return false
		}
	}
	return true
}

// Only the fixed, include-untracked stash argv may use the stash push subcommand.
func stashArgument(file *ast.File, target *ast.BasicLit) bool {
	allowed := false
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 9 || call.Args[5] != target {
			return true
		}
		method, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || method.Sel.Name != "run" {
			return true
		}
		for i, want := range []string{`"stash"`, `"push"`, `"--include-untracked"`, `"--message"`} {
			arg, ok := call.Args[i+4].(*ast.BasicLit)
			if !ok || arg.Value != want {
				return true
			}
		}
		message, ok := call.Args[8].(*ast.Ident)
		allowed = ok && message.Name == "message"
		return true
	})
	return allowed
}

func TestStashGitArgumentIsNarrowlyAllowed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args      string
		forbidden bool
	}{
		{`"stash", "push", "--include-untracked", "--message", message`, false},
		{`"stash", "push", "--message", message`, true},
		{`"stash", "push", "--all", "--message", message`, true},
		{`"stash", "push", "--include-untracked", "--message", message, "--force"`, true},
		{`"push", "--include-untracked", "--message", message`, true},
		{`"push", "--", "--include-untracked", "--message", message`, true},
	} {
		file, err := parser.ParseFile(token.NewFileSet(), "arguments.go", "package gitops; func probe() { r.run(ctx, path, nil, nil, "+tc.args+") }", 0)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			value, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			found = found || forbiddenGitArgument(file, lit, value)
			return true
		})
		if found != tc.forbidden {
			t.Errorf("%s: forbidden=%v, want %v", tc.args, found, tc.forbidden)
		}
	}
}

func TestForbiddenGitArgumentVariants(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args      string
		forbidden bool
	}{
		{`"reset --hard"`, true},
		{`"git clean -fd"`, true},
		{`"push origin main"`, true},
		{`"--force-with-lease"`, true},
		{`"worktree", "remove", "--force-with-lease"`, true},
		{`"branch", "--force"`, true},
		{`"worktree remove --force"`, true},
		{`"worktree", "remove", "--force"`, false},
		{`"merge", "--ff-only"`, false},
	} {
		file, err := parser.ParseFile(token.NewFileSet(), "arguments.go", "package gitops; func probe() { command("+tc.args+") }", 0)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		ast.Inspect(file, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				value, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				found = found || forbiddenGitArgument(file, lit, value)
			}
			return true
		})
		if found != tc.forbidden {
			t.Errorf("%s: forbidden=%v, want %v", tc.args, found, tc.forbidden)
		}
	}
}

func removalArgument(file *ast.File, target *ast.BasicLit) bool {
	allowed := false
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		for i, arg := range call.Args {
			if arg != target || i < 2 {
				continue
			}
			first, ok1 := call.Args[i-2].(*ast.BasicLit)
			second, ok2 := call.Args[i-1].(*ast.BasicLit)
			if ok1 && ok2 && first.Value == `"worktree"` && second.Value == `"remove"` {
				allowed = true
			}
		}
		return true
	})
	return allowed
}

func TestFastForwardCheckoutProtectsUserChanges(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	put(t, path, "file", "candidate\n")
	candidate := capture(t, r, path, 1)
	if err := r.UpdateBranch(context.Background(), candidate, base); err == nil {
		t.Fatal("CAS accepted checked-out branch")
	}
	if err := r.FastForwardCheckout(context.Background(), path, candidate, base); err == nil {
		t.Fatal("accepted task checkout")
	}
	put(t, dir, "file", "operator change\n")
	if err := r.FastForwardCheckout(context.Background(), dir, candidate, base); !errors.Is(err, ErrMainCheckoutDirty) {
		t.Fatal(err)
	}
	if got := gitTest(t, dir, "rev-parse", "HEAD"); got != base {
		t.Fatal(got)
	}
	put(t, dir, "file", "base\n")
	put(t, dir, "untracked", "keep\n")
	if err := r.FastForwardCheckout(context.Background(), dir, candidate, base); err != nil {
		t.Fatal(err)
	}
	if got := gitTest(t, dir, "rev-parse", "HEAD"); got != candidate {
		t.Fatal(got)
	}
	err := r.FastForwardCheckout(context.Background(), dir, candidate, base)
	var moved *ErrBranchMoved
	if !errors.As(err, &moved) || moved.Actual != candidate {
		t.Fatal(err)
	}
}

func TestWorktreeOwnershipAndRecreation(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	if err := r.RemoveWorktree(context.Background(), dir, "main"); err == nil {
		t.Fatal("accepted user checkout removal")
	}
	if err := r.RemoveWorktree(context.Background(), path, "theora/g/wrong/a1"); err == nil {
		t.Fatal("accepted wrong branch")
	}
	foreign := filepath.Join(dir, ".theora", "worktrees", "foreign")
	gitTest(t, dir, "worktree", "add", "-b", "theora/foreign", foreign, base)
	if err := r.RemoveWorktree(context.Background(), foreign, "theora/foreign"); err == nil {
		t.Fatal("accepted unowned worktree")
	}
	put(t, path, "file", "unfinished\n")
	reopened, err := Open(context.Background(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.RemoveWorktree(context.Background(), path, "theora/g/t/a1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if got := gitTest(t, dir, "branch", "--list", "theora/g/t/a1"); got != "" {
		t.Fatal(got)
	}
	integration, err := r.PrepareIntegration(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	put(t, integration, "file", "unfinished merge\n")
	if _, err := r.PrepareIntegration(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := gitTest(t, integration, "status", "--porcelain"); got != "" {
		t.Fatal(got)
	}
}

func TestDiffAndLimits(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	put(t, path, "spaced file", "content\n")
	candidate := capture(t, r, path, 1)
	files, err := r.ChangedFiles(context.Background(), base, candidate)
	if err != nil || strings.Join(files, ",") != "spaced file" {
		t.Fatalf("%v %v", files, err)
	}
	diff, truncated, err := r.Diff(context.Background(), base, candidate, 10)
	if err != nil || !truncated || len(diff) != 10 {
		t.Fatalf("%q %v %v", diff, truncated, err)
	}
	diff, truncated, err = r.Diff(context.Background(), base, candidate, 524288)
	if err != nil || truncated || !strings.Contains(string(diff), "+content") {
		t.Fatalf("%q %v %v", diff, truncated, err)
	}
	stat, err := r.DiffStat(context.Background(), base, candidate)
	if err != nil || !strings.Contains(string(stat), "1 file changed") {
		t.Fatalf("%s %v", stat, err)
	}
	if err := r.AddWorktree(context.Background(), filepath.Join(dir, ".theora", "worktrees", strings.Repeat("x", 201)), "theora/long", base); err == nil {
		t.Fatal("accepted long path")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.Head(ctx); err == nil {
		t.Fatal("ignored cancellation")
	}
}

func TestRemoveWorktreeAfterInterruptedDeletion(t *testing.T) {
	t.Parallel()
	for _, branchDeleted := range []bool{false, true} {
		t.Run(strconv.FormatBool(branchDeleted), func(t *testing.T) {
			r, dir, base := repository(t)
			path := taskTree(t, r, dir, base)
			gitTest(t, dir, "worktree", "remove", path)
			if branchDeleted {
				gitTest(t, dir, "branch", "-D", "theora/g/t/a1")
			}
			reopened, err := Open(context.Background(), dir, "main")
			if err != nil {
				t.Fatal(err)
			}
			if err := reopened.RemoveWorktree(context.Background(), path, "theora/g/t/a1"); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(path + ".owner"); !os.IsNotExist(err) {
				t.Fatalf("ownership record remains: %v", err)
			}
			if got := gitTest(t, dir, "branch", "--list", "theora/g/t/a1"); got != "" {
				t.Fatal(got)
			}
			if got := gitTest(t, dir, "rev-parse", "main"); got != base {
				t.Fatalf("main changed: %s", got)
			}
		})
	}
}

func TestPrepareIntegrationAfterInterruptedDeletion(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	path, err := r.PrepareIntegration(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	gitTest(t, dir, "worktree", "remove", path)
	reopened, err := Open(context.Background(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopened.PrepareIntegration(context.Background())
	if err != nil || got != path {
		t.Fatalf("integration recreation: %s, %v", got, err)
	}
	if got := gitTest(t, path, "rev-parse", "HEAD"); got != base {
		t.Fatal(got)
	}
	if err := reopened.ownedTree(context.Background(), path, ""); err != nil {
		t.Fatal(err)
	}
}

func TestInterruptedDeletionRejectsReusedLocations(t *testing.T) {
	t.Parallel()
	for _, occupant := range []string{"directory", "checkout", "registration"} {
		t.Run(occupant, func(t *testing.T) {
			r, dir, base := repository(t)
			path := taskTree(t, r, dir, base)
			gitTest(t, dir, "worktree", "remove", path)
			switch occupant {
			case "directory":
				put(t, path, "user-file", "keep\n")
			case "checkout":
				gitTest(t, dir, "worktree", "add", filepath.Join(dir, "user-tree"), "theora/g/t/a1")
			case "registration":
				gitTest(t, dir, "worktree", "add", "--detach", path, base)
			}
			reopened, err := Open(context.Background(), dir, "main")
			if err != nil {
				t.Fatal(err)
			}
			if err := reopened.RemoveWorktree(context.Background(), path, "theora/g/t/a1"); err == nil {
				t.Fatal("accepted a reused location")
			}
			if got := gitTest(t, dir, "rev-parse", "theora/g/t/a1"); got != base {
				t.Fatal(got)
			}
			if _, err := os.Lstat(path + ".owner"); err != nil {
				t.Fatal(err)
			}
			if occupant == "directory" {
				data, err := os.ReadFile(filepath.Join(path, "user-file"))
				if err != nil || string(data) != "keep\n" {
					t.Fatalf("user directory changed: %q, %v", data, err)
				}
			}
		})
	}
}

func TestFailedWorktreeAddRetainsOwnership(t *testing.T) {
	t.Parallel()
	r, dir, _ := repository(t)
	put(t, dir, ".gitattributes", "file filter=fail\n")
	gitTest(t, dir, "add", ".gitattributes")
	gitTest(t, dir, "commit", "-m", "require checkout filter")
	base := gitTest(t, dir, "rev-parse", "HEAD")
	gitTest(t, dir, "config", "filter.fail.smudge", "git nonexistent-command")
	gitTest(t, dir, "config", "filter.fail.required", "true")
	path := filepath.Join(dir, ".theora", "worktrees", "g--t--a1")
	branch := "theora/g/t/a1"
	if err := r.AddWorktree(context.Background(), path, branch, base); err == nil {
		t.Fatal("required smudge failure was ignored")
	}
	if got := gitTest(t, dir, "rev-parse", "refs/heads/"+branch); got != base {
		t.Fatalf("failed checkout did not leave the created task ref: %s", got)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("failed checkout left a worktree directory: %v", err)
	}
	if got := gitTest(t, dir, "worktree", "list", "--porcelain"); strings.Contains(got, "branch refs/heads/"+branch) {
		t.Fatalf("failed checkout left a worktree registration: %s", got)
	}
	data, err := os.ReadFile(path + ".owner")
	if err != nil || string(data) != branch {
		t.Fatalf("failed checkout lost ownership: %q, %v", data, err)
	}
	reopened, err := Open(context.Background(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.RemoveWorktree(context.Background(), path, branch); err != nil {
		t.Fatal(err)
	}
	if got := gitTest(t, dir, "branch", "--list", branch); got != "" {
		t.Fatalf("task ref remains after cleanup: %s", got)
	}
	if _, err := os.Lstat(path + ".owner"); !os.IsNotExist(err) {
		t.Fatalf("ownership remains after cleanup: %v", err)
	}
	if got := gitTest(t, dir, "rev-parse", "main"); got != base {
		t.Fatalf("cleanup changed main: %s", got)
	}
	gitTest(t, dir, "config", "--remove-section", "filter.fail")
	if err := reopened.AddWorktree(context.Background(), path, branch, base); err != nil {
		t.Fatalf("next attempt failed: %v", err)
	}
}

func TestWorktreeAddRejectsExistingTaskRef(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	branch := "theora/g/t/a1"
	gitTest(t, dir, "branch", branch, base)
	path := filepath.Join(dir, ".theora", "worktrees", "g--t--a1")
	if err := r.AddWorktree(context.Background(), path, branch, base); err == nil {
		t.Fatal("accepted an existing task ref")
	}
	if _, err := os.Lstat(path + ".owner"); !os.IsNotExist(err) {
		t.Fatalf("claimed a pre-existing task ref: %v", err)
	}
	if err := r.RemoveWorktree(context.Background(), path, branch); err == nil {
		t.Fatal("accepted deletion of an unowned task ref")
	}
	if got := gitTest(t, dir, "rev-parse", "refs/heads/"+branch); got != base {
		t.Fatalf("pre-existing task ref changed: %s", got)
	}
}

func TestWorktreeAddRejectsCancelledAndInvalidInput(t *testing.T) {
	t.Parallel()
	for _, input := range []string{"cancelled", "invalid-path"} {
		t.Run(input, func(t *testing.T) {
			r, dir, base := repository(t)
			path := filepath.Join(dir, ".theora", "worktrees", "g--t--a1")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if input == "cancelled" {
				cancel()
			} else {
				path = filepath.Join(dir, "outside")
			}
			if err := r.AddWorktree(ctx, path, "theora/g/t/a1", base); err == nil {
				t.Fatal("accepted invalid input")
			}
			if _, err := os.Lstat(path + ".owner"); !os.IsNotExist(err) {
				t.Fatalf("invalid input created ownership: %v", err)
			}
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				t.Fatalf("invalid input created worktree directory: %v", err)
			}
			if got := gitTest(t, dir, "branch", "--list", "theora/g/t/a1"); got != "" {
				t.Fatalf("invalid input created task ref: %s", got)
			}
		})
	}
}
