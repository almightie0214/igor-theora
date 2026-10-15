package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gitops"
)

func projectHome(t *testing.T) string {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return home
}

func projectGitText(t *testing.T, dir string, args ...string) string {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var env []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(strings.ToUpper(key), "GIT_") {
			env = append(env, entry)
		}
	}
	cmd.Env = append(env, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(args, err, string(data))
	}
	return strings.TrimSpace(string(data))
}

func projectRepo(t *testing.T, born bool) string {
	dir := t.TempDir()
	gitTest(t, dir, "init", "-b", "main")
	if born {
		gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "--allow-empty", "-m", "initial")
	}
	return dir
}

func addProject(t *testing.T, dir string, args ...string) string {
	code, out, stderr := invoke(t, dir, append([]string{"project", "add", dir}, args...)...)
	if code != 0 || stderr != "" {
		t.Fatal(code, out, stderr)
	}
	return out
}

func checkRunStartupLogs(t *testing.T, stderr string) {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	if len(lines) != 4 {
		t.Fatalf("want contracts INFO, startup INFO, missing-provider INFO and run ERROR: %s", stderr)
	}
	for i, line := range lines {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("stderr is not slog JSONL: %s %v", stderr, err)
		}
		level := "INFO"
		if i == len(lines)-1 {
			level = "ERROR"
		}
		if record["level"] != level {
			t.Fatalf("wrong log level: %s", line)
		}
		if i == 0 && (record["msg"] != "contracts" || record["harness"] != "theora") {
			t.Fatalf("missing contract sources: %s", line)
		}
		if i == 1 && record["msg"] != "upstream: fixture; hosting: on" {
			t.Fatalf("missing startup modes: %s", line)
		}
		if i == 2 && (record["msg"] != "role provider unavailable at start" || record["provider"] != "codex") {
			t.Fatalf("missing provider not logged: %s", line)
		}
	}
}

func TestRunLogsContractSources(t *testing.T) {
	projectHome(t)
	for _, present := range []bool{false, true} {
		dir := readyRunProject(t)
		cfg := config.Default(dir, config.DefaultRoles(dir))
		cfg.Roles.Implementer.Provider, cfg.Roles.Reviewer.Provider, cfg.Roles.Maestro.Provider, cfg.Roles.Briefer.Provider, cfg.Roles.Designer.Provider = "xai", "xai", "xai", "xai", "xai"
		writeTestFile(t, filepath.Join(dir, ".theora", "config", "xai-auth.json"), `{"provider":"xai","access_token":"test","refresh_token":"test","expires_at":"2099-01-01T00:00:00Z"}`)
		if present {
			writeTestFile(t, filepath.Join(dir, ".theora", "AGENTS.md"), "Project harness")
			writeTestFile(t, filepath.Join(dir, ".theora", "roles", "reviewer", "agent.md"), strings.Repeat("Project reviewer. ", 300))
		}
		var logs bytes.Buffer
		deps, closeDeps, err := localRunDeps(t, context.Background(), cfg, slog.New(slog.NewJSONHandler(&logs, nil)))
		if err != nil {
			t.Fatal(err, logs.String())
		}
		if err := closeDeps(); err != nil {
			t.Fatal(err)
		}
		if deps.ProjectPath != dir {
			t.Fatal("wrong project dependency", deps.ProjectPath)
		}
		var entry map[string]any
		for _, line := range strings.Split(logs.String(), "\n") {
			var value map[string]any
			if json.Unmarshal([]byte(line), &value) == nil && value["msg"] == "contracts" {
				entry = value
			}
		}
		if entry["level"] != "INFO" {
			t.Fatal("no contracts INFO", logs.String())
		}
		for _, name := range []string{"harness", "implementer", "reviewer", "maestro", "briefer", "designer", "curator", "retro"} {
			want := "theora"
			if present && (name == "harness" || name == "reviewer") {
				want = "project"
			}
			if entry[name] != want {
				t.Fatalf("source %s=%v want=%s logs=%s", name, entry[name], want, logs.String())
			}
		}
	}
}

