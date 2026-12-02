package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// This is the actual v4 DDL from 81b8b4593^, not a v5 database with its version changed.
func v4Fixture(t *testing.T, path string) *sql.DB {
	t.Helper()
	ddl, err := os.ReadFile("testdata/schema_v4.sql")
	designError(t, err, nil)
	designError(t, os.MkdirAll(filepath.Dir(path), 0700), nil)
	db, err := sql.Open("sqlite", writerDSN(path))
	designError(t, err, nil)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	v4Exec(t, db, string(ddl))
	v4Exec(t, db, "PRAGMA wal_autocheckpoint=0")
	return db
}

func TestMigrationV4PreservesDataAndSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "project", ".theora", "data", "core.sqlite3")
	db := v4Fixture(t, path)
	v4SeedUserData(t, db)
	fresh := newStore(t)
	before := v4DataSnapshot(t, db, fresh.db)
	v4SeedDeadData(t, db)
	v4Verify(t, db, 4)
	info, err := os.Stat(path + "-wal")
	if err != nil || info.Size() == 0 {
		t.Fatalf("fixture must contain uncheckpointed WAL data: %v", err)
	}
	s, err := Open(path)
	designError(t, err, nil)
	defer s.Close()
	v4Verify(t, s.db, 5)
	after := v4DataSnapshot(t, s.db, fresh.db)
	for table, want := range before {
		if !reflect.DeepEqual(after[table], want) {
			t.Errorf("%s rows changed:\nwant %v\ngot  %v", table, want, after[table])
		}
	}
	if got, want := v4SchemaSnapshot(t, s.db), v4SchemaSnapshot(t, fresh.db); !reflect.DeepEqual(got, want) {
		t.Errorf("upgraded sqlite_master differs from fresh v5:\ngot  %v\nwant %v", got, want)
	}
	v4CheckBackup(t, path)
	v4CheckSequence(t, s.db)
}

func TestMigrationV4HomeDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".theora", "data", "core.sqlite3")
	db := v4Fixture(t, path)
	v4Exec(t, db, `INSERT INTO design_chats(id,title,created_at,updated_at) VALUES(1,'home design','now','now');
	 INSERT INTO design_turns(id,chat_id,text,created_at) VALUES(1,1,'home question','now');
	 INSERT INTO design_attachments(id,turn_id,name,mime,size,data) VALUES(1,1,'home.bin','application/octet-stream',3,x'0001ff');`)
	designError(t, db.Close(), nil)
	s, err := Open(path)
	designError(t, err, nil)
	defer s.Close()
	v4Verify(t, s.db, 5)
	inputCount(t, s.db, "SELECT COUNT(*) FROM design_chats WHERE title='home design'", 1)
	inputCount(t, s.db, "SELECT COUNT(*) FROM design_attachments WHERE hex(data)='0001FF'", 1)
	backups, err := filepath.Glob(path + ".bak-v4-*")
	if err != nil || len(backups) != 1 {
		t.Fatalf("home backups = %v, %v", backups, err)
	}
}

func TestMigrationV4DetachesRetiredProvenance(t *testing.T) {
	path := filepath.Join(t.TempDir(), "provenance.sqlite3")
	db := v4Fixture(t, path)
	v4SeedUserData(t, db)
	v4SeedDeadData(t, db)
	v4Exec(t, db, `UPDATE decisions SET source_decision=100,source_input=100 WHERE id=1;
	 UPDATE advisor_questions SET source_decision=100 WHERE id=1;
	 UPDATE design_turns SET task_question_seq=100 WHERE id=1;
	 UPDATE design_drafts SET registered_run=100,goal_id='-2' WHERE chat_id=1 AND id='D-1';`)
	v4Verify(t, db, 4)
	s, err := Open(path)
	designError(t, err, nil)
	defer s.Close()
	v4Verify(t, s.db, schemaVersion)
	for _, query := range []string{
		`SELECT COUNT(*) FROM decisions WHERE id=1 AND choice='choice' AND reason='reason' AND source_decision IS NULL AND source_input IS NULL`,
		`SELECT COUNT(*) FROM advisor_questions WHERE id=1 AND question='question' AND context='context' AND source_decision IS NULL`,
		`SELECT COUNT(*) FROM design_turns WHERE id=1 AND text='kept turn' AND answer='kept answer' AND task_question_seq IS NULL`,
		`SELECT COUNT(*) FROM design_drafts WHERE chat_id=1 AND id='D-1' AND body='draft body' AND registered_run IS NULL AND goal_id IS NULL`,
		`SELECT COUNT(*) FROM design_attachments WHERE turn_id=1 AND hex(data)='000102FEFF'`,
	} {
		inputCount(t, s.db, query, 1)
	}
}

