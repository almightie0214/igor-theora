package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
)

// These local views belong to the command consumers, not the engine API.
type projectRepository interface {
	LocalIndex(context.Context, string, ...string) (string, error)
	Clone(context.Context, string, string) error
	Remote(context.Context, string) (string, bool, error)
	TrackingHead(context.Context, string, string) (string, error)
	Fetch(context.Context, string, string) (gitops.CommandResult, error)
	PushCommit(context.Context, string, string, string) error
}
type hostingRepository interface {
	Upstream(context.Context, string) (string, bool, error)
}
type runRepository interface {
	hostingRepository
	RefHead(context.Context, string) (string, error)
}
type gateRepository interface {
	Head(context.Context) (string, error)
	FileAt(context.Context, string, string) ([]byte, error)
}
type statusRepository interface {
	Head(context.Context) (string, error)
	BuildChanged(context.Context, string, string) (bool, error)
	CommitExists(context.Context, string) (bool, error)
}
type gitMetadata func(context.Context, string, ...string) ([]byte, error)

type projectGit func(index string, args ...string) (string, error)

// projectInspect validates a project root without writing and returns the
// branch HEAD names so the caller can decide the merge branch.
type projectInspect func(context.Context, string) (projectRepository, string, []error)

// projectCloneBoundary opens the Git boundary a clone runs through. Git creates
// the target itself, so a directory that does not exist yet has no repository to
// validate and the boundary names its parent instead.
type projectCloneBoundary func(string) (projectRepository, error)

// inspectProjectGit validates a project root and reports the branch HEAD names.
// The merge branch is chosen from that name by the add procedure.
func inspectProjectGit(ctx context.Context, project string) (projectRepository, string, []error) {
	repo, head, failures := gitops.InspectProject(ctx, project)
	if repo == nil {
		return nil, head, failures
	}
	return repo, head, failures
}

// projectTarget is the judged state the add steps continue from: the Git
// boundary to run through, the merge branch, the plan to apply, and whether a
// clone just brought the repository.
type projectTarget struct {
	repo        projectRepository
	branch, git string
	plan        projectPlan
	cloned      bool
}

// projectTargetFor judges the target without writing, then creates the missing
// repository the chosen start makes: a new one, or the one an address brings.
func projectTargetFor(ctx context.Context, a *arguments, out io.Writer, inspect projectInspect, clone projectCloneBoundary) (projectTarget, int, error) {
	repo, branch, plan, failures := projectSetup(ctx, a.project, inspect)
	if len(failures) > 0 {
		return projectTargetFailures(out, failures)
	}
	if a.clone != "" {
		return projectClone(ctx, a, out, inspect, clone, repo)
	}
	if !plan.Init {
		return projectTarget{repo: repo, branch: branch, plan: plan, git: "already a repo"}, 0, nil
	}
	if err := os.MkdirAll(a.project, 0700); err != nil {
		return projectTarget{}, 1, err
	}
	// The directory exists now, so the stored path becomes its physical spelling
	// and the real target can be checked before git writes anything.
	physical, err := gitops.PhysicalPath(a.project)
	if err != nil {
		return projectTarget{}, 1, err
	}
	a.project = physical
	if repo, _, _, failures = projectSetup(ctx, physical, inspect); len(failures) > 0 {
		return projectTarget{}, 1, errors.Join(failures...)
	}
	if _, err := repo.LocalIndex(ctx, "", "init", "-b", branch); err != nil {
		return projectTarget{}, 1, err
	}
	if repo, branch, plan, failures = projectSetup(ctx, physical, inspect); len(failures) > 0 {
		return projectTarget{}, 1, errors.Join(failures...)
	}
	return projectTarget{repo: repo, branch: branch, plan: plan, git: "initialized"}, 0, nil
}

// projectTargetFailures prints the validation failures and reports them as the
// request-level failure the add ends with.
func projectTargetFailures(out io.Writer, failures []error) (projectTarget, int, error) {
	code, err := projectFailures(out, failures)
	return projectTarget{}, code, err
}

