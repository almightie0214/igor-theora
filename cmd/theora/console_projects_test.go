package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleProjectSources(t *testing.T) {
	t.Run("identity", checkConsoleSourceIdentity)
	t.Run("partial", checkConsoleSourceFailures)
	t.Run("registry_error", func(t *testing.T) {
		home := projectHome(t)
		project := consoleSourceFixture(t, filepath.Join(t.TempDir(), "current"), "current")
		p := consoleProjectSources(project)
		if len(p.Sources) != 1 || !p.Sources[0].Current || p.Sources[0].Error != "" || p.Error != "" {
			t.Fatalf("unregistered current project: %+v", p)
		}
		writeConsoleSourceRegistry(t, home, nil)
		if err := os.WriteFile(filepath.Join(home, ".theora", "projects.json"), []byte("invalid JSON"), 0600); err != nil {
			t.Fatal(err)
		}
		p = consoleProjectSources(project)
		if p.Error == "" || len(p.Sources) != 1 || p.Sources[0].Error != "" {
			t.Fatalf("registry failure hid current source: %+v", p)
		}
		readConsoleSourceTask(t, p, "", "current")
	})
}

func checkConsoleSourceIdentity(t *testing.T) {
	home, root := projectHome(t), t.TempDir()
	current := consoleSourceFixture(t, filepath.Join(root, "one", "app"), "current")
	external := consoleSourceFixture(t, filepath.Join(root, "two", "app"), "external")
	entries := []projectEntry{
		{Path: external, Branch: "external-main"},
		{Path: current, Branch: "current-main"},
		{Path: current + string(filepath.Separator) + "."},
		{Path: external + string(filepath.Separator)},
	}
	writeConsoleSourceRegistry(t, home, entries)
	p := consoleProjectSources(current)
	if p.Error != "" || len(p.Sources) != 2 {
		t.Fatalf("deduplication: %+v", p)
	}
	a, b := p.Sources[0], p.Sources[1]
	if !a.Current || b.Current || a.Name != b.Name || a.ID == b.ID || a.ID == "" || b.ID == "" {
		t.Fatalf("source identity: %+v", p)
	}
	if a.Error != "" || b.Error != "" || a.Branch != "current-main" || b.Branch != "external-main" {
		t.Fatalf("source metadata: %+v", p)
	}
	readConsoleSourceTask(t, p, "", "current")
	readConsoleSourceTask(t, p, a.ID, "current")
	readConsoleSourceTask(t, p, b.ID, "external")
	checkConsoleSourceAccess(t, p, external)
	checkConsoleSourceIDs(t, home, a, b)
}

func checkConsoleSourceAccess(t *testing.T, p consoleProjects, external string) {
	for _, id := range []string{external, filepath.Join(t.TempDir(), "unregistered"), strings.Repeat("f", 64), "../app"} {
		if s, err := p.open(id); !errors.Is(err, errConsoleProjectUnknown) {
			if s != nil {
				s.Close()
			}
			t.Fatalf("unregistered source %q error=%v", id, err)
		}
	}
}

func checkConsoleSourceIDs(t *testing.T, home string, a, b consoleProjectSource) {
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: a.Path, Branch: "changed"}, {Path: b.Path}})
	next := consoleProjectSources(a.Path)
	if len(next.Sources) != 2 || next.Sources[0].ID != a.ID || next.Sources[1].ID != b.ID {
		t.Fatalf("IDs changed with registry order/metadata: %+v", next)
	}
	// The same project has the same ID when a different console starts.
	next = consoleProjectSources(b.Path)
	if len(next.Sources) != 2 || next.Sources[0].ID != b.ID || next.Sources[1].ID != a.ID {
		t.Fatalf("IDs depend on console startup source: %+v", next)
	}
}

func checkConsoleSourceFailures(t *testing.T) {
	home, root := projectHome(t), t.TempDir()
	current := consoleSourceFixture(t, filepath.Join(root, "current"), "current")
	good := consoleSourceFixture(t, filepath.Join(root, "good"), "good")
	missingDB := filepath.Join(root, "missing-db")
	if err := os.Mkdir(missingDB, 0700); err != nil {
		t.Fatal(err)
	}
	badSchema := filepath.Join(root, "schema")
	path := filepath.Join(badSchema, ".theora", "data", "core.sqlite3")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE unrelated(id INTEGER)"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	badFile := filepath.Join(root, "file")
	if err := os.WriteFile(badFile, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	entries := []projectEntry{{Path: good}, {Path: missingDB}, {Path: badSchema}, {Path: filepath.Join(root, "absent")}, {Path: "relative"}, {Path: ""}, {Path: badFile}}
	writeConsoleSourceRegistry(t, home, entries)
	p := consoleProjectSources(current)
	if p.Error != "" || len(p.Sources) != len(entries)+1 {
		t.Fatalf("failed sources omitted: %+v", p)
	}
	readConsoleSourceTask(t, p, p.Sources[0].ID, "current")
	readConsoleSourceTask(t, p, p.Sources[1].ID, "good")
	for _, source := range p.Sources[2:] {
		if source.Error == "" {
			t.Fatalf("failed source not marked unavailable: %+v", source)
		}
		if s, err := p.open(source.ID); err == nil {
			s.Close()
			t.Fatalf("failed source opened: %+v", source)
		}
	}
	if files, err := os.ReadDir(missingDB); err != nil || len(files) != 0 {
		t.Fatalf("missing database created files: %v error=%v", files, err)
	}
}

func consoleSourceFixture(t *testing.T, project, title string) string {
	path := filepath.Join(project, ".theora", "data", "core.sqlite3")
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	err = s.AddGoal(context.Background(), graph.Goal{ID: "g", Title: title}, []graph.Task{{GoalID: "g", ID: "t", Title: title, Status: graph.ReadyStatus}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return project
}

func writeConsoleSourceRegistry(t *testing.T, home string, entries []projectEntry) {
	path := filepath.Join(home, ".theora", "projects.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(projectRegistry{Projects: entries})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func readConsoleSourceTask(t *testing.T, sources consoleProjects, id, title string) {
	s, err := sources.open(id)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	task, err := s.Task(context.Background(), graph.TaskRef{GoalID: "g", ID: "t"})
	if err != nil || task.Title != title {
		t.Fatalf("source %q task=%+v error=%v", id, task, err)
	}
	if err := s.AddGoal(context.Background(), graph.Goal{ID: "forbidden", Title: "write"}, nil, nil); err == nil {
		t.Fatal("source connection allowed writing")
	}
}
