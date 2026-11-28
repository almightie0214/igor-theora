package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

const v3SchemaSQL = `
CREATE TABLE IF NOT EXISTS goals (
  id TEXT PRIMARY KEY, title TEXT NOT NULL, spec TEXT NOT NULL,
  summary TEXT NOT NULL DEFAULT '',
  defect_of TEXT NOT NULL DEFAULT '',
  related_goals TEXT NOT NULL DEFAULT '[]',
  stopped INTEGER NOT NULL DEFAULT 0,
  priority INTEGER NOT NULL DEFAULT 0 CHECK (priority >= 0),
  first_request_order INTEGER NOT NULL DEFAULT 0 CHECK (first_request_order >= 0),
  design TEXT NOT NULL DEFAULT '',
  issue INTEGER NOT NULL DEFAULT 0,
  seq INTEGER,
  created_at TEXT NOT NULL,
  wiki_request INTEGER NOT NULL DEFAULT 0,
  wiki_failures INTEGER NOT NULL DEFAULT 0,
  issue_card TEXT NOT NULL DEFAULT '',
  issue_closed INTEGER NOT NULL DEFAULT 0 CHECK (issue_closed IN (-1,0,1)));
CREATE TABLE IF NOT EXISTS tasks (
  goal_id TEXT NOT NULL REFERENCES goals(id), id TEXT NOT NULL,
  title TEXT NOT NULL, spec TEXT NOT NULL,
  touches TEXT NOT NULL DEFAULT '[]',
  allowed TEXT NOT NULL DEFAULT '[]',
  checks TEXT NOT NULL DEFAULT '[]',
  brief TEXT NOT NULL DEFAULT '',
  compare TEXT NOT NULL DEFAULT '',
  reverts TEXT NOT NULL DEFAULT '',
  execution_selected INTEGER NOT NULL DEFAULT 0 CHECK (execution_selected IN (0,1)),
  command_generation INTEGER NOT NULL DEFAULT 0 CHECK (command_generation >= 0),
  status TEXT NOT NULL CHECK (status IN ('pending','ready','running','done','blocked','paused')),
  attempt INTEGER NOT NULL DEFAULT 0,
  pause_reason TEXT NOT NULL DEFAULT '' CHECK (pause_reason IN ('','user_stop','answer_wait')),
  blocked_reason TEXT, merged_commit TEXT,
  seq INTEGER,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  issue_noted INTEGER NOT NULL DEFAULT 0 CHECK (issue_noted IN (0,1)),
  PRIMARY KEY (goal_id, id));
CREATE TABLE IF NOT EXISTS task_claims (
  goal_id TEXT NOT NULL, task_id TEXT NOT NULL, path TEXT NOT NULL,
  restart_attempt INTEGER NOT NULL DEFAULT 0,
  at TEXT NOT NULL,
  PRIMARY KEY (goal_id, task_id, path),
  FOREIGN KEY (goal_id, task_id) REFERENCES tasks(goal_id, id));
CREATE TABLE IF NOT EXISTS task_edges (
  goal_id TEXT NOT NULL, from_goal TEXT NOT NULL, from_task TEXT NOT NULL, to_task TEXT NOT NULL,
  PRIMARY KEY (goal_id, from_goal, from_task, to_task),
  FOREIGN KEY (from_goal, from_task) REFERENCES tasks(goal_id, id),
  FOREIGN KEY (goal_id, to_task) REFERENCES tasks(goal_id, id));
CREATE TABLE IF NOT EXISTS runs (
  id INTEGER PRIMARY KEY AUTOINCREMENT, goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
  attempt INTEGER NOT NULL, round INTEGER NOT NULL,
  stage TEXT NOT NULL CHECK (stage IN ('prepare','implement','capture','gate','review','merge','curate','goal_review','design','retro','design_review','check','wiki','grade','advisor')),
  status TEXT NOT NULL CHECK (status IN ('running','succeeded','failed','interrupted')),
  failure TEXT, started_at TEXT NOT NULL, finished_at TEXT,
  worktree TEXT, base_commit TEXT, candidate_commit TEXT, merged_commit TEXT,
  result TEXT,
  progress TEXT,
  model TEXT NOT NULL DEFAULT '',
  parent_run INTEGER,
  FOREIGN KEY (goal_id, task_id) REFERENCES tasks(goal_id, id));
CREATE TABLE IF NOT EXISTS events (
  seq INTEGER PRIMARY KEY AUTOINCREMENT, run_id INTEGER NOT NULL REFERENCES runs(id),
  at TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('model_request','model_response','tool_call','tool_result','note')),
  payload TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS usage (
  id INTEGER PRIMARY KEY,
  at TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('response','tried','refresh','judge')),
  run_id INTEGER REFERENCES runs(id),
  owner_run INTEGER REFERENCES runs(id),
  goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
  stage TEXT NOT NULL,
  provider TEXT, account TEXT, model TEXT, effort TEXT, tier TEXT, status TEXT,
  input INTEGER, cached_input INTEGER, output INTEGER,
  cache_write_5m INTEGER, cache_write_1h INTEGER,
  cache_result TEXT,
  cache_kept INTEGER NOT NULL DEFAULT 0 CHECK (cache_kept IN (0,1)),
  prev_input INTEGER,
  estimated_usd REAL CHECK (estimated_usd >= 0),
  CHECK ((run_id IS NULL) = (owner_run IS NULL)),
  CHECK (kind = 'judge' OR run_id IS NOT NULL));
CREATE TABLE IF NOT EXISTS decisions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  run_id INTEGER NOT NULL REFERENCES runs(id),
  goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
  call_id TEXT NOT NULL, situation TEXT NOT NULL, choice TEXT NOT NULL, reason TEXT NOT NULL,
  paths TEXT NOT NULL DEFAULT '[]',
  source_decision INTEGER REFERENCES decisions(id),
  source_input INTEGER REFERENCES task_inputs(id),
  at TEXT NOT NULL,
  UNIQUE (run_id, call_id),
  FOREIGN KEY (goal_id, task_id) REFERENCES tasks(goal_id, id));
CREATE TABLE IF NOT EXISTS advisor_questions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  run_id INTEGER NOT NULL REFERENCES runs(id),
  call_id TEXT NOT NULL, question TEXT NOT NULL, context TEXT NOT NULL DEFAULT '',
  source_decision INTEGER REFERENCES decisions(id),
  at TEXT NOT NULL,
  UNIQUE (run_id, call_id));
CREATE TABLE IF NOT EXISTS advisor_requests (
  run_id INTEGER PRIMARY KEY REFERENCES runs(id),
  decision_id INTEGER REFERENCES decisions(id),
  question_id INTEGER REFERENCES advisor_questions(id),
  advice_run INTEGER REFERENCES runs(id),
  CHECK ((decision_id IS NOT NULL) + (question_id IS NOT NULL) + (advice_run IS NOT NULL) = 1));
CREATE TABLE IF NOT EXISTS human_questions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  advisor_run INTEGER NOT NULL UNIQUE REFERENCES runs(id),
  goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
  summary TEXT NOT NULL, instruction TEXT NOT NULL, reason TEXT NOT NULL,
  category TEXT NOT NULL DEFAULT '',
  at TEXT NOT NULL,
  FOREIGN KEY (goal_id, task_id) REFERENCES tasks(goal_id, id));
CREATE TABLE IF NOT EXISTS task_inputs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('tell','advisor_answer','redirect','human_answer')),
  body TEXT NOT NULL, created_at TEXT NOT NULL,
  source_turn INTEGER,
  source_decision INTEGER REFERENCES decisions(id),
  source_question INTEGER REFERENCES human_questions(id),
  source_run INTEGER REFERENCES runs(id),
  delivered_run INTEGER REFERENCES runs(id),
  FOREIGN KEY (goal_id, task_id) REFERENCES tasks(goal_id, id));
CREATE TABLE IF NOT EXISTS answer_waits (
  question_id INTEGER PRIMARY KEY REFERENCES human_questions(id),
  run_id INTEGER NOT NULL REFERENCES runs(id),
  started_at TEXT NOT NULL, deadline TEXT NOT NULL CHECK (deadline > started_at),
  ended_at TEXT);
CREATE TABLE IF NOT EXISTS attempt_advice (
  run_id INTEGER PRIMARY KEY REFERENCES runs(id),
  definition_hash TEXT NOT NULL,
  command_generation INTEGER NOT NULL CHECK (command_generation >= 0),
  at TEXT NOT NULL,
  applied_decision INTEGER REFERENCES decisions(id) DEFERRABLE INITIALLY DEFERRED,
  applied_verdict TEXT CHECK (applied_verdict IN ('continue','split')),
  applied_at TEXT,
  CHECK ((applied_verdict IS NULL) = (applied_at IS NULL) AND (applied_decision IS NULL) = (applied_verdict IS NOT 'split')));
CREATE TABLE IF NOT EXISTS quotas (
  provider TEXT PRIMARY KEY, observed_at TEXT,
  plan TEXT NOT NULL DEFAULT '', credits TEXT NOT NULL DEFAULT '',
  windows TEXT NOT NULL DEFAULT '[]', error TEXT NOT NULL DEFAULT '', error_at TEXT,
  credit_state TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS quota_observations (
  seq INTEGER PRIMARY KEY AUTOINCREMENT, account_key TEXT NOT NULL, at TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('merge','replace','error')),
  windows TEXT NOT NULL DEFAULT '[]', plan TEXT NOT NULL DEFAULT '',
  credits TEXT NOT NULL DEFAULT '', credit_state TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS chat_marks (
  key TEXT PRIMARY KEY, goal_id TEXT, task_id TEXT, at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS run_control (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  auto_start INTEGER NOT NULL DEFAULT 0 CHECK (auto_start IN (0,1)),
  command_generation INTEGER NOT NULL DEFAULT 0 CHECK (command_generation >= 0));
INSERT OR IGNORE INTO run_control(id) VALUES(1);
CREATE TABLE IF NOT EXISTS landing_check_cancels (
  request_seq INTEGER PRIMARY KEY REFERENCES events(seq),
  goal_id TEXT NOT NULL REFERENCES goals(id),
  at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS design_chats (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  model TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL,
  draft TEXT NOT NULL DEFAULT '',
  draft_revision INTEGER NOT NULL DEFAULT 0,
  goal_id TEXT,
  registered_at TEXT,
  registering_revision INTEGER,
  last_design_turn_id INTEGER,
  queue_paused INTEGER NOT NULL DEFAULT 0,
  registering_turn_id INTEGER,
  mode TEXT NOT NULL DEFAULT 'sandbox',
  folders TEXT NOT NULL DEFAULT '[]',
  checkpoint TEXT NOT NULL DEFAULT '',
  checkpoint_tainted INTEGER NOT NULL DEFAULT 0,
  context_version INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS design_drafts (
  chat_id INTEGER NOT NULL,
  id TEXT NOT NULL,
  title TEXT NOT NULL,
  revision INTEGER NOT NULL,
  body TEXT NOT NULL,
  goal_id TEXT,
  registered_at TEXT,
  registered_run INTEGER,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (chat_id, id));
CREATE TABLE IF NOT EXISTS design_turns (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  chat_id INTEGER NOT NULL REFERENCES design_chats(id),
  kind TEXT NOT NULL DEFAULT '',
  delivery TEXT NOT NULL DEFAULT 'ready',
  request_id TEXT NOT NULL DEFAULT '',
  request_hash TEXT NOT NULL DEFAULT '',
  accepts_choices INTEGER NOT NULL DEFAULT 0,
  edit_version INTEGER NOT NULL DEFAULT 0,
  previous_turn_id INTEGER,
  source_turn_id INTEGER,
  task_question_seq INTEGER REFERENCES human_questions(id),
  decision TEXT,
  answers TEXT,
  choice_closed_at TEXT,
  text TEXT NOT NULL,
  created_at TEXT NOT NULL,
  run_id INTEGER,
  answer TEXT,
  notice TEXT NOT NULL DEFAULT '',
  answered_at TEXT,
  model TEXT NOT NULL DEFAULT '',
  answered_model TEXT NOT NULL DEFAULT '',
  context_used INTEGER NOT NULL DEFAULT 0,
  context_window INTEGER NOT NULL DEFAULT 0,
  compacted_at TEXT,
  error TEXT NOT NULL DEFAULT '',
  unread INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS design_attachments (
  id INTEGER PRIMARY KEY,
  turn_id INTEGER NOT NULL REFERENCES design_turns(id),
  name TEXT NOT NULL,
  mime TEXT NOT NULL,
  size INTEGER NOT NULL,
  data BLOB NOT NULL);
CREATE UNIQUE INDEX IF NOT EXISTS goals_seq ON goals(seq);
CREATE UNIQUE INDEX IF NOT EXISTS tasks_seq ON tasks(seq);
INSERT OR IGNORE INTO goals(id,title,spec,seq,created_at)
 SELECT 'theora-designer','Design chats','Reserved for design runs',1,'2026-01-01T00:00:00Z';
INSERT OR IGNORE INTO tasks(goal_id,id,title,spec,status,blocked_reason,seq,created_at,updated_at)
 SELECT 'theora-designer','designer','Design chats','Reserved for design runs','blocked','closed: reserved for design runs',1,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z';
INSERT OR IGNORE INTO goals(id,title,spec,seq,created_at)
 SELECT 'theora-retro','Retrospectives','Reserved for retro runs',2,'2026-01-01T00:00:00Z';
INSERT OR IGNORE INTO tasks(goal_id,id,title,spec,status,blocked_reason,seq,created_at,updated_at)
 SELECT 'theora-retro','retro','Retrospectives','Reserved for retro runs','blocked','closed: reserved for retro runs',2,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z';
INSERT OR IGNORE INTO goals(id,title,spec,seq,created_at)
 SELECT 'theora-lanes','Delegate lanes','Reserved for lane runs',3,'2026-01-01T00:00:00Z';
INSERT OR IGNORE INTO tasks(goal_id,id,title,spec,status,blocked_reason,seq,created_at,updated_at)
 SELECT 'theora-lanes','lanes','Delegate lanes','Reserved for lane runs','blocked','closed: reserved for lane runs',3,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z';
PRAGMA user_version = 3;
`

