package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gitops"
)

type projectCall struct {
	index string
	args  []string
}

type projectStub struct {
	calls     []projectCall
	fail      string
	dirty     string
	unborn    bool
	remote    string
	tracking  string
	branch    string
	empty     bool
	pushIndex int
	push      projectCall
	cloneErr  error
	cloned    []string
	failPush  bool
}

// Clone writes the repository Git would have created, using the branch the
// remote's default names. Neither the address nor Git's stderr is stored; the
// address is recorded only so a test can prove Git was called with it.
func (f *projectStub) Clone(_ context.Context, address, target string) error {
	f.cloned = append(f.cloned, address)
	if f.cloneErr != nil {
		return f.cloneErr
	}
	if err := os.MkdirAll(filepath.Join(target, ".git"), 0700); err != nil {
		return err
	}
	branch := f.branch
	if branch == "" {
		branch = "main"
	}
	return os.WriteFile(filepath.Join(target, ".git", "HEAD"), []byte("ref: refs/heads/"+branch+"\n"), 0600)
}

func (f *projectStub) Remote(_ context.Context, _ string) (string, bool, error) {
	return f.remote, f.remote != "", nil
}

// TrackingHead reports the remote branch's head. An empty remote has no such
// ref, so its head is empty; a fetched remote reports what the test set.
func (f *projectStub) TrackingHead(_ context.Context, remote, branch string) (string, error) {
	f.calls = append(f.calls, projectCall{args: []string{"tracking", remote, branch}})
	if f.empty {
		return "", nil
	}
	if f.tracking != "" {
		return f.tracking, nil
	}
	return strings.Repeat("a", 40), nil
}

func (f *projectStub) Fetch(_ context.Context, remote, branch string) (gitops.CommandResult, error) {
	f.calls = append(f.calls, projectCall{args: []string{"fetch", remote, branch}})
	return gitops.CommandResult{}, nil
}

func (f *projectStub) PushCommit(_ context.Context, remote, commit, branch string) error {
	f.pushIndex = len(f.calls)
	f.push = projectCall{args: []string{commit, branch}}
	f.calls = append(f.calls, projectCall{args: []string{"push", remote, commit, branch}})
	if f.fail == "push" || f.failPush {
		return stubGitFailure
	}
	return nil
}

// pushed reports the remote, commit and branch of the publication, or empty
// values when the add published nothing.
func (f *projectStub) pushed() (string, string, string) {
	if len(f.push.args) != 2 {
		return "", "", ""
	}
	return "origin", f.push.args[0], f.push.args[1]
}

// stubGitFailure is the shape gitops reports a failed command in: the reason
// name without the raw stderr. Tests assert on the reason, never on Git's text.
var stubGitFailure = fmt.Errorf("git status: %w (cause: permission_denied)", errors.New("exit status 1"))

// projectExitError is a Git command that failed with one exit status, so the
// stub can model an unborn branch without running git.
type projectExitError struct{ code int }

func (e projectExitError) Error() string { return "git exited" }
func (e projectExitError) ExitCode() int { return e.code }

