package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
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
	if err := projectBranchArguments(a); err != nil {
		return err
	}
	return projectAddressError(a.clone)
}

func projectBranchArguments(a arguments) error {
	if a.clone != "" && (a.branch != "" || a.newBranch) {
		return errors.New(lang.Text(lang.Current(), "clone에는 브랜치를 고를 수 없다"))
	}
	if a.newBranch && a.branch == "" {
		return errors.New(lang.Text(lang.Current(), "--new-branch에는 --branch가 필요하다"))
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

// Git creates the target, so the clone runs in its parent directory.
func projectCloneRepo(project string) (projectRepository, error) {
	return gitops.CloneBoundary(project)
}

// List only: the directory and database stay, so adding again restores history.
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
		fmt.Fprintf(out, lang.Text(lang.Current(), "목록에서 뺐다: %s\n"), strings.TrimSpace(name))
	}
	return code, err
}

// List name only, so a running project may be renamed; an empty name is a format error for every later read.
func projectRename(name, next string, out io.Writer) (int, error) {
	language := lang.Current()
	next = strings.TrimSpace(next)
	if next == "" {
		return 2, fmt.Errorf(lang.Text(language, "%w: 이름은 비어 있을 수 없다"), errProjectInvalid)
	}
	var previous string
	err := projectRegistryUpdate(func(registry *projectRegistry) error {
		i, err := projectFind(*registry, name)
		if err != nil {
			return err
		}
		for j, entry := range registry.Projects {
			if j != i && strings.EqualFold(entry.Name, next) {
				return fmt.Errorf(lang.Text(language, "%w: 이름 %q"), errProjectExists, next)
			}
		}
		previous = registry.Projects[i].Name
		registry.Projects[i].Name = next
		return nil
	})
	code, err := projectExit(err)
	if err == nil {
		fmt.Fprintf(out, lang.Text(language, "이름: %s → %s\n"), previous, next)
	}
	return code, err
}

// Add steps run first and only the path is rewritten, so a failed procedure leaves the list unchanged.
func projectPathMove(ctx context.Context, name, path, clone, cwd string, out io.Writer, inspect projectInspect, boundary projectCloneBoundary) (int, error) {
	language := lang.Current()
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
				return 2, fmt.Errorf(lang.Text(language, "%w: 경로 %s"), errProjectExists, newPath)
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
			return errors.New(lang.Text(language, "목록이 그 사이 바뀌었다: 다시 실행"))
		}
		// The install may have started an engine, so in-use is rechecked under the list lock.
		if reason := projectBusy(old.Path); reason != "" {
			return fmt.Errorf("%w: %s", errProjectBusy, reason)
		}
		for k, entry := range registry.Projects {
			if k != j && sameProjectPath(entry.Path, newPath) {
				return fmt.Errorf(lang.Text(language, "%w: 경로 %s"), errProjectExists, newPath)
			}
		}
		registry.Projects[j].Path = newPath
		return nil
	})
	if err != nil {
		if cloned {
			fmt.Fprintf(out, lang.Text(language, "받아 온 디렉터리를 그대로 둔다: %s\n"), newPath)
		}
		return projectExit(err)
	}
	fmt.Fprintf(out, lang.Text(language, "경로: %s → %s\n"), old.Path, newPath)
	return 0, nil
}

func projectConfigPath(project string) string {
	return filepath.Join(project, ".theora", "config", "theora.json")
}

// Command startup validates the home through config.Load or its settings-free boundary.
func settingsDir() string {
	dir, err := config.SettingsDir()
	if err != nil {
		panic(err)
	}
	return dir
}

func settingsPath() string {
	return settingsFileIn("theora.json")
}

func settingsFileIn(name string) string {
	return filepath.Join(settingsDir(), name)
}

func projectHasSettings(project string) bool {
	_, err := os.Lstat(projectConfigPath(project))
	return err == nil
}

func projectHasGit(project string) bool {
	_, err := os.Lstat(filepath.Join(project, ".git"))
	return err == nil
}