type v3Fixture struct {
	projectDir string
	homeDir    string
	projectKey string
	baseCommit string
	wikiCommit string
	repo       *gitops.Repo
}

func setupV3Fixture(t *testing.T) v3Fixture {
	t.Helper()
	ctx := context.Background()
	projectDir := t.TempDir()
	homeDir := t.TempDir()

	repo, baseCommit, wikiCommit := initV3GitRepo(t, ctx, projectDir)
	phys, err := gitops.PhysicalPath(projectDir)
	if err != nil {
		t.Fatal(err)
	}
	projectKey := fmt.Sprintf("project:%x", sha256.Sum256([]byte(strings.ToLower(phys))))

	f := v3Fixture{
		projectDir: projectDir,
		homeDir:    homeDir,
		projectKey: projectKey,
		baseCommit: baseCommit,
		wikiCommit: wikiCommit,
		repo:       repo,
	}
	seedV3Database(t, f)
	seedV3HomeDatabase(t, f.homeDir)
	seedV3DiskAssets(t, f)
	return f
}

func seedV3HomeDatabase(t *testing.T, homeDir string) {
	t.Helper()
	dbPath := filepath.Join(homeDir, "data", "core.sqlite3")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", sqliteDSN(dbPath, "journal_mode(WAL)", "foreign_keys(ON)", "busy_timeout(5000)"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(v3SchemaSQL); err != nil {
		t.Fatalf("apply v3 home schema: %v", err)
	}
	stmts := []string{
		`INSERT INTO quotas(provider,observed_at,plan,credits,windows,error,error_at,credit_state) VALUES
		 ('codex','2026-01-02T01:00:00Z','pro','42','[{"label":"5h","used_percent":35,"resets_at":"2026-01-02T06:00:00Z"}]','',NULL,'usable'),
		 ('agy',NULL,'','','[]','rate limited','2026-01-02T01:05:00Z','empty')`,
		`INSERT INTO quota_observations(seq,account_key,at,kind,windows,plan,credits,credit_state,error) VALUES
		 (10,'codex','2026-01-02T01:00:00Z','replace','[{"label":"5h","used_percent":35,"resets_at":"2026-01-02T06:00:00Z"}]','pro','42','usable',''),
		 (11,'agy','2026-01-02T01:05:00Z','error','[]','','','empty','rate limited')`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed v3 home SQL: %v", err)
		}
	}
}

