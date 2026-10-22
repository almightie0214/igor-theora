package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

type projectCall struct {
	index string
	args  []string
}

type projectStub struct {
	calls       []projectCall
	fail, dirty string
	unborn      bool
}

// projectExitError is a Git command that failed with one exit status, so the
// stub can model an unborn branch without running git.
type projectExitError struct{ code int }

func (e projectExitError) Error() string { return "git exited" }
func (e projectExitError) ExitCode() int { return e.code }

func (f *projectStub) LocalIndex(_ context.Context, index string, args ...string) (string, error) {
	f.calls = append(f.calls, projectCall{index, append([]string(nil), args...)})
	if args[0] == f.fail {
		return "", errors.New("injected Git failure")
	}
	switch args[0] {
	case "status":
		return f.dirty, nil
	case "symbolic-ref":
		return "main", nil
	case "rev-parse":
		if f.unborn {
			return "", projectExitError{1}
		}
		return strings.Repeat("a", 40), nil
	case "write-tree":
		return strings.Repeat("b", 40), nil
	case "-c":
		return strings.Repeat("c", 40), nil
	}
	return "", nil
}

// addFor runs one add against the stub Git and returns its exit code, error
// and printed output.
func addFor(t *testing.T, dir string, stub *projectStub) (int, error, string) {
	var out bytes.Buffer
	code, err := projectAddWithGit(contractContext(t), arguments{project: dir}, dir, &out, projectStubInspect(t, dir, stub))
	return code, err, out.String()
}

// projectStubInspect serves validation of one directory from a git stub. A
// second call after `git init` gets the repository the stub just claimed, and a
// directory created under a link may be named by either spelling.
func projectStubInspect(t *testing.T, dir string, stub *projectStub) projectInspect {
	return func(_ context.Context, path string) (projectRepository, string, []error) {
		if !sameProjectSpelling(dir, path) {
			t.Fatal(path, dir)
		}
		return stub, "main", nil
	}
}

func projectFailuresOf(t *testing.T, dir string, failures ...error) projectInspect {
	return func(_ context.Context, path string) (projectRepository, string, []error) {
		if !sameProjectSpelling(dir, path) {
			t.Fatal(path, dir)
		}
		return nil, "", failures
	}
}

// sameProjectSpelling compares two names for one directory, resolving links so
// an add that stores the physical path still matches the alias it was given.
func sameProjectSpelling(left, right string) bool {
	if left == right {
		return true
	}
	leftPath, leftErr := gitops.PhysicalPath(left)
	rightPath, rightErr := gitops.PhysicalPath(right)
	return leftErr == nil && rightErr == nil && strings.EqualFold(leftPath, rightPath)
}

func TestProjectAdd(t *testing.T) {
	t.Run("console", caseConsoleProjectAdd)
	t.Run("console-input", caseConsoleProjectInput)
	t.Run("branch", caseProjectAddBranch)
	t.Run("missing-path", caseProjectAddMissingPath)
	t.Run("existing-project", caseProjectAddExisting)
	t.Run("settings-no-git", caseProjectAddSettingsNoGit)
	t.Run("plan-writes-nothing", caseProjectPlanWriteFree)
	t.Run("no-path-on-failure", caseProjectAddFailureWritesNothing)
	t.Run("database", caseProjectAddDatabase)
	t.Run("registry-change", caseProjectRegistryChange)
	t.Run("busy", caseProjectRegistryBusy)
	t.Run("source-branch", caseConsoleProjectSourceBranch)
	t.Run("list-signal", caseChangeHubListSignal)
	t.Run("arguments", caseProjectArguments)
	t.Run("api-busy", caseConsoleProjectAPIBusy)
	t.Run("empty-rename", caseProjectEmptyRename)
	t.Run("path-busy-during-install", caseProjectPathBusyDuringInstall)
	t.Run("unborn-first-commit", caseProjectUnbornFirstCommit)
	t.Run("broken-settings", caseProjectBrokenSettings)
	t.Run("db-link", caseProjectDatabaseLink)
	t.Run("created-physical-path", caseProjectCreatedPhysicalPath)
	t.Run("shared-settings", caseProjectAddSharedSettings)
	for _, mode := range []string{"create", "registry-busy", "inspect-error", "dirty", "duplicate-name", "duplicate-path", "cas-error"} {
		t.Run(mode, func(t *testing.T) { caseProjectAddCLI(t, mode) })
	}
}