func (f *projectStub) LocalIndex(_ context.Context, index string, args ...string) (string, error) {
	f.calls = append(f.calls, projectCall{index, append([]string(nil), args...)})
	if args[0] == f.fail {
		return "", stubGitFailure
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
	return addWith(t, arguments{project: dir}, dir, stub)
}

// addWith runs one add with the given arguments against the stub Git. The stub
// is also the clone boundary, so an address never reaches a real remote.
func addWith(t *testing.T, a arguments, dir string, stub *projectStub) (int, error, string) {
	var out bytes.Buffer
	code, err := projectAddWithGit(contractContext(t), a, dir, &out, projectStubInspect(t, dir, stub), stubBoundary(stub))
	return code, err, out.String()
}

// stubBoundary makes the stub Git the clone boundary too, so a test address
// never reaches a real remote.
func stubBoundary(stub *projectStub) projectCloneBoundary {
	return func(string) (projectRepository, error) { return stub, nil }
}

// stalledClone is the clone boundary of a procedure that names no address: a
// call would mean the add cloned without being asked to.
func stalledClone() projectCloneBoundary {
	return func(string) (projectRepository, error) {
		return nil, errors.New("clone ran without an address")
	}
}

// passedAdd fails unless the add succeeded.
func passedAdd(t *testing.T, code int, err error, out string) {
	if code != 0 || err != nil {
		t.Fatal(code, err, out)
	}
}

// refusedAdd fails unless the add refused with the wanted exit code.
func refusedAdd(t *testing.T, want, code int, err error, out string) {
	if code != want || err == nil {
		t.Fatal(code, err, out)
	}
}

// projectStubInspect serves validation of one directory from a git stub. A
// second call after `git init` gets the repository the stub just claimed, and a
// directory created under a link may be named by either spelling.
func projectStubInspect(t *testing.T, dir string, stub *projectStub) projectInspect {
	return func(_ context.Context, path string) (projectRepository, string, []error) {
		if !sameProjectSpelling(dir, path) {
			t.Fatal(path, dir)
		}
		branch := stub.branch
		if branch == "" {
			branch = "main"
		}
		return stub, branch, nil
	}
}

// existingRepo writes the settings, the git directory and both target files of
// a project that already has everything an add would create.
func existingRepo(t *testing.T, dir string) {
	configProject(t, dir)
	writeTestFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
	writeTestFile(t, filepath.Join(dir, ".gitignore"), ".theora/\n")
	writeTestFile(t, filepath.Join(dir, "theora.gate.json"), "{\"commands\":[]}\n")
}

// syncedRepo is a repository on main with a gate file but neither settings nor
// .gitignore, so an add there has one file to write and must compare the local
// head with its remote before writing anything.
func syncedRepo(t *testing.T, dir string) {
	writeTestFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
	writeTestFile(t, filepath.Join(dir, "theora.gate.json"), "{\"commands\":[]}\n")
}

// caseProjectClone clones into a target with no repository and continues the
// ordinary add steps for the project Git created.
func caseProjectClone(t *testing.T) {
	projectHome(t)
	dir := filepath.Join(t.TempDir(), "fresh")
	stub := &projectStub{remote: "origin"}
	code, err, out := addWith(t, arguments{project: dir, clone: "https://host/r.git"}, dir, stub)
	passedAdd(t, code, err, out)
	if !strings.Contains(out, "git: cloned") {
		t.Fatal("clone summary", out)
	}
	// The clone supplied the default branch, so the settings name it.
	if branch, err := readProjectBranch(dir); err != nil || branch != "main" {
		t.Fatal("clone did not store the default branch", branch, err)
	}
	// Git was called once, with the address the user gave.
	if !slices.Equal(stub.cloned, []string{"https://host/r.git"}) {
		t.Fatal("clone did not receive the address", stub.cloned)
	}
	registry, readErr := projectRegistryRead()
	if readErr != nil || len(registry.Projects) != 1 || registry.Projects[0].Path != dir {
		t.Fatal("clone did not reach the list", registry, readErr)
	}
	// A repository Git just cloned already holds what its remote has, so the add
	// never fetches it again.
	if slices.ContainsFunc(stub.calls, func(c projectCall) bool { return c.args[0] == "fetch" }) {
		t.Fatal("a fresh clone was fetched", stub.calls)
	}
}

// caseProjectCloneDefaultBranch refuses a cloned default branch that is not main
// or master, keeping the fetched directory and leaving the list unchanged.
func caseProjectCloneDefaultBranch(t *testing.T) {
	projectHome(t)
	dir := filepath.Join(t.TempDir(), "fresh")
	code, err, out := addWith(t, arguments{project: dir, clone: "https://host/r.git"}, dir, &projectStub{branch: "trunk"})
	refusedAdd(t, 2, code, err, out)
	if !strings.Contains(out, dir) {
		t.Fatal("refusal did not name the kept directory", out)
	}
	if info, statErr := os.Stat(dir); statErr != nil || !info.IsDir() {
		t.Fatal("refusal removed the cloned directory", statErr)
	}
	if registry, _ := projectRegistryRead(); len(registry.Projects) != 0 {
		t.Fatal("refused clone reached the list", registry)
	}
}

// caseProjectCloneRefusals refuses, before Git runs, an address outside the
// accepted forms and a target a clone cannot fill, leaving both untouched and
// never repeating the address or Git's own diagnostic.
func caseProjectCloneRefusals(t *testing.T) {
	projectHome(t)
	for _, address := range []string{"-upload-pack=x", "+refs/x", "file:///srv/r.git"} {
		dir := filepath.Join(t.TempDir(), "fresh")
		stub := &projectStub{}
		code, err, out := addWith(t, arguments{project: dir, clone: address}, dir, stub)
		refusedAdd(t, 2, code, err, out)
		if strings.Contains(out, address) || (err != nil && strings.Contains(err.Error(), address)) {
			t.Fatal("refusal repeated the address", out, err)
		}
		if _, statErr := os.Lstat(dir); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatal("refused address created the path", statErr)
		}
		if len(stub.calls) != 0 {
			t.Fatal("refused address ran Git", stub.calls)
		}
	}
	// An occupied target is refused before Git runs, so Git never sees it.
	full := t.TempDir()
	writeTestFile(t, filepath.Join(full, "keep"), "user file")
	stub := &projectStub{}
	code, err, out := addWith(t, arguments{project: full, clone: "https://host/r.git"}, full, stub)
	refusedAdd(t, 2, code, err, out)
	if readFileString(t, filepath.Join(full, "keep")) != "user file" {
		t.Fatal("refusal touched the occupied directory")
	}
	if slices.ContainsFunc(stub.calls, func(c projectCall) bool { return c.args[0] == "clone" }) {
		t.Fatal("occupied directory was offered to Git", stub.calls)
	}
	if len(stub.cloned) != 0 {
		t.Fatal("occupied directory reached the clone boundary", stub.cloned)
	}
	// A directory that already holds a repository is refused the same way, and
	// its repository is left exactly as it was.
	repoDir := t.TempDir()
	existingRepo(t, repoDir)
	repoStub := &projectStub{}
	code, err, out = addWith(t, arguments{project: repoDir, clone: "https://host/r.git"}, repoDir, repoStub)
	refusedAdd(t, 2, code, err, out)
	if len(repoStub.cloned) != 0 {
		t.Fatal("an existing repository reached the clone boundary", repoStub.cloned)
	}
	if readFileString(t, filepath.Join(repoDir, ".gitignore")) != ".theora/\n" {
		t.Fatal("refusal rewrote the existing repository")
	}
	if registry, _ := projectRegistryRead(); len(registry.Projects) != 0 {
		t.Fatal("refused repository reached the list", registry)
	}
}

