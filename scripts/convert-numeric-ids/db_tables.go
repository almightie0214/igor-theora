package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

func copyGoals(ctx context.Context, src *sql.DB, tx *sql.Tx, plan *migrationPlan) error {
	rows, err := src.QueryContext(ctx, `SELECT id,title,spec,summary,defect_of,related_goals,stopped,priority,first_request_order,design,issue,seq,created_at,wiki_request,wiki_failures,issue_card,issue_closed FROM goals ORDER BY seq, id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, title, spec, summary, defectOf, related, design, createdAt, issueCard string
		var stopped, priority, firstOrder, issue, wikiReq, wikiFail, issueClosed int
		var seq sql.NullInt64
		if err := rows.Scan(&id, &title, &spec, &summary, &defectOf, &related, &stopped, &priority, &firstOrder, &design, &issue, &seq, &createdAt, &wikiReq, &wikiFail, &issueCard, &issueClosed); err != nil {
			return err
		}
		if res, ok := reservedGoalMap[id]; ok {
			if _, err := tx.ExecContext(ctx, `UPDATE goals SET created_at=? WHERE id=?`, createdAt, res.id); err != nil {
				return err
			}
			continue
		}
		newID := plan.goalMap[id]
		newDefect, err := mapOptionalTaskRef(defectOf, plan)
		if err != nil {
			return fmt.Errorf("goal %s defect_of: %w", id, err)
		}
		newRelated, err := mapRelatedGoalsJSON(related, plan)
		if err != nil {
			return fmt.Errorf("goal %s related_goals: %w", id, err)
		}
		compare := 0
		if strings.HasPrefix(id, "theora-compare-") {
			compare = 1
		}
		if plan.publishedWiki[id] {
			wikiReq = 0
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO goals(id,title,spec,summary,defect_of,related_goals,stopped,compare,priority,first_request_order,design,issue,seq,created_at,wiki_request,wiki_failures,issue_card,issue_closed)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			newID, title, spec, summary, newDefect, newRelated, stopped, compare, priority, firstOrder, design, issue, seq.Int64, createdAt, wikiReq, wikiFail, issueCard, issueClosed)
		if err != nil {
			return fmt.Errorf("insert goal %s->%s: %w", id, newID, err)
		}
	}
	return rows.Err()
}

func copyTasks(ctx context.Context, src *sql.DB, tx *sql.Tx, plan *migrationPlan) error {
	rows, err := src.QueryContext(ctx, `SELECT goal_id,id,title,spec,touches,allowed,checks,brief,compare,reverts,execution_selected,command_generation,status,attempt,pause_reason,blocked_reason,merged_commit,seq,created_at,updated_at,issue_noted FROM tasks ORDER BY seq, goal_id, id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var oldGoal, oldID, title, spec, touches, allowed, checks, brief, compareJSON, reverts, status, pauseReason, createdAt, updatedAt string
		var blockedReason, mergedCommit sql.NullString
		var execSel, cmdGen, attempt, issueNoted int
		var seq sql.NullInt64
		if err := rows.Scan(&oldGoal, &oldID, &title, &spec, &touches, &allowed, &checks, &brief, &compareJSON, &reverts, &execSel, &cmdGen, &status, &attempt, &pauseReason, &blockedReason, &mergedCommit, &seq, &createdAt, &updatedAt, &issueNoted); err != nil {
			return err
		}
		if res, ok := reservedTaskMap[taskKey{oldGoal, oldID}]; ok {
			if _, err := tx.ExecContext(ctx, `UPDATE tasks SET created_at=?,updated_at=? WHERE goal_id=? AND id=?`, createdAt, updatedAt, res.id, res.id); err != nil {
				return err
			}
			continue
		}
		newGoal := plan.goalMap[oldGoal]
		newID := plan.taskMap[taskKey{oldGoal, oldID}]
		goalReview := 0
		if oldID == "goal-review" {
			goalReview = 1
		}
		newReverts, err := mapOptionalTaskRef(reverts, plan)
		if err != nil {
			return fmt.Errorf("task %s/%s reverts: %w", oldGoal, oldID, err)
		}
		newCompare, err := mapCompareJSON(compareJSON, plan)
		if err != nil {
			return fmt.Errorf("task %s/%s compare: %w", oldGoal, oldID, err)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO tasks(goal_id,id,title,spec,touches,allowed,checks,brief,compare,reverts,goal_review,execution_selected,command_generation,status,attempt,pause_reason,blocked_reason,merged_commit,seq,created_at,updated_at,issue_noted)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			newGoal, newID, title, spec, touches, allowed, checks, brief, newCompare, newReverts, goalReview, execSel, cmdGen, status, attempt, pauseReason, blockedReason, mergedCommit, seq.Int64, createdAt, updatedAt, issueNoted)
		if err != nil {
			return fmt.Errorf("insert task %s/%s->%s/%s: %w", oldGoal, oldID, newGoal, newID, err)
		}
	}
	return rows.Err()
}

