package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
)

func jsonRows(db queryer, query string, args ...any) ([]json.RawMessage, error) {
	return readRows(db, query, func(r *sql.Rows, v *json.RawMessage) error { return r.Scan((*[]byte)(v)) }, args...)
}

type Project struct {
	Repo string `json:"repo"`
	Name string `json:"name"`
}

// Projects lists the one used last first.
func (s *Store) Projects() ([]Project, error) {
	return readRows(s.db, `SELECT coalesce(t.repo,c.repo,i.repo) AS project FROM item_lifetimes i LEFT JOIN tasks t ON t.id=i.id LEFT JOIN conversations c ON c.id=i.id
 WHERE project IS NOT NULL GROUP BY project ORDER BY max(i.opened_at) DESC,project`, func(r *sql.Rows, p *Project) error {
		err := r.Scan(&p.Repo)
		p.Name = filepath.Base(p.Repo)
		return err
	})
}

const decisionJSON = `json_patch(json_object('id',d.rowid,'kind',d.kind,'task',d.task_id,'round',d.round,
 'choice',d.choice,'recorded_at',d.recorded_at,'read',json(iif(d.notified,'true','false'))),
 iif(d.kind='stop' AND d.choice='canceled','{}',json_object('actor',d.actor,'situation',d.situation,'reason',d.reason)))`

const taskDecisions = "SELECT " + decisionJSON + " FROM decisions d WHERE task_id=? ORDER BY rowid"
const inboxKind = "kind IN ('intervention','landing','stop')"
const taskMessages = `SELECT json_object('id',id,'conversation_id',conversation_id,'conversation_title',(SELECT title FROM conversations WHERE id=messages.conversation_id),'body',body,'recorded_at',recorded_at,'delivered_at',delivered_at) FROM messages WHERE task_id=? ORDER BY id`

func (s *Store) Inbox(project string, unread bool, before int64) ([]json.RawMessage, error) {
	return jsonRows(s.db, `SELECT json_set(`+decisionJSON+`,'$.origin_conversation',t.origin_conversation,'$.task_title',t.spec->>'title') FROM decisions d JOIN tasks t ON t.id=d.task_id
 WHERE `+inboxKind+` AND (?1='' OR t.repo=?1) AND (NOT ?2 OR d.notified=0) AND (?3=0 OR d.rowid<?3) ORDER BY d.rowid DESC LIMIT 200`, project, unread, before)
}
func (s *Store) ReadInbox(ids []int64, all bool, project string) error {
	if all {
		_, err := s.exec("UPDATE decisions SET notified=1 WHERE "+inboxKind+" AND notified=0 AND (?1='' OR task_id IN (SELECT id FROM tasks WHERE repo=?1))", project)
		return err
	}
	_, err := s.exec("UPDATE decisions SET notified=1 WHERE "+inboxKind+" AND rowid IN (SELECT value FROM json_each(?))", jsonText{ids})
	return err
}

// Usage records public IDs; only the current definition's catalog survives reconciliation.
const contextRatio = `(SELECT 1.0*u.input/nullif(m.context_window,0) FROM usage u LEFT JOIN provider_models m
 ON m.model=u.model AND (m.provider=u.provider OR (u.provider GLOB 'custom:*' AND m.provider GLOB u.provider||'@*'))
 WHERE u.session_id=s.id ORDER BY u.rowid DESC LIMIT 1)`
const sessionEvents = ` FROM events e WHERE e.task_id=s.task_id AND e.transcript_path=s.checkpoint_path`

const consoleSessions = `SELECT json_object('id',s.id,'role',s.role,'piece',s.piece_id,'started_at',started_at,'ended_at',ended_at,
 'usage',` + sessionTotals + `) FROM sessions s WHERE s.task_id=? ORDER BY s.id`

const pieceRounds = `(SELECT json_group_array(round ORDER BY round) FROM piece_rounds WHERE task_id=p.task_id AND piece_id=p.id)`

const pieceFields = `'id',p.id,'rounds',` + pieceRounds + `,'description',description,
 'usage',` + pieceTotals + `, 'usage_by_round',(SELECT json_group_object(round,json(total)) FROM
   (SELECT round,` + usageTotals + ` AS total FROM usage WHERE task_id=p.task_id AND piece_id=p.id GROUP BY round)), 'status',status`

const consolePieces = `SELECT json_object(` + pieceFields + `,'start_snapshot',start_snapshot,'end_snapshot',end_snapshot,'report',json(report),'commands',json(commands),
 'started_at',s.started_at,'ended_at',s.ended_at,'context_usage',` + contextRatio + `,
 'last_command',(SELECT json_object('summary',summary)` + sessionEvents + `
 AND e.piece_id=p.id AND e.kind='function_call_output' AND
 (SELECT substr(call.summary,1,instr(call.summary||' ',' ')-1) FROM events call WHERE call.task_id=e.task_id AND
 call.transcript_path=e.transcript_path AND call.kind='function_call' AND call.id<e.id ORDER BY call.id DESC LIMIT 1)='shell'
 ORDER BY e.id DESC LIMIT 1))
 FROM pieces p LEFT JOIN sessions s ON s.id=(SELECT max(id) FROM sessions s WHERE s.task_id=p.task_id AND s.role='implementer' AND s.piece_id=p.id)
 WHERE p.task_id=? ORDER BY p.rowid`