// caseProjectAddCLI runs the add procedure from the CLI entry point with a git
// stub for one outcome.
func caseProjectAddCLI(t *testing.T, mode string) {
	home := projectHome(t)
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "go.mod"), "module fixture\n")
	writeTestFile(t, filepath.Join(dir, "user.txt"), "user working contents")
	writeTestFile(t, filepath.Join(dir, ".git", "index"), "user staged contents")
	stub := &projectStub{}
	inspect := projectStubInspect(t, dir, stub)
	switch mode {
	case "registry-busy":
		writeTestFile(t, filepath.Join(home, ".theora", "projects.json.lock"), "locked")
	case "duplicate-path":
		writeConsoleSourceRegistry(t, home, []projectEntry{{Path: dir}})
	case "duplicate-name":
		// A different directory already holds this dir's default name, so only
		// the name rule can refuse the add.
		other := t.TempDir()
		writeTestFile(t, filepath.Join(other, "go.mod"), "module fixture\n")
		writeConsoleSourceRegistry(t, home, []projectEntry{{Name: strings.ToUpper(filepath.Base(dir)), Path: other}})
	case "inspect-error":
		inspect = projectFailuresOf(t, dir, errors.New("invalid primary repository"))
	case "dirty":
		stub.dirty = " M .gitignore"
	case "cas-error":
		stub.fail = "update-ref"
	}
	var out bytes.Buffer
	code, err := projectAddWithGit(contractContext(t), arguments{project: dir}, dir, &out, inspect)
	want := map[string]int{"create": 0, "registry-busy": 0, "inspect-error": 2, "dirty": 2, "duplicate-name": 1, "duplicate-path": 1, "cas-error": 1}[mode]
	if code != want || (err != nil) != (want != 0) {
		t.Fatal(mode, code, err, out.String())
	}
	if readFileString(t, filepath.Join(dir, "user.txt")) != "user working contents" || readFileString(t, filepath.Join(dir, ".git", "index")) != "user staged contents" {
		t.Fatal("user index/tree changed")
	}
	if want != 0 {
		checkRefusedAdd(t, mode, dir, stub.calls)
		return
	}
	checkCreatedProject(t, dir, mode, out.String(), stub.calls)
}

// checkRefusedAdd confirms a refused add wrote neither settings nor the list.
func checkRefusedAdd(t *testing.T, mode, dir string, calls []projectCall) {
	if strings.Contains(mode, "duplicate") {
		registry, err := projectRegistryRead()
		if err != nil || len(registry.Projects) != 1 {
			t.Fatal(registry, err)
		}
		if _, err := os.Lstat(projectConfigPath(dir)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("duplicate add wrote settings", err)
		}
		return
	}
	if registry, _ := projectRegistryRead(); len(registry.Projects) != 0 {
		t.Fatal("refused add wrote the list", registry)
	}
	if _, err := os.Lstat(projectConfigPath(dir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("refused add wrote settings", err)
	}
	if slices.ContainsFunc(calls, func(c projectCall) bool { return c.args[0] == "reset" }) {
		t.Fatal("refused add reset the index")
	}
}

func caseProjectAddBranch(t *testing.T) {
	for _, tc := range []struct {
		name, settings, head string
		hasSettings, hasRepo bool
		want                 string
	}{
		{"head-main", "", "main", false, true, "main"},
		{"head-master", "", "master", false, true, "master"},
		{"head-other", "", "topic", false, true, ""},
		{"head-detached", "", "", false, true, ""},
		{"settings-win", "develop", "develop", true, true, "develop"},
		{"settings-head-mismatch", "develop", "main", true, true, ""},
		{"init-main", "", "", false, false, "main"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			branch, failures := projectBranch(tc.head, tc.settings, tc.hasSettings, tc.hasRepo)
			if branch != tc.want || (len(failures) == 0) != (tc.want != "") {
				t.Fatal(branch, failures)
			}
		})
	}
	// A repository on another branch stops the add with exit 2 and no list entry.
	projectHome(t)
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "go.mod"), "module fixture\n")
	writeTestFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/topic\n")
	blocked := func(context.Context, string) (projectRepository, string, []error) {
		return &projectStub{}, "topic", nil
	}
	var out bytes.Buffer
	code, err := projectAddWithGit(contractContext(t), arguments{project: dir}, dir, &out, blocked)
	if code != 2 || err == nil || !strings.Contains(out.String(), "main 또는 master") {
		t.Fatal(code, err, out.String())
	}
	if registry, _ := projectRegistryRead(); len(registry.Projects) != 0 {
		t.Fatal("refused branch was registered", registry)
	}
}

// A missing path becomes a new repository under main; nothing else is needed.
func caseProjectAddMissingPath(t *testing.T) {
	projectHome(t)
	dir := filepath.Join(t.TempDir(), "fresh")
	stub := &projectStub{}
	inspected := 0
	inspect := func(_ context.Context, path string) (projectRepository, string, []error) {
		inspected++
		if path != dir {
			t.Fatal(path, dir)
		}
		return stub, "main", nil
	}
	var out bytes.Buffer
	code, err := projectAddWithGit(contractContext(t), arguments{project: dir}, dir, &out, inspect)
	if code != 0 || err != nil {
		t.Fatal(code, err, out.String())
	}
	if inspected != 2 {
		t.Fatal("validation did not rerun on the new repository", inspected)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatal("missing path was not created", err)
	}
	if !slices.ContainsFunc(stub.calls, func(c projectCall) bool {
		return reflect.DeepEqual(c.args, []string{"init", "-b", "main"})
	}) {
		t.Fatal("new repository was not initialized on main", stub.calls)
	}
	cfg, err := config.Load(projectConfigPath(dir))
	if err != nil || cfg.Project.Branch != "main" {
		t.Fatal(cfg, err)
	}
	checkProjectDatabase(t, dir)
	registry, err := projectRegistryRead()
	if err != nil || len(registry.Projects) != 1 || registry.Projects[0].Name != "fresh" {
		t.Fatal(registry, err)
	}
}

