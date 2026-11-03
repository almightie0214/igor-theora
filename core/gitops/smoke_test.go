package gitops

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestBuildChanged(t *testing.T) {
	t.Run("history-shapes", checkBuildHistory)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	for _, tc := range []struct {
		path string
		want bool
	}{
		{"roles/designer/tools.md", true},
		{"AGENTS.md", true},
		{"contracts.go", true},
		{"docs/guide.md", false},
	} {
		t.Run(tc.path, func(t *testing.T) {
			r, dir, base := repository(t)
			put(t, dir, tc.path, "changed\n")
			gitTest(t, dir, "add", tc.path)
			gitTest(t, dir, "commit", "-qm", "change input")
			head := gitTest(t, dir, "rev-parse", "HEAD")
			got, err := r.BuildChanged(context.Background(), base, head)
			if err != nil || got != tc.want {
				t.Fatalf("BuildChanged = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

func TestRevertCommit(t *testing.T) {
	for _, mode := range []string{"merge", "fast-forward"} {
		t.Run(mode, func(t *testing.T) { checkRevertCommit(t, mode) })
	}
}

func TestProjectInitialization(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"candidate-files", checkInitializationCandidateFiles},
		{"clone-with-commit", checkInitializationCloneWithCommit},
		{"clone-empty-remote", checkInitializationCloneEmptyRemote},
		{"clone-absent-repository", checkInitializationCloneAbsentRepository},
	} {
		t.Run(tc.name, tc.run)
	}
}

func checkInitializationCandidateFiles(t *testing.T) {
	r, dir, base := repository(t)
	ctx := context.Background()
	put(t, dir, "file", "staged user edit\n")
	gitTest(t, dir, "add", "file")
	put(t, dir, "file", "unstaged user edit\n")
	put(t, dir, "initial.txt", "project defaults\n")
	index := filepath.Join(dir, ".git", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	temporary := filepath.Join(t.TempDir(), "index")
	for _, args := range [][]string{{"read-tree", base}, {"add", "--", "initial.txt"}} {
		if _, err := r.LocalIndex(ctx, temporary, args...); err != nil {
			t.Fatal(err)
		}
	}
	tree, err := r.LocalIndex(ctx, temporary, "write-tree")
	if err != nil {
		t.Fatal(err)
	}
	commit, err := r.LocalIndex(ctx, temporary, "-c", "user.name=Theora", "-c", "user.email=theora@local", "commit-tree", tree, "-p", base, "-m", "initial project files")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.LocalIndex(ctx, temporary, "update-ref", "--no-deref", "refs/heads/main", commit, base); err != nil {
		t.Fatal(err)
	}
	if got := gitTest(t, dir, "diff", "--name-only", base, commit); got != "initial.txt" {
		t.Fatal(got)
	}
	if _, err := r.LocalIndex(ctx, temporary, "update-ref", "--no-deref", "refs/heads/main", base, base); err == nil {
		t.Fatal("stale CAS overwrote branch")
	}
	after, err := os.ReadFile(index)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("user index changed", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "file"))
	if err != nil || string(data) != "unstaged user edit\n" {
		t.Fatal("user worktree changed", err)
	}
}

func TestRepository(t *testing.T) {
	t.Run("WithBranch", checkWithBranch)
	t.Run("OpenRejectsBareLinkedAndWrongBranch", checkOpenRejectsBareLinkedAndWrongBranch)
	t.Run("InspectProjectWithoutCommit", checkInspectProjectWithoutCommit)
}

func TestOwnedWorktree(t *testing.T) {
	t.Run("WorktreeOwnershipAndRecreation", checkWorktreeOwnershipAndRecreation)
	t.Run("RemoveWorktreeAfterInterruptedDeletion", checkRemoveWorktreeAfterInterruptedDeletion)
	t.Run("InterruptedDeletionRejectsReusedLocations", checkInterruptedDeletionRejectsReusedLocations)
	t.Run("CheckoutDetached", checkCheckoutDetached)
	t.Run("CheckDetached", checkCheckDetached)
	t.Run("GateBaseDetached", checkGateBaseDetached)
	t.Run("TaskStateOperations", checkTaskStateOperations)
	t.Run("TaskStateSequence", checkTaskStateSequence)
	t.Run("FastForwardTask", checkFastForwardTask)
	t.Run("DetachedTreeShape", checkDetachedTreeShape)
}

func TestCandidateCapture(t *testing.T) {
	t.Run("CaptureCommitsOnlyTrackedChanges", checkCaptureCommitsOnlyTrackedChanges)
	t.Run("SalvageIncludesUntrackedAndLeavesIndexUntouched", checkSalvageIncludesUntrackedAndLeavesIndexUntouched)
	t.Run("SubmitTreeObservation", checkSubmitTreeObservation)
}

func TestMergeHead(t *testing.T) {
	t.Run("MergeFastForwardAndNoFF", checkMergeFastForwardAndNoFF)
	t.Run("GitMergeHeadReportsConflicts", checkGitMergeHeadReportsConflicts)
	t.Run("MergeSameOlderAndConflict", checkMergeBoundaries)
	t.Run("MixedConflictCapture", checkMixedConflictCapture)
}

// 자식 테스트 실행기는 운영 system 설정 대신 fixture 파일만 Git에 넘긴다.
func runSystemGit(name string) int {
	cmd := exec.Command(name, os.Args[1:]...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_SYSTEM="+filepath.Join(os.Args[2], ".theora", "system.gitconfig"), "GIT_CONFIG_GLOBAL="+os.DevNull)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if cmd.Run() != nil {
		return 1
	}
	return 0
}

func TestTreeReads(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"FileAt", checkFileAt},
		{"BaseTreeFiles", checkBaseTreeFiles},
		{"BaseCheckCommit", checkBaseCheckCommit},
		{"IsAncestorDistinguishesReachabilityAndErrors", checkIsAncestorDistinguishesReachabilityAndErrors},
		{"CommitsBetweenReachabilityAndErrors", checkCommitsBetweenReachabilityAndErrors},
		{"UpstreamLogGraphAndLimit", checkUpstreamLogGraphAndLimit},
	} {
		t.Run(tc.name, tc.run)
	}
}

func TestLocalBranchAdvance(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"AdvanceBranchCreatesFastForwardsAndRefusesRewind", checkAdvanceBranchCreatesFastForwardsAndRefusesRewind},
		{"AdvanceBranchSkipsUncheckedOutBranch", checkAdvanceBranchSkipsUncheckedOutBranch},
	} {
		t.Run(tc.name, tc.run)
	}
}

