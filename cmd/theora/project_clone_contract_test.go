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
	calls      []projectCall
	fail       string
	dirty      string
	unborn     bool
	remote     string
	tracking   string
	branch     string
	empty      bool
	attached   int
	attachErr  error
	attachHead string
	pushIndex  int
	push       projectCall
	cloneErr   error
	cloned     []string
	failPush   bool
	incomplete bool
	localHead  string
}

// Neither the address nor Git's stderr is stored; the address is recorded only so a test can prove the call.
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

func (f *projectStub) Upstream(context.Context, string) (string, bool, error) {
	return f.remote, f.remote != "" && !f.incomplete && !f.empty, nil
}

func (f *projectStub) AttachLocalOrigin(context.Context, string, string) (bool, error) {
	f.attached++
	if f.attachErr != nil {
		return false, f.attachErr
	}
	if f.unborn {
		return false, nil
	}
	f.remote = "theora-local"
	f.tracking = f.localHead
	if f.attachHead != "" {
		f.tracking = f.attachHead
	}
	return true, nil
}

// An empty remote has no tracking ref, so its head is empty.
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
	if f.empty && branch != "" {
		return gitops.CommandResult{ExitCode: 128}, errors.New("git fetch: exit status 128 (cause: unknown)")
	}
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

func (f *projectStub) pushed() (string, string, string) {
	if len(f.push.args) != 2 {
		return "", "", ""
	}
	return "origin", f.push.args[0], f.push.args[1]
}

// Tests assert the reason name, never Git's text.
var stubGitFailure = fmt.Errorf("git status: %w (cause: permission_denied)", errors.New("exit status 1"))

// Models an unborn branch without running git.
type projectExitError struct{ code int }

func (e projectExitError) Error() string { return "git exited" }
func (e projectExitError) ExitCode() int { return e.code }

func (f *projectStub) LocalIndex(_ context.Context, index string, args ...string) (string, error) {
	f.calls = append(f.calls, projectCall{index, append([]string(nil), args...)})
	if args[0] == f.fail {
		return "", stubGitFailure
	}
	switch args[0] {
	case "check-ref-format":
		return args[len(args)-1], nil
	case "status":
		return f.dirty, nil
	case "symbolic-ref":
		return "main", nil
	case "rev-parse":
		if f.unborn {
			return "", projectExitError{1}
		}
		if f.localHead != "" {
			return f.localHead, nil
		}
		return strings.Repeat("a", 40), nil
	case "update-ref":
		f.unborn = false
		f.localHead = args[3]
	case "write-tree":
		return strings.Repeat("b", 40), nil
	case "-c":
		return strings.Repeat("c", 40), nil
	}
	return "", nil
}

func addFor(t *testing.T, dir string, stub *projectStub) (int, error, string) {
	return addWith(t, arguments{project: dir}, dir, stub)
}

// The stub is the clone boundary, so a test address never reaches a real remote.
func addWith(t *testing.T, a arguments, dir string, stub *projectStub) (int, error, string) {
	var out bytes.Buffer
	code, err := projectAddWithGit(contractContext(t), a, dir, &out, projectStubInspect(t, dir, stub), stubBoundary(stub))
	return code, err, out.String()
}

// The stub is the clone boundary, so a test address never reaches a real remote.
func stubBoundary(stub *projectStub) projectCloneBoundary {
	return func(string) (projectRepository, error) { return stub, nil }
}

// A call would mean the add cloned without being asked.
func stalledClone() projectCloneBoundary {
	return func(string) (projectRepository, error) {
		return nil, errors.New("clone ran without an address")
	}
}

func passedAdd(t *testing.T, code int, err error, out string) {
	if code != 0 || err != nil {
		t.Fatal(code, err, out)
	}
}

func refusedAdd(t *testing.T, want, code int, err error, out string) {
	if code != want || err == nil {
		t.Fatal(code, err, out)
	}
}

// A second call after git init sees the repository the stub just claimed, and a linked directory may use either spelling.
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

func existingRepo(t *testing.T, dir string) {
	configProject(t, dir)
	writeTestFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
	writeTestFile(t, filepath.Join(dir, ".gitignore"), ".theora/\n")
	writeTestFile(t, filepath.Join(dir, "theora.gate.json"), "{\"commands\":[]}\n")
}