// A directory that already holds settings, git and the target files is added
// without creating a file or a commit.
func caseProjectAddExisting(t *testing.T) {
	projectHome(t)
	dir := t.TempDir()
	configProject(t, dir)
	writeTestFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
	writeTestFile(t, filepath.Join(dir, ".gitignore"), ".theora/\n")
	writeTestFile(t, filepath.Join(dir, "theora.gate.json"), "{\"commands\":[]}\n")
	stub := &projectStub{}
	var out bytes.Buffer
	code, err := projectAddWithGit(contractContext(t), arguments{project: dir, name: "mine"}, dir, &out, projectStubInspect(t, dir, stub))
	if code != 0 || err != nil {
		t.Fatal(code, err, out.String())
	}
	for _, text := range []string{"· .gitignore (kept)", "· theora.gate.json (kept)", "commit: none", "· .theora/config/theora.json (kept)"} {
		if !strings.Contains(out.String(), text) {
			t.Fatal("summary lost", text, out.String())
		}
	}
	for _, call := range stub.calls {
		switch call.args[0] {
		case "init", "read-tree", "write-tree", "update-index", "update-ref", "-c":
			t.Fatal("existing files were written or committed", call.args)
		}
	}
	if readFileString(t, filepath.Join(dir, ".gitignore")) != ".theora/\n" {
		t.Fatal("kept file changed")
	}
	registry, err := projectRegistryRead()
	if err != nil || len(registry.Projects) != 1 || registry.Projects[0].Name != "mine" || registry.Projects[0].Path != dir {
		t.Fatal(registry, err)
	}
}

// Settings without a repository take the same procedure: no clone address means
// a new repository, and the settings are kept as they are.
func caseProjectAddSettingsNoGit(t *testing.T) {
	projectHome(t)
	dir := t.TempDir()
	configProject(t, dir)
	before := readFileString(t, projectConfigPath(dir))
	stub := &projectStub{}
	var out bytes.Buffer
	code, err := projectAddWithGit(contractContext(t), arguments{project: dir}, dir, &out, projectStubInspect(t, dir, stub))
	if code != 0 || err != nil {
		t.Fatal(code, err, out.String())
	}
	if !slices.ContainsFunc(stub.calls, func(c projectCall) bool { return c.args[0] == "init" }) || !strings.Contains(out.String(), "git: initialized") {
		t.Fatal("settings without git were not initialized", out.String(), stub.calls)
	}
	if readFileString(t, projectConfigPath(dir)) != before {
		t.Fatal("existing settings were rewritten")
	}
	registry, err := projectRegistryRead()
	if err != nil || len(registry.Projects) != 1 || registry.Projects[0].Path != dir {
		t.Fatal("settings without git did not reach the list", registry, err)
	}
}

// projectPlan writes nothing, so building it twice leaves every file alone.
func caseProjectPlanWriteFree(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "go.mod"), "module fixture\n")
	for range 2 {
		plan, err := projectPlanFor(dir)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(plan.Files, []string{".gitignore", "theora.gate.json"}) || plan.Gate != "초안" {
			t.Fatal(plan)
		}
	}
	for _, name := range []string{".gitignore", "theora.gate.json", ".theora"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("plan wrote", name, err)
		}
	}
	writeTestFile(t, filepath.Join(dir, ".gitignore"), ".theora/\n")
	writeTestFile(t, filepath.Join(dir, "theora.gate.json"), "{\"commands\":[]}\n")
	if plan, err := projectPlanFor(dir); err != nil || len(plan.Files) != 0 {
		t.Fatal(plan, err)
	}
}

// A validation failure must not create the directory it was asked to add.
func caseProjectAddFailureWritesNothing(t *testing.T) {
	projectHome(t)
	dir := filepath.Join(t.TempDir(), "missing-parent", "child")
	var out bytes.Buffer
	code, err := projectAddWithGit(contractContext(t), arguments{project: dir}, dir, &out, projectStubInspect(t, dir, &projectStub{}))
	if code != 2 || err == nil {
		t.Fatal(code, err, out.String())
	}
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed add created the path", err)
	}
	if registry, _ := projectRegistryRead(); len(registry.Projects) != 0 {
		t.Fatal("failed add wrote the list")
	}
}

// A list entry exists only when the project database could be opened.
func caseProjectAddDatabase(t *testing.T) {
	projectHome(t)
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "go.mod"), "module fixture\n")
	// A file that is not a database makes the schema application fail after
	// validation passed, so the open failure itself is exercised.
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "core.sqlite3"), "not a database")
	code, err, out := addFor(t, dir, &projectStub{})
	if code != 1 || err == nil || !strings.Contains(err.Error(), "DB") {
		t.Fatal(code, err, out)
	}
	if registry, readErr := projectRegistryRead(); readErr != nil || len(registry.Projects) != 0 {
		t.Fatal("a project without a database reached the list", registry, readErr)
	}
}