func checkIntegrationHeadWithoutUpstream(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	if got, err := r.IntegrationHead(ctx); err != nil || got != base {
		t.Fatal("local head", got, err)
	}
	next := gitTest(t, dir, "commit-tree", base+"^{tree}", "-p", base, "-m", "next")
	gitTest(t, dir, "update-ref", "refs/theora/main", next)
	if got, err := r.IntegrationHead(ctx); err != nil || got != base {
		t.Fatal("local head with retained ref", got, err)
	}
}

func checkAdvanceBranchSkipsUncheckedOutBranch(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"missing", "direct", "symbolic"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			r, dir, base := repository(t)
			ctx := context.Background()
			path := taskTree(t, r, dir, base)
			put(t, path, "file", "next\n")
			next := capture(t, r, path, 1)
			old := base
			switch mode {
			case "missing":
				old = ""
			case "direct":
				gitTest(t, dir, "branch", "release", base)
			case "symbolic":
				gitTest(t, dir, "symbolic-ref", "refs/heads/release", "refs/heads/main")
			}
			refs := gitTest(t, dir, "for-each-ref", "--format=%(refname) %(objectname) %(symref)", "refs/heads/")
			status := gitTest(t, dir, "status", "--porcelain")
			if _, err := r.AdvanceBranch(ctx, "release", next, old); !errors.Is(err, ErrBranchNotCheckedOut) {
				t.Fatal(err)
			}
			if got := gitTest(t, dir, "for-each-ref", "--format=%(refname) %(objectname) %(symref)", "refs/heads/"); got != refs {
				t.Fatal("refs changed", got)
			}
			if got := gitTest(t, dir, "status", "--porcelain"); got != status {
				t.Fatal("checkout changed", got)
			}
		})
	}
}