func initV3GitRepo(t *testing.T, ctx context.Context, dir string) (*gitops.Repo, string, string) {
	t.Helper()
	raw, _, _ := gitops.InspectProject(ctx, dir)
	if _, err := raw.Local(ctx, dir, "init", "-b", "main"); err != nil {
		t.Fatalf("git init: %v", err)
	}
	writeFileTest(t, filepath.Join(dir, "README.md"), "hello\n")
	writeFileTest(t, filepath.Join(dir, "docs", "wiki", "index.md"), "# Wiki\n")
	if _, err := raw.Local(ctx, dir, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Local(ctx, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "initial"); err != nil {
		t.Fatal(err)
	}
	writeFileTest(t, filepath.Join(dir, "docs", "wiki", "alpha.md"), "# Alpha\n")
	if _, err := raw.Local(ctx, dir, "add", "docs/wiki/alpha.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Local(ctx, dir, "-c", "user.name=Theora Librarian", "-c", "user.email=theora@local", "commit", "-m", "Wiki 40\n\nWiki-Base: 0000000000000000000000000000000000000000\nWiki-Goals: alpha"); err != nil {
		t.Fatal(err)
	}
	repo, err := gitops.Open(ctx, dir, "main")
	if err != nil {
		t.Fatalf("gitops.Open: %v", err)
	}
	base, err := repo.Head(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AttachLocalOrigin(ctx, dir, "main"); err != nil {
		t.Fatalf("AttachLocalOrigin: %v", err)
	}
	// Checked-out v3 worktree + standalone branch + compare ref + unpublished wiki ref.
	wtOld := filepath.Join(dir, ".theora", "worktrees", "alpha--step-a--a1")
	if err := os.MkdirAll(filepath.Dir(wtOld), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Local(ctx, dir, "worktree", "add", "-b", "theora/alpha/step-a/a1", wtOld, base); err != nil {
		t.Fatal(err)
	}
	writeFileTest(t, wtOld+".owner", "theora/alpha/step-a/a1")
	if _, err := repo.Local(ctx, dir, "branch", "theora/numeric-card-ids/goal-review/a1", base); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Local(ctx, dir, "update-ref", "--no-deref", "refs/theora-compare/theora-compare-ab/arm-a", base); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Local(ctx, dir, "update-ref", "--no-deref", "refs/theora-wiki/41", base); err != nil {
		t.Fatal(err)
	}
	return repo, base, base
}

func seedV3Database(t *testing.T, f v3Fixture) {
	t.Helper()
	dbPath := filepath.Join(f.projectDir, ".theora", "data", "core.sqlite3")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", sqliteDSN(dbPath, "journal_mode(WAL)", "foreign_keys(ON)", "busy_timeout(5000)"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(v3SchemaSQL); err != nil {
		t.Fatalf("apply v3 schema: %v", err)
	}
	seedV3GoalsAndTasks(t, db, f)
	seedV3RunsAndEvents(t, db, f)
	seedV3DraftsAndTurns(t, db)
}

func seedV3GoalsAndTasks(t *testing.T, db *sql.DB, f v3Fixture) {
	t.Helper()
	const ts = "2026-01-02T00:00:00Z"
	stmts := []string{
		`INSERT INTO goals(id,title,spec,seq,created_at) VALUES ('theora-check','Landing checks','Reserved',9,'` + ts + `'), ('theora-wiki','Project wiki','Reserved',10,'` + ts + `')`,
		`INSERT INTO tasks(goal_id,id,title,spec,status,blocked_reason,seq,created_at,updated_at) VALUES ('theora-check','check','Landing checks','Reserved','blocked','closed: reserved',11,'` + ts + `','` + ts + `'), ('theora-wiki','wiki','Project wiki','Reserved','blocked','closed: reserved',12,'` + ts + `','` + ts + `')`,
		`INSERT INTO goals(id,title,spec,summary,design,seq,created_at,wiki_request) VALUES
		 ('alpha','알파 기능','알파 사양','요약','# Alpha design',4,'` + ts + `',1),
		 ('numeric-card-ids','번호 카드','번호 사양','','',5,'` + ts + `',1),
		 ('design-root-cause','후속 원인 분석','후속 사양','','',6,'` + ts + `',0),
		 ('theora-compare-ab','비교 실험','비교 사양','','',7,'` + ts + `',0),
		 ('revert-alpha','알파 되돌리기','되돌림 사양','','',8,'` + ts + `',0)`,
		`UPDATE goals SET defect_of='alpha/step-a', related_goals='["alpha"]' WHERE id='revert-alpha'`,
		`INSERT INTO tasks(goal_id,id,title,spec,touches,allowed,status,attempt,merged_commit,seq,created_at,updated_at,compare,reverts) VALUES
		 ('alpha','step-a','첫 단계','사양 a','["core/a.go"]','["core/a.go"]','done',1,'` + f.baseCommit + `',4,'` + ts + `','` + ts + `','',''),
		 ('alpha','goal-review','전체 검토','검토 사양','["core/a.go"]','["core/a.go"]','done',1,'` + f.baseCommit + `',5,'` + ts + `','` + ts + `','',''),
		 ('numeric-card-ids','work','번호 구현','구현 사양','["core/b.go"]','["core/b.go"]','done',1,'` + f.baseCommit + `',6,'` + ts + `','` + ts + `','',''),
		 ('numeric-card-ids','goal-review','번호 전체 검토','검토','["core/b.go"]','["core/b.go"]','done',1,'` + f.baseCommit + `',7,'` + ts + `','` + ts + `','',''),
		 ('design-root-cause','fix-root','원인 수정','원인 사양','["core/c.go"]','["core/c.go"]','running',1,NULL,8,'` + ts + `','` + ts + `','',''),
		 ('design-root-cause','stale-split','만료 분할','만료 사양','["core/d.go"]','["core/d.go"]','running',1,NULL,13,'` + ts + `','` + ts + `','',''),
		 ('theora-compare-ab','arm-a','비교 팔 A','팔 사양','["core/a.go"]','["core/a.go"]','ready',0,NULL,9,'` + ts + `','` + ts + `','{"source":"alpha/step-a","pair":1,"base":"` + f.baseCommit + `","arm":"a"}',''),
		 ('revert-alpha','rev-1','되돌리기 1','되돌림','["core/a.go"]','["core/a.go"]','ready',0,NULL,10,'` + ts + `','` + ts + `','','alpha/step-a')`,
		`INSERT INTO task_edges(goal_id,from_goal,from_task,to_task) VALUES
		 ('alpha','alpha','step-a','goal-review'),
		 ('numeric-card-ids','numeric-card-ids','work','goal-review'),
		 ('design-root-cause','numeric-card-ids','goal-review','fix-root'),
		 ('design-root-cause','numeric-card-ids','goal-review','stale-split')`,
		`INSERT INTO task_claims(goal_id,task_id,path,restart_attempt,at) VALUES ('design-root-cause','fix-root','core/extra.go',1,'` + ts + `')`,
		`INSERT INTO chat_marks(key,goal_id,task_id,at) VALUES ('handover:alpha/step-a:10','alpha','step-a','` + ts + `')`,
		`UPDATE run_control SET auto_start=1, command_generation=3 WHERE id=1`,
		`UPDATE tasks SET execution_selected=1, command_generation=3 WHERE goal_id='design-root-cause' AND id IN ('fix-root','stale-split')`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed SQL %s: %v", stmt, err)
		}
	}
}

func seedV3RunsAndEvents(t *testing.T, db *sql.DB, f v3Fixture) {
	t.Helper()
	const ts = "2026-01-02T01:00:00Z"
	wtPath := filepath.Join(f.projectDir, ".theora", "worktrees", "alpha--step-a--a1")
	salvagePath := filepath.Join(f.projectDir, ".theora", "salvage", "alpha--step-a--a1-r10.patch")
	assetRoot := filepath.Join(f.projectDir, ".theora", "agent-assets", "alpha", "step-a", "a1")

	captureRes, _ := json.Marshal(map[string]any{"asset_root": assetRoot, "asset_digest": strings.Repeat("a", 64), "salvage_patch": salvagePath})
	checkRes := `{"goal":"alpha","items":[{"item":"체크","result":"pass","reason":"ok","evidence":[]}]}`
	goalRevRes := `{"verdict":"changes_requested","summary":"missed","added_task":"step-a","findings":[],"missed":[{"finding":1,"task":"step-a","review_run":10}]}`
	advisorSplit := `{"request_id":20,"verdict":"split","call_id":"call-split","reason":"too large","instruction":"split it","split":{"tasks":[{"id":"prep-1","title":"준비 1","spec":"사양 1","touches":["core/c.go"]},{"id":"prep-2","title":"준비 2","spec":"사양 2","deps":["prep-1","numeric-card-ids/goal-review"],"touches":["core/c.go"]}],"integration_spec":"통합 검증"}}`
	staleSplit := `{"request_id":22,"verdict":"split","call_id":"call-stale","reason":"too large","instruction":"split stale","split":{"tasks":[{"id":"stale-1","title":"만료 준비","spec":"사양","touches":["core/d.go"]}],"integration_spec":"만료 통합"}}`

	validV3Hash := v3TaskDefinitionHash(t, db, "design-root-cause", "fix-root")
	staleV3Hash := v3TaskDefinitionHash(t, db, "design-root-cause", "stale-split")
	// Add a new prerequisite to stale-split AFTER its v3 definition_hash was captured, making it stale.
	if _, err := db.Exec(`INSERT INTO task_edges(goal_id,from_goal,from_task,to_task) VALUES ('design-root-cause','alpha','step-a','stale-split')`); err != nil {
		t.Fatal(err)
	}

	validAdvice := store.AttemptAdvice{
		SourceRun: 20, Goal: "design-root-cause", Task: "fix-root", Attempt: 1,
		DefinitionHash: validV3Hash, CommandGeneration: 3, At: time.Date(2026, 1, 2, 1, 0, 0, 0, time.UTC),
	}
	validAdviceJSON, _ := json.Marshal(validAdvice)
	staleAdvice := store.AttemptAdvice{
		SourceRun: 22, Goal: "design-root-cause", Task: "stale-split", Attempt: 1,
		DefinitionHash: staleV3Hash, CommandGeneration: 3, At: time.Date(2026, 1, 2, 1, 0, 0, 0, time.UTC),
	}
	staleAdviceJSON, _ := json.Marshal(staleAdvice)

	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("seed run/event: %v", err)
		}
	}
	// Run 10: capture on alpha/step-a
	exec(`INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,started_at,finished_at,worktree,candidate_commit,result) VALUES(10,'alpha','step-a',1,1,'capture','succeeded',?,?,?,?,?)`, ts, ts, wtPath, f.baseCommit, string(captureRes))
	// Run 11: goal_review on alpha/goal-review
	exec(`INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,started_at,finished_at,result) VALUES(11,'alpha','goal-review',1,1,'goal_review','succeeded',?,?,?)`, ts, ts, goalRevRes)
	// Run 12: landing check on theora-check/check
	exec(`INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,started_at,finished_at,result) VALUES(12,'theora-check','check',0,1,'check','succeeded',?,?,?)`, ts, ts, checkRes)
	// Run 20/21: valid failed implement + advisor split on design-root-cause/fix-root
	exec(`INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,failure,started_at,finished_at,result) VALUES(20,'design-root-cause','fix-root',1,1,'implement','failed','no_submit',?,?,?)`, ts, ts, `{}`)
	exec(`INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,started_at,finished_at,result,parent_run) VALUES(21,'design-root-cause','fix-root',1,1,'advisor','succeeded',?,?,?,20)`, ts, ts, advisorSplit)
	// Run 22/23: stale failed implement + advisor split on design-root-cause/stale-split
	exec(`INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,failure,started_at,finished_at,result) VALUES(22,'design-root-cause','stale-split',1,1,'implement','failed','no_submit',?,?,?)`, ts, ts, `{}`)
	exec(`INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,started_at,finished_at,result,parent_run) VALUES(23,'design-root-cause','stale-split',1,1,'advisor','succeeded',?,?,?,22)`, ts, ts, staleSplit)
	// Run 30: design run for chat 1 draft-new
	exec(`INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,started_at,finished_at,result) VALUES(30,'theora-designer','designer',0,1,'design','succeeded',?,?,?)`, ts, ts, `{"text":"ok","draft_action":{"action":"review","revision":1,"goal":"new-draft"}}`)
	// Run 31: design_review PASS for chat 1 new-draft
	exec(`INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,started_at,finished_at,result) VALUES(31,'theora-designer','designer',0,1,'design_review','succeeded',?,?,?)`, ts, ts, `{"revision":1,"goal":"new-draft","review":{"verdict":"pass","summary":"good","findings":[]}}`)
	// Run 32: design run for chat 2 unreg-goal (register proposal)
	exec(`INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,started_at,finished_at,result) VALUES(32,'theora-designer','designer',0,1,'design','succeeded',?,?,?)`, ts, ts, `{"text":"reg","draft_action":{"action":"register","revision":1,"goal":"unreg-goal"}}`)
	// Run 33: open design_review run for chat 2 unreg-goal
	exec(`INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,started_at,result) VALUES(33,'theora-designer','designer',0,1,'design_review','running',?,?)`, ts, `{"revision":1,"goal":"unreg-goal","review":{"verdict":"pass","summary":"ready","findings":[]}}`)
	// Run 41: unpublished wiki run for numeric-card-ids
	exec(`INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,started_at,finished_at,result) VALUES(41,'theora-wiki','wiki',0,1,'wiki','succeeded',?,?,?)`, ts, ts, `{"summary":"wiki"}`)

	assetNote, _ := json.Marshal(map[string]any{"asset_request": map[string]any{"candidate": f.baseCommit, "commit": f.baseCommit, "manifest": "[]", "root": assetRoot, "digest": strings.Repeat("a", 64)}})
	salvageNote, _ := json.Marshal(map[string]any{"salvage_patch": salvagePath})
	exec(`INSERT INTO events(seq,run_id,at,kind,payload) VALUES
	 (100,10,'`+ts+`','note','{"landing_check_request":"alpha"}'),
	 (101,12,'`+ts+`','note','{"landing_check":"alpha","request":100}'),
	 (102,10,'`+ts+`','note',?),
	 (103,10,'`+ts+`','note',?),
	 (104,41,'`+ts+`','note','{"wiki_goals":["numeric-card-ids"]}'),
	 (105,41,'`+ts+`','note','{"wiki_commit":"`+f.wikiCommit+`"}')`, string(salvageNote), string(assetNote))

	exec(`INSERT INTO landing_check_cancels(request_seq,goal_id,at) VALUES (100,'alpha','` + ts + `')`)
	exec(`INSERT INTO attempt_advice(run_id,definition_hash,command_generation,at) VALUES (20,?,3,?),(22,?,3,?)`, validV3Hash, ts, staleV3Hash, ts)
	exec(`INSERT INTO decisions(id,run_id,goal_id,task_id,call_id,situation,choice,reason,at) VALUES
	 (50,21,'design-root-cause','fix-root','call-split',?,?,?,?),
	 (51,23,'design-root-cause','stale-split','call-stale',?,?,?,?)`,
		string(validAdviceJSON), advisorSplit, "too large", ts,
		string(staleAdviceJSON), staleSplit, "too large", ts)
	exec(`INSERT INTO advisor_requests(run_id,advice_run) VALUES (21,20),(23,22)`)
	exec(`INSERT INTO human_questions(id,advisor_run,goal_id,task_id,summary,instruction,reason,at) VALUES (1,21,'design-root-cause','fix-root','질문','확인','이유','` + ts + `')`)
	exec(`INSERT INTO task_inputs(id,goal_id,task_id,kind,body,created_at,source_question) VALUES (1,'design-root-cause','fix-root','human_answer','답변','` + ts + `',1)`)

	// Usage: ordinary response, judge with empty goal_id & run_id!=NULL (inherits owner_run), judge with empty goal_id & run_id IS NULL (becomes NULL).
	exec(`INSERT INTO usage(id,at,kind,run_id,owner_run,goal_id,task_id,stage,provider,model,input,output) VALUES
	 (1,'` + ts + `','response',10,10,'alpha','step-a','capture','codex','gpt-5',100,50),
	 (2,'` + ts + `','judge',10,10,'','','lessons','typesafe','jev',200,10),
	 (3,'` + ts + `','judge',NULL,NULL,'','','uicheck','typesafe','jev',300,20)`)
}

