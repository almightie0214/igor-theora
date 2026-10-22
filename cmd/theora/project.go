package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

// projectInspect validates a project root without writing and returns the
// branch HEAD names so the caller can decide the merge branch.
type projectInspect func(context.Context, string) (projectRepository, string, []error)

func projectArguments(a arguments) error {
	if a.command != "project add" {
		return nil
	}
	if s := strings.TrimSpace(a.values[0]); s == "" {
		return errors.New("--project must not be blank (project path)")
	}
	return nil
}

func projectCommand(ctx context.Context, a arguments, cwd string, out io.Writer) (int, error) {
	switch a.command {
	case "project list":
		err := projectList(out)
		return resultCode(err), err
	case "project remove":
		return projectRemove(ctx, a.values[0], out)
	case "project rename":
		return projectRename(a.values[0], a.values[1], out)
	case "project path":
		return projectPathMove(ctx, a.values[0], a.values[1], cwd, out, inspectProjectGit)
	}
	path := a.values[0]
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	a.project = filepath.Clean(path)
	return projectAddWithGit(ctx, a, cwd, out, inspectProjectGit)
}

func projectAdd(ctx context.Context, a arguments, cwd string, out io.Writer) (int, error) {
	return projectAddWithGit(ctx, a, cwd, out, inspectProjectGit)
}

// projectRemove takes the project off the list only: the directory, its
// .theora/ and its database stay, so adding it again restores its history.
func projectRemove(ctx context.Context, name string, out io.Writer) (int, error) {
	err := projectRegistryUpdate(func(registry *projectRegistry) error {
		i, err := projectFind(*registry, name)
		if err != nil {
			return err
		}
		if reason := projectBusy(registry.Projects[i].Path); reason != "" {
			return fmt.Errorf("%w: %s", errProjectBusy, reason)
		}
		registry.Projects = slices.Delete(registry.Projects, i, i+1)
		return nil
	})
	code, err := projectExit(err)
	if err == nil {
		fmt.Fprintf(out, "목록에서 뺐다: %s\n", strings.TrimSpace(name))
	}
	return code, err
}

// projectRename changes only the list name, so it is allowed while the
// project runs.
func projectRename(name, next string, out io.Writer) (int, error) {
	next = strings.TrimSpace(next)
	var previous string
	err := projectRegistryUpdate(func(registry *projectRegistry) error {
		i, err := projectFind(*registry, name)
		if err != nil {
			return err
		}
		for j, entry := range registry.Projects {
			if j != i && strings.EqualFold(entry.Name, next) {
				return fmt.Errorf("%w: 이름 %q", errProjectExists, next)
			}
		}
		previous = registry.Projects[i].Name
		registry.Projects[i].Name = next
		return nil
	})
	code, err := projectExit(err)
	if err == nil {
		fmt.Fprintf(out, "이름: %s → %s\n", previous, next)
	}
	return code, err
}

// projectPathMove points a registered name at another directory. It runs the
// add steps on the new directory first and rewrites only the path, so a
// failed procedure leaves the list unchanged.
func projectPathMove(ctx context.Context, name, path, cwd string, out io.Writer, inspect projectInspect) (int, error) {
	registry, err := projectRegistryRead()
	if err != nil {
		return 1, err
	}
	i, err := projectFind(registry, name)
	if err != nil {
		return projectExit(err)
	}
	old := registry.Projects[i]
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	newPath, err := projectPathValue(path)
	if err != nil {
		return 2, err
	}
	if newPath != old.Path {
		for _, entry := range registry.Projects {
			if sameProjectPath(entry.Path, newPath) && !strings.EqualFold(entry.Name, old.Name) {
				return 2, fmt.Errorf("%w: 경로 %s", errProjectExists, newPath)
			}
		}
		if reason := projectBusy(old.Path); reason != "" {
			return 2, fmt.Errorf("%w: %s", errProjectBusy, reason)
		}
		a := arguments{project: newPath, name: old.Name}
		if code, err := projectInstall(ctx, a, cwd, out, inspect); err != nil {
			return code, err
		}
	}
	err = projectRegistryUpdate(func(registry *projectRegistry) error {
		j, err := projectFind(*registry, old.Name)
		if err != nil {
			return err
		}
		if registry.Projects[j].Path != old.Path {
			return errors.New("목록이 그 사이 바뀌었다: 다시 실행")
		}
		for k, entry := range registry.Projects {
			if k != j && sameProjectPath(entry.Path, newPath) {
				return fmt.Errorf("%w: 경로 %s", errProjectExists, newPath)
			}
		}
		registry.Projects[j].Path = newPath
		return nil
	})
	if err != nil {
		return projectExit(err)
	}
	fmt.Fprintf(out, "경로: %s → %s\n", old.Path, newPath)
	return 0, nil
}