func TestRunProjectContractUnreadable(t *testing.T) {
	projectHome(t)
	dir := t.TempDir()
	cfg := config.Default(dir, config.DefaultRoles(dir))
	if err := os.MkdirAll(filepath.Join(dir, ".theora", "roles", "reviewer"), 0700); err != nil {
		t.Fatal(err)
	}
	called := false
	_, err := assembleRunDeps(context.Background(), cfg, slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)), nil, func() *fileProvider {
		called = true
		return nil
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "role contract unreadable") || called {
		t.Fatalf("startup error=%v provider initialized=%t", err, called)
	}
}

func TestProjectAddDoesNotCopyContracts(t *testing.T) {
	projectHome(t)
	dir := outsideRepoDir(t)
	out := addProject(t, dir)
	for _, name := range []string{"AGENTS.md", "roles"} {
		if _, err := os.Lstat(filepath.Join(dir, ".theora", name)); !os.IsNotExist(err) {
			t.Fatalf("copied contract %s: %v", name, err)
		}
	}
	line := "계약을 이 프로젝트에 맞게 바꾸려면 .theora/AGENTS.md 또는 .theora/roles/<role>/agent.md를 둔다 (없으면 Theora 것을 쓴다)"
	if strings.Count(out, line+"\n") != 1 {
		t.Fatal("missing or repeated contract guidance", out)
	}
}

func TestProjectAddRefusesParentRepo(t *testing.T) {
	home := projectHome(t)
	parent := projectRepo(t, true)
	dir := filepath.Join(parent, "sub")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "user.txt"), "keep")
	head := projectGitText(t, parent, "rev-parse", "HEAD")
	index := readFileString(t, filepath.Join(parent, ".git", "index"))
	code, out, stderr := invoke(t, parent, "project", "add", "sub")
	if code != 2 || !strings.Contains(out, "repository toplevel") {
		t.Fatal(code, out, stderr)
	}
	for _, name := range []string{".git", ".theora", ".gitignore", "theora.gate.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatal("wrote rejected project", name, err)
		}
	}
	if head != projectGitText(t, parent, "rev-parse", "HEAD") || index != readFileString(t, filepath.Join(parent, ".git", "index")) || readFileString(t, filepath.Join(dir, "user.txt")) != "keep" {
		t.Fatal("changed parent repository or user file")
	}
	if _, err := os.Stat(filepath.Join(home, ".theora", "projects.json")); !os.IsNotExist(err) {
		t.Fatal("wrote registry", err)
	}
}

func TestProjectAddChecksPhysicalPathLength(t *testing.T) {
	projectHome(t)
	root := t.TempDir()
	target := filepath.Join(root, strings.Repeat("x", max(1, 180-len(root))))
	if err := os.MkdirAll(target, 0700); err != nil {
		t.Fatal(err)
	}
	gitTest(t, target, "init", "-b", "main")
	gitTest(t, target, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "--allow-empty", "-m", "initial")
	link := filepath.Join(t.TempDir(), "alias")
	parentDirectoryLink(t, target, link)
	physical, err := os.Readlink(link)
	if err != nil {
		t.Fatal(err)
	}
	if len(filepath.Join(physical, ".theora", "worktrees", "integration")) <= 200 {
		t.Fatal("fixture physical path must exceed 200", physical)
	}
	if len(filepath.Join(link, ".theora", "worktrees", "integration")) > 200 {
		t.Fatal("fixture alias must pass the lexical length check", link)
	}
	head := projectGitText(t, target, "rev-parse", "HEAD")
	code, out, stderr := invoke(t, root, "project", "add", link)
	if code != 2 || !strings.Contains(out, "exceeds 200") {
		t.Fatal(code, out, stderr)
	}
	if _, err := gitops.Open(context.Background(), link, "main"); err == nil || !strings.Contains(err.Error(), "exceeds 200") {
		t.Fatal("Open must reject the same physical length", err)
	}
	for _, name := range []string{".gitignore", "theora.gate.json", ".theora"} {
		if _, err := os.Stat(filepath.Join(target, name)); !os.IsNotExist(err) {
			t.Fatal("wrote through rejected link", name, err)
		}
	}
	if projectGitText(t, target, "rev-parse", "HEAD") != head {
		t.Fatal("committed through rejected link")
	}
}