// caseProjectCloneFailure keeps the fetched directory and names it when a step
// after a successful clone fails, so the user never loses what Git downloaded.
func caseProjectCloneFailure(t *testing.T) {
	projectHome(t)
	dir := filepath.Join(t.TempDir(), "fresh")
	// The clone succeeds; the publication of the commit is refused afterwards.
	stub := &projectStub{remote: "origin"}
	target := projectStubInspect(t, dir, stub)
	inspect := func(ctx context.Context, path string) (projectRepository, string, []error) {
		if _, statErr := os.Stat(path); statErr != nil {
			return nil, "main", nil
		}
		return target(ctx, path)
	}
	var out bytes.Buffer
	stub.failPush = true
	code, err := projectAddWithGit(contractContext(t), arguments{project: dir, clone: "https://host/r.git"}, dir, &out, inspect, stubBoundary(stub))
	if code != 1 || err == nil {
		t.Fatal("a refused publication after a clone was accepted", code, err, out.String())
	}
	if _, statErr := os.Stat(dir); statErr != nil {
		t.Fatal("a failed add removed the cloned directory", statErr)
	}
	if registry, _ := projectRegistryRead(); len(registry.Projects) != 0 {
		t.Fatal("failed clone reached the list", registry)
	}
	// The kept directory is named, and neither the address nor Git's own stderr
	// is repeated.
	if !strings.Contains(out.String(), dir) {
		t.Fatal("failed clone did not name the kept directory", out.String())
	}
	if strings.Contains(out.String(), "https://host/r.git") || strings.Contains(out.String(), "fatal:") {
		t.Fatal("failure output repeated the address or Git's stderr", out.String())
	}
}