// projectClone brings the address into the target and then continues the
// ordinary add steps for the project Git created. A failure after the clone
// keeps the directory and names it: Theora never removes a user's directory.
func projectClone(ctx context.Context, a *arguments, out io.Writer, inspect projectInspect, clone projectCloneBoundary, repo projectRepository) (projectTarget, int, error) {
	if failures := projectCloneChecks(a.clone, a.project, repo != nil); len(failures) > 0 {
		return projectTargetFailures(out, failures)
	}
	boundary := repo
	if boundary == nil {
		created, err := clone(a.project)
		if err != nil {
			return projectTarget{}, 1, err
		}
		boundary = created
	}
	if err := boundary.Clone(ctx, a.clone, a.project); err != nil {
		return projectTarget{}, 1, fmt.Errorf("저장소를 받아 오지 못했다: %w", err)
	}
	physical, err := gitops.PhysicalPath(a.project)
	if err != nil {
		return projectTarget{}, 1, err
	}
	a.project = physical
	repo, branch, plan, failures := projectSetup(ctx, physical, inspect)
	if len(failures) > 0 {
		fmt.Fprintf(out, "받아 온 디렉터리를 그대로 둔다: %s\n", physical)
		return projectTargetFailures(out, failures)
	}
	return projectTarget{repo: repo, branch: branch, plan: plan, git: "cloned", cloned: true}, 0, nil
}

// projectCloneChecks refuses, before Git runs, every target a clone cannot use:
// an address outside the accepted forms, and a directory that already holds a
// repository or any other entry.
func projectCloneChecks(address, project string, hasRepo bool) []error {
	if err := projectAddressError(address); err != nil {
		return []error{err}
	}
	if !hasRepo {
		return nil
	}
	if projectHasGit(project) {
		return []error{errors.New("이미 저장소가 있다: 주소에서 받아 오지 않는다")}
	}
	entries, err := os.ReadDir(project)
	if err != nil {
		return []error{err}
	}
	if len(entries) > 0 {
		return []error{errors.New("비어 있지 않은 디렉터리에는 주소에서 받아 올 수 없다")}
	}
	return nil
}

// projectAddressError accepts only the address forms project add clones from:
// https, ssh, Git's scp-like user@host:path, and a local absolute path. A value
// Git would read as an option is refused here, before any Git runs.
func projectAddressError(address string) error {
	if address == "" {
		return nil
	}
	if strings.HasPrefix(address, "-") || strings.HasPrefix(address, "+") {
		return fmt.Errorf("%w: 저장소 주소가 -로 시작한다", errProjectInvalid)
	}
	if filepath.IsAbs(address) || strings.HasPrefix(address, "https://") || strings.HasPrefix(address, "ssh://") {
		return nil
	}
	if at := strings.Index(address, "@"); at > 0 && at+1 < len(address) {
		if colon := strings.Index(address[at:], ":"); colon > 1 && !strings.Contains(address, "://") {
			return nil
		}
	}
	return fmt.Errorf("%w: 저장소 주소는 https://, ssh://, git@host:path 또는 로컬 절대 경로여야 한다", errProjectInvalid)
}

// projectRemote decides whether the planned commit may be made. A project with
// a remote keeps the same head on both sides first, so add's commit cannot land
// on a branch the user moved; the commit is published there afterwards.
func projectRemote(ctx context.Context, target projectTarget, head string) (string, int, error) {
	// A project with no file to commit publishes nothing, so neither the
	// condition nor the fetch before it applies: a branch behind its remote is
	// still registered.
	if head != "" && len(target.plan.Files) == 0 {
		return "", 0, nil
	}
	remote, hasRemote, err := target.repo.Remote(ctx, target.branch)
	if err != nil || !hasRemote {
		return "", 1, err
	}
	// A just-cloned repository already holds what its remote has.
	if !target.cloned {
		if _, err := target.repo.Fetch(ctx, remote, target.branch); err != nil {
			return "", 1, err
		}
	}
	tracking, err := target.repo.TrackingHead(ctx, remote, target.branch)
	if err != nil {
		return "", 1, err
	}
	// An empty remote and an unborn local branch are the same state: the
	// publication of the first commit creates the remote branch.
	if tracking != head {
		return "", 2, fmt.Errorf("로컬 head는 %s, 원격 head는 %s다: 원격과 맞춘 뒤 다시 실행", projectHeadName(head), projectHeadName(tracking))
	}
	return remote, 0, nil
}

func projectTargetChecks(ctx context.Context, r projectRepository, branch string) []error {
	run := func(index string, args ...string) (string, error) { return r.LocalIndex(ctx, index, args...) }
	if err := projectDirtyTargets(run, branch); err != nil {
		return []error{err}
	}
	return nil
}

func projectDirtyTargets(run projectGit, branch string) error {
	status, err := run("", "status", "--porcelain", "--untracked-files=no", "--", ".gitignore", "theora.gate.json")
	if err != nil {
		return err
	}
	head, err := projectHead(run, branch)
	if err != nil {
		return err
	}
	if head == "" && status == "" {
		status, err = run("", "ls-files", "--", ".gitignore", "theora.gate.json")
		if err != nil {
			return err
		}
	}
	if status != "" {
		return errors.New(".gitignore·theora.gate.json에 commit되지 않은 변경이 있다: commit하거나 되돌린 뒤 다시 실행")
	}
	return nil
}

