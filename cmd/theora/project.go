package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

func projectArguments(a arguments) error {
	if a.command == "project path" {
		return projectAddressError(a.clone)
	}
	if a.command != "project add" {
		return nil
	}
	if s := strings.TrimSpace(a.values[0]); s == "" {
		return errors.New("--project must not be blank (project path)")
	}
	return projectAddressError(a.clone)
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
		return projectPathMove(ctx, a.values[0], a.values[1], a.clone, cwd, out, inspectProjectGit, projectCloneRepo)
	}
	path := a.values[0]
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	a.project = filepath.Clean(path)
	return projectAddWithGit(ctx, a, cwd, out, inspectProjectGit, projectCloneRepo)
}

func projectAdd(ctx context.Context, a arguments, cwd string, out io.Writer) (int, error) {
	return projectAddWithGit(ctx, a, cwd, out, inspectProjectGit, projectCloneRepo)
}

// projectCloneRepo is the boundary a clone runs through: Git creates the target,
// so the command runs in its parent directory.
func projectCloneRepo(project string) (projectRepository, error) {
	return gitops.CloneBoundary(project)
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
// project runs. An empty name is refused before the list is touched: every
// later read treats a nameless entry as a format error.
func projectRename(name, next string, out io.Writer) (int, error) {
	next = strings.TrimSpace(next)
	if next == "" {
		return 2, fmt.Errorf("%w: 이름은 비어 있을 수 없다", errProjectInvalid)
	}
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
func projectPathMove(ctx context.Context, name, path, clone, cwd string, out io.Writer, inspect projectInspect, boundary projectCloneBoundary) (int, error) {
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
	cloned := false
	if newPath != old.Path {
		for _, entry := range registry.Projects {
			if sameProjectPath(entry.Path, newPath) && !strings.EqualFold(entry.Name, old.Name) {
				return 2, fmt.Errorf("%w: 경로 %s", errProjectExists, newPath)
			}
		}
		if reason := projectBusy(old.Path); reason != "" {
			return 2, fmt.Errorf("%w: %s", errProjectBusy, reason)
		}
		a := arguments{project: newPath, name: old.Name, clone: clone}
		if code, err := projectInstall(ctx, &a, cwd, out, inspect, boundary); err != nil {
			return code, err
		}
		newPath = a.project
		cloned = a.clone != ""
	}
	err = projectRegistryUpdate(func(registry *projectRegistry) error {
		j, err := projectFind(*registry, old.Name)
		if err != nil {
			return err
		}
		if registry.Projects[j].Path != old.Path {
			return errors.New("목록이 그 사이 바뀌었다: 다시 실행")
		}
		// The install may have started an engine or console, so the in-use
		// condition is rechecked under the list lock, right before the change.
		if reason := projectBusy(old.Path); reason != "" {
			return fmt.Errorf("%w: %s", errProjectBusy, reason)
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
		if cloned {
			fmt.Fprintf(out, "받아 온 디렉터리를 그대로 둔다: %s\n", newPath)
		}
		return projectExit(err)
	}
	fmt.Fprintf(out, "경로: %s → %s\n", old.Path, newPath)
	return 0, nil
}

func projectConfigPath(project string) string {
	return filepath.Join(project, ".theora", "config", "theora.json")
}

// settingsDir is the directory a project's settings files live in: the directory
// its project block names, else the project's own (§4).
func settingsDir(project string) string {
	return config.SettingsDir(projectConfigPath(project))
}

// settingsPath and settingsFileIn name files of that directory; a writer changes
// them, so every project naming the directory sees the same settings.
func settingsPath(project string) string {
	return settingsFileIn(project, "theora.json")
}

func settingsFileIn(project, name string) string {
	return filepath.Join(settingsDir(project), name)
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
// settings; the registration list stores no copy that could disagree. A
// present but unreadable or invalid settings file is an error, not an absence:
// registering it would report success for a project that cannot run.
func projectSettingsBranch(project string) (string, bool, error) {
	path := projectConfigPath(project)
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	} else if err != nil {
		return "", true, err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return "", true, fmt.Errorf("프로젝트 설정을 읽지 못했다: %w", err)
	}
	if strings.TrimSpace(cfg.Project.Branch) == "" {
		return "", true, errors.New("프로젝트 설정의 project.branch가 비어 있다")
	}
	return cfg.Project.Branch, true, nil
}

// projectPlan is the write-free judgement of what an add must create.
type projectPlan struct {
	// Init reports that the directory has no repository yet.
	Init bool `json:"init"`
	// Files are the missing target files the procedure will create.
	Files []string `json:"files"`
	// Gate is the gate state shown in the summary: 초안 or 없음.
	Gate string `json:"gate"`
	// Guide reports that no marker chose a gate draft.
	Guide bool `json:"guide"`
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
func projectAddWithGit(ctx context.Context, a arguments, cwd string, out io.Writer, inspect projectInspect, clone projectCloneBoundary) (code int, err error) {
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
	if code, err := projectInstall(ctx, &a, cwd, out, inspect, clone); err != nil {
		return code, err
	}
	// A directory created under a linked parent is stored by its physical path,
	// the same spelling every later read resolves.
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
// missing pieces, the publication of the commit, settings and the database. It
// rewrites a.project to the directory's physical path once it exists. The list
// is the caller's.
func projectInstall(ctx context.Context, a *arguments, cwd string, out io.Writer, inspect projectInspect, clone projectCloneBoundary) (code int, err error) {
	target, code, err := projectTargetFor(ctx, a, out, inspect, clone)
	if err != nil {
		return code, err
	}
	// A directory this procedure fetched stays, even when a later step fails: the
	// user must be told where it is. A caller that keeps failing afterwards (the
	// list write of project path) names the same directory again.
	defer func() {
		if err != nil && target.cloned {
			fmt.Fprintf(out, "받아 온 디렉터리를 그대로 둔다: %s\n", a.project)
		}
	}()
	run := func(index string, args ...string) (string, error) { return target.repo.LocalIndex(ctx, index, args...) }
	a.branch = target.branch
	head, err := projectHead(run, a.branch)
	if err != nil {
		return 1, err
	}
	remote, code, err := projectRemote(ctx, target, head)
	if err != nil {
		return code, err
	}
	if err := projectWriteFiles(a.project, target.plan, out); err != nil {
		return 1, err
	}
	commit, err := projectCommitFiles(*a, target.plan, head, remote, run, func(commit string) error {
		return target.repo.PushCommit(ctx, remote, commit, target.branch)
	})
	if err != nil {
		return 1, err
	}
	settings := "· .theora/config/theora.json (kept)"
	if !projectHasSettings(a.project) {
		if err := initialize(*a, cwd); err != nil {
			return 1, err
		}
		settings = "+ .theora/config/theora.json"
	}
	if err := projectDatabase(a.project); err != nil {
		return 1, fmt.Errorf("프로젝트 DB를 열지 못했다: %w", err)
	}
	fmt.Fprintln(out, settings)
	fmt.Fprintf(out, "gate: %s\ngit: %s\ncommit: %s\n", target.plan.Gate, target.git, commit)
	fmt.Fprintln(out, "계약을 이 프로젝트에 맞게 바꾸려면 .theora/AGENTS.md 또는 .theora/roles/<role>/agent.md를 둔다 (없으면 Theora 것을 쓴다)")
	return 0, nil
}

// projectInspectState names the directory state projectSetup already judged.
// A validation failure wins. Otherwise a missing path, an empty directory, a
// directory without .git and a repository are distinct: settings do not make a
// repository.
func projectInspectState(path string, failures []error) string {
	if len(failures) > 0 {
		return "invalid"
	}
	info, err := os.Stat(path)
	if err != nil {
		return "missing"
	}
	if projectHasGit(path) {
		return "git"
	}
	if !info.IsDir() {
		return "invalid"
	}
	entries, err := os.ReadDir(path)
	if err != nil || len(entries) == 0 {
		return "empty"
	}
	return "no_git"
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
	settings, hasSettings, err := projectSettingsBranch(path)
	if err != nil {
		return repo, "", projectPlan{}, append(failures, err)
	}
	branch, branchFailures := projectBranch(head, settings, hasSettings, hasRepo)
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
func projectBranch(head, settings string, hasSettings, hasRepo bool) (string, []error) {
	if hasSettings {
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

func projectFileChecks(project string) []error {
	var failures []error
	// Refuse redirected files and state directories before any project writes.
	// A linked .theora/data would let the database land outside the project.
	for _, target := range []struct {
		name      string
		directory bool
	}{
		{".gitignore", false}, {"theora.gate.json", false}, {".theora/data/core.sqlite3", false},
		{".theora", true}, {".theora/config", true}, {".theora/tmp", true}, {".theora/data", true},
	} {
		info, err := os.Lstat(filepath.Join(project, target.name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			failures = append(failures, err)
			continue
		}
		if err != nil {
			continue
		}
		if info.IsDir() != target.directory || info.Mode()&os.ModeSymlink != 0 {
			want := map[bool]string{true: "directory", false: "regular file"}[target.directory]
			failures = append(failures, fmt.Errorf("%s must be a %s, not a link", target.name, want))
		}
	}
	return failures
}

// projectPresentTargets is the target files that exist on disk, the content of
// an unborn repository's first commit.
func projectPresentTargets(project string) []string {
	var files []string
	for _, name := range []string{".gitignore", "theora.gate.json"} {
		if info, err := os.Lstat(filepath.Join(project, name)); err == nil && info.Mode().IsRegular() {
			files = append(files, name)
		}
	}
	return files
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
	// An add run from inside a Theora project shares that project's settings:
	// the new file carries only the project block, because its other keys are
	// read from the shared file and would only be dropped as unknown (§0.1-6).
	if projectHasSettings(cwd) {
		cfg.Project.Settings = settingsDir(cwd)
		return config.SaveProject(path, cfg.Project)
	}
	return config.Save(path, cfg)
}

// projectDatabase creates or migrates the project database, so a registered
// project is usable without running the engine once first. It rechecks the
// confinement of the database path, because the checks in projectSetup ran
// before the settings write created .theora/.
func projectDatabase(project string) error {
	if failures := projectFileChecks(project); len(failures) > 0 {
		return errors.Join(failures...)
	}
	s, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return err
	}
	return s.Close()
}