func v4SeedUserData(t *testing.T, db *sql.DB) {
	t.Helper()
	v4Exec(t, db, `INSERT INTO goals(id,title,spec,summary,compare,priority,first_request_order,design,issue,seq,created_at,wiki_request,issue_card)
	 VALUES('G-1','kept goal','spec','summary',1,3,7,'design',42,1,'2026-01-01T00:00:00Z',2,'card');
	 INSERT INTO tasks(goal_id,id,title,spec,compare,status,seq,created_at,updated_at,allowed,checks,brief,attempt,command_generation)
	 VALUES('G-1','T-1','kept task','task spec','old compare','ready',1,'created','updated','["core/"]','[["go","test"]]','brief',3,9),
	 ('G-1','T-2','dependent task','dependent spec','','pending',2,'created','updated','[]','[]','',0,0);
	 INSERT INTO task_edges VALUES('G-1','G-1','T-1','T-2');
	 INSERT INTO task_claims VALUES('G-1','T-1','core/store',2,'claimed');
	 UPDATE run_control SET auto_start=1,command_generation=12 WHERE id=1;`)
	stages := []string{"prepare", "implement", "capture", "gate", "review", "merge", "goal_review", "design", "design_review", "wiki", "advisor"}
	for i, stage := range stages {
		v4Exec(t, db, `INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,started_at,result,model)
		 VALUES(?,'G-1','T-1',3,2,?,'succeeded','started','{"revision":1}','kept-model')`, i+1, stage)
	}
	v4Exec(t, db, `INSERT INTO events(seq,run_id,at,kind,payload) VALUES(1,2,'event-at','note','{"kept":true}');
	 INSERT INTO usage(id,at,kind,run_id,owner_run,goal_id,task_id,stage,input,cached_input,output,cache_write_5m,estimated_usd,cache_kept)
	 VALUES(1,'usage-at','response',2,2,'G-1','T-1','implement',100,20,30,10,0.5,1),
	 (2,'usage-at','tried',2,2,'G-1','T-1','implement',NULL,NULL,NULL,NULL,NULL,0),
	 (3,'usage-at','judge',NULL,NULL,NULL,NULL,'capture',4,2,1,NULL,0.1,0);
	 INSERT INTO decisions(id,run_id,goal_id,task_id,call_id,situation,choice,reason,paths,at)
	 VALUES(1,2,'G-1','T-1','decision-call','situation','choice','reason','["core/store"]','decision-at');
	 INSERT INTO advisor_questions(id,run_id,call_id,question,context,source_decision,at)
	 VALUES(1,2,'question-call','question','context',1,'question-at');
	 INSERT INTO advisor_requests(run_id,decision_id) VALUES(11,1);
	 INSERT INTO human_questions(id,advisor_run,goal_id,task_id,summary,instruction,reason,category,at)
	 VALUES(1,11,'G-1','T-1','summary','instruction','reason','scope','human-at');
	 INSERT INTO task_inputs(id,goal_id,task_id,kind,body,created_at,source_decision,source_question,source_run,delivered_run)
	 VALUES(1,'G-1','T-1','human_answer','kept answer','input-at',1,1,11,2);
	 UPDATE decisions SET source_input=1 WHERE id=1;
	 INSERT INTO answer_waits VALUES(1,2,'2026-01-01','2026-01-02',NULL);
	 INSERT INTO attempt_advice(run_id,definition_hash,command_generation,at,applied_decision,applied_verdict,applied_at)
	 VALUES(2,'hash',9,'advice-at',1,'split','applied-at');
	 INSERT INTO attempt_advice(run_id,definition_hash,command_generation,at)
	 VALUES(3,'removed decision',0,'old');
	 INSERT INTO quotas(provider,observed_at,plan,credits,windows,credit_state) VALUES('codex','observed','plan','credits','[{"used":3}]','known');
	 INSERT INTO quota_observations(seq,account_key,at,kind,windows,plan) VALUES(1,'account','observed','merge','[{"used":3}]','plan');
	 INSERT INTO chat_marks VALUES('handover:G-1/T-1:1','G-1','T-1','marked');`)
	v4SeedDesignData(t, db)
}