// One file to write, so the add must compare the local head with its remote before writing.
func syncedRepo(t *testing.T, dir string) {
	writeTestFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
	writeTestFile(t, filepath.Join(dir, "theora.gate.json"), "{\"commands\":[]}\n")
}

func caseProjectClone(t *testing.T) {
	testHome(t)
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
	if !slices.Equal(stub.cloned, []string{"https://host/r.git"}) {
		t.Fatal("clone did not receive the address", stub.cloned)
	}
	registry, readErr := projectRegistryRead()
	if readErr != nil || len(registry.Projects) != 1 || registry.Projects[0].Path != dir {
		t.Fatal("clone did not reach the list", registry, readErr)
	}
	// A just-cloned repository already holds what its remote has, so the add must not fetch again.
	if slices.ContainsFunc(stub.calls, func(c projectCall) bool { return c.args[0] == "fetch" }) {
		t.Fatal("a fresh clone was fetched", stub.calls)
	}
}

func caseProjectCloneDefaultBranch(t *testing.T) {
	testHome(t)
	projectHome(t)
	dir := filepath.Join(t.TempDir(), "fresh")
	code, err, out := addWith(t, arguments{project: dir, clone: "https://host/r.git"}, dir, &projectStub{branch: "trunk"})
	passedAdd(t, code, err, out)
	if branch, err := readProjectBranch(dir); err != nil || branch != "trunk" {
		t.Fatal("clone did not register its default branch", branch, err)
	}
	if registry, _ := projectRegistryRead(); len(registry.Projects) != 1 {
		t.Fatal("clone did not reach the list", registry)
	}
}