func copyTaskClaims(ctx context.Context, src *sql.DB, tx *sql.Tx, plan *migrationPlan) error {
	rows, err := src.QueryContext(ctx, `SELECT goal_id,task_id,path,restart_attempt,at FROM task_claims`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var oldGoal, oldTask, path, at string
		var restartAttempt int
		if err := rows.Scan(&oldGoal, &oldTask, &path, &restartAttempt, &at); err != nil {
			return err
		}
		newGoal, newTask, err := mapGoalTask(oldGoal, oldTask, plan)
		if err != nil {
			return fmt.Errorf("task_claims: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO task_claims(goal_id,task_id,path,restart_attempt,at) VALUES(?,?,?,?,?)`, newGoal, newTask, path, restartAttempt, at); err != nil {
			return err
		}
	}
	return rows.Err()
}

func copyTaskEdges(ctx context.Context, src *sql.DB, tx *sql.Tx, plan *migrationPlan) error {
	rows, err := src.QueryContext(ctx, `SELECT goal_id,from_goal,from_task,to_task FROM task_edges`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var goalID, fromGoal, fromTask, toTask string
		if err := rows.Scan(&goalID, &fromGoal, &fromTask, &toTask); err != nil {
			return err
		}
		newGoal, newTo, err := mapGoalTask(goalID, toTask, plan)
		if err != nil {
			return fmt.Errorf("task_edges target: %w", err)
		}
		newFromGoal, newFromTask, err := mapGoalTask(fromGoal, fromTask, plan)
		if err != nil {
			return fmt.Errorf("task_edges source: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO task_edges(goal_id,from_goal,from_task,to_task) VALUES(?,?,?,?)`, newGoal, newFromGoal, newFromTask, newTo); err != nil {
			return err
		}
	}
	return rows.Err()
}

func copyRuns(ctx context.Context, src *sql.DB, tx *sql.Tx, plan *migrationPlan) error {
	rows, err := src.QueryContext(ctx, `SELECT id,goal_id,task_id,attempt,round,stage,status,failure,started_at,finished_at,worktree,base_commit,candidate_commit,merged_commit,result,progress,model,parent_run FROM runs ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var oldGoal, oldTask, stage, status, startedAt, model string
		var attempt, round int
		var failure, finishedAt, worktree, baseCommit, candCommit, mergedCommit, result, progress sql.NullString
		var parentRun sql.NullInt64
		if err := rows.Scan(&id, &oldGoal, &oldTask, &attempt, &round, &stage, &status, &failure, &startedAt, &finishedAt, &worktree, &baseCommit, &candCommit, &mergedCommit, &result, &progress, &model, &parentRun); err != nil {
			return err
		}
		newGoal, newTask, err := mapGoalTask(oldGoal, oldTask, plan)
		if err != nil {
			return fmt.Errorf("run %d: %w", id, err)
		}
		plan.runs[id] = runInfo{oldGoal: oldGoal, oldTask: oldTask, newGoal: newGoal, newTask: newTask, stage: stage, status: status, finishedAt: finishedAt.String}
		if worktree.Valid && worktree.String != "" {
			worktree.String = mapWorktreePath(worktree.String, plan)
		}
		if result.Valid && result.String != "" {
			converted, err := convertRunResult(stage, oldGoal, id, result.String, plan)
			if err != nil {
				return fmt.Errorf("run %d (%s) result: %w", id, stage, err)
			}
			result.String = converted
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,failure,started_at,finished_at,worktree,base_commit,candidate_commit,merged_commit,result,progress,model,parent_run)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, newGoal, newTask, attempt, round, stage, status, failure, startedAt, finishedAt, worktree, baseCommit, candCommit, mergedCommit, result, progress, model, parentRun)
		if err != nil {
			return fmt.Errorf("insert run %d: %w", id, err)
		}
	}
	return rows.Err()
}

type wikiState struct {
	goals   []string
	commit  string
	dropped bool
}

func copyEventsAndWikiDrops(ctx context.Context, src *sql.DB, tx *sql.Tx, plan *migrationPlan) error {
	rows, err := src.QueryContext(ctx, `SELECT seq,run_id,at,kind,payload FROM events ORDER BY seq`)
	if err != nil {
		return err
	}
	defer rows.Close()
	wikis := map[int64]*wikiState{}
	for rows.Next() {
		var seq, runID int64
		var at, kind, payload string
		if err := rows.Scan(&seq, &runID, &at, &kind, &payload); err != nil {
			return err
		}
		if kind == "note" {
			if plan.runs[runID].stage == "wiki" {
				trackWikiNote(wikis, runID, payload)
			}
			converted, err := convertEventNote(payload, plan)
			if err != nil {
				return fmt.Errorf("event %d note: %w", seq, err)
			}
			payload = converted
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO events(seq,run_id,at,kind,payload) VALUES(?,?,?,?,?)`, seq, runID, at, kind, payload); err != nil {
			return fmt.Errorf("insert event %d: %w", seq, err)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return dropUnpublishedWikiRuns(ctx, tx, wikis, plan)
}

func trackWikiNote(wikis map[int64]*wikiState, runID int64, payload string) {
	var note struct {
		Goals   []string `json:"wiki_goals"`
		Commit  string   `json:"wiki_commit"`
		Dropped bool     `json:"wiki_dropped"`
	}
	if json.Unmarshal([]byte(payload), &note) != nil {
		return
	}
	st := wikis[runID]
	if st == nil {
		st = &wikiState{}
		wikis[runID] = st
	}
	if len(note.Goals) > 0 {
		st.goals = note.Goals
	}
	if note.Commit != "" {
		st.commit = note.Commit
	}
	if note.Dropped {
		st.dropped = true
	}
}

func dropUnpublishedWikiRuns(ctx context.Context, tx *sql.Tx, wikis map[int64]*wikiState, plan *migrationPlan) error {
	for runID, st := range wikis {
		info := plan.runs[runID]
		if info.stage != "wiki" || info.status != "succeeded" || st.commit == "" || st.dropped {
			continue
		}
		at := info.finishedAt
		if at == "" {
			at = "1970-01-01T00:00:00Z"
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note','{"wiki_dropped":true}')`, runID, at); err != nil {
			return fmt.Errorf("append wiki_dropped note for run %d: %w", runID, err)
		}
		plan.dropWikiRuns = append(plan.dropWikiRuns, runID)
	}
	return nil
}

func copyUsage(ctx context.Context, src *sql.DB, tx *sql.Tx, plan *migrationPlan) error {
	rows, err := src.QueryContext(ctx, `SELECT id,at,kind,run_id,owner_run,goal_id,task_id,stage,provider,account,model,effort,tier,status,input,cached_input,output,cache_write_5m,cache_write_1h,cache_result,cache_kept,prev_input,estimated_usd FROM usage ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var at, kind, oldGoal, oldTask, stage string
		var runID, ownerRun, input, cached, output, cw5m, cw1h, prevInput sql.NullInt64
		var provider, account, model, effort, tier, status, cacheResult sql.NullString
		var cacheKept int
		var estUSD sql.NullFloat64
		if err := rows.Scan(&id, &at, &kind, &runID, &ownerRun, &oldGoal, &oldTask, &stage, &provider, &account, &model, &effort, &tier, &status, &input, &cached, &output, &cw5m, &cw1h, &cacheResult, &cacheKept, &prevInput, &estUSD); err != nil {
			return err
		}
		newGoal, newTask, err := resolveUsageGoalTask(oldGoal, oldTask, runID, ownerRun, plan)
		if err != nil {
			return fmt.Errorf("usage %d: %w", id, err)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO usage(id,at,kind,run_id,owner_run,goal_id,task_id,stage,provider,account,model,effort,tier,status,input,cached_input,output,cache_write_5m,cache_write_1h,cache_result,cache_kept,prev_input,estimated_usd)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, at, kind, runID, ownerRun, newGoal, newTask, stage, provider, account, model, effort, tier, status, input, cached, output, cw5m, cw1h, cacheResult, cacheKept, prevInput, estUSD)
		if err != nil {
			return fmt.Errorf("insert usage %d: %w", id, err)
		}
	}
	return rows.Err()
}

func resolveUsageGoalTask(oldGoal, oldTask string, runID, ownerRun sql.NullInt64, plan *migrationPlan) (sql.NullString, sql.NullString, error) {
	if oldGoal != "" && oldTask != "" {
		g, t, err := mapGoalTask(oldGoal, oldTask, plan)
		return sql.NullString{String: g, Valid: true}, sql.NullString{String: t, Valid: true}, err
	}
	if !runID.Valid {
		return sql.NullString{}, sql.NullString{}, nil
	}
	ownerID := ownerRun.Int64
	if !ownerRun.Valid {
		ownerID = runID.Int64
	}
	info, ok := plan.runs[ownerID]
	if !ok {
		return sql.NullString{}, sql.NullString{}, fmt.Errorf("owner_run %d not found", ownerID)
	}
	return sql.NullString{String: info.newGoal, Valid: true}, sql.NullString{String: info.newTask, Valid: true}, nil
}

func copyDecisions(ctx context.Context, src *sql.DB, tx *sql.Tx, plan *migrationPlan) error {
	rows, err := src.QueryContext(ctx, `SELECT id,run_id,goal_id,task_id,call_id,situation,choice,reason,paths,source_decision,source_input,at FROM decisions ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, runID int64
		var oldGoal, oldTask, callID, situation, choice, reason, paths, at string
		var srcDec, srcIn sql.NullInt64
		if err := rows.Scan(&id, &runID, &oldGoal, &oldTask, &callID, &situation, &choice, &reason, &paths, &srcDec, &srcIn, &at); err != nil {
			return err
		}
		newGoal, newTask, err := mapGoalTask(oldGoal, oldTask, plan)
		if err != nil {
			return fmt.Errorf("decision %d: %w", id, err)
		}
		if plan.runs[runID].stage == "advisor" && choice != "" {
			choice, err = convertAdvisorSplitJSON(choice, oldGoal, plan)
			if err != nil {
				return fmt.Errorf("decision %d choice: %w", id, err)
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO decisions(id,run_id,goal_id,task_id,call_id,situation,choice,reason,paths,source_decision,source_input,at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, id, runID, newGoal, newTask, callID, situation, choice, reason, paths, srcDec, srcIn, at)
		if err != nil {
			return fmt.Errorf("insert decision %d: %w", id, err)
		}
	}
	return rows.Err()
}

func copyVerbatimTables(ctx context.Context, src *sql.DB, tx *sql.Tx, _ *migrationPlan) error {
	specs := []struct {
		selectSQL, insertSQL string
		cols                 int
	}{
		{`SELECT id,run_id,call_id,question,context,source_decision,at FROM advisor_questions ORDER BY id`, `INSERT INTO advisor_questions(id,run_id,call_id,question,context,source_decision,at) VALUES(?,?,?,?,?,?,?)`, 7},
		{`SELECT run_id,decision_id,question_id,advice_run FROM advisor_requests`, `INSERT INTO advisor_requests(run_id,decision_id,question_id,advice_run) VALUES(?,?,?,?)`, 4},
		{`SELECT question_id,run_id,started_at,deadline,ended_at FROM answer_waits`, `INSERT INTO answer_waits(question_id,run_id,started_at,deadline,ended_at) VALUES(?,?,?,?,?)`, 5},
		{`SELECT run_id,definition_hash,command_generation,at,applied_decision,applied_verdict,applied_at FROM attempt_advice`, `INSERT INTO attempt_advice(run_id,definition_hash,command_generation,at,applied_decision,applied_verdict,applied_at) VALUES(?,?,?,?,?,?,?)`, 7},
		{`SELECT provider,observed_at,plan,credits,windows,error,error_at,credit_state FROM quotas`, `INSERT INTO quotas(provider,observed_at,plan,credits,windows,error,error_at,credit_state) VALUES(?,?,?,?,?,?,?,?)`, 8},
		{`SELECT seq,account_key,at,kind,windows,plan,credits,credit_state,error FROM quota_observations ORDER BY seq`, `INSERT INTO quota_observations(seq,account_key,at,kind,windows,plan,credits,credit_state,error) VALUES(?,?,?,?,?,?,?,?,?)`, 9},
	}
	for _, sp := range specs {
		if err := copySimpleTable(ctx, src, tx, sp.selectSQL, sp.insertSQL, sp.cols); err != nil {
			return err
		}
	}
	return nil
}

func copySimpleTable(ctx context.Context, src *sql.DB, tx *sql.Tx, selectSQL, insertSQL string, cols int) error {
	rows, err := src.QueryContext(ctx, selectSQL)
	if err != nil {
		return err
	}
	defer rows.Close()
	vals := make([]any, cols)
	ptrs := make([]any, cols)
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, insertSQL, vals...); err != nil {
			return err
		}
	}
	return rows.Err()
}

func copyHumanQuestions(ctx context.Context, src *sql.DB, tx *sql.Tx, plan *migrationPlan) error {
	rows, err := src.QueryContext(ctx, `SELECT id,advisor_run,goal_id,task_id,summary,instruction,reason,category,at FROM human_questions ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, advRun int64
		var oldGoal, oldTask, summary, instruction, reason, category, at string
		if err := rows.Scan(&id, &advRun, &oldGoal, &oldTask, &summary, &instruction, &reason, &category, &at); err != nil {
			return err
		}
		newGoal, newTask, err := mapGoalTask(oldGoal, oldTask, plan)
		if err != nil {
			return fmt.Errorf("human_questions %d: %w", id, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO human_questions(id,advisor_run,goal_id,task_id,summary,instruction,reason,category,at) VALUES(?,?,?,?,?,?,?,?,?)`, id, advRun, newGoal, newTask, summary, instruction, reason, category, at); err != nil {
			return err
		}
	}
	return rows.Err()
}

func copyTaskInputs(ctx context.Context, src *sql.DB, tx *sql.Tx, plan *migrationPlan) error {
	rows, err := src.QueryContext(ctx, `SELECT id,goal_id,task_id,kind,body,created_at,source_turn,source_decision,source_question,source_run,delivered_run FROM task_inputs ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var oldGoal, oldTask, kind, body, createdAt string
		var srcTurn, srcDec, srcQ, srcRun, delivRun sql.NullInt64
		if err := rows.Scan(&id, &oldGoal, &oldTask, &kind, &body, &createdAt, &srcTurn, &srcDec, &srcQ, &srcRun, &delivRun); err != nil {
			return err
		}
		newGoal, newTask, err := mapGoalTask(oldGoal, oldTask, plan)
		if err != nil {
			return fmt.Errorf("task_inputs %d: %w", id, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO task_inputs(id,goal_id,task_id,kind,body,created_at,source_turn,source_decision,source_question,source_run,delivered_run) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, id, newGoal, newTask, kind, body, createdAt, srcTurn, srcDec, srcQ, srcRun, delivRun); err != nil {
			return err
		}
	}
	return rows.Err()
}

func copyChatMarks(ctx context.Context, src *sql.DB, tx *sql.Tx, plan *migrationPlan) error {
	rows, err := src.QueryContext(ctx, `SELECT key,goal_id,task_id,at FROM chat_marks`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key, at string
		var oldGoal, oldTask sql.NullString
		if err := rows.Scan(&key, &oldGoal, &oldTask, &at); err != nil {
			return err
		}
		newKey, err := mapChatMarkKey(key, plan)
		if err != nil {
			return fmt.Errorf("chat_marks %q: %w", key, err)
		}
		if oldGoal.Valid && oldGoal.String != "" && oldTask.Valid && oldTask.String != "" {
			g, t, err := mapGoalTask(oldGoal.String, oldTask.String, plan)
			if err != nil {
				return fmt.Errorf("chat_marks %q ref: %w", key, err)
			}
			oldGoal.String, oldTask.String = g, t
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO chat_marks(key,goal_id,task_id,at) VALUES(?,?,?,?)`, newKey, oldGoal, oldTask, at); err != nil {
			return fmt.Errorf("insert chat_marks %q->%q: %w", key, newKey, err)
		}
	}
	return rows.Err()
}

func copyRunControl(ctx context.Context, src *sql.DB, tx *sql.Tx, _ *migrationPlan) error {
	var autoStart, cmdGen int64
	err := src.QueryRowContext(ctx, `SELECT auto_start,command_generation FROM run_control WHERE id=1`).Scan(&autoStart, &cmdGen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE run_control SET auto_start=?,command_generation=? WHERE id=1`, autoStart, cmdGen)
	return err
}

func copyLandingCheckCancels(ctx context.Context, src *sql.DB, tx *sql.Tx, plan *migrationPlan) error {
	rows, err := src.QueryContext(ctx, `SELECT request_seq,goal_id,at FROM landing_check_cancels`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var reqSeq int64
		var oldGoal, at string
		if err := rows.Scan(&reqSeq, &oldGoal, &at); err != nil {
			return err
		}
		newGoal, ok := plan.goalMap[oldGoal]
		if !ok {
			return fmt.Errorf("landing_check_cancels: unknown goal %q", oldGoal)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO landing_check_cancels(request_seq,goal_id,at) VALUES(?,?,?)`, reqSeq, newGoal, at); err != nil {
			return err
		}
	}
	return rows.Err()
}