func TestProjectAddRegistryContention(t *testing.T) {
	home := projectHome(t)
	first := outsideRepoDir(t)
	addProject(t, first)
	path := filepath.Join(home, ".theora", "projects.json")
	before := readFileString(t, path)
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Remove(lock.Name()); err != nil && !os.IsNotExist(err) {
			t.Error(err)
		}
	})
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	second := outsideRepoDir(t)
	out := addProject(t, second)
	if !strings.Contains(out, "목록: WARN") || strings.Contains(out, "목록: 기록됨") || readFileString(t, path) != before {
		t.Fatal("contention must warn without overwriting the registry", out)
	}
	if _, err := config.Load(filepath.Join(second, ".theora", "config", "theora.json")); err != nil {
		t.Fatal("contention must not prevent project creation", err)
	}
	if err := os.Remove(lock.Name()); err != nil {
		t.Fatal(err)
	}
	addProject(t, outsideRepoDir(t))
	assertProjectRegistry(t, readFileString(t, path))
}

func TestProjectAddConcurrentRegistry(t *testing.T) {
	home := projectHome(t)
	first := outsideRepoDir(t)
	addProject(t, first)
	type result struct {
		path, out, stderr string
		code              int
	}
	const count = 6
	results := make(chan result, count)
	start := make(chan struct{})
	for range count {
		dir := outsideRepoDir(t)
		go func() {
			<-start
			var out, stderr bytes.Buffer
			code := executeWithIssues(context.Background(), []string{"project", "add", dir}, dir, &out, &stderr, "127.0.0.1:1", testIssues(), nil)
			results <- result{dir, out.String(), stderr.String(), code}
		}()
	}
	close(start)
	var added []result
	for range count {
		r := <-results
		if r.code != 0 || r.stderr != "" {
			t.Fatal(r)
		}
		added = append(added, r)
	}
	_, registry, err := projectRegistryRead()
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for _, entry := range registry.Projects {
		if paths[entry.Path] {
			t.Fatal("duplicate registry entry", entry)
		}
		paths[entry.Path] = true
	}
	if !paths[first] {
		t.Fatal("lost the previous project", home)
	}
	for _, r := range added {
		if strings.Contains(r.out, "목록: 기록됨") {
			if !paths[r.path] {
				t.Fatal("lost a successfully recorded project", r)
			}
		} else if !strings.Contains(r.out, "목록: WARN") {
			t.Fatal("missing registry outcome", r)
		}
	}
}

func TestProjectAddEmptyDirectory(t *testing.T) {
	projectHome(t)
	dir := outsideRepoDir(t)
	out := addProject(t, dir, "--branch", "trunk")
	info, err := os.Stat(filepath.Join(dir, ".git"))
	if err != nil || !info.IsDir() {
		t.Fatal(info, err)
	}
	if got := projectGitText(t, dir, "ls-tree", "--name-only", "trunk"); got != ".gitignore" {
		t.Fatal(got)
	}
	if got := projectGitText(t, dir, "rev-list", "--count", "trunk"); got != "1" {
		t.Fatal(got)
	}
	cfgPath := filepath.Join(dir, ".theora", "config", "theora.json")
	cfg, err := config.Load(cfgPath)
	if err != nil || cfg.Project.Path != dir || cfg.Project.Branch != "trunk" || cfg.Project.HarnessContract != config.DefaultHarness() {
		t.Fatal(cfg.Project, err)
	}
	if !strings.Contains(readFileString(t, cfgPath), `"harness_contract"`) {
		t.Fatal("missing harness key")
	}
	for _, text := range []string{"+ .gitignore", "gate: 없음", "git: initialized", "commit: ", "theora.gate.json을 commit하라", "README.md", ".theora/AGENTS.md"} {
		if !strings.Contains(out, text) {
			t.Fatalf("missing %q: %s", text, out)
		}
	}
	for _, name := range []string{"theora.gate.json", ".theora/AGENTS.md", ".theora/roles"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatal(name, err)
		}
	}
	if status := projectGitText(t, dir, "status", "--porcelain"); status != "" {
		t.Fatal(status)
	}
}

