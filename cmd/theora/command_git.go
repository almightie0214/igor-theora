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
	"github.com/almightie0214/igor-theora/core/lang"
)

// These local views belong to the command consumers, not the engine API.
type projectRepository interface {
	LocalIndex(context.Context, string, ...string) (string, error)
	Clone(context.Context, string, string) error
	upstreamRepository
	TrackingHead(context.Context, string, string) (string, error)
	Fetch(context.Context, string, string) (gitops.CommandResult, error)
	PushCommit(context.Context, string, string, string) error
}
type upstreamRepository interface {
	Remote(context.Context, string) (string, bool, error)
	Upstream(context.Context, string) (string, bool, error)
	AttachLocalOrigin(context.Context, string, string) (bool, error)
}
type hostingRepository interface {
	Upstream(context.Context, string) (string, bool, error)
	GitHubRepo(context.Context, string) (string, error)
}

func ensureUpstream(ctx context.Context, repo upstreamRepository, project, branch string) (bool, error) {
	_, exists, err := repo.Remote(ctx, branch)
	if err != nil {
		return false, err
	}
	if exists {
		_, complete, err := repo.Upstream(ctx, branch)
		return complete, err
	}
	return repo.AttachLocalOrigin(ctx, project, branch)
}

type gateRepository interface {
	IntegrationHead(context.Context) (string, error)
	FileAt(context.Context, string, string) ([]byte, error)
}
type statusRepository interface {
	IntegrationHead(context.Context) (string, error)
	BuildChanged(context.Context, string, string) (bool, error)
	CommitExists(context.Context, string) (bool, error)
}
type gitMetadata func(context.Context, string, ...string) ([]byte, error)

type projectGit func(index string, args ...string) (string, error)

type projectInspect func(context.Context, string) (projectRepository, string, []error)

// Git creates the target itself, so a missing directory has no repository to validate and the boundary names its parent.
type projectCloneBoundary func(string) (projectRepository, error)

func inspectProjectGit(ctx context.Context, project string) (projectRepository, string, []error) {
	repo, head, failures := gitops.InspectProject(ctx, project)
	if repo == nil {
		return nil, head, failures
	}
	return repo, head, failures
}

type projectTarget struct {
	repo        projectRepository
	branch, git string
	plan        projectPlan
	cloned      bool
}

func projectTargetFor(ctx context.Context, a *arguments, out io.Writer, inspect projectInspect, clone projectCloneBoundary) (projectTarget, int, error) {
	if err := projectBranchArguments(*a); err != nil {
		return projectTarget{}, 2, err
	}
	if a.clone == "" && projectHasGit(a.project) {
		return projectSelectTarget(ctx, a, out, inspect)
	}
	repo, branch, plan, failures := projectSetup(ctx, a.project, inspect, a.branch)
	if len(failures) > 0 {
		return projectTargetFailures(out, failures)
	}
	if a.clone != "" {
		return projectClone(ctx, a, out, inspect, clone, repo)
	}
	if a.branch != "" {
		boundary := repo
		if boundary == nil {
			var err error
			boundary, err = clone(a.project)
			if err != nil {
				return projectTarget{}, 1, err
			}
		}
		if err := projectBranchName(ctx, boundary, branch); err != nil {
			return projectTarget{}, 2, err
		}
	}
	if err := os.MkdirAll(a.project, 0700); err != nil {
		return projectTarget{}, 1, err
	}
	// The directory exists now, so the stored path becomes its physical spelling before git writes.
	physical, err := gitops.PhysicalPath(a.project)
	if err != nil {
		return projectTarget{}, 1, err
	}
	a.project = physical
	if repo, _, _, failures = projectSetup(ctx, physical, inspect, branch); len(failures) > 0 {
		return projectTarget{}, 1, errors.Join(failures...)
	}
	if _, err := repo.LocalIndex(ctx, "", "init", "-b", branch); err != nil {
		return projectTarget{}, 1, err
	}
	if repo, branch, plan, failures = projectSetup(ctx, physical, inspect, branch); len(failures) > 0 {
		return projectTarget{}, 1, errors.Join(failures...)
	}
	return projectTarget{repo: repo, branch: branch, plan: plan, git: "initialized"}, 0, nil
}