func seedV3DraftsAndTurns(t *testing.T, db *sql.DB) {
	t.Helper()
	const ts = "2026-01-02T02:00:00Z"
	regDraft := `{"id":"alpha","title":"알파 기능","spec":"알파 사양","tasks":[{"id":"step-a","title":"첫 단계","spec":"사양 a","touches":["core/a.go"]},{"id":"extra-step","title":"추가 단계","spec":"추가 사양","deps":["step-a"],"touches":["core/x.go"]}]}`
	unregDraft1 := `{"id":"new-draft","title":"새 초안","spec":"새 사양","defect_of":"alpha/step-a","related_goals":["alpha"],"tasks":[{"id":"one","title":"작업 1","spec":"사양 1","deps":["alpha/step-a"],"touches":["core/n1.go"]},{"id":"two","title":"작업 2","spec":"사양 2","deps":["one"],"touches":["core/n2.go"]}]}`
	unregDraft2 := `{"id":"unreg-goal","title":"미등록 Goal","spec":"미등록 사양","defect_of":"alpha/step-a","related_goals":["alpha"],"tasks":[{"id":"first","title":"첫 작업","spec":"사양 1","deps":["numeric-card-ids/goal-review"],"touches":["core/u1.go"]},{"id":"second","title":"둘째 작업","spec":"사양 2","deps":["first"],"touches":["core/u2.go"]}]}`
	regCard := `{"kind":"register","questions":[{"title":"Goal new-draft를 등록할까요?","description":"r1 검토를 통과했습니다.","options":[{"id":"go","label":"등록"},{"id":"later","label":"아직"}],"recommended":"go"}]}`

	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("seed draft/turn: %v", err)
		}
	}
	exec(`INSERT INTO design_chats(id,title,draft,draft_revision,goal_id,created_at,updated_at) VALUES
	 (1,'채팅 1',?,1,'alpha',?,?),
	 (2,'채팅 2',?,1,NULL,?,?)`, unregDraft1, ts, ts, unregDraft2, ts, ts)
	exec(`INSERT INTO design_drafts(chat_id,id,title,revision,body,goal_id,registered_at,updated_at) VALUES
	 (1,'alpha','알파 기능',1,?,'alpha',?,?),
	 (1,'new-draft','새 초안',1,?,NULL,NULL,?),
	 (2,'unreg-goal','미등록 Goal',1,?,NULL,NULL,?)`, regDraft, ts, ts, unregDraft1, ts, unregDraft2, ts)
	exec(`INSERT INTO design_turns(id,chat_id,kind,delivery,accepts_choices,source_turn_id,decision,text,created_at,run_id,answer,answered_at) VALUES
	 (1,1,'','done',1,NULL,NULL,'초안 만들어줘',?,30,'만들었습니다',?),
	 (2,1,'review','done',1,1,?,'검토',?,31,'PASS',?),
	 (3,1,'answer','done',1,2,NULL,'Goal new-draft를 등록할까요?: 아직',?,NULL,'등록하지 않았습니다.',?),
	 (4,2,'','done',1,NULL,NULL,'등록해줘',?,32,'등록 제안',?),
	 (5,2,'review','ready',1,4,NULL,'검토',?,33,NULL,NULL)`, ts, ts, regCard, ts, ts, ts, ts, ts, ts, ts)
}

