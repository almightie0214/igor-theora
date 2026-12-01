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
	{LanesGoal, LanesTask, "Delegate lanes", "Reserved for lane runs", "closed: reserved for lane runs"},
	{WikiGoal, WikiTask, "Project wiki", "Reserved for wiki runs", "closed: reserved for wiki runs"},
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

func checkPublicationColumns(t *testing.T) {
	s := newStore(t)
	addTasks(t, s)
	var request, failures, closed, noted int
	var card string
	if err := s.db.QueryRow(`SELECT wiki_request,wiki_failures,issue_card,issue_closed FROM goals WHERE id='G-1'`).Scan(&request, &failures, &card, &closed); err != nil || request != 0 || failures != 0 || card != "" || closed != 0 {
		t.Fatalf("publication defaults: %d %d %q %d %v", request, failures, card, closed, err)
	}
	if err := s.db.QueryRow(`SELECT issue_noted FROM tasks WHERE goal_id='G-1' AND id='T-1'`).Scan(&noted); err != nil || noted != 0 {
		t.Fatalf("task issue default: %d %v", noted, err)
	}
	for _, tc := range []struct {
		query string
		valid bool
	}{
		{"UPDATE goals SET issue_closed=-1 WHERE id='G-1'", true},
		{"UPDATE goals SET issue_closed=1 WHERE id='G-1'", true},
		{"UPDATE goals SET issue_closed=0 WHERE id='G-1'", true},
		{"UPDATE goals SET issue_closed=-2 WHERE id='G-1'", false},
		{"UPDATE goals SET issue_closed=2 WHERE id='G-1'", false},
		{"UPDATE goals SET issue_closed=NULL WHERE id='G-1'", false},
		{"UPDATE goals SET wiki_request=NULL WHERE id='G-1'", false},
		{"UPDATE goals SET wiki_failures=NULL WHERE id='G-1'", false},
		{"UPDATE goals SET issue_card=NULL WHERE id='G-1'", false},
		{"UPDATE tasks SET issue_noted=1 WHERE goal_id='G-1'", true},
		{"UPDATE tasks SET issue_noted=0 WHERE goal_id='G-1'", true},
		{"UPDATE tasks SET issue_noted=-1 WHERE goal_id='G-1'", false},
		{"UPDATE tasks SET issue_noted=2 WHERE goal_id='G-1'", false},
		{"UPDATE tasks SET issue_noted=NULL WHERE goal_id='G-1'", false},
	} {
		if _, err := s.db.Exec(tc.query); (err == nil) != tc.valid {
			t.Errorf("%s: %v; valid=%t", tc.query, err, tc.valid)
		}
	}
}

// §16 events insert: no JSON-parsing trigger may run on every event row.
func assertNoEventTriggers(t *testing.T, db *sql.DB) {
	inputCount(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND tbl_name='events'`, 0)
}

func assertCanonicalObjects(t *testing.T, db *sql.DB) {
	for _, object := range [][2]string{
		{"index", "goals_seq"}, {"index", "tasks_seq"}, {"index", "tasks_goal_review"},
		{"index", "design_request_id"}, {"index", "design_answer_source"},
		{"index", "design_turns_chat"}, {"index", "design_attachments_turn"},
		{"index", "goal_room"}, {"index", "task_chat_question"},
		{"trigger", "design_turn_unread"}, {"trigger", "design_draft_register_once"},
		{"trigger", "task_pause_stop"}, {"trigger", "task_pause_state"}, {"trigger", "task_pause_insert"},
		{"trigger", "goal_room_delete"}, {"trigger", "chat_marks_validate"},
		{"index", "usage_at"}, {"index", "usage_run"}, {"index", "usage_task"}, {"index", "usage_judge_at"},
		{"index", "decisions_task"}, {"index", "human_questions_task"},
		{"index", "task_inputs_answer"}, {"index", "task_inputs_advisor"},
		{"index", "advisor_requests_decision"}, {"index", "advisor_requests_question"},
		{"index", "events_failure_choices"},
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
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != schemaVersion {
		t.Fatalf("user_version = %d, %v; want %d", version, err, schemaVersion)
	}
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM goals WHERE seq < 0),
	 (SELECT COUNT(*) FROM tasks WHERE seq < 0)`).Scan(&goals, &tasks); err != nil || goals != 3 || tasks != 3 {
		t.Fatalf("reserved rows = %d/%d, %v; want 3/3", goals, tasks, err)
	}
}

func checkRemovedSchemaArtifacts(t *testing.T) {
	s := newStore(t)
	for _, table := range []struct{ name, columns string }{
		{"goals", "'compare'"}, {"tasks", "'compare'"}, {"usage", "'cache_kept'"},
		{"design_chats", "'mode','folders','checkpoint_tainted'"},
	} {
		inputCount(t, s.db, `SELECT COUNT(*) FROM pragma_table_info('`+table.name+`') WHERE name IN (`+table.columns+`)`, 0)
	}
	inputCount(t, s.db, `SELECT COUNT(*) FROM sqlite_master WHERE name IN ('landing_check_cancels','events_check_requests','events_check_results')`, 0)
	ref := addTasks(t, s)
	for _, stage := range []string{"curate", "retro", "check", "grade"} {
		if _, err := s.StartRun(t.Context(), Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: stage, StartedAt: designAt()}); err == nil {
			t.Fatalf("removed stage %q accepted", stage)
		}
	}
	run, err := s.StartRun(t.Context(), Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "implement", StartedAt: designAt()})
	designError(t, err, nil)
	if _, err := s.db.Exec(`INSERT INTO usage(at,kind,run_id,owner_run,goal_id,task_id,stage) VALUES(?,'refresh',?,?,?,?,'implement')`, timestamp(designAt()), run, run, ref.GoalID, ref.ID); err == nil {
		t.Fatal("removed refresh usage accepted")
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