func TestProjectAddKeepsIndexAndTree(t *testing.T) {
	projectHome(t)
	dir := projectRepo(t, true)
	writeTestFile(t, filepath.Join(dir, "B"), "base B")
	writeTestFile(t, filepath.Join(dir, "go.mod"), "module example.org/test\n")
	gitTest(t, dir, "add", "B", "go.mod")
	gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "base")
	base := projectGitText(t, dir, "rev-parse", "HEAD")
	writeTestFile(t, filepath.Join(dir, "A"), "staged A")
	gitTest(t, dir, "add", "A")
	writeTestFile(t, filepath.Join(dir, "B"), "dirty B")
	addProject(t, dir)
	if got := projectGitText(t, dir, "diff-tree", "--no-commit-id", "--name-only", "-r", base, "HEAD"); got != ".gitignore\ntheora.gate.json" {
		t.Fatal(got)
	}
	if tree := projectGitText(t, dir, "ls-tree", "--name-only", "HEAD"); strings.Contains(tree, "A") {
		t.Fatal(tree)
	}
	if got := projectGitText(t, dir, "show", ":A"); got != "staged A" {
		t.Fatal(got)
	}
	if got := projectGitText(t, dir, "show", "HEAD:B"); got != "base B" {
		t.Fatal(got)
	}
	if readFileString(t, filepath.Join(dir, "B")) != "dirty B" {
		t.Fatal("B changed")
	}
	status := projectGitText(t, dir, "status", "--porcelain")
	if !strings.Contains(status, "A  A") || !strings.Contains(status, " M B") || strings.Contains(status, ".gitignore") || strings.Contains(status, "theora.gate.json") {
		t.Fatal(status)
	}
}

func TestProjectAddRefusesDirtyTargets(t *testing.T) {
	projectHome(t)
	for _, mode := range []string{"staged-and-modified", "new-gate", "unborn"} {
		t.Run(mode, func(t *testing.T) {
			dir := projectRepo(t, mode != "unborn")
			head := ""
			if mode != "unborn" {
				head = projectGitText(t, dir, "rev-parse", "HEAD")
			}
			name := ".gitignore"
			if mode == "new-gate" {
				name = "theora.gate.json"
			}
			writeTestFile(t, filepath.Join(dir, name), "A\n")
			gitTest(t, dir, "add", name)
			writeTestFile(t, filepath.Join(dir, name), "B\n")
			writeTestFile(t, filepath.Join(dir, "other"), "untouched")
			index := readFileString(t, filepath.Join(dir, ".git", "index"))
			code, out, stderr := invoke(t, dir, "project", "add", dir)
			if code != 2 || !strings.Contains(out+stderr, "commit하거나 되돌린 뒤 다시 실행") {
				t.Fatal(code, out, stderr)
			}
			if index != readFileString(t, filepath.Join(dir, ".git", "index")) || readFileString(t, filepath.Join(dir, name)) != "B\n" || readFileString(t, filepath.Join(dir, "other")) != "untouched" {
				t.Fatal("user data changed")
			}
			if got := projectGitText(t, dir, "show", ":"+name); got != "A" {
				t.Fatal(got)
			}
			if head != "" && projectGitText(t, dir, "rev-parse", "HEAD") != head {
				t.Fatal("head changed")
			}
			if head == "" {
				if _, err := os.Stat(filepath.Join(dir, ".git", "refs", "heads", "main")); !os.IsNotExist(err) {
					t.Fatal("unborn gained a commit", err)
				}
			}
			if _, err := os.Stat(filepath.Join(dir, ".theora")); !os.IsNotExist(err) {
				t.Fatal("created state", err)
			}
		})
	}
}

func TestProjectAddUntrackedGitignoreAllowed(t *testing.T) {
	projectHome(t)
	dir := projectRepo(t, true)
	writeTestFile(t, filepath.Join(dir, ".gitignore"), "custom\n")
	addProject(t, dir)
	if got := projectGitText(t, dir, "show", "HEAD:.gitignore"); got != "custom\n.theora/" {
		t.Fatal(got)
	}
	if got := projectGitText(t, dir, "status", "--porcelain"); got != "" {
		t.Fatal(got)
	}
}

