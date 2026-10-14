package main

import (
	"bytes"
	"context"
	"encoding/json"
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

func TestProjectAddEmptyDirectory(t *testing.T) {
	projectHome(t)
	dir := t.TempDir()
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
	writeTestFile(t, filepath.Join(dir, ".gitignore"), " /.theora/ \n")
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
		dir := t.TempDir()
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
	first, second := t.TempDir(), t.TempDir()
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
		out := addProject(t, t.TempDir())
		if !strings.Contains(out, "목록: WARN") {
			t.Fatal(out)
		}
	})
}
