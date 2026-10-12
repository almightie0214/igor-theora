package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func oldDesignDatabase(t *testing.T) string {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	old := strings.Replace(schema, "  design_published TEXT NOT NULL DEFAULT '',\n", "", 1)
	if _, err := db.Exec(old); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"done", "closed", "open", "mixed"} {
		if _, err := db.Exec(`INSERT INTO goals(id,title,spec,design,created_at) VALUES(?,?,?,?,?)`, id, id, id, "Design "+id, "2020-01-01"); err != nil {
			t.Fatal(err)
		}
		status, reason := "done", ""
		if id == "closed" {
			status, reason = "blocked", "closed: stopped"
		}
		if id == "open" {
			status = "ready"
		}
		if _, err := db.Exec(`INSERT INTO tasks(goal_id,id,title,spec,status,blocked_reason,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`, id, "t1", id, id, status, reason, "2020-01-01", "2020-01-01"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO tasks(goal_id,id,title,spec,status,created_at,updated_at) VALUES('mixed','t2','t2','t2','pending','2020-01-01','2020-01-01')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestGoalDesignPublishedColumnBackfill(t *testing.T) {
	t.Parallel()
	path := oldDesignDatabase(t)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, id := range []string{"done", "closed", "open", "mixed"} {
		goal, err := s.Goal(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		want := ""
		if id == "done" || id == "closed" {
			want = DesignHash(goal.Design)
		}
		if goal.DesignPublished != want {
			t.Fatal(goal, want)
		}
	}
	// Opening again must not fill pending Goals as if they were old completed ones.
	if err := s.SetGoalDesignPublished(t.Context(), "open", "Design open", "written"); err != nil {
		t.Fatal(err)
	}
	next, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	goal, err := next.Goal(t.Context(), "open")
	if err != nil || goal.DesignPublished != "written" {
		t.Fatal(goal, err)
	}
}