const consoleStage = `SELECT json_object('name',t.stage_name,'started_at',t.stage_started_at,'session_id',s.id,'check_name',t.stage_check,'context_usage',` + contextRatio + `,
 'last_tool',(SELECT json_object('name',substr(summary,1,instr(summary||' ',' ')-1))` + sessionEvents + `
 AND kind='function_call' ORDER BY id DESC LIMIT 1))
 FROM tasks t LEFT JOIN sessions s ON s.id=t.stage_session_id WHERE t.id=? AND t.stage_name IS NOT NULL`

type ConsoleDetail struct {
	Controls         json.RawMessage   `json:"controls"`
	Review           json.RawMessage   `json:"review"`
	Meter            json.RawMessage   `json:"meter"`
	Pending          bool              `json:"landing_pending"`
	Roles            []RoleUsage       `json:"roles"`
	Origin           *TaskOrigin       `json:"origin"`
	Summary          TaskSummary       `json:"summary"`
	Rounds           []json.RawMessage `json:"rounds"`
	Pieces           []json.RawMessage `json:"pieces"`
	Sessions         []json.RawMessage `json:"sessions"`
	Decisions        []json.RawMessage `json:"decisions"`
	Messages         []json.RawMessage `json:"messages"`
	Stage            json.RawMessage   `json:"stage"`
	Landing          json.RawMessage   `json:"landing"`
	ProviderSwitches []json.RawMessage `json:"provider_switches"`
}

func (s *Store) ConsoleDetail(ctx context.Context, id string) (ConsoleDetail, error) {
	var d ConsoleDetail
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return d, err
	}
	defer tx.Rollback()
	tasks, err := s.summaries(tx, "WHERE id=? AND NOT archived", id)
	if err != nil {
		return d, err
	}
	if len(tasks) == 0 {
		return d, sql.ErrNoRows
	}
	d.Summary = tasks[0]
	err = tx.QueryRow(`SELECT CAST(spec->'controls' AS BLOB),CAST(review AS BLOB),CAST(CASE WHEN ? AND meter->>'started_at' IS NOT NULL THEN
 json_set(meter,'$.elapsed_ns',(meter->>'elapsed_ns')+max(0,cast((julianday(?3)-julianday(meter->>'started_at'))*86400000000000 AS INTEGER)),'$.sampled_at',?3)
 ELSE meter END AS BLOB),landing_pending FROM tasks JOIN item_lifetimes USING(id) WHERE id=?2`, d.Summary.Display == "running" || d.Summary.Display == "landing", id, stamp()).Scan(&d.Controls, &d.Review, &d.Meter, &d.Pending)
	if err != nil {
		return d, err
	}
	d.Roles, err = roleUsage(tx, id)
	if err != nil {
		return d, err
	}
	d.Origin, err = taskOrigin(tx, id)
	if err != nil {
		return d, err
	}
	for _, q := range []struct {
		dst   *[]json.RawMessage
		query string
	}{
		{&d.Rounds, `SELECT json_object('number',number,'usage',` + roundTotals + `,'started_at',started_at,'ended_at',ended_at,'candidate_snapshot',candidate_snapshot,
 'intervention_stage',intervention_stage,'verdict',json(verdict)) FROM rounds r WHERE task_id=? ORDER BY number`},
		{&d.Pieces, consolePieces}, {&d.Sessions, consoleSessions}, {&d.Decisions, taskDecisions},
		{&d.Messages, taskMessages},
		{&d.ProviderSwitches, `SELECT json_object('id',id,'summary',summary,'recorded_at',recorded_at,
 'attempt_accounts',(SELECT json_group_array(value->>'account') FROM json_each(data,'$.tried')))
 FROM events WHERE task_id=? AND kind IN ('model_response','memo_model_response')
 AND data->>'status' IN ('completed','incomplete') AND json_array_length(data,'$.tried')>0 ORDER BY id`},
	} {
		*q.dst, err = jsonRows(tx, q.query, id)
		if err != nil {
			return d, err
		}
	}
	for _, q := range []struct {
		dst   *json.RawMessage
		query string
	}{
		{&d.Stage, consoleStage},
		{&d.Landing, `SELECT json_object('round',round,'complete',json(iif(complete,'true','false')),'base_branch',base_branch,
 'targets',json(targets),'commit_hash',commit_hash,'push_result',push_result,'worktree_action',worktree_action,'backup_snapshot',backup_snapshot,'recorded_at',recorded_at) FROM landings WHERE task_id=?`},
	} {
		rows, err := jsonRows(tx, q.query, id)
		if err != nil {
			return d, err
		}
		if len(rows) > 0 {
			*q.dst = rows[0]
		}
	}
	return d, nil
}