// caseProjectCloneEmptyDirectory clones into a directory that already exists and
// is empty, which Git can fill.
func caseProjectCloneEmptyDirectory(t *testing.T) {
	projectHome(t)
	dir := t.TempDir()
	stub := &projectStub{}
	code, err, out := addWith(t, arguments{project: dir, clone: "https://host/r.git"}, dir, stub)
	passedAdd(t, code, err, out)
	if !slices.Equal(stub.cloned, []string{"https://host/r.git"}) {
		t.Fatal("empty directory was not offered to the clone", stub.cloned)
	}
	if branch, err := readProjectBranch(dir); err != nil || branch != "main" {
		t.Fatal("empty-directory clone did not store the default branch", branch, err)
	}
	if registry, _ := projectRegistryRead(); len(registry.Projects) != 1 || registry.Projects[0].Path != dir {
		t.Fatal("empty-directory clone did not reach the list", registry)
	}
}

// caseProjectCloneRefused keeps nothing behind when the clone itself fails: no
// directory, no settings and no list entry.
func caseProjectCloneRefused(t *testing.T) {
	projectHome(t)
	dir := filepath.Join(t.TempDir(), "fresh")
	stub := &projectStub{cloneErr: fmt.Errorf("git clone: %w (cause: repository_not_found)", errors.New("exit status 128"))}
	code, err, out := addWith(t, arguments{project: dir, clone: "https://host/r.git"}, dir, stub)
	if code != 1 || err == nil {
		t.Fatal("a failed clone was accepted", code, err, out)
	}
	// The cause name reaches the user; the address and Git's raw stderr do not.
	if !strings.Contains(err.Error(), "repository_not_found") || strings.Contains(err.Error(), "fatal:") ||
		strings.Contains(err.Error(), "https://host/r.git") {
		t.Fatal("clone failure did not name its cause", err)
	}
	if registry, _ := projectRegistryRead(); len(registry.Projects) != 0 {
		t.Fatal("failed clone reached the list", registry)
	}
}

// caseProjectPathClone runs the same clone procedure from project path, so a
// registered name can move onto a freshly fetched repository.
func caseProjectPathClone(t *testing.T) {
	home := projectHome(t)
	old := t.TempDir()
	writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "moved", Path: old}})
	dir := filepath.Join(t.TempDir(), "fresh")
	stub := &projectStub{}
	inner := projectStubInspect(t, dir, stub)
	inspect := func(ctx context.Context, path string) (projectRepository, string, []error) {
		if _, statErr := os.Stat(path); statErr != nil {
			// Validation before the clone only judges the missing parent.
			return nil, "main", nil
		}
		return inner(ctx, path)
	}
	var out bytes.Buffer
	code, err := projectPathMove(contractContext(t), "moved", dir, "https://host/r.git", dir, &out, inspect, stubBoundary(stub))
	if code != 0 || err != nil {
		t.Fatal(code, err, out.String())
	}
	registry, readErr := projectRegistryRead()
	if readErr != nil || len(registry.Projects) != 1 || registry.Projects[0].Path != dir {
		t.Fatal("path clone did not move the entry", registry, readErr)
	}
}