func v4SeedDesignData(t *testing.T, db *sql.DB) {
	t.Helper()
	v4Exec(t, db, `INSERT INTO design_chats(id,model,kind,title,draft,draft_id,draft_revision,goal_id,registered_at,last_design_turn_id,mode,folders,checkpoint,checkpoint_tainted,context_version,created_at,updated_at)
	 VALUES(1,'designer','goal','kept chat','draft text','D-1',2,'G-1','registered',1,'sandbox','["core"]','checkpoint',1,3,'created','updated');
	 INSERT INTO design_drafts(chat_id,id,seq,title,revision,body,goal_id,registered_at,registered_run,updated_at)
	 VALUES(1,'D-1',1,'kept draft',2,'draft body','G-1','registered',9,'updated');
	 INSERT INTO design_turns(id,chat_id,kind,request_id,task_question_seq,text,created_at,run_id,answer,answered_at,model,answered_model,context_used,context_window)
	 VALUES(1,1,'answer','request-id',1,'kept turn','created',8,'kept answer','answered','designer','reviewer',100,1000);
	 INSERT INTO design_attachments(id,turn_id,name,mime,size,data) VALUES(1,1,'kept.bin','application/octet-stream',5,x'000102feff');`)
}

func v4SeedDeadData(t *testing.T, db *sql.DB) {
	t.Helper()
	for i, stage := range []string{"retro", "check", "curate", "grade", "implement", "advisor"} {
		goal, task := "G-1", "T-1"
		if i == 4 {
			goal, task = "-2", "-2"
		}
		if i == 5 {
			goal, task = "-4", "-4"
		}
		v4Exec(t, db, `INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,started_at) VALUES(?,?,?,1,1,?,'succeeded','old')`, 100+i, goal, task, stage)
		v4Exec(t, db, `INSERT INTO events(seq,run_id,at,kind,payload) VALUES(?,?,'old','note','{"landing_check_request":"x"}')`, 100+i, 100+i)
		v4Exec(t, db, `INSERT INTO usage(id,at,kind,run_id,owner_run,goal_id,task_id,stage) VALUES(?,'old','response',?,?,?,?,?)`, 100+i, 100+i, 100+i, goal, task, stage)
		v4SeedDeadDependencies(t, db, 100+i, goal, task)
	}
	v4Exec(t, db, `INSERT INTO usage(id,at,kind,run_id,owner_run,goal_id,task_id,stage) VALUES
	 (200,'old','refresh',2,2,'G-1','T-1','implement'),
	 (201,'old','tried',2,100,'G-1','T-1','implement');
	 INSERT INTO landing_check_cancels VALUES(101,'G-1','old');
	 INSERT INTO task_claims VALUES('-2','-2','dead',0,'old');
	 INSERT INTO task_edges VALUES('G-1','-4','-4','T-1');
	 INSERT INTO task_edges VALUES('-2','G-1','T-1','-2');
	 INSERT INTO advisor_requests(run_id,advice_run) VALUES(3,100);
	 INSERT INTO task_inputs(id,goal_id,task_id,kind,body,created_at,source_run,delivered_run) VALUES
	 (201,'G-1','T-1','tell','removed source','old',100,2),
	 (202,'G-1','T-1','tell','removed delivery','old',2,100);
	 INSERT INTO human_questions(id,advisor_run,goal_id,task_id,summary,instruction,reason,at)
	 VALUES(201,4,'-2','-2','old','old','old','old');
	 INSERT INTO answer_waits VALUES(201,1,'2026-01-01','2026-01-02',NULL);
	 UPDATE attempt_advice SET applied_decision=100,applied_verdict='split',applied_at='old' WHERE run_id=3;`)
}

func v4SeedDeadDependencies(t *testing.T, db *sql.DB, id int, goal, task string) {
	t.Helper()
	v4Exec(t, db, `INSERT INTO decisions(id,run_id,goal_id,task_id,call_id,situation,choice,reason,at) VALUES(?,?,?,?,?,'old','old','old','old')`, id, id, goal, task, fmt.Sprint(id))
	v4Exec(t, db, `INSERT INTO advisor_questions(id,run_id,call_id,question,source_decision,at) VALUES(?,?,?,'old',?,'old')`, id, id, fmt.Sprint(id), id)
	v4Exec(t, db, `INSERT INTO advisor_requests(run_id,question_id) VALUES(?,?)`, id, id)
	v4Exec(t, db, `INSERT INTO human_questions(id,advisor_run,goal_id,task_id,summary,instruction,reason,at) VALUES(?,?,?,?,'old','old','old','old')`, id, id, goal, task)
	v4Exec(t, db, `INSERT INTO task_inputs(id,goal_id,task_id,kind,body,created_at,source_decision,source_question,source_run,delivered_run) VALUES(?,?,?,'human_answer','old','old',?,?,?,?)`, id, goal, task, id, id, id, id)
	v4Exec(t, db, `UPDATE decisions SET source_input=? WHERE id=?`, id, id)
	v4Exec(t, db, `INSERT INTO answer_waits VALUES(?,?,'2026-01-01','2026-01-02',NULL)`, id, id)
	v4Exec(t, db, `INSERT INTO attempt_advice(run_id,definition_hash,command_generation,at,applied_decision,applied_verdict,applied_at) VALUES(?,'old',0,'old',?,'split','old')`, id, id)
}

