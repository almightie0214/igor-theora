package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type taskKey struct {
	goal, task string
}

type draftKey struct {
	chatID int64
	oldID  string
}

type runInfo struct {
	oldGoal, oldTask string
	newGoal, newTask string
	stage, status    string
	finishedAt       string
}

type adviceHashTransition struct {
	oldCurrent string
	newCurrent string
}

type migrationPlan struct {
	goalMap           map[string]string
	taskMap           map[taskKey]string
	draftMap          map[draftKey]string
	draftSeq          map[draftKey]int64
	draftChatOnly     map[string]string
	chatByRun         map[int64]int64
	runs              map[int64]runInfo
	publishedWiki     map[string]bool
	dropWikiRuns      []int64
	userGoals         int
	userTasks         int
	quotas            int
	quotaObservations int
}

func (p *migrationPlan) lookupGoal(old string) (string, bool) {
	v, ok := p.goalMap[old]
	return v, ok
}

func (p *migrationPlan) lookupTask(oldGoal, oldTask string) (string, bool) {
	v, ok := p.taskMap[taskKey{oldGoal, oldTask}]
	return v, ok
}

var reservedGoalMap = map[string]struct {
	id  string
	seq int64
}{
	"theora-designer": {store.DesignGoal, -1},
	"theora-retro":    {store.RetroGoal, -2},
	"theora-lanes":    {store.LanesGoal, -3},
	"theora-check":    {store.CheckGoal, -4},
	"theora-wiki":     {store.WikiGoal, -5},
}

var reservedTaskMap = map[taskKey]struct {
	id  string
	seq int64
}{
	{"theora-designer", "designer"}: {store.DesignTask, -1},
	{"theora-retro", "retro"}:       {store.RetroTask, -2},
	{"theora-lanes", "lanes"}:       {store.LanesTask, -3},
	{"theora-check", "check"}:       {store.CheckTask, -4},
	{"theora-wiki", "wiki"}:         {store.WikiTask, -5},
}

func sqliteDSN(path string, pragmas ...string) string {
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path), OmitHost: true}
	q := url.Values{}
	for _, p := range pragmas {
		q.Add("_pragma", p)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func convertDatabase(ctx context.Context, srcPath, dstPath string, publishedWiki map[string]bool) (*migrationPlan, error) {
	src, err := sql.Open("sqlite", sqliteDSN(srcPath, "busy_timeout(5000)"))
	if err != nil {
		return nil, fmt.Errorf("open source sqlite: %w", err)
	}
	defer src.Close()
	if err := checkSourceVersion(ctx, src); err != nil {
		return nil, err
	}
	plan, err := buildMigrationPlan(ctx, src, publishedWiki)
	if err != nil {
		return nil, err
	}
	if err := initV4Schema(dstPath); err != nil {
		return nil, err
	}
	if err := populateV4Database(ctx, src, dstPath, plan); err != nil {
		return nil, err
	}
	if err := verifyV4Store(dstPath); err != nil {
		return nil, err
	}
	if err := checkpointAndDetachWAL(ctx, dstPath); err != nil {
		return nil, err
	}
	return plan, nil
}

func checkSourceVersion(ctx context.Context, src *sql.DB) error {
	var version int
	if err := src.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read user_version: %w", err)
	}
	if version == 4 {
		return errors.New("database is already converted (user_version=4)")
	}
	if version != 3 {
		return fmt.Errorf("unsupported schema user_version=%d (expected 3)", version)
	}
	return nil
}

func initV4Schema(dstPath string) error {
	s, err := store.Open(dstPath)
	if err != nil {
		return fmt.Errorf("initialize v4 schema: %w", err)
	}
	return s.Close()
}

func verifyV4Store(dstPath string) error {
	s, err := store.Open(dstPath)
	if err != nil {
		return fmt.Errorf("verify v4 store.Open: %w", err)
	}
	return s.Close()
}

