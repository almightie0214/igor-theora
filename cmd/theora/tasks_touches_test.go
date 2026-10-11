package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestGoalAddSuggestsTouchesFromSpec(t *testing.T) {
	t.Parallel()
	dir := gitProject(t)
	s, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	files := []string{"p/z.go", "p/y.go", "p/x.go", "p/w.go", "p/u.go", "p/t.go", "p/s.go", "p/r.go", "p/q.go", "p/o.go", "p/n.go"}
	for _, name := range files {
		writeTestFile(t, filepath.Join(dir, filepath.FromSlash(name)), "package p\n")
	}
	gitTest(t, dir, "add", "p")
	gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "Add paths")
	writeTestFile(t, filepath.Join(dir, "untracked.go"), "package p\n")
	for _, tc := range []struct{ name, taskSpec, goalSpec, want string }{
		{"ordered", "`p/z.go` untracked.go p/missing.go", "p/ p/y.go", "후보: p/z.go, p/, p/y.go"},
		{"ten", strings.Join(files, " "), "p/", "후보: " + strings.Join(files[:10], ", ")},
		{"none", "missing.go untracked.go p", "no paths", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(map[string]any{"id": "new", "title": "Goal", "spec": tc.goalSpec, "tasks": []map[string]any{{"id": "t", "title": "Task", "spec": tc.taskSpec}}})
			if err != nil {
				t.Fatal(err)
			}
			specFile := filepath.Join(t.TempDir(), "goal.json")
			writeTestFile(t, specFile, string(data))
			// The input file and caller are outside the project; only project HEAD counts.
			code, out, stderr := invoke(t, t.TempDir(), "--project", dir, "goal", "add", specFile)
			if code != 2 || out != "" || !strings.Contains(stderr, "touches_required at $.tasks[0].touches") {
				t.Fatalf("refusal: %d %q %s", code, out, stderr)
			}
			var log struct {
				Error string `json:"error"`
			}
			if err := json.Unmarshal([]byte(strings.TrimSpace(stderr)), &log); err != nil {
				t.Fatal(err)
			}
			_, candidates, ok := strings.Cut(log.Error, "후보: ")
			if tc.want == "" {
				if ok {
					t.Fatal(stderr)
				}
			} else if "후보: "+strings.TrimSpace(candidates) != tc.want {
				t.Fatal(stderr)
			}
			if goals, err := s.Goals(context.Background()); err != nil || len(goals) != 0 {
				t.Fatalf("registered: %+v %v", goals, err)
			}
		})
	}
}

func TestConsoleGoalAddSuggestsTouches(t *testing.T) {
	t.Parallel()
	dir := gitProject(t)
	s, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	writeTestFile(t, filepath.Join(dir, "docs", "spec.md"), "text\n")
	gitTest(t, dir, "add", "docs/spec.md")
	gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "Doc path")
	c := newConsoleControl(context.Background(), dir, "", newConsoleSignals())
	data := []byte(`{"id":"new","title":"Goal","spec":"docs/","tasks":[{"id":"t","title":"Task","spec":"docs/spec.md"}]}`)
	_, code, err := c.goal(context.Background(), data, s)
	if code != 400 || err == nil || !strings.Contains(err.Error(), "후보: docs/spec.md, docs/") {
		t.Fatal(code, err)
	}
	if goals, err := s.Goals(context.Background()); err != nil || len(goals) != 0 {
		t.Fatalf("registered: %+v %v", goals, err)
	}
}