func v4DataSnapshot(t *testing.T, db, latest *sql.DB) map[string][]string {
	t.Helper()
	rows, err := latest.Query(`SELECT m.name,p.name FROM sqlite_master m JOIN pragma_table_info(m.name) p
	 WHERE m.type='table' AND m.name NOT LIKE 'sqlite_%' ORDER BY m.name,p.cid`)
	designError(t, err, nil)
	columns := make(map[string][]string)
	for rows.Next() {
		var table, column string
		designError(t, rows.Scan(&table, &column), nil)
		columns[table] = append(columns[table], `"`+column+`"`)
	}
	designError(t, errors.Join(rows.Err(), rows.Close()), nil)
	snapshot := make(map[string][]string)
	for table, names := range columns {
		snapshot[table] = v4QueryRows(t, db, "SELECT "+strings.Join(names, ",")+" FROM "+table+" WHERE "+v4KeptRows(table))
	}
	return snapshot
}

func v4KeptRows(table string) string {
	if table == "goals" || table == "tasks" {
		return "seq NOT IN (-2,-4)"
	}
	return "1"
}

func v4QueryRows(t *testing.T, db *sql.DB, query string) []string {
	t.Helper()
	rows, err := db.Query(query)
	designError(t, err, nil)
	defer rows.Close()
	columns, err := rows.Columns()
	designError(t, err, nil)
	var result []string
	for rows.Next() {
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		designError(t, rows.Scan(pointers...), nil)
		encoded, err := json.Marshal(values)
		designError(t, err, nil)
		result = append(result, string(encoded))
	}
	designError(t, rows.Err(), nil)
	slices.Sort(result)
	return result
}

func v4SchemaSnapshot(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	rows, err := db.Query(`SELECT type,name,tbl_name,COALESCE(sql,'') FROM sqlite_master
	 WHERE name NOT IN ('sqlite_sequence','sqlite_stat1','sqlite_stat4') ORDER BY type,name`)
	designError(t, err, nil)
	defer rows.Close()
	result := make(map[string]string)
	for rows.Next() {
		var kind, name, table, ddl string
		designError(t, rows.Scan(&kind, &name, &table, &ddl), nil)
		ddl = strings.ReplaceAll(ddl, "IF NOT EXISTS ", "")
		// ALTER TABLE quotes its destination identifier; quoting does not change structure.
		ddl = strings.ReplaceAll(ddl, `"`+table+`"`, table)
		result[kind+":"+name] = strings.Join(strings.Fields(ddl), " ")
	}
	designError(t, rows.Err(), nil)
	return result
}

func v4Verify(t *testing.T, db *sql.DB, wantVersion int) {
	t.Helper()
	var version int
	designError(t, db.QueryRow("PRAGMA user_version").Scan(&version), nil)
	if version != wantVersion {
		t.Fatalf("user_version = %d; want %d", version, wantVersion)
	}
	var integrity string
	designError(t, db.QueryRow("PRAGMA quick_check").Scan(&integrity), nil)
	if integrity != "ok" {
		t.Fatalf("quick_check = %q", integrity)
	}
	if rows := v4QueryRows(t, db, "PRAGMA foreign_key_check"); len(rows) != 0 {
		t.Fatalf("foreign_key_check = %v", rows)
	}
}

func v4CheckBackup(t *testing.T, path string) {
	t.Helper()
	backups, err := filepath.Glob(path + ".bak-v4-*")
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups = %v, %v", backups, err)
	}
	db, err := sql.Open("sqlite", backups[0])
	designError(t, err, nil)
	defer db.Close()
	v4Verify(t, db, 4)
	inputCount(t, db, "SELECT COUNT(*) FROM runs", 17)
	inputCount(t, db, "SELECT COUNT(*) FROM landing_check_cancels", 1)
	inputCount(t, db, "SELECT COUNT(*) FROM design_attachments WHERE hex(data)='000102FEFF'", 1)
}

func v4CheckSequence(t *testing.T, db *sql.DB) {
	t.Helper()
	result, err := db.Exec(`INSERT INTO runs(goal_id,task_id,attempt,round,stage,status,started_at)
	 VALUES('G-1','T-1',4,1,'implement','running','new')`)
	designError(t, err, nil)
	id, err := result.LastInsertId()
	designError(t, err, nil)
	if id <= 105 {
		t.Fatalf("run identity reused after rebuild: got %d; want > 105", id)
	}
}

func v4Exec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	_, err := db.Exec(query, args...)
	if err != nil {
		t.Fatalf("fixture SQL failed: %v\n%s", err, query)
	}
}