func seedV3DiskAssets(t *testing.T, f v3Fixture) {
	t.Helper()
	theora := filepath.Join(f.projectDir, ".theora")
	writeFileTest(t, filepath.Join(theora, "lessons", "alpha.pairs.md"),
		"## L10.0\n- task: alpha/step-a attempt 1\n- file: core/a.go:10\n- finding: f\n- rule: r\n- why: w\n- fix: x\n- fixed_in: run 10\n\n")
	writeFileTest(t, filepath.Join(theora, "lessons", "log"), "L10.0\n")
	writeFileTest(t, filepath.Join(theora, "lessons", "reviewer", "pairs.md"),
		"## R11.0\n- task: alpha/step-a\n- file: core/a.go:10\n- finding: f\n- rule: r\n- missed_by: 10\n- summary: s\n\n")
	writeFileTest(t, filepath.Join(theora, "lessons", "reviewer", "log"), "R11.0\n")

	sharedBody := fmt.Sprintf("## %s/L10.0\n- task: alpha/step-a attempt 1\n- file: core/a.go:10\n\n## project:other00000000000000000000000000000000000000000000000000000000/L1.0\n- task: alpha/step-a attempt 1\n- file: core/a.go:10\n\n", f.projectKey)
	writeFileTest(t, filepath.Join(f.homeDir, "lessons", "pairs.md"), sharedBody)
	sharedRev := fmt.Sprintf("## %s/R11.0\n- task: alpha/step-a\n- file: core/a.go:10\n\n## project:other00000000000000000000000000000000000000000000000000000000/R1.0\n- task: alpha/step-a\n- file: core/a.go:10\n\n", f.projectKey)
	writeFileTest(t, filepath.Join(f.homeDir, "lessons", "reviewer", "pairs.md"), sharedRev)

	body := "# 회고 카드\n본문\n"
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
	writeFileTest(t, filepath.Join(theora, "retro", "cards", "R1.1.md"),
		fmt.Sprintf("status: adopted\nissue: 0\nsynced: %s\nnotified: adopted\ngoal: alpha\nreason: \n---\n%s", hash, body))
	writeFileTest(t, filepath.Join(theora, "decisions", "alpha", "step-a.md"),
		"## D1\n\nGoal: alpha / Task: step-a / attempt: 1 / round: 1 / author run: 10 / call_id: c1\n\n### Situation\n\ns\n")
	writeFileTest(t, filepath.Join(theora, "goal-review", "alpha", "index.md"), "# index\n")
	writeFileTest(t, filepath.Join(theora, "evidence", "alpha", "check-12", "report.md"), "# Landing check: alpha\n\n| 항목 |\n")
	writeFileTest(t, filepath.Join(theora, "evidence", "uicheck", "keep.txt"), "keep\n")
	writeFileTest(t, filepath.Join(theora, "agent-assets", "alpha", "step-a", "a1", "skill.md"), "skill\n")
	writeFileTest(t, filepath.Join(theora, "web", "alpha", "step-a", "look", "r1-1.png"), "png")
	writeFileTest(t, filepath.Join(theora, "outputs", "alpha--step-a--a1", "out.txt"), "out\n")
	writeFileTest(t, filepath.Join(theora, "salvage", "alpha--step-a--a1-r10.patch"), "diff\n")
	writeFileTest(t, filepath.Join(theora, "data", "inbox-dismissed.json"), "[\"design-ready:1/new-draft:r1\",\"other-key\"]\n")
}

func v3TaskDefinitionHash(t *testing.T, db *sql.DB, goalID, taskID string) string {
	t.Helper()
	var def string
	err := db.QueryRow(`SELECT json_array(g.title,g.spec,g.design,t.title,t.spec,t.touches,t.allowed,t.checks,t.brief,t.compare,t.reverts,
 (SELECT json_group_array(json_array(from_goal,from_task)) FROM (SELECT from_goal,from_task FROM task_edges WHERE goal_id=t.goal_id AND to_task=t.id ORDER BY from_goal,from_task)))
 FROM tasks t JOIN goals g ON g.id=t.goal_id WHERE t.goal_id=? AND t.id=?`, goalID, taskID).Scan(&def)
	if err != nil {
		t.Fatalf("compute v3 definition hash for %s/%s: %v", goalID, taskID, err)
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(def)))
}

func writeFileTest(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}