func projectConfigPath(project string) string {
	return filepath.Join(project, ".theora", "config", "theora.json")
}

func projectHasSettings(project string) bool {
	_, err := os.Lstat(projectConfigPath(project))
	return err == nil
}

func projectHasGit(project string) bool {
	_, err := os.Lstat(filepath.Join(project, ".git"))
	return err == nil
}

// projectSettingsBranch is the merge branch committed in the project's own
// settings; the registration list stores no copy that could disagree.
func projectSettingsBranch(project string) string {
	cfg, err := config.Load(projectConfigPath(project))
	if err != nil || strings.TrimSpace(cfg.Project.Branch) == "" {
		return ""
	}
	return cfg.Project.Branch
}

// projectPlan is the write-free judgement of what an add must create.
type projectPlan struct {
	// Init reports that the directory has no repository yet.
	Init bool
	// Files are the missing target files the procedure will create.
	Files []string
	// Gate is the gate state shown in the summary: 초안 or 없음.
	Gate string
	// Guide reports that no marker chose a gate draft.
	Guide bool
}

// projectPlanFor judges the target files without writing any of them, so the
// same plan can be built twice and change nothing.
func projectPlanFor(project string) (projectPlan, error) {
	plan := projectPlan{Gate: "초안"}
	kept, err := projectIgnoreKept(project)
	if err != nil {
		return plan, err
	}
	if !kept {
		plan.Files = append(plan.Files, ".gitignore")
	}
	if _, err := os.Lstat(filepath.Join(project, "theora.gate.json")); err == nil {
		return plan, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return plan, err
	}
	commands, err := draftCommands(project)
	if err != nil {
		return plan, err
	}
	if len(commands) == 0 {
		plan.Gate, plan.Guide = "없음", true
		return plan, nil
	}
	plan.Files = append(plan.Files, "theora.gate.json")
	return plan, nil
}