func caseProjectCloneRefusals(t *testing.T) {
	testHome(t)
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
	// An existing repository is refused before Git runs and left as it was.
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

func caseProjectCloneFailure(t *testing.T) {
	testHome(t)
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
	// The kept directory is named; the address and Git's stderr are not repeated.
	if !strings.Contains(out.String(), dir) {
		t.Fatal("failed clone did not name the kept directory", out.String())
	}
	if strings.Contains(out.String(), "https://host/r.git") || strings.Contains(out.String(), "fatal:") {
		t.Fatal("failure output repeated the address or Git's stderr", out.String())
	}
}

func caseProjectCloneEmptyDirectory(t *testing.T) {
	testHome(t)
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

func caseProjectCloneRefused(t *testing.T) {
	testHome(t)
	projectHome(t)
	dir := filepath.Join(t.TempDir(), "fresh")
	stub := &projectStub{cloneErr: fmt.Errorf("git clone: %w (cause: repository_not_found)", errors.New("exit status 128"))}
	code, err, out := addWith(t, arguments{project: dir, clone: "https://host/r.git"}, dir, stub)
	if code != 1 || err == nil {
		t.Fatal("a failed clone was accepted", code, err, out)
	}
	if !strings.Contains(err.Error(), "repository_not_found") || strings.Contains(err.Error(), "fatal:") ||
		strings.Contains(err.Error(), "https://host/r.git") {
		t.Fatal("clone failure did not name its cause", err)
	}
	if registry, _ := projectRegistryRead(); len(registry.Projects) != 0 {
		t.Fatal("failed clone reached the list", registry)
	}
}

func caseProjectPathClone(t *testing.T) {
	testHome(t)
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

func caseProjectPathCloneListFailure(t *testing.T) {
	testHome(t)
	home := projectHome(t)
	old := t.TempDir()
	writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "moved", Path: old}})
	// A held list lock fails the final update after install, the window where the list write follows a finished clone.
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

func caseProjectRemoteSync(t *testing.T) {
	testHome(t)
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
	// Fetch before the tracking head, so the comparison sees the remote now rather than the last clone.
	fetch := slices.IndexFunc(stub.calls, func(c projectCall) bool { return c.args[0] == "fetch" })
	tracking := slices.IndexFunc(stub.calls, func(c projectCall) bool { return c.args[0] == "tracking" })
	if tracking < 0 || tracking < fetch {
		t.Fatal("the tracking head was read before the fetch", stub.calls)
	}
	if slices.ContainsFunc(stub.calls, func(c projectCall) bool { return c.args[0] == "push" }) {
		t.Fatal("diverged heads were published", stub.calls)
	}
	// Differing heads write no target file, commit, settings, or list entry.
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

func caseProjectRemotePublish(t *testing.T) {
	testHome(t)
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
	if !slices.ContainsFunc(stub.calls, func(c projectCall) bool {
		return c.args[0] == "-c" && slices.Contains(c.args, "commit-tree") &&
			slices.Contains(c.args, "-p") && slices.Contains(c.args, strings.Repeat("a", 40))
	}) {
		t.Fatal("the commit's parent was not the compared head", stub.calls)
	}
	// This repository starts without settings, so a pre-push settings write would show up as a new file.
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

// No tracking ref, so the empty remote equals the unborn local branch and the push creates it without an upstream.
func caseProjectRemoteEmpty(t *testing.T) {
	testHome(t)
	for _, mode := range []string{"clone", "existing"} {
		t.Run(mode, func(t *testing.T) {
			projectHome(t)
			dir := filepath.Join(t.TempDir(), "fresh")
			stub := &projectStub{remote: "origin", empty: true, unborn: true}
			a := arguments{project: dir}
			if mode == "clone" {
				a.clone = "https://host/r.git"
			} else {
				writeTestFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
			}
			code, err, out := addWith(t, a, dir, stub)
			passedAdd(t, code, err, out)
			remote, commit, branch := stub.pushed()
			if remote != "origin" || branch != "main" || commit == "" {
				t.Fatal("an empty remote was not published", remote, commit, branch)
			}
			if mode != "clone" {
				fetch := slices.IndexFunc(stub.calls, func(c projectCall) bool { return c.args[0] == "fetch" })
				if fetch < 0 || !slices.Equal(stub.calls[fetch].args, []string{"fetch", "origin", ""}) {
					t.Fatal("existing empty remote did not use its configured fetch refspec", stub.calls)
				}
				tracking := slices.IndexFunc(stub.calls, func(c projectCall) bool { return c.args[0] == "tracking" })
				if tracking <= fetch || tracking >= stub.pushIndex {
					t.Fatal("empty remote was not fetched and compared before publication", stub.calls)
				}
			}
			registry, readErr := projectRegistryRead()
			if readErr != nil || len(registry.Projects) != 1 {
				t.Fatal("empty remote registration", registry, readErr)
			}
			if slices.ContainsFunc(stub.calls, func(c projectCall) bool {
				return c.args[0] == "branch" || (c.args[0] == "config" && len(c.args) > 1 && c.args[1] == "--set")
			}) {
				t.Fatal("publication configured an upstream", stub.calls)
			}
		})
	}
}

func caseProjectRemoteNoFiles(t *testing.T) {
	testHome(t)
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

func originGit(t *testing.T, repo *gitops.Repo, args ...string) string {
	out, err := repo.LocalIndex(contractContext(t), "", args...)
	if err != nil {
		t.Fatal(args, err)
	}
	return out
}

// The Git state itself (origin creation, push, object format, unborn) belongs to core/gitops; what
// the add decides on top of it — which state asks for an origin, what a refusal leaves behind and
// what the user reads — is checked here through the stub repository.
func caseNoUpstreamCreatesLocalOrigin(t *testing.T) {
	for _, mode := range []string{"new", "engine-ahead", "unborn", "incomplete", "existing"} {
		t.Run(mode, func(t *testing.T) { checkOriginAdd(t, mode) })
	}
	for _, target := range []string{"add", "path"} {
		t.Run("origin-refused/"+target, func(t *testing.T) { checkOriginRefused(t, target) })
	}
}

func checkOriginAdd(t *testing.T, mode string) {
	projectHome(t)
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
	writeTestFile(t, filepath.Join(dir, "go.mod"), "module fixture\n")
	stub := originAddStub(mode)
	code, err, out := addFor(t, dir, stub)
	switch mode {
	case "engine-ahead":
		// The engine published an integrated commit the local branch does not hold, so the add refuses.
		refusedAdd(t, 2, code, err, out)
		checkOriginWriteFree(t, dir, stub)
		if registry, err := projectRegistryRead(); err != nil || len(registry.Projects) != 0 {
			t.Fatal("refused add reached the list", registry, err)
		}
	case "incomplete", "existing":
		passedAdd(t, code, err, out)
		checkOriginUserRemote(t, mode, stub, out)
	default:
		passedAdd(t, code, err, out)
		checkOriginCreated(t, mode, dir, stub, out)
	}
}

func originAddStub(mode string) *projectStub {
	stub := &projectStub{}
	switch mode {
	case "engine-ahead":
		stub.attachHead = strings.Repeat("b", 40)
	case "unborn":
		stub.unborn = true
	case "incomplete":
		stub.remote, stub.incomplete = "origin", true
	case "existing":
		stub.remote = "origin"
	}
	return stub
}

// A user remote is kept as it is and published to; only an incomplete one names the setting to fix.
func checkOriginUserRemote(t *testing.T, mode string, stub *projectStub, out string) {
	if stub.attached != 0 || !slices.ContainsFunc(stub.calls, func(c projectCall) bool { return c.args[0] == "push" && c.args[1] == "origin" }) {
		t.Fatal("a user remote was replaced or not published to", stub.attached, stub.calls)
	}
	if got := strings.Contains(out, "git branch --set-upstream-to=origin/main main"); got != (mode == "incomplete") {
		t.Fatal("upstream notice followed the incomplete state", mode, out)
	}
}

// An unborn branch has nothing to publish at first, so the origin is asked for again after the first
// commit; publishing to it then is core/gitops' own push, not the add's.
func checkOriginCreated(t *testing.T, mode, dir string, stub *projectStub, out string) {
	want := 1
	if mode == "unborn" {
		want = 2
	} else if !slices.ContainsFunc(stub.calls, func(c projectCall) bool { return c.args[0] == "push" && c.args[1] == "theora-local" }) {
		t.Fatal("the add commit was not published to the created origin", stub.calls)
	}
	if stub.attached != want || stub.remote != "theora-local" || strings.Contains(out, "--set-upstream-to") {
		t.Fatal("the created origin was not completed without an upstream notice", mode, stub.attached, stub.remote, out)
	}
	if registry, err := projectRegistryRead(); err != nil || len(registry.Projects) != 1 {
		t.Fatal("the project was not registered", registry, err)
	}
	if mode != "new" {
		return
	}
	// A second install finds the origin it made and leaves the remote and head alone.
	before := len(stub.calls)
	stub.attached = 0
	var repeat bytes.Buffer
	code, err := projectInstall(contractContext(t), &arguments{project: dir}, dir, &repeat, projectStubInspect(t, dir, stub), stubBoundary(stub))
	passedAdd(t, code, err, repeat.String())
	if stub.attached != 0 || slices.ContainsFunc(stub.calls[before:], func(c projectCall) bool { return c.args[0] == "update-ref" || c.args[0] == "push" }) {
		t.Fatal("a repeated install rewrote the remote, committed or published", stub.calls[before:])
	}
}

// A refused local origin is surfaced by add and by path, and neither writes the project.
func checkOriginRefused(t *testing.T, target string) {
	home := projectHome(t)
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
	writeTestFile(t, filepath.Join(dir, "go.mod"), "module fixture\n")
	stub := &projectStub{attachErr: errors.New("theora-local points to another address")}
	if target == "path" {
		writeConsoleSourceRegistry(t, home, []projectEntry{{Name: "moved", Path: t.TempDir()}})
	}
	listed := registrySnapshot(t)
	var code int
	var err error
	var out bytes.Buffer
	if target == "add" {
		code, err = projectAddWithGit(contractContext(t), arguments{project: dir}, dir, &out, projectStubInspect(t, dir, stub), stubBoundary(stub))
	} else {
		code, err = projectPathMove(contractContext(t), "moved", dir, "", dir, &out, projectStubInspect(t, dir, stub), stalledClone())
	}
	if code != 1 || !errors.Is(err, stub.attachErr) || stub.attached != 1 {
		t.Fatal("a refused local origin was accepted", target, code, err, out.String())
	}
	checkOriginWriteFree(t, dir, stub)
	if got := registrySnapshot(t); got != listed {
		t.Fatalf("refused %s changed the list: %s", target, got)
	}
}

func checkOriginWriteFree(t *testing.T, dir string, stub *projectStub) {
	for _, name := range []string{".gitignore", "theora.gate.json", ".theora/config/theora.json"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name))); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("refused add wrote", name, err)
		}
	}
	if slices.ContainsFunc(stub.calls, func(c projectCall) bool { return c.args[0] == "update-ref" || c.args[0] == "push" }) {
		t.Fatal("refused add committed or published", stub.calls)
	}
}

func registrySnapshot(t *testing.T) string {
	registry, err := projectRegistryRead()
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprint(registry.Projects)
}

func readProjectBranch(project string) (string, error) {
	cfg, err := config.Load(projectConfigPath(project))
	if err != nil {
		return "", err
	}
	return cfg.Project.Branch, nil
}
