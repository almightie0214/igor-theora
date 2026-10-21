package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/config"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type projectCall struct {
	index string
	args  []string
}

type projectStub struct {
	calls       []projectCall
	fail, dirty string
}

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
		return strings.Repeat("a", 40), nil
	case "write-tree":
		return strings.Repeat("b", 40), nil
	case "-c":
		return strings.Repeat("c", 40), nil
	}
	return "", nil
}

func TestProjectAdd(t *testing.T) {
	t.Run("console", caseConsoleProjectAdd)
	t.Run("console-input", caseConsoleProjectInput)
	for _, mode := range []string{"create", "registry-busy", "inspect-error", "dirty", "cas-error", "existing"} {
		t.Run(mode, func(t *testing.T) {
			home := projectHome(t)
			dir := t.TempDir()
			writeTestFile(t, filepath.Join(dir, "go.mod"), "module fixture\n")
			writeTestFile(t, filepath.Join(dir, "user.txt"), "user working contents")
			writeTestFile(t, filepath.Join(dir, ".git", "index"), "user staged contents")
			if mode == "registry-busy" {
				writeTestFile(t, filepath.Join(home, ".theora", "projects.json.lock"), "locked")
			}
			if mode == "existing" {
				configProject(t, dir)
			}
			stub := &projectStub{}
			if mode == "dirty" {
				stub.dirty = " M .gitignore"
			}
			if mode == "cas-error" {
				stub.fail = "update-ref"
			}
			inspectCalls := 0
			inspect := func(_ context.Context, path, branch string) (projectRepository, []error) {
				inspectCalls++
				if path != dir || branch != "main" {
					t.Fatal(path, branch)
				}
				if mode == "inspect-error" {
					return nil, []error{errors.New("invalid primary repository")}
				}
				return stub, nil
			}
			var out bytes.Buffer
			code, err := projectAddWithGit(contractContext(t), arguments{project: dir, branch: "main"}, dir, &out, inspect)
			want := 0
			switch mode {
			case "inspect-error", "dirty":
				want = 2
			case "cas-error", "existing":
				want = 1
			}
			if code != want || (err != nil) != (want != 0) {
				t.Fatal(code, err, out.String())
			}
			if mode == "existing" && inspectCalls != 0 {
				t.Fatal("inspected already configured project")
			}
			if readFileString(t, filepath.Join(dir, "user.txt")) != "user working contents" || readFileString(t, filepath.Join(dir, ".git", "index")) != "user staged contents" {
				t.Fatal("user index/tree changed")
			}
			if want != 0 {
				return
			}
			checkCreatedProject(t, dir, mode, out.String(), stub.calls)
		})
	}
}

