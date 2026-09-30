package bridge

import (
	"bytes"

	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func folderTestRepository(t *testing.T, path string) string {
	t.Helper()
	for _, args := range [][]string{{"init", "-b", "main", path}, {"-C", path, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "Initial fixture"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git fixture: %v: %s", err, out)
		}
	}
	return path
}

func folderServerFixture(t *testing.T) (Config, LocalAPIConfig) {
	t.Helper()
	root := t.TempDir()
	repo := folderTestRepository(t, filepath.Join(root, "seed"))
	target := filepath.Join(root, "integration.git")
	if out, err := exec.Command("git", "clone", "--bare", "--no-hardlinks", repo, target).CombinedOutput(); err != nil {
		t.Fatalf("bare fixture: %v: %s", err, out)
	}
	pin, err := studio.PinIntegrationGitTarget(t.Context(), "seed/main", target, "refs/heads/main")
	if err != nil {
		t.Fatal(err)
	}
	roles, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	goPath, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	return resolvedTestConfig(t, filepath.Join(root, "data")), LocalAPIConfig{Project: "seed", Principal: "operator", AuthorityRevision: "folder-open", LocalAuthBypass: true, Development: &ProjectDevelopmentConfig{GitRepository: repo, RoleContractRepository: roles, WorktreeRoot: filepath.Join(root, "worktrees"), ScratchRoot: filepath.Join(root, "scratch"), IntegrationGitTarget: pin, GoExecutable: goPath}}
}

func folderRequest(t *testing.T, s *LocalAPIServer, route string, input, output any, status int) {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.Origin+route, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Origin", s.Origin)
	r.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != status {
		t.Fatalf("%s: %s", route, response.Status)
	}
	if output != nil {
		if err = json.NewDecoder(response.Body).Decode(output); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProjectFoldersConnectReopenAndIsolate(t *testing.T) {
	runtime, api := folderServerFixture(t)
	s, _, err := StartLocalAPI(t.Context(), runtime, api)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	path := folderTestRepository(t, filepath.Join(t.TempDir(), "작업 폴더 with spaces"))
	var opened projectFolderResult
	folderRequest(t, s, "/api/projects/open", projectFolderCommand{Path: path}, &opened, 200)
	if opened.Project == "seed" || opened.Path != path {
		t.Fatal("folder did not get an independent project", opened)
	}
	var again projectFolderResult
	folderRequest(t, s, "/api/projects/open", projectFolderCommand{Project: opened.Project}, &again, 200)
	if again != opened {
		t.Fatal("reopen changed project identity")
	}
	var snapshot flow.TaskListProjection
	folderRequest(t, s, "/api/flow/tasks/query", localQuery{Project: opened.Project}, &snapshot, 200)
	if snapshot.Project != opened.Project || len(snapshot.Goals) != 0 {
		t.Fatal("new project leaked goals", snapshot)
	}
	if s.projectDevelopment(opened.Project).config.API.Development.GitRepository != path {
		t.Fatal("execution retained seed source")
	}
	var directories projectDirectoryList
	folderRequest(t, s, "/api/projects/directories", struct{ Path string }{Path: path}, &directories, 200)
	if directories.Path != path || len(directories.Roots) == 0 {
		t.Fatal("folder navigation failed", directories)
	}
	folderRequest(t, s, "/api/projects/directories", struct{ Path string }{Path: "relative"}, nil, 409)
	folderRequest(t, s, "/api/projects/open", projectFolderCommand{Path: t.TempDir()}, nil, 409)
	folderRequest(t, s, "/api/flow/tasks/query", localQuery{Project: "unregistered"}, nil, 403)
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, _, err = StartLocalAPI(t.Context(), runtime, api)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	folderRequest(t, s, "/api/projects/open", projectFolderCommand{Project: opened.Project}, &again, 200)
	if again != opened || s.projectDevelopment(opened.Project) == nil {
		t.Fatal("restart lost folder/execution association")
	}
	var recent struct{ Projects []projectFolderView }
	folderRequest(t, s, "/api/projects/query", struct{}{}, &recent, 200)
	if len(recent.Projects) != 2 {
		t.Fatal("cancellation or invalid folder changed recent projects", recent)
	}
}

func TestProjectFolderSetupCanRetryAfterInvalidRoot(t *testing.T) {
	runtime, api := folderServerFixture(t)
	s, _, err := StartLocalAPI(t.Context(), runtime, api)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	path := folderTestRepository(t, filepath.Join(t.TempDir(), "retry-source"))
	reserved := filepath.Join(path, ".theora", "scratch")
	if err = os.MkdirAll(filepath.Dir(reserved), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(reserved, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.connections.open(t.Context(), path, ""); err == nil {
		t.Fatal("invalid root accepted")
	}
	if err = os.Remove(reserved); err != nil {
		t.Fatal(err)
	}
	if _, err = s.connections.open(t.Context(), path, ""); err != nil {
		t.Fatalf("repaired root cannot retry: %v", err)
	}
}

func TestProjectFolderSetupRetriesAfterCloneRejection(t *testing.T) {
	runtime, api := folderServerFixture(t)
	s, _, err := StartLocalAPI(t.Context(), runtime, api)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	path := folderTestRepository(t, filepath.Join(t.TempDir(), "retry-clone"))
	defaults := *s.connections.defaults.Development
	invalid := defaults
	invalid.GoExecutable = "not-absolute"
	s.connections.defaults.Development = &invalid
	if _, err = s.connections.open(t.Context(), path, ""); err == nil {
		t.Fatal("invalid late configuration accepted")
	}
	entries, err := os.ReadDir(filepath.Join(path, ".theora", "data"))
	if err != nil || len(entries) != 1 {
		t.Fatal("failure did not retain its owned target", entries, err)
	}
	s.connections.defaults.Development = &defaults
	opened, err := s.connections.open(t.Context(), path, "")
	if err != nil {
		t.Fatalf("completed clone before rejection blocked retry: %v", err)
	}
	if filepath.Base(opened.Development.IntegrationGitTarget.GitRepository) == entries[0].Name() {
		t.Fatal("retry re-pinned abandoned target")
	}
}

func TestProjectFolderSetupDoesNotBlockConnectedRouting(t *testing.T) {
	runtime, api := folderServerFixture(t)
	s, _, err := StartLocalAPI(t.Context(), runtime, api)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.connections.setupMu.Lock()
	defer s.connections.setupMu.Unlock()
	ready := make(chan bool, 1)
	go func() { ready <- s.connections.handler(api.Project) != nil }()
	select {
	case ok := <-ready:
		if !ok {
			t.Fatal("registered handler disappeared")
		}
	case <-time.After(time.Second):
		t.Fatal("setup blocked unrelated routing")
	}
}