func checkIsAncestorDistinguishesReachabilityAndErrors(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	put(t, path, "new", "candidate\n")
	candidate := capture(t, r, path, 1)
	for _, test := range []struct {
		ancestor, head string
		want           bool
	}{
		{base, candidate, true}, {candidate, candidate, true}, {candidate, base, false},
	} {
		got, err := r.IsAncestor(context.Background(), test.ancestor, test.head)
		if err != nil || got != test.want {
			t.Fatalf("%s -> %s: %v %v", test.ancestor, test.head, got, err)
		}
	}
	for _, test := range []struct{ ancestor, head string }{
		{"--bad", base}, {base, "HEAD"}, {strings.Repeat("0", 40), base},
	} {
		if got, err := r.IsAncestor(context.Background(), test.ancestor, test.head); err == nil || got {
			t.Fatalf("invalid input not rejected: %+v %v %v", test, got, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.IsAncestor(ctx, base, candidate); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}

func checkFileAt(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	put(t, dir, "file", "uncommitted change\n")
	got, err := r.FileAt(ctx, base, "file")
	if err != nil || string(got) != "base\n" {
		t.Fatalf("committed file = %q, %v", got, err)
	}
	content := "\x00binary\r\nwith trailing whitespace \n"
	gate := `{"commands":[["go","test","./..."]]}` + "\n"
	put(t, dir, "nested/file with spaces", content)
	put(t, dir, "theora.gate.json", gate)
	gitTest(t, dir, "add", "-A")
	gitTest(t, dir, "commit", "-m", "add files")
	head := gitTest(t, dir, "rev-parse", "HEAD")
	t.Run("file contents", func(t *testing.T) {
		for name, want := range map[string]string{"nested/file with spaces": content, "theora.gate.json": gate} {
			got, err := r.FileAt(ctx, head, name)
			if err != nil || !bytes.Equal(got, []byte(want)) {
				t.Fatalf("FileAt(%q) = %q, %v", name, got, err)
			}
		}
	})
	t.Run("missing files", func(t *testing.T) {
		for _, name := range []string{"absent", "nested/missing", "file*", "theora.gate.json"} {
			if _, err := r.FileAt(ctx, base, name); !errors.Is(err, ErrFileNotFound) {
				t.Fatalf("missing %q at base: %v", name, err)
			}
		}
	})
	t.Run("other failures are not missing files", func(t *testing.T) {
		if _, err := r.FileAt(ctx, strings.Repeat("0", len(base)), "absent"); err == nil || errors.Is(err, ErrFileNotFound) {
			t.Fatalf("invalid commit reported as missing file: %v", err)
		}
		for _, name := range []string{"", "/file", "../file", "nested/../../file", "./file", "file\x00"} {
			if _, err := r.FileAt(ctx, base, name); err == nil || errors.Is(err, ErrFileNotFound) {
				t.Fatalf("invalid path %q: %v", name, err)
			}
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := r.FileAt(canceled, base, "absent"); !errors.Is(err, context.Canceled) || errors.Is(err, ErrFileNotFound) {
			t.Fatalf("canceled read: %v", err)
		}
	})
}

func gitTest(t *testing.T, dir string, args ...string) string {
	name, err := gitExecutable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(name, append([]string{"-C", dir, "-c", "user.name=Test", "-c", "user.email=test@local", "-c", "commit.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func checkOpenRejectsBareLinkedAndWrongBranch(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	bare := t.TempDir()
	gitTest(t, bare, "init", "--bare")
	linked := taskTree(t, r, dir, base)
	for _, tc := range []struct{ path, branch string }{{bare, "main"}, {linked, "main"}, {dir, "absent"}, {filepath.Join(dir, ".git"), "main"}} {
		if _, err := Open(context.Background(), tc.path, tc.branch); err == nil {
			t.Errorf("accepted %s %s", tc.path, tc.branch)
		}
	}
}

func checkCaptureCommitsOnlyTrackedChanges(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	put(t, path, "ignored", "omit\n")
	put(t, path, "new file", "include\n")
	index := gitTest(t, path, "rev-parse", "--path-format=absolute", "--git-path", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	tree, files, err := r.SubmitTree(context.Background(), path, base)
	if err != nil || !reflect.DeepEqual(files, []string{"new file"}) {
		t.Fatalf("submit: %q %v", files, err)
	}
	after, err := os.ReadFile(index)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("submit changed index", err)
	}
	first := capture(t, r, path, 1)
	if gitTest(t, path, "rev-parse", first+"^{tree}") != tree {
		t.Fatal("capture differs from submitted tree")
	}
	data, err := r.StagedData(context.Background(), path, "new file")
	if err != nil || string(data) != "include\n" {
		t.Fatalf("staged: %q %v", data, err)
	}
	if got := gitTest(t, path, "ls-tree", "--name-only", first); strings.Contains(got, "ignored") || !strings.Contains(got, "new file") {
		t.Fatal(got)
	}
	if _, err := r.Capture(context.Background(), path, Message{Summary: "empty", Task: "g/t", Attempt: 1, Round: 2}); !errors.Is(err, ErrNothingToCommit) {
		t.Fatal(err)
	}
	put(t, path, "file", "second\n")
	second := capture(t, r, path, 2)
	if got := gitTest(t, path, "rev-parse", second+"^"); got != first {
		t.Fatal(got)
	}
	if got := gitTest(t, path, "show", "-s", "--format=%B", second); got != "implement task\n\nTask: g/t\nAttempt: 1\nRound: 2" {
		t.Fatal(got)
	}
}

func checkSalvageIncludesUntrackedAndLeavesIndexUntouched(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	patch := filepath.Join(dir, ".theora", "salvage", "task.patch")
	head := checkSalvageCommitted(t, r, path, base, patch)
	put(t, path, "file", "staged\n")
	gitTest(t, path, "add", "file")
	index := gitTest(t, path, "rev-parse", "--path-format=absolute", "--git-path", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	put(t, path, "file", "unstaged\n")
	put(t, path, "extra", "untracked\n")
	large := strings.Repeat("large untracked line\n", 32*1024)
	put(t, path, "large", large)
	put(t, path, "ignored", "omit\n")
	n, err := r.Salvage(context.Background(), path, base, patch)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(patch)
	if err != nil {
		t.Fatal(err)
	}
	if n != len(data) || !bytes.Contains(data, []byte("+untracked")) || !bytes.Contains(data, []byte("+unstaged")) || bytes.Contains(data, []byte("omit")) {
		t.Fatalf("%d: %s", n, data)
	}
	after, err := os.ReadFile(index)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("index changed: %v", err)
	}
	if gitTest(t, path, "rev-parse", "HEAD") != head || gitTest(t, path, "status", "--porcelain") == "" {
		t.Fatal("salvage changed task head or discarded edits")
	}
	gitTest(t, dir, "apply", "--check", patch)
	gitTest(t, dir, "apply", patch)
	got, err := os.ReadFile(filepath.Join(dir, "large"))
	if err != nil || string(got) != large {
		t.Fatalf("large untracked content incomplete: %v (got %d bytes, want %d)", err, len(got), len(large))
	}
}

func checkMergeFastForwardAndNoFF(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	put(t, path, "candidate", "candidate\n")
	candidate := capture(t, r, path, 1)
	integration, err := r.PrepareIntegration(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	merged, err := r.Merge(context.Background(), integration, base, candidate)
	if err != nil || merged != candidate {
		t.Fatalf("%s %v", merged, err)
	}
	put(t, dir, "main-file", "main\n")
	gitTest(t, dir, "add", "main-file")
	gitTest(t, dir, "commit", "-m", "advance")
	head := gitTest(t, dir, "rev-parse", "HEAD")
	merged, err = r.Merge(context.Background(), integration, head, candidate)
	if err != nil {
		t.Fatal(err)
	}
	if parents := gitTest(t, integration, "show", "-s", "--format=%P", merged); parents != head+" "+candidate {
		t.Fatal(parents)
	}
	if got := gitTest(t, dir, "rev-parse", "HEAD"); got != head {
		t.Fatal("merge advanced main")
	}
	checkMergedTree(t, r, integration, merged)
}

func checkGitMergeHeadReportsConflicts(t *testing.T) {
	t.Run("conflict_and_empty_capture", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		r, dir, base := repository(t)
		path := taskTree(t, r, dir, base)
		put(t, path, "file", "candidate\n")
		candidate := capture(t, r, path, 1)
		put(t, dir, "file", "upstream\n")
		gitTest(t, dir, "add", "file")
		gitTest(t, dir, "commit", "-qm", "Upstream file")
		head := gitTest(t, dir, "rev-parse", "HEAD")
		files, err := r.MergeHead(ctx, path, head)
		if err != nil || !reflect.DeepEqual(files, []string{"file"}) || !r.PendingMerge(ctx, path) {
			t.Fatalf("%v %v", files, err)
		}
		checkTaskStateValue(t, r, path, TaskState{Head: candidate, Operations: []string{"MERGE_HEAD=" + head}})
		if err := r.AbortMerge(ctx, path); err != nil {
			t.Fatal(err)
		}
		if r.PendingMerge(ctx, path) || gitTest(t, path, "rev-parse", "HEAD") != candidate || gitTest(t, path, "status", "--porcelain") != "" {
			t.Fatal("abort did not restore candidate")
		}
		if _, err := r.MergeHead(ctx, path, head); err != nil {
			t.Fatal(err)
		}
		put(t, path, "file", "candidate\n")
		gitTest(t, path, "add", "-A")
		checkTaskStateValue(t, r, path, TaskState{Head: candidate, Operations: []string{"MERGE_HEAD=" + head}})
		if got := gitTest(t, path, "status", "--porcelain"); got != "" {
			t.Fatal(got)
		}
		merged := capture(t, r, path, 2)
		if parents := gitTest(t, path, "show", "-s", "--format=%P", merged); parents != candidate+" "+head {
			t.Fatal(parents)
		}
		if r.PendingMerge(ctx, path) {
			t.Fatal("merge still pending")
		}
		log, err := r.UpstreamLog(ctx, base, head)
		if err != nil || len(log) != 1 || !strings.HasPrefix(log[0], head[:12]+" Upstream file") {
			t.Fatalf("%v %v", log, err)
		}
	})
	t.Run("clean_refused_and_errors", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		r, dir, base := repository(t)
		path := taskTree(t, r, dir, base)
		put(t, dir, "file", "upstream\n")
		gitTest(t, dir, "add", "file")
		gitTest(t, dir, "commit", "-qm", "Advance")
		head := gitTest(t, dir, "rev-parse", "HEAD")
		put(t, path, "file", "dirty\n")
		if _, err := r.MergeHead(ctx, path, head); !errors.Is(err, ErrMergeRefused) {
			t.Fatalf("refusal: %v", err)
		}
		if r.PendingMerge(ctx, path) {
			t.Fatal("refusal created merge")
		}
		if actual, err := r.WorktreeHead(ctx, path); err != nil || actual != base {
			t.Fatal("refusal changed task head", actual, err)
		}
		if dirty, err := r.Dirty(ctx, path); err != nil || !dirty {
			t.Fatal("refusal discarded dirty state", dirty, err)
		}
		if data, err := os.ReadFile(filepath.Join(path, "file")); err != nil || string(data) != "dirty\n" {
			t.Fatal("refusal changed dirty file", string(data), err)
		}
		put(t, path, "file", "base\n")
		files, err := r.MergeHead(ctx, path, head)
		if err != nil || files != nil || r.PendingMerge(ctx, path) {
			t.Fatalf("clean: %v %v", files, err)
		}
		checkCleanHeadResult(t, r, path, base, head)
		for _, input := range []struct{ path, commit string }{{path, "invalid"}, {dir, head}} {
			if _, err := r.MergeHead(ctx, input.path, input.commit); err == nil {
				t.Fatal("accepted invalid input")
			}
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := r.MergeHead(canceled, path, head); err == nil {
			t.Fatal("accepted canceled context")
		}
	})
}

func checkGitPushCommitToBranch(t *testing.T) {
	r, dir, base := repository(t)
	ctx := context.Background()
	bare := t.TempDir()
	gitTest(t, bare, "init", "--bare")
	gitTest(t, dir, "remote", "add", "origin", bare)
	if err := r.PushCommit(ctx, "origin", base, "theora-release"); err != nil {
		t.Fatal(err)
	}
	if got := gitTest(t, bare, "rev-parse", "refs/heads/theora-release"); got != base {
		t.Fatalf("created head=%s, want %s", got, base)
	}
	child := gitTest(t, dir, "commit-tree", base+"^{tree}", "-p", base, "-m", "child")
	if err := r.PushCommit(ctx, "origin", child, "theora-release"); err != nil {
		t.Fatal(err)
	}
	other := gitTest(t, dir, "commit-tree", base+"^{tree}", "-p", base, "-m", "other")
	if err := r.PushCommit(ctx, "origin", other, "theora-release"); err == nil {
		t.Fatal("accepted non-fast-forward commit")
	}
	if got := gitTest(t, bare, "rev-parse", "refs/heads/theora-release"); got != child {
		t.Fatalf("remote head=%s, want %s", got, child)
	}
	if _, err := r.Fetch(ctx, "origin", "theora-release"); err != nil {
		t.Fatal(err)
	}
	if got, err := r.RemoteHead(ctx, "origin", "theora-release"); err != nil || got != child {
		t.Fatalf("fetched head %s %v", got, err)
	}
	gitTest(t, dir, "config", "branch.main.remote", "origin")
	gitTest(t, dir, "config", "branch.main.merge", "refs/heads/main")
	gitTest(t, dir, "update-ref", "refs/remotes/origin/main", child)
	if got, err := r.IntegrationHead(ctx); err != nil || got != child {
		t.Fatal("remote-tracking head", got, err)
	}
	// The remote key alone tells which upstream is configured; a configured one whose tracking ref
	// is gone cannot run, so it is an error, not a complete upstream.
	if remote, ok, err := r.Remote(ctx, "main"); err != nil || !ok || remote != "origin" {
		t.Fatalf("configured remote %q %v %v", remote, ok, err)
	}
	if remote, ok, err := r.Upstream(ctx, "main"); err != nil || !ok || remote != "origin" {
		t.Fatalf("complete upstream %q %v %v", remote, ok, err)
	}
	gitTest(t, dir, "update-ref", "-d", "refs/remotes/origin/main")
	if _, ok, err := r.Upstream(ctx, "main"); err == nil || ok {
		t.Fatalf("upstream without a tracking ref reported complete: %v %v", ok, err)
	}
	gitTest(t, dir, "config", "--unset", "branch.main.remote")
	if _, ok, err := r.Remote(ctx, "main"); err != nil || ok {
		t.Fatalf("absent remote key reported one: %v %v", ok, err)
	}
	if got := gitTest(t, dir, "for-each-ref", "refs/heads/theora-release"); got != "" {
		t.Fatalf("created local ref: %s", got)
	}
	for _, branch := range []string{"", "main:other", "main..other"} {
		if err := r.PushCommit(ctx, "origin", child, branch); err == nil {
			t.Fatalf("accepted invalid branch %q", branch)
		}
	}
	t.Run("invalid input without git", func(t *testing.T) {
		missing := *r
		missing.executable = filepath.Join(t.TempDir(), "missing-git")
		if err := missing.PushCommit(ctx, "origin", base, "theora-release"); !errors.Is(err, os.ErrNotExist) && !errors.Is(err, exec.ErrNotFound) {
			t.Fatalf("valid input did not reach the missing executable: %v", err)
		}
		for _, tc := range []struct{ remote, commit, branch string }{
			{"", base, "theora-release"},
			{"origin", "HEAD", "theora-release"},
			{"origin", strings.Repeat("A", 40), "theora-release"},
			{"origin", strings.Repeat("g", 40), "theora-release"},
			{"origin", strings.Repeat("a", 63), "theora-release"},
			{"origin", strings.Repeat("g", 64), "theora-release"},
			{"origin", base, "-main"},
			{"origin", base, "+main"},
		} {
			err := missing.PushCommit(ctx, tc.remote, tc.commit, tc.branch)
			if err == nil || errors.Is(err, os.ErrNotExist) || errors.Is(err, exec.ErrNotFound) {
				t.Errorf("validation invoked git or accepted %+v: %v", tc, err)
			}
		}
	})
}

func checkWithBranch(t *testing.T) {
	r, dir, base := repository(t)
	ctx := context.Background()
	put(t, dir, "file", "other\n")
	gitTest(t, dir, "checkout", "-q", "-b", "other")
	gitTest(t, dir, "commit", "-qam", "other")
	other := gitTest(t, dir, "rev-parse", "HEAD")
	copied, err := r.WithBranch(ctx, "other")
	if err != nil {
		t.Fatal(err)
	}
	if copied == r || copied.path != r.path || copied.branch != "other" || copied.executable != r.executable || copied.refs != r.refs {
		t.Fatalf("copy = %+v, original = %+v", copied, r)
	}
	if head, err := copied.Head(ctx); err != nil || head != other {
		t.Fatalf("copy head = %q, %v; want %q", head, err, other)
	}
	if head, err := r.Head(ctx); err != nil || head != base || r.branch != "main" {
		t.Fatalf("original head = %q (%s), %v; want %q on main", head, r.branch, err, base)
	}
	checkBoundCapture(t, copied, dir, base, other)
	checkWithBranchErrors(t, r, dir)
}

func checkInspectProjectWithoutCommit(t *testing.T) {
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	// 저장소 부재만 checkout 밖에서 검사하고, 쓰는 저장소는 테스트 임시 경로에 둔다.
	absent, err := os.MkdirTemp(cache, "theora-project-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Remove(absent); err != nil {
			t.Error(err)
		}
	})
	ctx := context.Background()
	r, head, failures := InspectProject(ctx, absent)
	selected, err := gitExecutable()
	if err != nil {
		t.Fatal(err)
	}
	if r == nil || r.executable != selected || len(failures) != 0 {
		t.Fatal(r, failures)
	}
	if head != "" {
		t.Fatalf("absent repository reported branch %q", head)
	}
	dir := t.TempDir()
	if _, err := r.Local(ctx, dir, "init", "-b", "main"); err != nil {
		t.Fatal(err)
	}
	if r, head, failures = InspectProject(ctx, dir); len(failures) != 0 || head != "main" {
		t.Fatal(head, failures)
	}
	if _, err := Open(ctx, dir, "main"); err == nil {
		t.Fatal("Open accepted a branch without a commit")
	}
	if _, err := os.Stat(filepath.Join(dir, ".theora")); !os.IsNotExist(err) {
		t.Fatal("inspection wrote project state", err)
	}
	child := filepath.Join(dir, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	if _, _, failures := InspectProject(ctx, child); len(failures) == 0 {
		t.Fatal("accepted a parent repository's subdirectory")
	}
}

func checkCheckoutDetached(t *testing.T) {
	for _, mode := range []string{"owned", "no-owner", "task-branch", "not-direct-child", "not-commit", "missing-git"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			r, dir, base := repository(t)
			put(t, dir, "AGENTS.md", "next contracts\n")
			gitTest(t, dir, "add", "AGENTS.md")
			gitTest(t, dir, "commit", "-m", "next")
			head, path := gitTest(t, dir, "rev-parse", "HEAD"), detachedCheckoutPath(t, r, dir, base, mode)
			if mode == "not-commit" {
				head = "main"
			}
			put(t, path, "file", "dirty\n")
			put(t, path, "ignored", "keep ignored\n")
			put(t, path, "untracked/nested", "keep untracked\n")
			before := gitTest(t, path, "status", "--porcelain", "--ignored")
			put(t, dir, "file", "staged user edit\n")
			gitTest(t, dir, "add", "file")
			put(t, dir, "file", "unstaged user edit\n")
			userState, userDiff := gitTest(t, dir, "status", "--porcelain=v2", "--branch"), gitTest(t, dir, "diff", "--binary")
			if mode == "missing-git" {
				if err := os.Remove(filepath.Join(path, ".git")); err != nil {
					t.Fatal(err)
				}
			}
			err := r.CheckoutDetached(context.Background(), path, head)
			if got := gitTest(t, dir, "status", "--porcelain=v2", "--branch"); got != userState || gitTest(t, dir, "diff", "--binary") != userDiff {
				t.Fatal("user HEAD, branch, index or worktree changed", got)
			}
			if (err != nil) != (mode != "owned") {
				t.Fatalf("checkout error = %v for %s", err, mode)
			}
			wantHead, wantStatus, files := base, before, map[string]string{"file": "dirty\n", "ignored": "keep ignored\n", "untracked/nested": "keep untracked\n"}
			if mode == "owned" {
				wantHead, wantStatus = head, ""
				files = map[string]string{"file": "base\n", "AGENTS.md": "next contracts\n"}
			}
			if mode != "missing-git" && (gitTest(t, path, "rev-parse", "HEAD") != wantHead || gitTest(t, path, "status", "--porcelain", "--ignored") != wantStatus) {
				t.Fatal("unexpected build head or status")
			}
			for name, want := range files {
				if data, err := os.ReadFile(filepath.Join(path, name)); err != nil || string(data) != want {
					t.Fatalf("%s = %q, %v", name, data, err)
				}
			}
		})
	}
}

func detachedCheckoutPath(t *testing.T, r *Repo, dir, base, mode string) string {
	path := filepath.Join(dir, ".theora", "worktrees", "build")
	if mode == "task-branch" {
		return taskTree(t, r, dir, base)
	}
	if mode == "not-direct-child" {
		path = filepath.Join(dir, "outside")
		gitTest(t, dir, "worktree", "add", "--detach", path, base)
		put(t, dir, "outside.owner", "")
	} else if err := r.AddWorktree(context.Background(), path, "", base); err != nil {
		t.Fatal(err)
	}
	if mode == "no-owner" {
		if err := os.Remove(path + ".owner"); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func checkTaskStateOperations(t *testing.T) {
	r, dir, base := repository(t)
	path := taskTree(t, r, dir, base)
	ctx := context.Background()
	checkTaskStateValue(t, r, path, TaskState{Head: base})
	checkTaskStateRejected(t, r, path)
	put(t, path, "staged.txt", "staged\n")
	gitTest(t, path, "add", "staged.txt")
	index := gitTest(t, path, "diff", "--cached")
	checkTaskStateValue(t, r, path, TaskState{Head: base})
	if got := gitTest(t, path, "diff", "--cached"); got != index || index == "" {
		t.Fatal("task state changed staged index")
	}
	gitTest(t, path, "checkout", "--detach")
	if _, err := r.TaskState(ctx, path, "theora/g/t/a1"); err == nil {
		t.Fatal("detached checkout accepted")
	}
	gitTest(t, path, "checkout", "theora/g/t/a1")
	if _, err := r.TaskState(ctx, path, "theora/g/wrong/a1"); err == nil {
		t.Fatal("wrong branch accepted")
	}
	for _, name := range []string{"BISECT_LOG", "BISECT_START", "CHERRY_PICK_HEAD", "rebase-apply", "rebase-merge"} {
		t.Run(name, func(t *testing.T) {
			marker := gitTest(t, path, "rev-parse", "--path-format=absolute", "--git-path", name)
			file := marker
			if strings.HasPrefix(name, "rebase-") {
				file = filepath.Join(marker, "next")
			}
			put(t, filepath.Dir(file), filepath.Base(file), "one\n")
			first, err := r.TaskState(ctx, path, "theora/g/t/a1")
			if err != nil || len(first.Operations) != 1 || !strings.HasPrefix(first.Operations[0], name+"=") {
				t.Fatal("operation absent", first, err)
			}
			put(t, filepath.Dir(file), filepath.Base(file), "two\n")
			second, err := r.TaskState(ctx, path, "theora/g/t/a1")
			if err != nil || reflect.DeepEqual(first, second) {
				t.Fatal("operation change missed", second, err)
			}
			if err := os.RemoveAll(marker); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func runSequenceConflict(t *testing.T, path, first, second, third string) {
	name, err := gitExecutable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(name, "-C", path, "-c", "user.name=Test", "-c", "user.email=test@local", "cherry-pick", "--no-commit", first, second, third)
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("cherry-pick unexpectedly succeeded: %s", out)
	}
}

func checkWorktreeOwnershipAndRecreation(t *testing.T) {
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
	path = moveOwnedTree(t, r, dir, path, base)
	reopened, err := Open(context.Background(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if state, err := reopened.TaskState(context.Background(), path, "theora/g/t/a2"); err != nil || state.Head != base {
		t.Fatal("moved task state", state, err)
	}
	if err := reopened.RemoveWorktree(context.Background(), path, "theora/g/t/a2"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if got := gitTest(t, dir, "branch", "--list", "theora/g/t/a*"); got != "" {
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

func checkRemoveWorktreeAfterInterruptedDeletion(t *testing.T) {
	t.Parallel()
	for _, branchDeleted := range []bool{false, true} {
		t.Run(strconv.FormatBool(branchDeleted), func(t *testing.T) {
			t.Parallel()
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

func checkInterruptedDeletionRejectsReusedLocations(t *testing.T) {
	t.Parallel()
	for _, occupant := range []string{"directory", "checkout", "registration"} {
		t.Run(occupant, func(t *testing.T) {
			t.Parallel()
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