func caseConsoleProjectAdd(t *testing.T) {
	for _, mode := range []string{"create", "name", "registry-busy", "inspect-error", "cas-error", "duplicate", "branch-key"} {
		t.Run(mode, func(t *testing.T) { caseConsoleProjectAddMode(t, mode) })
	}
}

func caseConsoleProjectAddMode(t *testing.T, mode string) {
	home := projectHome(t)
	cwd, _, c, h := writeConsole(t)
	dir := t.TempDir()
	body := consoleRow{"path": dir}
	switch mode {
	case "name":
		body["name"] = "이름 붙인 프로젝트"
	case "branch-key":
		body["branch"] = "main"
	case "registry-busy":
		writeTestFile(t, filepath.Join(home, ".theora", "projects.json.lock"), "locked")
	case "duplicate":
		writeConsoleSourceRegistry(t, home, []projectEntry{{Path: dir}})
	}
	writeTestFile(t, filepath.Join(dir, "go.mod"), "module fixture\n")
	stub := &projectStub{}
	if mode == "cas-error" {
		stub.fail = "update-ref"
	}
	var output string
	c.projectAdd = func(ctx context.Context, a arguments, gotCwd string, out io.Writer) (int, error) {
		if gotCwd != cwd {
			t.Fatal("wrong contracts directory", gotCwd)
		}
		var captured bytes.Buffer
		code, err := projectAddWithGit(ctx, a, gotCwd, io.MultiWriter(out, &captured), func(_ context.Context, path string) (projectRepository, string, []error) {
			if path != dir {
				t.Fatal(path)
			}
			if mode == "inspect-error" {
				return nil, "", []error{errors.New("invalid repository"), errors.New("path too long")}
			}
			return stub, "main", nil
		})
		output = captured.String()
		return code, err
	}
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	r := consolePost(h, "/project/add", string(data))
	var result map[string]string
	if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil {
		t.Fatal(err, r.Body)
	}
	want := map[string]int{"create": 200, "name": 200, "registry-busy": 200, "inspect-error": 400, "duplicate": 400, "branch-key": 400, "cas-error": 500}[mode]
	if r.Code != want {
		t.Fatal(r.Code, r.Body)
	}
	if want != 200 {
		text := map[string]string{"inspect-error": "invalid repository path too long 프로젝트 검증 실패", "cas-error": "injected Git failure", "duplicate": "이미 추가된 프로젝트", "branch-key": "unknown field"}[mode]
		if !strings.Contains(result["error"], text) || !strings.Contains(result["error"], strings.ReplaceAll(output, "\n", " ")) {
			t.Fatal("lost add failure output", r.Body)
		}
		return
	}
	checkConsoleProjectOutput(t, dir, mode, result["output"], output)
}

func checkConsoleProjectOutput(t *testing.T, dir, mode, got, output string) {
	if got != output {
		t.Fatal("changed CLI summary", got, output)
	}
	for _, text := range []string{"+ .theora/config/theora.json", "gate: 초안", "git: initialized", "commit: cccccccccccc"} {
		if !strings.Contains(got, text) {
			t.Fatal("missing summary", text, got)
		}
	}
	if cfg, err := config.Load(projectConfigPath(dir)); err != nil || cfg.Project.Branch != "main" {
		t.Fatal(cfg, err)
	}
	checkConsoleRegistry(t, dir, mode, got)
}

// checkConsoleRegistry confirms the list holds the entry the add described.
func checkConsoleRegistry(t *testing.T, dir, mode, got string) {
	registry, err := projectRegistryRead()
	if err != nil {
		t.Fatal(err)
	}
	switch mode {
	case "registry-busy":
		if len(registry.Projects) != 0 || !strings.Contains(got, "목록: WARN") {
			t.Fatal(registry, got)
		}
	case "name":
		if len(registry.Projects) != 1 || registry.Projects[0].Name != "이름 붙인 프로젝트" {
			t.Fatal(registry)
		}
	default:
		if len(registry.Projects) != 1 || registry.Projects[0].Name != filepath.Base(dir) || registry.Projects[0].Path != dir || !strings.Contains(got, "목록: 기록됨") {
			t.Fatal(registry, got)
		}
	}
}