// projectHead reads the local branch head. A missing ref exits 1 with no output,
// so an empty answer means unborn.
func projectHead(run projectGit, branch string) (string, error) {
	if branch == "" {
		return "", nil
	}
	out, err := run("", "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	if err != nil && !gitExit(err, 1) {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// gitExit reports a command that failed with one particular exit status.
func gitExit(err error, code int) bool {
	var status interface{ ExitCode() int }
	return errors.As(err, &status) && status.ExitCode() == code
}

// projectCommitFiles makes the plan's commit: only the missing target files,
// published to the remote before the local branch moves. An unborn repository
// always gets its first commit, so later Git reads see a head.
func projectCommitFiles(a arguments, plan projectPlan, head, remote string, run projectGit, publish func(string) error) (string, error) {
	files := plan.Files
	if head == "" {
		files = projectPresentTargets(a.project)
	} else if len(files) == 0 {
		return "none", nil
	}
	commit, err := projectCommit(a, head, files, remote, run, publish)
	if err != nil {
		return "", err
	}
	return commit[:12], nil
}

func projectCommit(a arguments, head string, files []string, remote string, run projectGit, publish func(string) error) (commit string, err error) {
	index, cleanup, indexErr := projectIndex(a.project)
	if indexErr != nil {
		return "", indexErr
	}
	// The temporary index is always removed; a cleanup failure must reach the
	// caller on both the success and the failure path, so it is joined into the
	// named result instead of a local variable.
	defer func() { err = errors.Join(err, cleanup()) }()
	commit, err = projectCommitTree(index, head, files, run)
	if err != nil {
		return "", err
	}
	// The commit is published before any local ref moves, so a remote that took
	// another commit in the meantime still refuses it and nothing is published.
	if remote != "" {
		if err := publish(commit); err != nil {
			return "", fmt.Errorf("원격 게시 거부: 원격이 그 사이 움직였을 수 있다. 원격과 맞춘 뒤 다시 실행: %w", err)
		}
	}
	if err := projectMoveBranch(run, index, a.branch, commit, head); err != nil {
		return "", err
	}
	if err := projectResetIndex(run, a.branch, files); err != nil {
		return "", err
	}
	return commit, nil
}

// projectIndex creates the temporary index the commit is built in, so the
// user's index is never touched.
func projectIndex(project string) (string, func() error, error) {
	tmp := filepath.Join(project, ".theora", "tmp")
	if err := os.MkdirAll(tmp, 0700); err != nil {
		return "", nil, err
	}
	file, err := os.CreateTemp(tmp, "project-index-")
	if err != nil {
		return "", nil, err
	}
	index := file.Name()
	if err := errors.Join(file.Close(), os.Remove(index)); err != nil {
		return "", nil, err
	}
	return index, func() error {
		if err := os.Remove(index); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}, nil
}

// projectCommitTree builds the commit from the head tree plus the target files.
func projectCommitTree(index, head string, files []string, run projectGit) (string, error) {
	base := head
	if base == "" {
		base = "--empty"
	}
	if _, err := run(index, "read-tree", base); err != nil {
		return "", err
	}
	if _, err := run(index, append([]string{"update-index", "--add", "--"}, files...)...); err != nil {
		return "", err
	}
	tree, err := run(index, "write-tree")
	if err != nil {
		return "", err
	}
	args := []string{"-c", "user.name=Theora", "-c", "user.email=theora@local", "commit-tree", tree}
	if head != "" {
		args = append(args, "-p", head)
	}
	return run(index, append(args, "-m", "Theora project add")...)
}

// projectMoveBranch publishes the local branch with the old head as expected.
func projectMoveBranch(run projectGit, index, branch, commit, head string) error {
	old := head
	if old == "" {
		old = strings.Repeat("0", len(commit))
	}
	if _, err := run(index, "update-ref", "--no-deref", "refs/heads/"+branch, commit, old); err != nil {
		return fmt.Errorf("commit 게시 거부: head가 바뀌었을 수 있다. 확인한 뒤 다시 실행: %w", err)
	}
	return nil
}

// projectResetIndex keeps the committed target files out of the user's index.
func projectResetIndex(run projectGit, branch string, files []string) error {
	head, err := run("", "symbolic-ref", "-q", "--short", "HEAD")
	if err != nil && !gitExit(err, 1) {
		return err
	}
	if head != branch {
		return nil
	}
	_, err = run("", append([]string{"reset", "-q", "--"}, files...)...)
	return err
}