// The list stores no branch copy. An unreadable or invalid file is an error, not absence: registering it would succeed for a project that cannot run.
func projectSettingsBranch(project string) (string, bool, error) {
	language := lang.Current()
	path := projectConfigPath(project)
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	} else if err != nil {
		return "", true, err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return "", true, fmt.Errorf(lang.Text(language, "프로젝트 설정을 읽지 못했다: %w"), err)
	}
	if strings.TrimSpace(cfg.Project.Branch) == "" {
		return "", true, errors.New(lang.Text(language, "프로젝트 설정의 project.branch가 비어 있다"))
	}
	return cfg.Project.Branch, true, nil
}

type projectPlan struct {
	Init  bool     `json:"init"`
	Files []string `json:"files"`
	Gate  string   `json:"gate"`
	Guide bool     `json:"guide"`
}

// Writes nothing, so building the plan twice changes no file.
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

func projectIgnoreKept(project string) (bool, error) {
	data, err := os.ReadFile(filepath.Join(project, ".gitignore"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	kept := false
	for _, line := range strings.Split(string(data), "\n") {
		// Leading whitespace is part of a Git pattern, and trimming an escaped trailing space leaves a backslash that cannot match.
		line = strings.TrimRight(strings.TrimSuffix(line, "\r"), " ")
		kept = kept || line == ".theora/" || line == "/.theora/"
	}
	return kept, nil
}

// Keep what exists and write the list last, so a failed step does not register a broken project.
func projectAddWithGit(ctx context.Context, a arguments, cwd string, out io.Writer, inspect projectInspect, clone projectCloneBoundary) (code int, err error) {
	language := lang.Current()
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
	// A directory created under a linked parent is stored by the physical path later reads resolve.
	err = projectRegistryUpdate(func(registry *projectRegistry) error {
		if err := projectAvailable(*registry, a.name, a.project); err != nil {
			return err
		}
		registry.Projects = append(registry.Projects, projectEntry{Name: a.name, Path: a.project, AddedAt: projectStamp()})
		return nil
	})
	if err != nil {
		if warnings, ok := out.(interface{ projectWarning() }); ok {
			warnings.projectWarning()
		}
		fmt.Fprintf(out, lang.Text(language, "목록: WARN %s\n"), err)
		return 0, nil
	}
	fmt.Fprintln(out, lang.Text(language, "목록: 기록됨"))
	return 0, nil
}

// Rewrites a.project to the physical path; the list write stays with the caller.
func projectInstall(ctx context.Context, a *arguments, cwd string, out io.Writer, inspect projectInspect, clone projectCloneBoundary) (code int, err error) {
	language := lang.Current()
	target, code, err := projectTargetFor(ctx, a, out, inspect, clone)
	if err != nil {
		return code, err
	}
	// A fetched directory stays and is named on later failure; project path's list write names it again.
	defer func() {
		if err != nil && target.cloned {
			fmt.Fprintf(out, lang.Text(language, "받아 온 디렉터리를 그대로 둔다: %s\n"), a.project)
		}
	}()
	run := func(index string, args ...string) (string, error) { return target.repo.LocalIndex(ctx, index, args...) }
	a.branch = target.branch
	head, err := projectHead(run, a.branch)
	if err != nil {
		return 1, err
	}
	complete, err := ensureUpstream(ctx, target.repo, a.project, a.branch)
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
	if !complete {
		if err := projectUpstreamNotice(ctx, target, a.project, out); err != nil {
			return 1, err
		}
	}
	settings := "· .theora/config/theora.json (kept)"
	if !projectHasSettings(a.project) {
		if err := initialize(*a, cwd); err != nil {
			return 1, err
		}
		settings = "+ .theora/config/theora.json"
	} else if cfg, err := config.Load(projectConfigPath(a.project)); err != nil {
		return 1, err
	} else if cfg.Project.Branch != a.branch {
		if err := projectBranchConfig(a.project, a.branch); err != nil {
			return 1, err
		}
		settings = "+ .theora/config/theora.json"
	}
	if err := projectDatabase(a.project); err != nil {
		return 1, fmt.Errorf(lang.Text(language, "프로젝트 DB를 열지 못했다: %w"), err)
	}
	fmt.Fprintln(out, settings)
	fmt.Fprintf(out, "gate: %s\ngit: %s\ncommit: %s\n", lang.Text(language, target.plan.Gate), target.git, commit)
	fmt.Fprintln(out, lang.Text(language, ".theora/AGENTS.md는 Theora 공통 계약 뒤에 더해진다. 역할 계약을 바꾸려면 .theora/roles/<role>/agent.md를 둔다 (없으면 Theora 역할 계약을 쓴다)"))
	return 0, nil
}

// Defaults belong to reads, not the saved choice of a project's contracts.
func projectBranchConfig(project, branch string) error {
	path := projectConfigPath(project)
	data, err := fileio.ReadFile(path)
	if err != nil {
		return err
	}
	if _, err := config.ParseWith(path, data, nil); err != nil {
		return err
	}
	var saved struct {
		Branch          string          `json:"branch"`
		RoleContracts   json.RawMessage `json:"role_contracts,omitempty"`
		HarnessContract json.RawMessage `json:"harness_contract,omitempty"`
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	if _, err := decoder.Token(); err != nil {
		return err
	}
	seen := make(map[string]bool)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		key := token.(string)
		name := strings.ToLower(key)
		if seen[name] || (name == "project" && key != name) {
			return fmt.Errorf("duplicate or noncanonical config key %q", key)
		}
		seen[name] = true
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return err
		}
		if key == "project" {
			if err := json.Unmarshal(raw, &saved); err != nil {
				return err
			}
		}
	}
	saved.Branch = branch
	return writeConfigJSON(filepath.Dir(path), filepath.Base(path), map[string]any{"project": saved})
}

// A validation failure wins; settings alone do not make a repository.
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

// Validates without writing, so a refused add leaves the target untouched.
func projectSetup(ctx context.Context, path string, inspect projectInspect, choice ...string) (projectRepository, string, projectPlan, []error) {
	if _, err := os.Stat(path); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, "", projectPlan{}, []error{err}
		}
		branch, _ := projectBranch("", "", false, false)
		if len(choice) > 0 && choice[0] != "" {
			branch = choice[0]
		}
		return nil, branch, projectPlan{Init: true, Gate: "없음"}, projectMissing(path)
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
	if len(choice) > 0 && choice[0] != "" {
		settings, hasSettings = choice[0], true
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

// Only what can be judged before the directory exists.
func projectMissing(path string) []error {
	var failures []error
	parent := filepath.Dir(path)
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		failures = append(failures, fmt.Errorf(lang.Text(lang.Current(), "부모가 실제 디렉터리가 아니다: %s"), parent))
	}
	if err := gitops.CheckProjectWorktreePath(path); err != nil {
		failures = append(failures, err)
	}
	return failures
}

func projectBranch(head, settings string, hasSettings, hasRepo bool) (string, []error) {
	language := lang.Current()
	if hasSettings {
		return settings, nil
	}
	if !hasRepo {
		return "main", nil
	}
	if head == "" {
		return "", []error{errors.New(lang.Text(language, "detached HEAD다: 브랜치를 골라 다시 실행"))}
	}
	return head, nil
}

func projectHeadName(head string) string {
	if head == "" {
		return lang.Text(lang.Current(), "브랜치가 아님")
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
	// A link is refused before any write: a linked .theora/data would put the database outside the project.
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

// Existing target files are an unborn repository's first commit.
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
		fmt.Fprintln(out, lang.Text(lang.Current(), "gate 없음: 검사를 두려면 theora.gate.json을 commit하라 (형식: https://github.com/almightie0214/igor-theora/blob/main/README.md#설정과-문서)"))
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

func initialize(a arguments, _ string) (err error) {
	path := projectConfigPath(a.project)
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
	return writeConfigJSON(filepath.Dir(path), filepath.Base(path), map[string]map[string]string{"project": {"branch": a.branch}})
}

// Rechecks confinement because projectSetup ran before the settings write created .theora/, and a registered project must open without a prior engine run.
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