func projectSelectTarget(ctx context.Context, a *arguments, out io.Writer, inspect projectInspect) (projectTarget, int, error) {
	repo, original, failures := inspect(ctx, a.project)
	if len(failures) > 0 {
		return projectTargetFailures(out, failures)
	}
	branch := a.branch
	if branch == "" {
		settings, hasSettings, err := projectSettingsBranch(a.project)
		if err != nil {
			return projectTargetFailures(out, []error{err})
		}
		branch, failures = projectBranch(original, settings, hasSettings, true)
		if len(failures) > 0 {
			return projectTargetFailures(out, failures)
		}
	}
	if a.branch != "" || branch != original {
		if err := projectBranchChoice(ctx, repo, branch, original, a.newBranch); err != nil {
			return projectTarget{}, 2, err
		}
	}
	changed := a.newBranch || branch != original
	previous := original
	if changed {
		var err error
		previous, err = projectSwitchBranch(ctx, repo, original, branch, a.newBranch)
		if err != nil {
			return projectTarget{}, 1, err
		}
	}
	selected := repo
	repo, branch, plan, failures := projectSetup(ctx, a.project, inspect, branch)
	if len(failures) > 0 {
		if changed {
			if err := projectRestoreHead(context.WithoutCancel(ctx), selected, previous, original == "", a.branch, a.newBranch); err != nil {
				failures = append(failures, err)
			}
		}
		return projectTargetFailures(out, failures)
	}
	return projectTarget{repo: repo, branch: branch, plan: plan, git: "already a repo"}, 0, nil
}

func projectSwitchBranch(ctx context.Context, repo projectRepository, original, branch string, create bool) (string, error) {
	previous := original
	if original == "" {
		var err error
		previous, err = repo.LocalIndex(ctx, "", "rev-parse", "--verify", "HEAD")
		if err != nil {
			return "", err
		}
	}
	args := []string{"switch", branch}
	if create {
		args = []string{"switch", "-c", branch}
	}
	_, err := repo.LocalIndex(ctx, "", args...)
	return previous, err
}

func projectBranchName(ctx context.Context, repo projectRepository, branch string) error {
	name, err := repo.LocalIndex(ctx, "", "check-ref-format", "--branch", branch)
	if err != nil {
		return err
	}
	if strings.TrimSpace(name) != branch {
		return fmt.Errorf(lang.Text(lang.Current(), "브랜치 이름을 그대로 적어라: %s"), branch)
	}
	return nil
}

func projectBranchChoice(ctx context.Context, repo projectRepository, branch, current string, create bool) error {
	if err := projectBranchName(ctx, repo, branch); err != nil {
		return err
	}
	if !create && branch == current {
		return nil
	}
	head, err := projectHead(func(index string, args ...string) (string, error) {
		return repo.LocalIndex(ctx, index, args...)
	}, branch)
	if err != nil {
		return err
	}
	if (head != "") == create {
		return fmt.Errorf(lang.Text(lang.Current(), "브랜치가 없거나 이미 있다: %s"), branch)
	}
	return nil
}

func projectRestoreHead(ctx context.Context, repo projectRepository, previous string, detached bool, created string, remove bool) error {
	args := []string{"switch", previous}
	if detached {
		args = []string{"switch", "--detach", previous}
	}
	if _, err := repo.LocalIndex(ctx, "", args...); err != nil {
		current, readErr := repo.LocalIndex(ctx, "", "rev-parse", "--abbrev-ref", "HEAD")
		return errors.Join(fmt.Errorf(lang.Text(lang.Current(), "원래 HEAD %s로 되돌리지 못했다, 지금 %s: %w"), previous, strings.TrimSpace(current), err), readErr)
	}
	if remove {
		_, err := repo.LocalIndex(ctx, "", "branch", "-d", created)
		return err
	}
	return nil
}

func projectTargetFailures(out io.Writer, failures []error) (projectTarget, int, error) {
	code, err := projectFailures(out, failures)
	return projectTarget{}, code, err
}

// A failure after the clone keeps the directory: Theora never removes a user's directory.
func projectClone(ctx context.Context, a *arguments, out io.Writer, inspect projectInspect, clone projectCloneBoundary, repo projectRepository) (projectTarget, int, error) {
	language := lang.Current()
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
		return projectTarget{}, 1, fmt.Errorf(lang.Text(language, "저장소를 받아 오지 못했다: %w"), err)
	}
	physical, err := gitops.PhysicalPath(a.project)
	if err != nil {
		return projectTarget{}, 1, err
	}
	a.project = physical
	repo, branch, plan, failures := projectSetup(ctx, physical, inspect)
	if len(failures) > 0 {
		fmt.Fprintf(out, lang.Text(language, "받아 온 디렉터리를 그대로 둔다: %s\n"), physical)
		return projectTargetFailures(out, failures)
	}
	return projectTarget{repo: repo, branch: branch, plan: plan, git: "cloned", cloned: true}, 0, nil
}

func projectCloneChecks(address, project string, hasRepo bool) []error {
	language := lang.Current()
	if err := projectAddressError(address); err != nil {
		return []error{err}
	}
	if !hasRepo {
		return nil
	}
	if projectHasGit(project) {
		return []error{errors.New(lang.Text(language, "이미 저장소가 있다: 주소에서 받아 오지 않는다"))}
	}
	entries, err := os.ReadDir(project)
	if err != nil {
		return []error{err}
	}
	if len(entries) > 0 {
		return []error{errors.New(lang.Text(language, "비어 있지 않은 디렉터리에는 주소에서 받아 올 수 없다"))}
	}
	return nil
}