// caseProjectPathCloneListFailure names the fetched directory when the list
// write of project path fails after the clone, and leaves the list unchanged.
func caseProjectPathCloneListFailure(t *testing.T) {
	home := projectHome(t)
	old := t.TempDir()
	writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "moved", Path: old}})
	// A held list lock file makes the final update fail after the install
	// succeeded, the window where the list write follows a finished clone.
	writeTestFile(t, filepath.Join(home, ".theora", "projects.json.lock"), "")
	dir := filepath.Join(t.TempDir(), "fresh")
	stub := &projectStub{}
	inner := projectStubInspect(t, dir, stub)
	inspect := func(ctx context.Context, path string) (projectRepository, string, []error) {
		if _, statErr := os.Stat(path); statErr != nil {
			return nil, "main", nil
		}
		return inner(ctx, path)
	}
	var out bytes.Buffer
	code, err := projectPathMove(contractContext(t), "moved", dir, "https://host/r.git", dir, &out, inspect, stubBoundary(stub))
	if code == 0 || err == nil {
		t.Fatal("a failed list write after a clone was accepted", code, err, out.String())
	}
	// The fetched directory is named even though the failure came after the clone.
	if !strings.Contains(out.String(), dir) {
		t.Fatal("the kept directory was not named after a list failure", out.String())
	}
	if _, statErr := os.Stat(dir); statErr != nil {
		t.Fatal("a failed list write removed the cloned directory", statErr)
	}
	registry, readErr := projectRegistryRead()
	if readErr != nil || len(registry.Projects) != 1 || registry.Projects[0].Path != old {
		t.Fatal("a failed list write changed the list", registry, readErr)
	}
}

// caseProjectRemoteSync compares the local head with the fetched remote head, so
// an add never commits onto a branch the user moved.
func caseProjectRemoteSync(t *testing.T) {
	projectHome(t)
	dir := t.TempDir()
	syncedRepo(t, dir)
	// A tracking ref behind the local head refuses the add before any write.
	stub := &projectStub{remote: "origin", tracking: strings.Repeat("b", 40)}
	code, err, out := addFor(t, dir, stub)
	refusedAdd(t, 2, code, err, out)
	if !strings.Contains(err.Error(), "원격과 맞춘 뒤") {
		t.Fatal("diverged heads did not name the fix", err)
	}
	if !slices.ContainsFunc(stub.calls, func(c projectCall) bool { return c.args[0] == "fetch" }) {
		t.Fatal("existing remote was not fetched before the comparison", stub.calls)
	}
	// The fetch happens before the tracking head is read, so the comparison sees
	// what the remote has now rather than what the last clone left.
	fetch := slices.IndexFunc(stub.calls, func(c projectCall) bool { return c.args[0] == "fetch" })
	tracking := slices.IndexFunc(stub.calls, func(c projectCall) bool { return c.args[0] == "tracking" })
	if tracking < 0 || tracking < fetch {
		t.Fatal("the tracking head was read before the fetch", stub.calls)
	}
	if slices.ContainsFunc(stub.calls, func(c projectCall) bool { return c.args[0] == "push" }) {
		t.Fatal("diverged heads were published", stub.calls)
	}
	// Nothing is written when the heads differ: no target file, no commit, no
	// settings and no list entry.
	if _, statErr := os.Stat(filepath.Join(dir, ".gitignore")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatal("a refused comparison wrote a target file", statErr)
	}
	if _, statErr := os.Stat(projectConfigPath(dir)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatal("a refused comparison wrote settings", statErr)
	}
	if registry, _ := projectRegistryRead(); len(registry.Projects) != 0 {
		t.Fatal("a refused comparison reached the list", registry)
	}
}