// projectIgnoreKept reports whether .gitignore already ignores .theora/.
func projectIgnoreKept(project string) (bool, error) {
	data, err := os.ReadFile(filepath.Join(project, ".gitignore"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	kept := false
	for _, line := range strings.Split(string(data), "\n") {
		// Leading whitespace is part of a Git pattern. Trimming an escaped
		// trailing space leaves its backslash, so it cannot match these rules.
		line = strings.TrimRight(strings.TrimSuffix(line, "\r"), " ")
		kept = kept || line == ".theora/" || line == "/.theora/"
	}
	return kept, nil
}

// projectAddWithGit registers one project by name. A new project and an
// already-used project take the same steps: keep what exists, create only what
// is missing, and write the list last.
func projectAddWithGit(ctx context.Context, a arguments, cwd string, out io.Writer, inspect projectInspect) (int, error) {
	path, err := projectPathValue(a.project)
	if err != nil {
		return 2, err
	}
	a.project, a.name = path, projectName(a.name, path)
	registry, err := projectRegistryRead()
	if err != nil {
		return 1, err
	}
	if err := projectAvailable(registry, a.name, a.project); err != nil {
		return 1, err
	}
	if code, err := projectInstall(ctx, a, cwd, out, inspect); err != nil {
		return code, err
	}
	err = projectRegistryUpdate(func(registry *projectRegistry) error {
		if err := projectAvailable(*registry, a.name, a.project); err != nil {
			return err
		}
		registry.Projects = append(registry.Projects, projectEntry{Name: a.name, Path: a.project, AddedAt: projectStamp()})
		return nil
	})
	if err != nil {
		fmt.Fprintf(out, "목록: WARN %s\n", err)
		return 0, nil
	}
	fmt.Fprintln(out, "목록: 기록됨")
	return 0, nil
}

// projectInstall runs the add steps before the list write: validation, the
// missing pieces, settings and the database. The list is the caller's.
func projectInstall(ctx context.Context, a arguments, cwd string, out io.Writer, inspect projectInspect) (int, error) {
	repo, branch, plan, failures := projectSetup(ctx, a.project, inspect)
	if len(failures) > 0 {
		return projectFailures(out, failures)
	}
	gitState := "already a repo"
	if plan.Init {
		if err := os.MkdirAll(a.project, 0700); err != nil {
			return 1, err
		}
		// The directory now exists, so its repository handle and its target files
		// can be checked before git writes anything.
		if repo, _, _, failures = projectSetup(ctx, a.project, inspect); len(failures) > 0 {
			return 1, errors.Join(failures...)
		}
		if _, err := repo.LocalIndex(ctx, "", "init", "-b", branch); err != nil {
			return 1, err
		}
		gitState = "initialized"
		if repo, branch, plan, failures = projectSetup(ctx, a.project, inspect); len(failures) > 0 {
			return 1, errors.Join(failures...)
		}
	}
	run := func(index string, args ...string) (string, error) { return repo.LocalIndex(ctx, index, args...) }
	a.branch = branch
	commit, err := projectWrite(a, plan, out, run)
	if err != nil {
		return 1, err
	}
	settings := "· .theora/config/theora.json (kept)"
	if !projectHasSettings(a.project) {
		if err := initialize(a, cwd); err != nil {
			return 1, err
		}
		settings = "+ .theora/config/theora.json"
	}
	if err := projectDatabase(a.project); err != nil {
		return 1, fmt.Errorf("프로젝트 DB를 열지 못했다: %w", err)
	}
	fmt.Fprintln(out, settings)
	fmt.Fprintf(out, "gate: %s\ngit: %s\ncommit: %s\n", plan.Gate, gitState, commit)
	fmt.Fprintln(out, "계약을 이 프로젝트에 맞게 바꾸려면 .theora/AGENTS.md 또는 .theora/roles/<role>/agent.md를 둔다 (없으면 Theora 것을 쓴다)")
	return 0, nil
}

// projectSetup validates the target without writing anything and returns the
// plan and the merge branch the procedure will use.
func projectSetup(ctx context.Context, path string, inspect projectInspect) (projectRepository, string, projectPlan, []error) {
	if _, err := os.Stat(path); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, "", projectPlan{}, []error{err}
		}
		return nil, "main", projectPlan{Init: true, Gate: "없음"}, projectMissing(path)
	}
	repo, head, failures := inspect(ctx, path)
	if repo == nil {
		return nil, "", projectPlan{}, failures
	}
	failures = append(failures, projectFileChecks(path)...)
	hasRepo := projectHasGit(path)
	branch, branchFailures := projectBranch(head, projectSettingsBranch(path), hasRepo)
	failures = append(failures, branchFailures...)
	plan, err := projectPlanFor(path)
	if err != nil {
		failures = append(failures, err)
	}
	plan.Init = !hasRepo
	if hasRepo {
		failures = append(failures, projectTargetChecks(ctx, repo, branch)...)
	}
	return repo, branch, plan, failures
}

// projectMissing checks only what can be judged before the directory exists.
func projectMissing(path string) []error {
	var failures []error
	parent := filepath.Dir(path)
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		failures = append(failures, fmt.Errorf("부모가 실제 디렉터리가 아니다: %s", parent))
	}
	if err := gitops.CheckProjectWorktreePath(path); err != nil {
		failures = append(failures, err)
	}
	return failures
}

// projectBranch decides the merge branch: the project's own settings first,
// then HEAD, then a new repository's main.
func projectBranch(head, settings string, hasRepo bool) (string, []error) {
	if settings != "" {
		if hasRepo && head != settings {
			return "", []error{fmt.Errorf("HEAD가 %s다: %s로 checkout한 뒤 다시 실행", projectHeadName(head), settings)}
		}
		return settings, nil
	}
	if !hasRepo {
		return "main", nil
	}
	if head != "main" && head != "master" {
		return "", []error{fmt.Errorf("HEAD가 %s다: main 또는 master를 checkout한 뒤 다시 실행", projectHeadName(head))}
	}
	return head, nil
}

func projectHeadName(head string) string {
	if head == "" {
		return "브랜치가 아님"
	}
	return head
}

func projectFailures(out io.Writer, failures []error) (int, error) {
	for _, err := range failures {
		fmt.Fprintln(out, err)
	}
	return 2, errProjectInvalid
}