func caseConsoleProjectInput(t *testing.T) {
	projectHome(t)
	cwd, _, c, h := writeConsole(t)
	c.projectAdd = func(context.Context, arguments, string, io.Writer) (int, error) {
		t.Fatal("invalid request invoked add")
		return 0, nil
	}
	path, err := json.Marshal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{}`, `{"path":""}`, `{"path":"relative"}`, `{"path":` + string(path) + `,"unknown":1}`, `{"path":` + string(path) + `,"branch":""}`, `{"path":` + string(path) + `,"branch":null}`, `{"path":` + string(path) + `,"branch":1}`, `{"path":` + string(path) + `,"name":1}`} {
		if r := consolePost(h, "/project/add", body); r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
	}
	external := t.TempDir()
	writeConsoleSourceRegistry(t, os.Getenv("HOME"), []projectEntry{{Name: "other", Path: external}})
	for _, source := range consoleProjectSources(cwd).Sources {
		if source.Current {
			// The browser's own request carries the current source and succeeds.
			c.projectAdd = func(_ context.Context, a arguments, _ string, out io.Writer) (int, error) {
				_, err := fmt.Fprintf(out, "%s", a.project)
				return 0, err
			}
			if r := consolePost(h, "/project/add?project="+source.ID, `{"path":`+string(path)+`}`); r.Code != 200 {
				t.Fatal("current source request", r.Code, r.Body)
			}
			continue
		}
		// A list write always acts on the console's own project, so naming
		// another source is refused before add runs.
		if r := consolePost(h, "/project/add?project="+source.ID, `{"path":`+string(path)+`}`); r.Code != 400 {
			t.Fatal("external project write", r.Code, r.Body)
		}
	}
}

func checkProjectDatabase(t *testing.T, dir string) {
	if _, err := os.Stat(filepath.Join(dir, ".theora", "data", "core.sqlite3")); err != nil {
		t.Fatal("registered project has no database", err)
	}
}

func checkCreatedProject(t *testing.T, dir, mode, out string, calls []projectCall) {
	cfg, err := config.Load(projectConfigPath(dir))
	if err != nil || cfg.Project.Branch != "main" {
		t.Fatal(cfg, err)
	}
	checkProjectCalls(t, calls)
	if _, err := os.Stat(filepath.Join(dir, "theora.gate.json")); err != nil {
		t.Fatal(err)
	}
	checkProjectDatabase(t, dir)
	registry, err := projectRegistryRead()
	if err != nil {
		t.Fatal(err)
	}
	if mode == "registry-busy" {
		if len(registry.Projects) != 0 || !strings.Contains(out, "목록: WARN") {
			t.Fatal(registry, out)
		}
		return
	}
	if len(registry.Projects) != 1 || registry.Projects[0].Name != filepath.Base(dir) {
		t.Fatal(registry, out)
	}
}

func checkProjectCalls(t *testing.T, calls []projectCall) {
	added, published := false, false
	for _, call := range calls {
		switch call.args[0] {
		case "read-tree", "write-tree", "-c", "update-index", "update-ref":
			if call.index == "" {
				t.Fatal("commit used user index", call.args)
			}
		}
		switch call.args[0] {
		case "update-index":
			added = true
			if !reflect.DeepEqual(call.args, []string{"update-index", "--add", "--", ".gitignore", "theora.gate.json"}) {
				t.Fatal(call.args)
			}
		case "update-ref":
			published = true
			if !reflect.DeepEqual(call.args, []string{"update-ref", "--no-deref", "refs/heads/main", strings.Repeat("c", 40), strings.Repeat("a", 40)}) {
				t.Fatal(call.args)
			}
		case "reset":
			if !reflect.DeepEqual(call.args, []string{"reset", "-q", "--", ".gitignore", "theora.gate.json"}) {
				t.Fatal(call.args)
			}
		}
	}
	if !added || !published {
		t.Fatal("initial files were not published", calls)
	}
}

// caseProjectRegistryChange covers remove, rename and path: the list contents
// after each, and how they find their target.
func caseProjectRegistryChange(t *testing.T) {
	home := projectHome(t)
	first, second := t.TempDir(), t.TempDir()
	writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "first", Path: first}, {Name: "second", Path: second}})
	var out bytes.Buffer
	if code, err := projectRename("FIRST", "이름", &out); code != 0 || err != nil {
		t.Fatal(code, err, out.String())
	}
	if code, err := projectRename("이름", "second", &out); code != 2 {
		t.Fatal("duplicate rename was accepted", code, err)
	}
	registry, err := projectRegistryRead()
	if err != nil || len(registry.Projects) != 2 || registry.Projects[0].Name != "이름" || registry.Projects[0].Path != first {
		t.Fatal(registry, err)
	}
	newDir := checkProjectPathReplacement(t, "이름", first, &out)
	var list bytes.Buffer
	if err := projectList(&list); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(list.String(), "이름\t"+newDir+"\tmain\ttheora.json: 있음") {
		t.Fatal("list lost the settings branch", list.String())
	}
	checkProjectPathRefusals(t, newDir, &out)
	checkProjectRemoval(t, second, &out)
}

// checkProjectPathReplacement moves one name to a new directory and confirms
// the list names the new one and the old directory is untouched.
func checkProjectPathReplacement(t *testing.T, name, first string, out *bytes.Buffer) string {
	newDir := t.TempDir()
	writeTestFile(t, filepath.Join(newDir, "go.mod"), "module fixture\n")
	out.Reset()
	code, err := projectPathMove(contractContext(t), name, newDir, newDir, out, projectStubInspect(t, newDir, &projectStub{}))
	if code != 0 || err != nil {
		t.Fatal(code, err, out.String())
	}
	if !strings.Contains(out.String(), "git: initialized") {
		t.Fatal("replacement did not initialize settings-less target", out.String())
	}
	registry, err := projectRegistryRead()
	if err != nil || len(registry.Projects) != 2 || registry.Projects[0].Name != name || registry.Projects[0].Path != newDir {
		t.Fatal(registry, err)
	}
	checkProjectDatabase(t, newDir)
	if _, err := os.Stat(filepath.Join(first, ".theora")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("path replacement touched the old directory", err)
	}
	return newDir
}

// checkProjectPathRefusals confirms a failed procedure and an occupied path
// leave the list as it was.
func checkProjectPathRefusals(t *testing.T, newDir string, out *bytes.Buffer) {
	blocked := t.TempDir()
	out.Reset()
	if code, err := projectPathMove(contractContext(t), "이름", blocked, blocked, out, projectFailuresOf(t, blocked, errors.New("invalid primary repository"))); code != 2 || err == nil {
		t.Fatal(code, err, out.String())
	}
	if registry, _ := projectRegistryRead(); registry.Projects[0].Path != newDir {
		t.Fatal("failed replacement moved the list", registry.Projects[0].Path)
	}
	if code, err := projectPathMove(contractContext(t), "second", newDir, newDir, out, projectStubInspect(t, newDir, &projectStub{})); code != 2 {
		t.Fatal("registered path was reused", code, err)
	}
}

// checkProjectRemoval removes one name and confirms only the list changed.
func checkProjectRemoval(t *testing.T, second string, out *bytes.Buffer) {
	out.Reset()
	if code, err := projectRemove(contractContext(t), "SECOND", out); code != 0 || err != nil {
		t.Fatal(code, err, out.String())
	}
	if registry, _ := projectRegistryRead(); len(registry.Projects) != 1 || registry.Projects[0].Name != "이름" {
		t.Fatal(registry)
	}
	if info, err := os.Stat(second); err != nil || !info.IsDir() {
		t.Fatal("remove touched the directory", err)
	}
	if code, err := projectRemove(contractContext(t), "absent", out); code != 2 {
		t.Fatal("unknown name was accepted", code, err)
	}
}

// caseProjectRegistryBusy checks that each in-use signal blocks remove and path
// but not rename, and that the list stays as it was.
func caseProjectRegistryBusy(t *testing.T) {
	for _, signal := range []string{"run.lock", "run.state", "execution", "ui.pid"} {
		t.Run(signal, func(t *testing.T) {
			home := projectHome(t)
			dir := t.TempDir()
			writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "busy", Path: dir}})
			writeProjectBusySignal(t, dir, signal)
			if reason := projectBusy(dir); reason == "" {
				t.Fatal(signal, "was not seen as in use")
			}
			var out bytes.Buffer
			if code, err := projectRemove(contractContext(t), "busy", &out); code != 2 || err == nil || !strings.Contains(err.Error(), "사용 중") {
				t.Fatal("remove accepted a busy project", code, err)
			}
			newDir := t.TempDir()
			if code, err := projectPathMove(contractContext(t), "busy", newDir, newDir, &out, projectStubInspect(t, newDir, &projectStub{})); code != 2 {
				t.Fatal("path accepted a busy project", code, err)
			}
			if registry, _ := projectRegistryRead(); len(registry.Projects) != 1 || registry.Projects[0].Path != dir {
				t.Fatal("busy refusal changed the list", registry)
			}
			if code, err := projectRename("busy", "renamed", &out); code != 0 || err != nil {
				t.Fatal("rename was refused while running", code, err, out.String())
			}
			if registry, _ := projectRegistryRead(); registry.Projects[0].Name != "renamed" {
				t.Fatal(registry)
			}
		})
	}
}

// writeProjectBusySignal writes the file signal one running process leaves.
func writeProjectBusySignal(t *testing.T, dir, signal string) {
	pid := os.Getpid()
	switch signal {
	case "run.lock":
		writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.lock"), fmt.Sprint(pid))
	case "run.state":
		writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.state"), fmt.Sprintf(`{"parent":{"pid":%d}}`, pid))
	case "execution":
		root, err := executionProject(dir)
		if err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.lock"), fmt.Sprint(pid))
		writeTestFile(t, runtimePath(root, "execution.json"), fmt.Sprintf(`{"project":%q,"pid":%d,"address":"127.0.0.1:1"}`, root, pid))
	case "ui.pid":
		writeTestFile(t, runtimePath(dir, "ui.pid"), fmt.Sprint(pid))
	}
}

// caseConsoleProjectSourceBranch checks that a source's branch and name come
// from that project's settings and the list, not from a list copy.
func caseConsoleProjectSourceBranch(t *testing.T) {
	home := projectHome(t)
	startup := t.TempDir()
	configProject(t, startup)
	other := t.TempDir()
	configProject(t, other)
	if err := saveProjectBranch(other, "master"); err != nil {
		t.Fatal(err)
	}
	writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "이름 있음", Path: other}})
	sources := consoleProjectSources(startup).Sources
	if len(sources) != 2 || sources[0].Branch != "main" || sources[0].Name != filepath.Base(startup) {
		t.Fatal(sources)
	}
	if sources[1].Name != "이름 있음" || sources[1].Branch != "master" {
		t.Fatal("list branch copy won over settings", sources[1])
	}
}

// saveProjectBranch rewrites only the merge branch of a project's settings.
func saveProjectBranch(project, branch string) error {
	path := projectConfigPath(project)
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	cfg.Project.Branch = branch
	return config.Save(path, cfg)
}

// caseChangeHubListSignal checks that a list signal repaints every screen even
// when it names a path no source holds any more.
func caseChangeHubListSignal(t *testing.T) {
	projectHome(t)
	dir := t.TempDir()
	configProject(t, dir)
	signals := newConsoleSignals()
	hub := &changeHub{project: dir, signals: signals, sources: consoleProjectSources(dir)}
	wake, take, remove := signals.subscribe()
	defer remove()
	<-wake
	take()
	hub.receive(filepath.Join(dir, "gone"), []string{"projects"})
	select {
	case <-wake:
	default:
		t.Fatal("list signal did not reach the screens")
	}
	if bits := take(); bits&1 == 0 {
		t.Fatal("list signal did not publish the source", bits)
	}
}

// caseProjectArguments checks the new commands reject a wrong argument count
// and an unknown flag before anything runs.
func caseProjectArguments(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{
		{"project", "add"},
		{"project", "add", dir, "extra"},
		{"project", "add", dir, "--branch", "main"},
		{"project", "remove"},
		{"project", "remove", "a", "b"},
		{"project", "rename", "a"},
		{"project", "rename", "a", "b", "c"},
		{"project", "path", "a"},
		{"project", "path", "a", "b", "--clone", "url"},
		{"project", "list", "extra"},
		{"project", "list", "--name", "x"},
	} {
		if code, _, _ := invoke(t, dir, args...); code != 2 {
			t.Fatal(args, code)
		}
	}
}

// caseConsoleProjectAPIBusy checks that /api/projects carries the same reason
// projectBusy reports, so the console and the CLI agree about a running project.
func caseConsoleProjectAPIBusy(t *testing.T) {
	home := projectHome(t)
	dir := t.TempDir()
	configProject(t, dir)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "run", Path: dir}})
	writeProjectBusySignal(t, dir, "ui.pid")
	s, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	var list struct {
		Projects []consoleRow
	}
	decodeProjectJSON(t, consoleGet(t, s, dir, "/api/projects"), &list)
	if len(list.Projects) != 1 {
		t.Fatal(list.Projects)
	}
	busy, _ := list.Projects[0]["busy"].(string)
	if busy == "" || busy != projectBusy(dir) || !strings.Contains(busy, "콘솔") {
		t.Fatal("api row lost the busy reason", list.Projects[0])
	}
}

// caseProjectEmptyRename checks a blank new name is refused before the list is
// written, so every later read still works.
func caseProjectEmptyRename(t *testing.T) {
	home := projectHome(t)
	dir := t.TempDir()
	writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "kept", Path: dir}})
	list := filepath.Join(home, ".theora", "projects.json")
	before := readFileString(t, list)
	var out bytes.Buffer
	for _, blank := range []string{"", "   "} {
		if code, err := projectRename("kept", blank, &out); code != 2 || err == nil {
			t.Fatal("blank rename was accepted", code, err)
		}
	}
	if readFileString(t, list) != before {
		t.Fatal("blank rename changed the list bytes")
	}
	if registry, err := projectRegistryRead(); err != nil || len(registry.Projects) != 1 || registry.Projects[0].Name != "kept" {
		t.Fatal("list is unreadable after a blank rename", registry, err)
	}
}

// caseProjectPathBusyDuringInstall checks the in-use condition is rechecked
// under the list lock: an engine that starts while the new directory installs
// still refuses the replacement and leaves the list unchanged.
func caseProjectPathBusyDuringInstall(t *testing.T) {
	home := projectHome(t)
	old := t.TempDir()
	writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "live", Path: old}})
	newDir := t.TempDir()
	writeTestFile(t, filepath.Join(newDir, "go.mod"), "module fixture\n")
	inner := projectStubInspect(t, newDir, &projectStub{})
	installed := false
	inspect := func(ctx context.Context, path string) (projectRepository, string, []error) {
		if !installed {
			installed = true
			writeProjectBusySignal(t, old, "ui.pid")
		}
		return inner(ctx, path)
	}
	var out bytes.Buffer
	code, err := projectPathMove(contractContext(t), "live", newDir, newDir, &out, inspect)
	if code != 2 || err == nil || !strings.Contains(err.Error(), "사용 중") {
		t.Fatal("path accepted a project that became busy", code, err)
	}
	if registry, _ := projectRegistryRead(); len(registry.Projects) != 1 || registry.Projects[0].Path != old {
		t.Fatal("busy refusal changed the list", registry)
	}
}

// caseProjectUnbornFirstCommit checks an unborn repository still gets a first
// commit when its target files already need no change, so later reads see a head.
func caseProjectUnbornFirstCommit(t *testing.T) {
	projectHome(t)
	dir := t.TempDir()
	configProject(t, dir)
	writeTestFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
	writeTestFile(t, filepath.Join(dir, ".gitignore"), ".theora/\n")
	writeTestFile(t, filepath.Join(dir, "theora.gate.json"), "{\"commands\":[]}\n")
	stub := &projectStub{unborn: true}
	code, err, out := addFor(t, dir, stub)
	if code != 0 || err != nil {
		t.Fatal(code, err, out)
	}
	if !slices.ContainsFunc(stub.calls, func(c projectCall) bool {
		return c.args[0] == "update-ref" && c.args[2] == "refs/heads/main" && c.args[4] == strings.Repeat("0", 40)
	}) {
		t.Fatal("unborn repository had no first commit ref", stub.calls)
	}
}

// caseProjectBrokenSettings checks an existing but invalid settings file is a
// validation failure: no file, commit, DB or list entry is written.
func caseProjectBrokenSettings(t *testing.T) {
	for _, body := range []string{"not json", `{"project":{"branch":""}}`} {
		t.Run(body, func(t *testing.T) {
			projectHome(t)
			dir := t.TempDir()
			writeTestFile(t, filepath.Join(dir, "go.mod"), "module fixture\n")
			writeTestFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
			writeTestFile(t, projectConfigPath(dir), body)
			stub := &projectStub{}
			code, err, out := addFor(t, dir, stub)
			if code != 2 || err == nil {
				t.Fatal("broken settings was accepted", code, err, out)
			}
			if readFileString(t, projectConfigPath(dir)) != body {
				t.Fatal("validation rewrote the settings")
			}
			if len(stub.calls) != 0 {
				t.Fatal("validation ran git", stub.calls)
			}
			if _, err := os.Stat(filepath.Join(dir, ".theora", "data", "core.sqlite3")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("validation created the database", err)
			}
			if registry, _ := projectRegistryRead(); len(registry.Projects) != 0 {
				t.Fatal("broken settings reached the list", registry)
			}
		})
	}
}

// caseProjectDatabaseLink checks the database boundary: a data path that is not
// the project's own is refused before the database write, so nothing outside the
// project changes and the list stays unchanged.
func caseProjectDatabaseLink(t *testing.T) {
	projectHome(t)
	external, linked := t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(linked, "go.mod"), "module fixture\n")
	if err := os.MkdirAll(filepath.Join(linked, ".theora"), 0700); err != nil {
		t.Fatal(err)
	}
	// The link exists on platforms that allow one, so the registration itself
	// must refuse it; either way the wrong-type entries below take that route.
	if projectLink(t, external, filepath.Join(linked, ".theora", "data")) {
		if code, err, out := addFor(t, linked, &projectStub{}); code != 2 || err == nil {
			t.Fatal("linked data directory was accepted", code, err, out)
		}
	}
	for _, bad := range []struct{ file, want string }{
		{".theora/data", ".theora/data"}, {".theora/data/core.sqlite3/keep", ".theora/data/core.sqlite3"},
	} {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "go.mod"), "module fixture\n")
		writeTestFile(t, filepath.Join(dir, filepath.FromSlash(bad.file)), "not what is required")
		if code, err, out := addFor(t, dir, &projectStub{}); code != 2 || err == nil || !strings.Contains(out, bad.want+" must be a ") {
			t.Fatal("wrong data path was accepted", bad.file, code, err, out)
		}
	}
	registry, readErr := projectRegistryRead()
	entries, listErr := os.ReadDir(external)
	if len(registry.Projects) != 0 || readErr != nil || listErr != nil || len(entries) != 0 {
		t.Fatal("refused data path reached the list or the linked target", registry, entries, readErr, listErr)
	}
}

// caseProjectCreatedPhysicalPath checks a created directory is stored by its
// physical spelling, the one every later read resolves.
func caseProjectCreatedPhysicalPath(t *testing.T) {
	projectHome(t)
	parent := t.TempDir()
	// A link to the real directory when the process may make one, otherwise a
	// case-only spelling: both differ from the spelling the add was given.
	if projectLink(t, parent, filepath.Join(parent, "alias")) {
		parent = filepath.Join(parent, "alias")
	} else {
		parent = strings.ToUpper(parent)
	}
	dir := filepath.Join(parent, "fresh")
	if code, err, out := addFor(t, dir, &projectStub{}); code != 0 || err != nil {
		t.Fatal(code, err, out)
	}
	physical, err := filepath.EvalSymlinks(dir)
	registry, listErr := projectRegistryRead()
	if err != nil || listErr != nil || len(registry.Projects) != 1 || registry.Projects[0].Path != physical {
		t.Fatal("list did not store the physical path", registry, err, listErr)
	}
}

// projectLink reports whether this platform let the test make a directory link.
// A missing link end is a broken fixture, not a platform limit.
func projectLink(t *testing.T, target, link string) bool {
	if os.Symlink(target, link) == nil {
		return true
	}
	for _, end := range []string{target, filepath.Dir(link)} {
		if _, err := os.Stat(end); err != nil {
			t.Fatal("link end is missing", end, err)
		}
	}
	return false
}