// caseProjectRemotePublish publishes the add's commit with a non-force push
// before moving the local branch, so a refused push leaves nothing behind.
func caseProjectRemotePublish(t *testing.T) {
	projectHome(t)
	dir := t.TempDir()
	syncedRepo(t, dir)
	stub := &projectStub{remote: "origin"}
	code, err, out := addFor(t, dir, stub)
	passedAdd(t, code, err, out)
	local := slices.IndexFunc(stub.calls, func(c projectCall) bool { return c.args[0] == "update-ref" })
	if stub.pushIndex == 0 || local < 0 || local < stub.pushIndex {
		t.Fatal("the commit was not published before the local ref moved", stub.calls)
	}
	if remote, commit, branch := stub.pushed(); remote != "origin" || branch != "main" || commit == "" {
		t.Fatal("the push did not name the branch and commit", remote, commit, branch)
	}
	// The published commit is built on the head the comparison accepted.
	if !slices.ContainsFunc(stub.calls, func(c projectCall) bool {
		return c.args[0] == "-c" && slices.Contains(c.args, "commit-tree") &&
			slices.Contains(c.args, "-p") && slices.Contains(c.args, strings.Repeat("a", 40))
	}) {
		t.Fatal("the commit's parent was not the compared head", stub.calls)
	}
	// A refused push writes no settings, moves no local ref and leaves no list
	// entry. This repository starts without settings, so a pre-push settings
	// write would show up as a new file.
	projectHome(t)
	refused := t.TempDir()
	syncedRepo(t, refused)
	refusedStub := &projectStub{remote: "origin", fail: "push"}
	code, err, out = addFor(t, refused, refusedStub)
	refusedAdd(t, 1, code, err, out)
	if slices.ContainsFunc(refusedStub.calls, func(c projectCall) bool { return c.args[0] == "update-ref" }) {
		t.Fatal("a refused push still moved the local ref", refusedStub.calls)
	}
	if _, statErr := os.Stat(projectConfigPath(refused)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatal("a refused push wrote settings", statErr)
	}
	if registry, _ := projectRegistryRead(); len(registry.Projects) != 0 {
		t.Fatal("a refused push reached the list", registry)
	}
}

// caseProjectRemoteEmpty publishes the first commit of a cloned empty remote: no
// tracking ref exists, so the empty state equals the unborn local branch and the
// push creates the remote branch without configuring an upstream.
func caseProjectRemoteEmpty(t *testing.T) {
	projectHome(t)
	dir := filepath.Join(t.TempDir(), "fresh")
	stub := &projectStub{remote: "origin", empty: true, unborn: true}
	code, err, out := addWith(t, arguments{project: dir, clone: "https://host/r.git"}, dir, stub)
	passedAdd(t, code, err, out)
	remote, commit, branch := stub.pushed()
	if remote != "origin" || branch != "main" || commit == "" {
		t.Fatal("an empty remote was not published", remote, commit, branch)
	}
	if slices.ContainsFunc(stub.calls, func(c projectCall) bool {
		return c.args[0] == "branch" || (c.args[0] == "config" && len(c.args) > 1 && c.args[1] == "--set")
	}) {
		t.Fatal("publication configured an upstream", stub.calls)
	}
}

// caseProjectRemoteNoFiles registers a project with nothing to commit without
// fetching, comparing or pushing, even when its branch is behind the remote.
func caseProjectRemoteNoFiles(t *testing.T) {
	projectHome(t)
	dir := t.TempDir()
	existingRepo(t, dir)
	stub := &projectStub{remote: "origin", tracking: strings.Repeat("b", 40)}
	code, err, out := addFor(t, dir, stub)
	passedAdd(t, code, err, out)
	if !strings.Contains(out, "commit: none") {
		t.Fatal("an add with nothing to commit did not say so", out)
	}
	for _, name := range []string{"fetch", "push"} {
		if slices.ContainsFunc(stub.calls, func(c projectCall) bool { return c.args[0] == name }) {
			t.Fatal("an add with nothing to commit ran", name, stub.calls)
		}
	}
	if registry, _ := projectRegistryRead(); len(registry.Projects) != 1 {
		t.Fatal("a project behind its remote was not registered", registry)
	}
}

// readProjectBranch returns the merge branch stored in a project's settings.
func readProjectBranch(project string) (string, error) {
	cfg, err := config.Load(projectConfigPath(project))
	if err != nil {
		return "", err
	}
	return cfg.Project.Branch, nil
}
