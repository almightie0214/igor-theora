package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

type reservedSeed struct{ goal, task, title, spec, reason string }

var reservedSeeds = []reservedSeed{
	{DesignGoal, DesignTask, "Design chats", "Reserved for design runs", "closed: reserved for design runs"},
	{RetroGoal, RetroTask, "Retrospectives", "Reserved for retro runs", "closed: reserved for retro runs"},
	{LanesGoal, LanesTask, "Delegate lanes", "Reserved for lane runs", "closed: reserved for lane runs"},
}

// schema.sql alone declares every index, trigger and reserved row; Go installation code only repeats it.
func checkOpenSchemaCanonical(t *testing.T) {
	path := filepath.Join(t.TempDir(), "canonical.sqlite3")
	db, err := sql.Open("sqlite", writerDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	assertCanonicalObjects(t, db)
	assertCanonicalSeeds(t, db)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	assertCanonicalSeeds(t, s.db)
	assertNoEventTriggers(t, s.db)
}

// §16 events insert: no JSON-parsing trigger may run on every event row.
func assertNoEventTriggers(t *testing.T, db *sql.DB) {
	inputCount(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND tbl_name='events'`, 0)
}

func assertCanonicalObjects(t *testing.T, db *sql.DB) {
	for _, object := range [][2]string{
		{"index", "goals_seq"}, {"index", "tasks_seq"},
		{"index", "design_request_id"}, {"index", "design_answer_source"},
		{"index", "design_turns_chat"}, {"index", "design_attachments_turn"},
		{"index", "task_chat_task"}, {"index", "task_chat_question"},
		{"trigger", "design_turn_unread"}, {"trigger", "design_draft_register_once"},
		{"trigger", "task_pause_stop"}, {"trigger", "task_pause_state"}, {"trigger", "task_pause_insert"},
		{"trigger", "task_chat_delete"}, {"trigger", "chat_marks_validate"},
		{"index", "usage_at"}, {"index", "usage_run"}, {"index", "usage_task"}, {"index", "usage_judge_at"},
		{"index", "decisions_task"}, {"index", "human_questions_task"},
		{"index", "task_inputs_answer"}, {"index", "task_inputs_advisor"},
		{"index", "advisor_requests_decision"}, {"index", "advisor_requests_question"},
	} {
		inputCount(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type='`+object[0]+`' AND name='`+object[1]+`'`, 1)
	}
}

func assertCanonicalSeeds(t *testing.T, db *sql.DB) {
	for _, seed := range reservedSeeds {
		assertCanonicalGoal(t, db, seed)
		assertCanonicalTask(t, db, seed)
	}
	var version, goals, tasks int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 1 {
		t.Fatalf("user_version = %d, %v; want 1", version, err)
	}
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM goals WHERE id IN ('theora-designer','theora-retro','theora-lanes')),
	 (SELECT COUNT(*) FROM tasks WHERE goal_id IN ('theora-designer','theora-retro','theora-lanes'))`).Scan(&goals, &tasks); err != nil || goals != 3 || tasks != 3 {
		t.Fatalf("reserved rows = %d/%d, %v; want 3/3", goals, tasks, err)
	}
}

func assertCanonicalGoal(t *testing.T, db *sql.DB, seed reservedSeed) {
	var title, spec string
	if err := db.QueryRow(`SELECT title,spec FROM goals WHERE id=?`, seed.goal).Scan(&title, &spec); err != nil || title != seed.title || spec != seed.spec {
		t.Fatalf("reserved goal %s = %q/%q, %v", seed.goal, title, spec, err)
	}
	for _, column := range []string{"created_at"} {
		var at string
		if err := db.QueryRow(`SELECT `+column+` FROM goals WHERE id=?`, seed.goal).Scan(&at); err != nil {
			t.Fatal(err)
		}
		assertCanonicalTime(t, seed.goal, at)
	}
}

func assertCanonicalTask(t *testing.T, db *sql.DB, seed reservedSeed) {
	var title, spec, status, reason string
	if err := db.QueryRow(`SELECT title,spec,status,COALESCE(blocked_reason,'') FROM tasks WHERE goal_id=? AND id=?`, seed.goal, seed.task).
		Scan(&title, &spec, &status, &reason); err != nil || title != seed.title || spec != seed.spec || status != "blocked" || reason != seed.reason {
		t.Fatalf("reserved task %s/%s = %q/%q %q %q, %v", seed.goal, seed.task, title, spec, status, reason, err)
	}
	for _, column := range []string{"created_at", "updated_at"} {
		var at string
		if err := db.QueryRow(`SELECT `+column+` FROM tasks WHERE goal_id=? AND id=?`, seed.goal, seed.task).Scan(&at); err != nil {
			t.Fatal(err)
		}
		assertCanonicalTime(t, seed.goal, at)
	}
}

func assertCanonicalTime(t *testing.T, goal, at string) {
	parsed, err := time.Parse(time.RFC3339, at)
	if err != nil || timestamp(parsed) != at {
		t.Fatalf("reserved %s time %q: %v", goal, at, err)
	}
}