func copyDesignAttachments(ctx context.Context, src *sql.DB, tx *sql.Tx, _ *migrationPlan) error {
	return copySimpleTable(ctx, src, tx,
		`SELECT id,turn_id,name,mime,size,data FROM design_attachments ORDER BY id`,
		`INSERT INTO design_attachments(id,turn_id,name,mime,size,data) VALUES(?,?,?,?,?,?)`, 6)
}

func recomputeAttemptAdviceHashes(ctx context.Context, _ *sql.DB, tx *sql.Tx, plan *migrationPlan) error {
	rows, err := tx.QueryContext(ctx, `SELECT a.run_id,
 json_array(g.title,g.spec,g.design,t.title,t.spec,t.touches,t.allowed,t.checks,t.brief,t.compare,t.reverts,
 (SELECT json_group_array(json_array(from_goal,from_task)) FROM (SELECT from_goal,from_task FROM task_edges WHERE goal_id=t.goal_id AND to_task=t.id ORDER BY from_goal,from_task)))
 FROM attempt_advice a JOIN runs r ON r.id=a.run_id JOIN tasks t ON t.goal_id=r.goal_id AND t.id=r.task_id JOIN goals g ON g.id=t.goal_id`)
	if err != nil {
		return fmt.Errorf("compute attempt_advice hashes: %w", err)
	}
	hashes := map[int64]string{}
	for rows.Next() {
		var runID int64
		var definition string
		if err := rows.Scan(&runID, &definition); err != nil {
			rows.Close()
			return err
		}
		hashes[runID] = fmt.Sprintf("%x", sha256.Sum256([]byte(definition)))
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for runID, hash := range hashes {
		if _, err := tx.ExecContext(ctx, `UPDATE attempt_advice SET definition_hash=? WHERE run_id=?`, hash, runID); err != nil {
			return fmt.Errorf("update attempt_advice %d hash: %w", runID, err)
		}
	}
	return syncAdvisorDecisionSituations(ctx, tx, plan, hashes)
}

func syncAdvisorDecisionSituations(ctx context.Context, tx *sql.Tx, plan *migrationPlan, hashes map[int64]string) error {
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
		next, changed, err := convertAttemptAdviceSituation(situation, plan, hashes)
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