// A value Git would read as an option is refused before any Git runs.
func projectAddressError(address string) error {
	language := lang.Current()
	if address == "" {
		return nil
	}
	if strings.HasPrefix(address, "-") || strings.HasPrefix(address, "+") {
		return fmt.Errorf(lang.Text(language, "%w: 저장소 주소가 -로 시작한다"), errProjectInvalid)
	}
	if filepath.IsAbs(address) || strings.HasPrefix(address, "https://") || strings.HasPrefix(address, "ssh://") {
		return nil
	}
	if at := strings.Index(address, "@"); at > 0 && at+1 < len(address) {
		if colon := strings.Index(address[at:], ":"); colon > 1 && !strings.Contains(address, "://") {
			return nil
		}
	}
	return fmt.Errorf(lang.Text(language, "%w: 저장소 주소는 https://, ssh://, git@host:path 또는 로컬 절대 경로여야 한다"), errProjectInvalid)
}

// The notice key is a constant so the language test can check it like the literal keys.
const projectUpstreamNoticeText = "upstream이 완전하지 않아 엔진이 참가하지 못한다: git branch --set-upstream-to=%s/%s %s\n"

func projectUpstreamNotice(ctx context.Context, target projectTarget, project string, out io.Writer) error {
	complete, err := ensureUpstream(ctx, target.repo, project, target.branch)
	if err != nil || complete {
		return err
	}
	remote, _, err := target.repo.Remote(ctx, target.branch)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, lang.Text(lang.Current(), projectUpstreamNoticeText), remote, target.branch, target.branch)
	return err
}

// A remote project must share the same head first, so add's commit cannot land on a branch the user moved.
func projectRemote(ctx context.Context, target projectTarget, head string) (string, int, error) {
	// Nothing to commit publishes nothing, so a branch behind its remote is still registered.
	if head != "" && len(target.plan.Files) == 0 {
		return "", 0, nil
	}
	remote, hasRemote, err := target.repo.Remote(ctx, target.branch)
	if err != nil || !hasRemote {
		return "", 1, err
	}
	// A just-cloned repository already holds what its remote has.
	if !target.cloned {
		// The configured refspec also succeeds when the remote has no branches yet.
		if _, err := target.repo.Fetch(ctx, remote, ""); err != nil {
			return "", 1, err
		}
	}
	tracking, err := target.repo.TrackingHead(ctx, remote, target.branch)
	if err != nil {
		return "", 1, err
	}
	// An empty remote and an unborn local branch are the same state: the first commit creates the remote branch.
	if tracking != head {
		return "", 2, fmt.Errorf(lang.Text(lang.Current(), "로컬 head는 %s, 원격 head는 %s다: 원격과 맞춘 뒤 다시 실행"), projectHeadName(head), projectHeadName(tracking))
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
		return errors.New(lang.Text(lang.Current(), ".gitignore·theora.gate.json에 commit되지 않은 변경이 있다: commit하거나 되돌린 뒤 다시 실행"))
	}
	return nil
}

// A missing ref exits 1 with no output, so an empty answer means unborn.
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

func gitExit(err error, code int) bool {
	var status interface{ ExitCode() int }
	return errors.As(err, &status) && status.ExitCode() == code
}

// An unborn repository always gets its first commit, so later Git reads see a head.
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
	// Cleanup failure is joined into the named result so it reaches the caller on both paths.
	defer func() { err = errors.Join(err, cleanup()) }()
	commit, err = projectCommitTree(index, head, files, run)
	if err != nil {
		return "", err
	}
	// Published before any local ref moves, so a remote that moved still refuses and nothing is published.
	if remote != "" {
		if err := publish(commit); err != nil {
			return "", fmt.Errorf(lang.Text(lang.Current(), "원격 게시 거부: 원격이 그 사이 움직였을 수 있다. 원격과 맞춘 뒤 다시 실행: %w"), err)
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

// The commit is built in a temporary index so the user's index is never touched.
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

// The old head is the expected value, so a moved branch refuses the update.
func projectMoveBranch(run projectGit, index, branch, commit, head string) error {
	old := head
	if old == "" {
		old = strings.Repeat("0", len(commit))
	}
	if _, err := run(index, "update-ref", "--no-deref", "refs/heads/"+branch, commit, old); err != nil {
		return fmt.Errorf(lang.Text(lang.Current(), "commit 게시 거부: head가 바뀌었을 수 있다. 확인한 뒤 다시 실행: %w"), err)
	}
	return nil
}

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