func caseConsoleProjectAdd(t *testing.T) {
	for _, mode := range []string{"create", "branch", "registry-busy", "inspect-error", "cas-error", "existing"} {
		t.Run(mode, func(t *testing.T) {
			home := projectHome(t)
			cwd, _, c, h := writeConsole(t)
			dir, branch := t.TempDir(), "main"
			body := consoleRow{"path": dir}
			if mode == "branch" {
				branch = "topic"
				body["branch"] = branch
			}
			writeTestFile(t, filepath.Join(dir, "go.mod"), "module fixture\n")
			if mode == "registry-busy" {
				writeTestFile(t, filepath.Join(home, ".theora", "projects.json.lock"), "locked")
			}
			if mode == "existing" {
				configProject(t, dir)
			}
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
				code, err := projectAddWithGit(ctx, a, gotCwd, io.MultiWriter(out, &captured), func(_ context.Context, path, gotBranch string) (projectRepository, []error) {
					if path != dir || gotBranch != branch {
						t.Fatal(path, gotBranch)
					}
					if mode == "inspect-error" {
						return nil, []error{errors.New("invalid repository"), errors.New("path too long")}
					}
					return stub, nil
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
			want := map[string]int{"create": 200, "branch": 200, "registry-busy": 200, "inspect-error": 400, "cas-error": 500, "existing": 400}[mode]
			if r.Code != want {
				t.Fatal(r.Code, r.Body)
			}
			if want != 200 {
				text := map[string]string{"inspect-error": "invalid repository path too long 프로젝트 검증 실패", "cas-error": "injected Git failure", "existing": "이미 추가된 프로젝트"}[mode]
				if !strings.Contains(result["error"], text) || !strings.Contains(result["error"], strings.ReplaceAll(output, "\n", " ")) {
					t.Fatal("lost add failure output", r.Body)
				}
				return
			}
			checkConsoleProjectAdded(t, dir, branch, mode, result["output"], output)
		})
	}
}

func checkConsoleProjectAdded(t *testing.T, dir, branch, mode, got, output string) {
	if got != output {
		t.Fatal("changed CLI summary", got, output)
	}
	for _, text := range []string{"+ .theora/config/theora.json", "gate: 초안", "git: initialized", "commit: cccccccccccc"} {
		if !strings.Contains(got, text) {
			t.Fatal("missing summary", text, got)
		}
	}
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil || cfg.Project.Path != dir || cfg.Project.Branch != branch {
		t.Fatal(cfg, err)
	}
	_, registry, err := projectRegistryRead()
	if err != nil {
		t.Fatal(err)
	}
	if mode == "registry-busy" {
		if len(registry.Projects) != 0 || !strings.Contains(got, "목록: WARN") {
			t.Fatal(registry, got)
		}
		return
	}
	if len(registry.Projects) != 1 || registry.Projects[0].Path != dir || registry.Projects[0].Branch != branch || !strings.Contains(got, "목록: 기록됨") {
		t.Fatal(registry, got)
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
	for _, body := range []string{`{}`, `{"path":""}`, `{"path":"relative"}`, `{"path":` + string(path) + `,"unknown":1}`, `{"path":` + string(path) + `,"branch":""}`, `{"path":` + string(path) + `,"branch":null}`, `{"path":` + string(path) + `,"branch":1}`} {
		if r := consolePost(h, "/project/add", body); r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
	}
	external := t.TempDir()
	if err := projectRecord(arguments{project: external, branch: "main"}); err != nil {
		t.Fatal(err)
	}
	for _, source := range consoleProjectSources(cwd).Sources {
		if !source.Current {
			if r := consolePost(h, "/project/add?project="+source.ID, `{"path":`+string(path)+`}`); r.Code != 400 {
				t.Fatal("external project write", r.Code, r.Body)
			}
			return
		}
	}
	t.Fatal("missing external test source")
}

func checkCreatedProject(t *testing.T, dir, mode, out string, calls []projectCall) {
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil || cfg.Project.Path != dir || cfg.Project.Branch != "main" {
		t.Fatal(cfg, err)
	}
	if mode == "registry-busy" && !strings.Contains(out, "목록: WARN") {
		t.Fatal(out)
	}
	checkProjectCalls(t, calls)
	if _, err := os.Stat(filepath.Join(dir, "theora.gate.json")); err != nil {
		t.Fatal(err)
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
		if call.args[0] == "update-index" {
			added = true
			if !reflect.DeepEqual(call.args, []string{"update-index", "--add", "--", ".gitignore", "theora.gate.json"}) {
				t.Fatal(call.args)
			}
		}
		if call.args[0] == "update-ref" {
			published = true
			if !reflect.DeepEqual(call.args, []string{"update-ref", "--no-deref", "refs/heads/main", strings.Repeat("c", 40), strings.Repeat("a", 40)}) {
				t.Fatal(call.args)
			}
		}
		if call.args[0] == "reset" && !reflect.DeepEqual(call.args, []string{"reset", "-q", "--", ".gitignore", "theora.gate.json"}) {
			t.Fatal(call.args)
		}
	}
	if !added || !published {
		t.Fatal("initial files were not published", calls)
	}
}