func TestProjectAddUnbornAlwaysCommits(t *testing.T) {
	projectHome(t)
	dir := projectRepo(t, false)
	writeTestFile(t, filepath.Join(dir, ".gitignore"), "/.theora/ \n")
	out := addProject(t, dir)
	if !strings.Contains(out, ".gitignore (kept)") || strings.Contains(out, "commit: none") {
		t.Fatal(out)
	}
	if tree := projectGitText(t, dir, "ls-tree", "--name-only", "HEAD"); tree != ".gitignore" {
		t.Fatal(tree)
	}
	if got := projectGitText(t, dir, "rev-list", "--count", "HEAD"); got != "1" {
		t.Fatal(got)
	}
}

func TestProjectAddIgnoresState(t *testing.T) {
	projectHome(t)
	for _, tc := range []struct {
		name, pattern string
		kept          bool
	}{
		{"leading-space", " /.theora/ \n", false},
		{"leading-tab", "\t.theora/\n", false},
		{"crlf", "/.theora/\r\n", true},
		{"trailing-spaces", ".theora/   \n", true},
		{"spaces-crlf", "/.theora/   \r\n", true},
		{"escaped-space", ".theora/\\ \n", false},
		{"trailing-tab", ".theora/\t\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := projectRepo(t, false)
			writeTestFile(t, filepath.Join(dir, ".gitignore"), tc.pattern)
			out := addProject(t, dir)
			if strings.Contains(out, ".gitignore (kept)") != tc.kept {
				t.Fatal(out)
			}
			want := tc.pattern
			if !tc.kept {
				want += ".theora/\n"
			}
			if got := readFileString(t, filepath.Join(dir, ".gitignore")); got != want {
				t.Fatalf("gitignore=%q want=%q", got, want)
			}
			state := ".theora/config/theora.json"
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(state))); err != nil {
				t.Fatal(err)
			}
			projectGitText(t, dir, "check-ignore", "-q", "--", state)
			if got := projectGitText(t, dir, "status", "--porcelain", "--untracked-files=all"); got != "" {
				t.Fatal("state exposed in git status", got)
			}
		})
	}
}

func TestProjectAddBornRepoNoChangeNoCommit(t *testing.T) {
	projectHome(t)
	dir := projectRepo(t, true)
	writeTestFile(t, filepath.Join(dir, ".gitignore"), ".theora/\n")
	writeTestFile(t, filepath.Join(dir, "theora.gate.json"), `{"commands":[["go","test","./..."]]}`)
	gitTest(t, dir, "add", ".gitignore", "theora.gate.json")
	gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "setup")
	head := projectGitText(t, dir, "rev-parse", "HEAD")
	out := addProject(t, dir)
	if !strings.Contains(out, "commit: none") || projectGitText(t, dir, "rev-parse", "HEAD") != head {
		t.Fatal(out)
	}
}

func TestProjectAddCasRefused(t *testing.T) {
	projectHome(t)
	dir := projectRepo(t, true)
	writeTestFile(t, filepath.Join(dir, "A"), "staged")
	gitTest(t, dir, "add", "A")
	index := readFileString(t, filepath.Join(dir, ".git", "index"))
	r, failures := gitops.InspectProject(context.Background(), dir, "main")
	if len(failures) != 0 {
		t.Fatal(failures)
	}
	moved := ""
	run := func(index string, args ...string) (string, error) {
		text, err := r.LocalIndex(context.Background(), index, args...)
		if len(args) == 1 && args[0] == "write-tree" && err == nil {
			moved = projectGitText(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "race")
			gitTest(t, dir, "update-ref", "refs/heads/main", moved)
		}
		return text, err
	}
	var out bytes.Buffer
	code, err := projectCreate(arguments{project: dir, branch: "main"}, dir, &out, run)
	if code != 1 || err == nil || !strings.Contains(err.Error(), "commit 게시 거부") || moved == "" {
		t.Fatal(code, err, out.String())
	}
	if projectGitText(t, dir, "rev-parse", "HEAD") != moved || index != readFileString(t, filepath.Join(dir, ".git", "index")) {
		t.Fatal("race changed head or user index")
	}
}