func checkpointAndDetachWAL(ctx context.Context, dstPath string) error {
	db, err := sql.Open("sqlite", sqliteDSN(dstPath, "busy_timeout(5000)"))
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return fmt.Errorf("checkpoint v4 database: %w", err)
	}
	if _, err := db.ExecContext(ctx, "PRAGMA journal_mode = DELETE"); err != nil {
		return fmt.Errorf("switch v4 database to delete journal mode: %w", err)
	}
	return nil
}

func buildMigrationPlan(ctx context.Context, src *sql.DB, publishedWiki map[string]bool) (*migrationPlan, error) {
	plan := &migrationPlan{
		goalMap:       map[string]string{},
		taskMap:       map[taskKey]string{},
		draftMap:      map[draftKey]string{},
		draftSeq:      map[draftKey]int64{},
		draftChatOnly: map[string]string{},
		chatByRun:     map[int64]int64{},
		runs:          map[int64]runInfo{},
		publishedWiki: publishedWiki,
	}
	if err := loadGoalTaskMaps(ctx, src, plan); err != nil {
		return nil, err
	}
	if err := loadDraftMaps(ctx, src, plan); err != nil {
		return nil, err
	}
	if err := loadRunChatMap(ctx, src, plan); err != nil {
		return nil, err
	}
	return plan, nil
}