func gitExit(err error, code int) bool {
	var status *exec.ExitError
	return errors.As(err, &status) && status.ExitCode() == code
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

func projectFileChecks(project string) []error {
	var failures []error
	// Refuse redirected files and state directories before any project writes.
	for _, name := range []string{".gitignore", "theora.gate.json", ".theora", ".theora/config", ".theora/tmp"} {
		info, err := os.Lstat(filepath.Join(project, name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			failures = append(failures, err)
		} else if err == nil {
			directory := strings.HasPrefix(name, ".theora")
			valid := info.Mode().IsRegular()
			if directory {
				valid = info.IsDir()
			}
			if !valid {
				failures = append(failures, fmt.Errorf("%s must be a %s, not a link", name, map[bool]string{true: "directory", false: "regular file"}[directory]))
			}
		}
	}
	return failures
}

type projectGit func(index string, args ...string) (string, error)

// projectWrite applies the plan: it creates only the missing target files and
// commits them, so a plan built twice changes nothing.
func projectWrite(a arguments, plan projectPlan, out io.Writer, run projectGit) (string, error) {
	if err := projectWriteFiles(a.project, plan, out); err != nil {
		return "", err
	}
	if len(plan.Files) == 0 {
		return "none", nil
	}
	head, err := projectHead(run, a.branch)
	if err != nil {
		return "", err
	}
	files := plan.Files
	if head == "" {
		files = []string{".gitignore"}
		if plan.Gate != "없음" {
			files = append(files, "theora.gate.json")
		}
	}
	commit, err := projectCommit(a, head, files, run)
	if err != nil {
		return "", err
	}
	return commit[:12], nil
}

func projectWriteFiles(project string, plan projectPlan, out io.Writer) error {
	ignore := slices.Contains(plan.Files, ".gitignore")
	if ignore {
		if err := projectAppendIgnore(project); err != nil {
			return err
		}
	}
	projectFileLine(out, ".gitignore", ignore)
	if plan.Guide {
		fmt.Fprintln(out, "gate 없음: 검사를 두려면 theora.gate.json을 commit하라 (형식: https://github.com/almightie0214/igor-theora/blob/main/README.md#설정과-문서)")
		return nil
	}
	gate := slices.Contains(plan.Files, "theora.gate.json")
	if gate {
		if err := draftGate(project, io.Discard); err != nil {
			return err
		}
	}
	projectFileLine(out, "theora.gate.json", gate)
	return nil
}

func projectAppendIgnore(project string) error {
	path := filepath.Join(project, ".gitignore")
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		data = append(data, '\n')
	}
	return os.WriteFile(path, append(data, []byte(".theora/\n")...), 0644)
}

func projectFileLine(out io.Writer, name string, changed bool) {
	if changed {
		fmt.Fprintln(out, "+ "+name)
	} else {
		fmt.Fprintln(out, "· "+name+" (kept)")
	}
}

func projectHead(run projectGit, branch string) (string, error) {
	if branch == "" {
		return "", nil
	}
	if _, err := run("", "show-ref", "--verify", "--quiet", "refs/heads/"+branch); gitExit(err, 1) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	return run("", "rev-parse", "--verify", "refs/heads/"+branch+"^{commit}")
}

func projectCommit(a arguments, head string, files []string, run projectGit) (commit string, err error) {
	tmp := filepath.Join(a.project, ".theora", "tmp")
	if err := os.MkdirAll(tmp, 0700); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(tmp, "project-index-")
	if err != nil {
		return "", err
	}
	index := file.Name()
	if err := errors.Join(file.Close(), os.Remove(index)); err != nil {
		return "", err
	}
	defer func() {
		if removeErr := os.Remove(index); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}()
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
	commit, err = run(index, append(args, "-m", "Theora project add")...)
	if err != nil {
		return "", err
	}
	old := head
	if old == "" {
		old = strings.Repeat("0", len(commit))
	}
	if _, err := run(index, "update-ref", "--no-deref", "refs/heads/"+a.branch, commit, old); err != nil {
		return "", fmt.Errorf("commit 게시 거부: head가 바뀌었을 수 있다. 확인한 뒤 다시 실행: %w", err)
	}
	branch, err := run("", "symbolic-ref", "-q", "--short", "HEAD")
	if err != nil && !gitExit(err, 1) {
		return "", err
	}
	if branch == a.branch {
		_, err = run("", append([]string{"reset", "-q", "--"}, files...)...)
	}
	return commit, err
}

func initialize(a arguments, cwd string) (err error) {
	path := projectConfigPath(a.project)
	cfg := config.Default(a.project, config.DefaultRoles(cwd))
	cfg.Project.Branch = a.branch
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("config initialization already active or inaccessible: %w", err)
	}
	defer func() { err = errors.Join(err, os.Remove(lock.Name())) }()
	if err := lock.Close(); err != nil {
		return err
	}
	if _, err := os.Lstat(path); err == nil {
		return errors.New("config already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return config.Save(path, cfg)
}

// projectDatabase creates or migrates the project database, so a registered
// project is usable without running the engine once first.
func projectDatabase(project string) error {
	s, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return err
	}
	return s.Close()
}