func TestProjectAddReportsAllFailures(t *testing.T) {
	projectHome(t)
	dir := projectRepo(t, true)
	parent := t.TempDir()
	parent = filepath.Join(parent, strings.Repeat("x", max(1, 180-len(parent))))
	if err := os.MkdirAll(parent, 0700); err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(parent, "linked")
	gitTest(t, dir, "worktree", "add", "-b", "linked", linked)
	code, out, stderr := invoke(t, dir, "project", "add", linked)
	if code != 2 || !strings.Contains(out, "linked worktree") || !strings.Contains(out, "exceeds 200") {
		t.Fatal(code, out, stderr)
	}
	for _, name := range []string{".gitignore", "theora.gate.json", ".theora"} {
		if _, err := os.Stat(filepath.Join(linked, name)); !os.IsNotExist(err) {
			t.Fatal(name, err)
		}
	}
}

func TestProjectAddRefusesInvalidPaths(t *testing.T) {
	projectHome(t)
	file := filepath.Join(t.TempDir(), "file")
	writeTestFile(t, file, "not a directory")
	for _, dir := range []string{file, filepath.Join(t.TempDir(), "missing")} {
		code, out, stderr := invoke(t, t.TempDir(), "project", "add", dir)
		if code != 2 || !strings.Contains(out, "must be a directory") {
			t.Fatal(code, out, stderr)
		}
	}
	for _, name := range []string{".gitignore", "theora.gate.json"} {
		dir := outsideRepoDir(t)
		if err := os.MkdirAll(filepath.Join(dir, name), 0700); err != nil {
			t.Fatal(err)
		}
		code, out, stderr := invoke(t, dir, "project", "add", dir)
		if code != 2 || !strings.Contains(out, name) {
			t.Fatal(code, out, stderr)
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); !os.IsNotExist(err) {
			t.Fatal("created repository on invalid target", err)
		}
	}
}

func TestProjectAddRefusesOtherBranch(t *testing.T) {
	projectHome(t)
	dir := projectRepo(t, true)
	gitTest(t, dir, "switch", "-c", "feature")
	code, out, stderr := invoke(t, dir, "project", "add", dir)
	if code != 2 || !strings.Contains(out, "main로 checkout한 뒤 다시 실행") {
		t.Fatal(code, out, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, ".gitignore")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func assertProjectRegistry(t *testing.T, data string) {
	var registry projectRegistry
	if err := json.Unmarshal([]byte(data), &registry); err != nil || len(registry.Projects) != 2 {
		t.Fatal(registry, err)
	}
	for _, entry := range registry.Projects {
		if _, err := time.Parse(time.RFC3339, entry.AddedAt); err != nil || !filepath.IsAbs(entry.Path) || entry.Branch != "main" {
			t.Fatal(entry, err)
		}
	}
}

func TestProjectListRegistry(t *testing.T) {
	home := projectHome(t)
	if code, out, stderr := invoke(t, t.TempDir(), "project", "list"); code != 0 || !strings.Contains(out, "추가된 프로젝트 없음") {
		t.Fatal(code, out, stderr)
	}
	first, second := outsideRepoDir(t), outsideRepoDir(t)
	addProject(t, first)
	addProject(t, second)
	path := filepath.Join(home, ".theora", "projects.json")
	before := readFileString(t, path)
	code, _, _ := invoke(t, first, "project", "add", first)
	if code != 1 || readFileString(t, path) != before {
		t.Fatal("duplicate changed registry", code)
	}
	if err := os.Remove(filepath.Join(first, ".theora", "config", "theora.json")); err != nil {
		t.Fatal(err)
	}
	addProject(t, first)
	if readFileString(t, path) != before {
		t.Fatal("re-add changed registry")
	}
	assertProjectRegistry(t, before)
	if err := os.Remove(filepath.Join(second, ".theora", "config", "theora.json")); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := invoke(t, first, "project", "list")
	if code != 0 || !strings.Contains(out, first+"\tmain\ttheora.json: 있음") || !strings.Contains(out, second+"\tmain\ttheora.json: 없음") {
		t.Fatal(code, out, stderr)
	}
	t.Run("home unavailable", func(t *testing.T) {
		t.Setenv("HOME", "")
		t.Setenv("USERPROFILE", "")
		out := addProject(t, outsideRepoDir(t))
		if !strings.Contains(out, "목록: WARN") {
			t.Fatal(out)
		}
	})
}
