package main

import (
	"bytes"
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/config"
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