func loadGoalTaskMaps(ctx context.Context, src *sql.DB, plan *migrationPlan) error {
	for old, res := range reservedGoalMap {
		plan.goalMap[old] = res.id
	}
	for old, res := range reservedTaskMap {
		plan.taskMap[old] = res.id
	}
	rows, err := src.QueryContext(ctx, `SELECT id, seq FROM goals ORDER BY seq, id`)
	if err != nil {
		return fmt.Errorf("read goals: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var seq sql.NullInt64
		if err := rows.Scan(&id, &seq); err != nil {
			return err
		}
		if _, ok := reservedGoalMap[id]; ok {
			continue
		}
		if !seq.Valid || seq.Int64 <= 0 {
			return fmt.Errorf("goal %q has invalid seq", id)
		}
		plan.goalMap[id] = graph.GoalID(int(seq.Int64))
		plan.userGoals++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return loadTaskMaps(ctx, src, plan)
}

func loadTaskMaps(ctx context.Context, src *sql.DB, plan *migrationPlan) error {
	rows, err := src.QueryContext(ctx, `SELECT goal_id, id, seq FROM tasks ORDER BY seq, goal_id, id`)
	if err != nil {
		return fmt.Errorf("read tasks: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var goalID, id string
		var seq sql.NullInt64
		if err := rows.Scan(&goalID, &id, &seq); err != nil {
			return err
		}
		if _, ok := reservedTaskMap[taskKey{goalID, id}]; ok {
			continue
		}
		if !seq.Valid || seq.Int64 <= 0 {
			return fmt.Errorf("task %s/%s has invalid seq", goalID, id)
		}
		plan.taskMap[taskKey{goalID, id}] = graph.TaskID(int(seq.Int64))
		plan.userTasks++
	}
	return rows.Err()
}

func loadDraftMaps(ctx context.Context, src *sql.DB, plan *migrationPlan) error {
	rows, err := src.QueryContext(ctx, `SELECT chat_id, id FROM design_drafts ORDER BY chat_id, rowid`)
	if err != nil {
		return fmt.Errorf("read design_drafts: %w", err)
	}
	defer rows.Close()
	counts := map[int64]int64{}
	ambiguous := map[string]bool{}
	for rows.Next() {
		var chatID int64
		var oldID string
		if err := rows.Scan(&chatID, &oldID); err != nil {
			return err
		}
		counts[chatID]++
		seq := counts[chatID]
		newID := graph.DraftID(seq)
		plan.draftMap[draftKey{chatID, oldID}] = newID
		plan.draftSeq[draftKey{chatID, oldID}] = seq
		if prev, exists := plan.draftChatOnly[oldID]; exists && prev != newID {
			ambiguous[oldID] = true
		} else {
			plan.draftChatOnly[oldID] = newID
		}
	}
	for id := range ambiguous {
		delete(plan.draftChatOnly, id)
	}
	return rows.Err()
}

func loadRunChatMap(ctx context.Context, src *sql.DB, plan *migrationPlan) error {
	for _, query := range []string{
		`SELECT run_id, chat_id FROM design_turns WHERE run_id IS NOT NULL`,
		`SELECT registered_run, chat_id FROM design_drafts WHERE registered_run IS NOT NULL`,
	} {
		rows, err := src.QueryContext(ctx, query)
		if err != nil {
			return err
		}
		for rows.Next() {
			var runID, chatID int64
			if err := rows.Scan(&runID, &chatID); err != nil {
				rows.Close()
				return err
			}
			plan.chatByRun[runID] = chatID
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
	}
	return propagatePriorRunChats(ctx, src, plan)
}

func propagatePriorRunChats(ctx context.Context, src *sql.DB, plan *migrationPlan) error {
	rows, err := src.QueryContext(ctx, `SELECT run_id, json_extract(payload,'$.turn_prior_run') FROM events WHERE kind='note' AND json_valid(payload) AND json_type(payload,'$.turn_prior_run')='integer'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	edges := map[int64][]int64{}
	for rows.Next() {
		var runID, prior int64
		if err := rows.Scan(&runID, &prior); err != nil {
			return err
		}
		edges[runID] = append(edges[runID], prior)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	queue := make([]int64, 0, len(plan.chatByRun))
	for runID := range plan.chatByRun {
		queue = append(queue, runID)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		chatID := plan.chatByRun[cur]
		for _, prior := range edges[cur] {
			if _, ok := plan.chatByRun[prior]; !ok {
				plan.chatByRun[prior] = chatID
				queue = append(queue, prior)
			}
		}
	}
	return nil
}

func populateV4Database(ctx context.Context, src *sql.DB, dstPath string, plan *migrationPlan) (err error) {
	dst, err := sql.Open("sqlite", sqliteDSN(dstPath, "foreign_keys(OFF)", "busy_timeout(5000)"))
	if err != nil {
		return fmt.Errorf("open v4 database: %w", err)
	}
	defer dst.Close()
	tx, err := dst.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	steps := []func(context.Context, *sql.DB, *sql.Tx, *migrationPlan) error{
		copyGoals, copyTasks, copyTaskClaims, copyTaskEdges, copyRuns,
		copyEventsAndWikiDrops, copyUsage, copyDecisions,
		copyVerbatimTables, copyHumanQuestions, copyTaskInputs,
		copyChatMarks, copyRunControl, copyLandingCheckCancels,
		copyDesignChats, copyDesignDrafts, copyDesignTurns,
		copyDesignAttachments, recomputeAttemptAdviceHashes, syncSQLiteSequence,
	}
	for _, step := range steps {
		if err = step(ctx, src, tx, plan); err != nil {
			return err
		}
	}
	if err = checkForeignKeys(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func checkForeignKeys(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("foreign_key_check: %w", err)
	}
	defer rows.Close()
	if rows.Next() {
		var table, parent string
		var rowid, fkid sql.NullInt64
		_ = rows.Scan(&table, &rowid, &parent, &fkid)
		return fmt.Errorf("foreign key violation in %s (rowid=%d parent=%s)", table, rowid.Int64, parent)
	}
	return rows.Err()
}

const adviceDefinitionSQL = `SELECT a.run_id, a.definition_hash,
 json_array(g.title,g.spec,g.design,t.title,t.spec,t.touches,t.allowed,t.checks,t.brief,t.compare,t.reverts,
 (SELECT json_group_array(json_array(from_goal,from_task)) FROM (SELECT from_goal,from_task FROM task_edges WHERE goal_id=t.goal_id AND to_task=t.id ORDER BY from_goal,from_task)))
 FROM attempt_advice a JOIN runs r ON r.id=a.run_id JOIN tasks t ON t.goal_id=r.goal_id AND t.id=r.task_id JOIN goals g ON g.id=t.goal_id`

type adviceQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readAdviceHashes(ctx context.Context, q adviceQueryer) (stored, current map[int64]string, err error) {
	rows, err := q.QueryContext(ctx, adviceDefinitionSQL)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	stored, current = map[int64]string{}, map[int64]string{}
	for rows.Next() {
		var runID int64
		var prevHash, definition string
		if err := rows.Scan(&runID, &prevHash, &definition); err != nil {
			return nil, nil, err
		}
		stored[runID] = prevHash
		current[runID] = fmt.Sprintf("%x", sha256.Sum256([]byte(definition)))
	}
	return stored, current, rows.Err()
}

// Preserve each AttemptAdvice's valid vs stale status: only hashes that matched the
// current v3 task definition are remapped to the v4 definition hash; already-stale
// advice keeps its non-matching hash so v4 still rejects it with ErrFailureSourceChanged.
func recomputeAttemptAdviceHashes(ctx context.Context, src *sql.DB, tx *sql.Tx, plan *migrationPlan) error {
	oldStored, oldCurrent, err := readAdviceHashes(ctx, src)
	if err != nil {
		return fmt.Errorf("compute v3 attempt_advice hashes: %w", err)
	}
	_, newCurrent, err := readAdviceHashes(ctx, tx)
	if err != nil {
		return fmt.Errorf("compute v4 attempt_advice hashes: %w", err)
	}
	transitions := map[int64]adviceHashTransition{}
	for runID, v3Cur := range oldCurrent {
		v4Cur := newCurrent[runID]
		transitions[runID] = adviceHashTransition{oldCurrent: v3Cur, newCurrent: v4Cur}
		if oldStored[runID] != v3Cur {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE attempt_advice SET definition_hash=? WHERE run_id=?`, v4Cur, runID); err != nil {
			return fmt.Errorf("update attempt_advice %d hash: %w", runID, err)
		}
	}
	return syncAdvisorDecisionSituations(ctx, tx, plan, transitions)
}

func syncAdvisorDecisionSituations(ctx context.Context, tx *sql.Tx, plan *migrationPlan, transitions map[int64]adviceHashTransition) error {
	rows, err := tx.QueryContext(ctx, `SELECT d.id, d.situation FROM decisions d JOIN runs r ON r.id=d.run_id WHERE r.stage='advisor'`)
	if err != nil {
		return err
	}
	type update struct {
		id        int64
		situation string
	}
	var updates []update
	for rows.Next() {
		var id int64
		var situation string
		if err := rows.Scan(&id, &situation); err != nil {
			rows.Close()
			return err
		}
		next, changed, err := convertAttemptAdviceSituation(situation, plan, transitions)
		if err != nil {
			rows.Close()
			return fmt.Errorf("decision %d situation: %w", id, err)
		}
		if changed {
			updates = append(updates, update{id: id, situation: next})
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, u := range updates {
		if _, err := tx.ExecContext(ctx, `UPDATE decisions SET situation=? WHERE id=?`, u.situation, u.id); err != nil {
			return err
		}
	}
	return nil
}

func syncSQLiteSequence(ctx context.Context, src *sql.DB, tx *sql.Tx, _ *migrationPlan) error {
	rows, err := src.QueryContext(ctx, `SELECT name, seq FROM sqlite_sequence`)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return nil
		}
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var seq int64
		if err := rows.Scan(&name, &seq); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE sqlite_sequence SET seq=MAX(seq,?) WHERE name=?`, seq, name)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			if _, err := tx.ExecContext(ctx, `INSERT INTO sqlite_sequence(name,seq) VALUES(?,?)`, name, seq); err != nil {
				return err
			}
		}
	}
	return rows.Err()
}
