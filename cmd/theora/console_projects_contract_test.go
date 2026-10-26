package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeConsoleSourceRegistry(t *testing.T, home string, entries []projectEntry) {
	path := filepath.Join(home, ".theora", "projects.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	for i := range entries {
		if entries[i].Name == "" {
			entries[i].Name = filepath.Base(entries[i].Path)
		}
	}
	data, err := json.Marshal(projectRegistry{Projects: entries})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

type consoleBranchRepo struct {
	projectStub
	listError bool
}

func (r *consoleBranchRepo) LocalIndex(ctx context.Context, index string, args ...string) (string, error) {
	if len(args) > 0 && args[0] == "for-each-ref" {
		if r.listError {
			return "", errors.New("cannot list branches")
		}
		return "topic\ndevelop\n", nil
	}
	return r.projectStub.LocalIndex(ctx, index, args...)
}

func caseConsoleProjectBranches(t *testing.T) {
	testHome(t)
	projectHome(t)
	_, _, _, h := writeConsole(t)
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/develop\n")
	stub := &consoleBranchRepo{}
	previous := consoleProjectInspect
	t.Cleanup(func() { consoleProjectInspect = previous })
	consoleProjectInspect = func(context.Context, string) (projectRepository, string, []error) {
		return stub, "develop", nil
	}
	before := projectTree(t, dir)
	response := consoleGetRequest(h, "/api/project/inspect?path="+urlQuery(dir))
	var view struct {
		Head, Branch string
		Branches     []string
		Failures     []string
	}
	if err := json.Unmarshal(response.Body.Bytes(), &view); err != nil || response.Code != 200 {
		t.Fatal(response.Code, response.Body, err)
	}
	if view.Head != "develop" || view.Branch != "develop" || !reflect.DeepEqual(view.Branches, []string{"develop", "topic"}) || len(view.Failures) != 0 {
		t.Fatal(view)
	}
	if !reflect.DeepEqual(projectTree(t, dir), before) {
		t.Fatal("branch inspection wrote files")
	}
	for _, call := range stub.calls {
		if call.args[0] == "fetch" || call.args[0] == "switch" {
			t.Fatal("branch inspection changed repository", call)
		}
	}
	stub.listError = true
	response = consoleGetRequest(h, "/api/project/inspect?path="+urlQuery(dir))
	if response.Code != 200 || !strings.Contains(response.Body.String(), "cannot list branches") || !strings.Contains(response.Body.String(), `"state":"invalid"`) {
		t.Fatal(response.Code, response.Body)
	}
	t.Run("branch-write", caseConsoleBranchWrite)
}

func caseConsoleBranchWrite(t *testing.T) {
	_, _, c, h := writeConsole(t)
	dir := t.TempDir()
	for _, fresh := range []bool{false, true} {
		c.projectAdd = func(_ context.Context, a arguments, _ string, _ io.Writer) (int, error) {
			if a.branch != "topic" || a.newBranch != fresh {
				t.Fatal(a.branch, a.newBranch, fresh)
			}
			return 0, nil
		}
		body := string(mustJSON(t, consoleRow{"path": dir, "branch": "topic", "new_branch": fresh}))
		if response := consolePost(h, "/project/add", body); response.Code != 200 {
			t.Fatal(response.Code, response.Body)
		}
	}
}
