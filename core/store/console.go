package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
)

func jsonRows(db queryer, query string, args ...any) ([]json.RawMessage, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []json.RawMessage{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		result = append(result, raw)
	}
	return result, rows.Err()
}

type Project struct {
	Repo string `json:"repo"`
	Name string `json:"name"`
}

func (s *Store) Projects() ([]Project, error) {
	rows, err := s.db.Query("SELECT repo FROM tasks UNION SELECT repo FROM conversations ORDER BY repo")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Project{}
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.Repo); err != nil {
			return nil, err
		}
		p.Name = filepath.Base(p.Repo)
		result = append(result, p)
	}
	return result, rows.Err()
}

const decisionJSON = `json_object('id',d.rowid,'kind',d.kind,'task',d.task_id,'round',d.round,'actor',d.actor,'situation',d.situation,
 'choice',d.choice,'summary',d.choice,'reason',d.reason,'recorded_at',d.recorded_at,'read',json(iif(d.notified,'true','false')))`

const taskDecisions = "SELECT " + decisionJSON + " FROM decisions d WHERE task_id=? ORDER BY rowid"
const taskMessages = `SELECT json_object('id',id,'conversation_id',conversation_id,'conversation_title',(SELECT title FROM conversations WHERE id=messages.conversation_id),'body',body,'recorded_at',recorded_at,'delivered_at',delivered_at) FROM messages WHERE task_id=? ORDER BY id`

func (s *Store) Inbox(project string, unread bool, before int64) ([]json.RawMessage, error) {
	return jsonRows(s.db, "SELECT json_set("+decisionJSON+",'$.origin_conversation',t.origin_conversation)"+` FROM decisions d JOIN tasks t ON t.id=d.task_id
 WHERE (?1='' OR t.repo=?1) AND (NOT ?2 OR d.notified=0) AND (?3=0 OR d.rowid<?3) ORDER BY d.rowid DESC LIMIT 200`, project, unread, before)
}
func (s *Store) ReadInbox(ids []int64, all bool, project string) error {
	if all {
		_, err := s.exec("UPDATE decisions SET notified=1 WHERE notified=0 AND (?1='' OR task_id IN (SELECT id FROM tasks WHERE repo=?1))", project)
		return err
	}
	_, err := s.exec("UPDATE decisions SET notified=1 WHERE rowid IN (SELECT value FROM json_each(?))", jsonText{ids})
	return err
}
func (s *Store) Accounts() ([]json.RawMessage, error) {
	return jsonRows(s.db, `SELECT json_object('provider',provider,'account',account,'state',json(state),'windows',
 (SELECT json_group_array(json_object('label',value->>'label','remaining_percent',100-(value->>'used_percent'),
 'resets_at',nullif(value->>'resets_at','0001-01-01T00:00:00Z'))) FROM json_each(quota,'$.windows')))
 FROM accounts ORDER BY provider,account`)
}

const contextRatio = `(SELECT 1.0*u.input/nullif(m.context_window,0) FROM usage u LEFT JOIN models m USING(provider,model)
 WHERE u.session_id=s.id ORDER BY u.rowid DESC LIMIT 1)`
const sessionEvents = ` FROM events e WHERE e.task_id=s.task_id AND e.transcript_path=s.checkpoint_path`
const consoleSessions = `SELECT json_object('id',s.id,'role',s.role,'piece',s.piece_id,'round',s.round,'started_at',started_at,'ended_at',ended_at,'end_reason',end_reason,
 'transcript_path',checkpoint_path,'context_tokens',u.input,'context_window',m.context_window,'context_usage',1.0*u.input/nullif(m.context_window,0),
 'tokens',(SELECT sum(input+output) FROM usage WHERE session_id=s.id),'cache_percent',(SELECT CASE WHEN count(*)=count(cached_input)
 THEN 100.0*sum(cached_input)/nullif(sum(input),0) END FROM usage WHERE session_id=s.id),
 'compactions',(SELECT count(*)` + sessionEvents + ` AND kind='compaction')) FROM sessions s
 LEFT JOIN usage u ON u.rowid=(SELECT max(rowid) FROM usage WHERE session_id=s.id)
 LEFT JOIN models m USING(provider,model) WHERE s.task_id=? ORDER BY s.id`

const consolePieces = `SELECT json_object('id',p.id,'round',p.round,'description',description,'acceptance',json(iif(acceptance,'true','false')),
 'status',status,'start_snapshot',start_snapshot,'end_snapshot',end_snapshot,'report',json(report),'commands',json(commands),
 'session_id',s.id,'started_at',s.started_at,'ended_at',s.ended_at,'context_usage',` + contextRatio + `,
 'last_command',(SELECT json_object('summary',summary,'recorded_at',recorded_at)` + sessionEvents + `
 AND e.kind='function_call_output' AND
 (SELECT substr(call.summary,1,instr(call.summary||' ',' ')-1) FROM events call WHERE call.task_id=e.task_id AND
 call.transcript_path=e.transcript_path AND call.kind='function_call' AND call.id<e.id ORDER BY call.id DESC LIMIT 1)='shell'
 ORDER BY e.id DESC LIMIT 1))
 FROM pieces p LEFT JOIN sessions s ON s.id=(SELECT max(id) FROM sessions WHERE task_id=p.task_id AND piece_id=p.id AND role='implementer')
 WHERE p.task_id=? ORDER BY p.round,p.rowid`

const consoleCoordinator = `SELECT json_object('id',s.id,'started_at',s.started_at,'context_usage',` + contextRatio + `,
 'last_tool',(SELECT json_object('name',substr(summary,1,instr(summary||' ',' ')-1),'recorded_at',recorded_at)` + sessionEvents + `
 AND kind='function_call' ORDER BY id DESC LIMIT 1)) FROM sessions s WHERE task_id=? AND role='orchestrator' ORDER BY s.id DESC LIMIT 1`

type ConsoleDetail struct {
	Origin        *TaskOrigin       `json:"origin"`
	Summary       TaskSummary       `json:"summary"`
	Spec          json.RawMessage   `json:"spec"`
	Rounds        []json.RawMessage `json:"rounds"`
	Pieces        []json.RawMessage `json:"pieces"`
	Sessions      []json.RawMessage `json:"sessions"`
	Decisions     []json.RawMessage `json:"decisions"`
	Messages      []json.RawMessage `json:"messages"`
	Usage         []json.RawMessage `json:"usage"`
	Coordinator   json.RawMessage   `json:"coordinator"`
	Acceptance    json.RawMessage   `json:"acceptance"`
	Landing       json.RawMessage   `json:"landing"`
	ProviderError *providerError    `json:"provider_error"`
}

func (s *Store) ConsoleDetail(ctx context.Context, id string) (ConsoleDetail, error) {
	var d ConsoleDetail
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return d, err
	}
	defer tx.Rollback()
	tasks, err := summaries(tx, id, "")
	if err != nil {
		return d, err
	}
	if len(tasks) == 0 {
		return d, sql.ErrNoRows
	}
	d.Summary = tasks[0]
	var spec []byte
	if err := tx.QueryRow("SELECT spec FROM tasks WHERE id=?", id).Scan(&spec); err != nil {
		return d, err
	}
	d.Spec = spec
	d.Origin, err = taskOrigin(tx, id)
	if err != nil {
		return d, err
	}
	for _, q := range []struct {
		dst   *[]json.RawMessage
		query string
	}{
		{&d.Rounds, `SELECT json_object('number',number,'started_at',started_at,'ended_at',ended_at,'candidate_snapshot',candidate_snapshot,
 'intervention_stage',intervention_stage,'verdict',json(verdict)) FROM rounds WHERE task_id=? ORDER BY number`},
		{&d.Pieces, consolePieces}, {&d.Sessions, consoleSessions}, {&d.Decisions, taskDecisions},
		{&d.Messages, taskMessages},
		{&d.Usage, `SELECT json_object('role',role,'tokens',sum(input+output)) FROM usage WHERE task_id=? GROUP BY role ORDER BY role`},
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
		{&d.Coordinator, consoleCoordinator},
		{&d.Acceptance, `SELECT json_object('command',command,'snapshot',snapshot,'pinned_at',pinned_at) FROM acceptance WHERE task_id=?`},
		{&d.Landing, `SELECT json_object('round',round,'repository',repository,'complete',json(iif(complete,'true','false')),'base_branch',base_branch,
 'commit_hash',commit_hash,'push_result',push_result,'worktree_action',worktree_action,'backup_snapshot',backup_snapshot,'recorded_at',recorded_at) FROM landings WHERE task_id=?`},
	} {
		rows, err := jsonRows(tx, q.query, id)
		if err != nil {
			return d, err
		}
		if len(rows) > 0 {
			*q.dst = rows[0]
		}
	}
	d.ProviderError, err = lastProviderError(tx, id)
	return d, err
}

type providerError struct {
	Session int64  `json:"session"`
	Time    string `json:"recorded_at"`
	Summary string `json:"summary"`
}

var responseEnd = regexp.MustCompile(`^[^,]*, [0-9]+ items( |$)`)

func lastProviderError(tx *sql.Tx, id string) (*providerError, error) {
	rows, err := tx.Query(`SELECT s.id,e.recorded_at,e.summary FROM sessions s JOIN events e ON e.id=(
 SELECT id FROM events WHERE task_id=s.task_id AND transcript_path=s.checkpoint_path AND kind='model_response' ORDER BY id DESC LIMIT 1)
 WHERE s.task_id=? ORDER BY e.id DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e providerError
		if err := rows.Scan(&e.Session, &e.Time, &e.Summary); err != nil {
			return nil, err
		}
		if prefix := responseEnd.FindString(e.Summary); prefix != "" && strings.TrimSpace(e.Summary[len(prefix):]) != "" {
			return &e, nil
		}
	}
	return nil, rows.Err()
}
func (s *Store) TranscriptPath(task string, id int64) (string, error) {
	var path string
	err := s.db.QueryRow("SELECT checkpoint_path FROM sessions WHERE task_id=? AND id=?", task, id).Scan(&path)
	return path, err
}

type TranscriptEvents struct {
	Compactions map[string][]string
	ShellCalls  map[string][]int64
}

func (s *Store) TranscriptEvents(task, path string) (TranscriptEvents, error) {
	out := TranscriptEvents{Compactions: map[string][]string{}, ShellCalls: map[string][]int64{}}
	rows, err := s.db.Query(`SELECT id,kind,summary,recorded_at FROM events WHERE task_id=? AND transcript_path=?
 AND (kind='compaction' OR (kind='function_call' AND substr(summary,1,6)='shell ')) ORDER BY id`, task, path)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var kind, summary, at string
		if err := rows.Scan(&id, &kind, &summary, &at); err != nil {
			return out, err
		}
		if kind == "function_call" {
			call := strings.TrimPrefix(summary, "shell ")
			out.ShellCalls[call] = append(out.ShellCalls[call], id)
		} else if _, key, ok := strings.Cut(summary, ", items "); ok {
			out.Compactions[key] = append(out.Compactions[key], at)
		}
	}
	return out, rows.Err()
}

type DiffRange struct {
	Base   string `json:"base"`
	End    string `json:"end"`
	RunDir string `json:"-"`
}

func (s *Store) DiffRange(task, piece string) (DiffRange, error) {
	var d DiffRange
	if piece != "" {
		err := s.db.QueryRow(`SELECT coalesce(run_dir,''),coalesce(start_snapshot,''),coalesce(end_snapshot,'')
 FROM pieces JOIN tasks ON tasks.id=pieces.task_id WHERE task_id=? AND pieces.id=?`, task, piece).Scan(&d.RunDir, &d.Base, &d.End)
		return d, err
	}
	err := s.db.QueryRow(`SELECT coalesce(run_dir,''),coalesce(json_extract(checkout,'$.Base'),''),coalesce((
 SELECT snapshot FROM (
 SELECT e.id AS seq,r.candidate_snapshot AS snapshot FROM rounds r JOIN events e ON e.task_id=r.task_id AND e.round=r.number AND e.kind='round_end' AND e.summary=r.candidate_snapshot WHERE r.task_id=t.id
 UNION ALL SELECT e.id,p.end_snapshot FROM pieces p JOIN events e ON e.task_id=p.task_id AND e.piece_id=p.id AND e.kind='piece' AND substr(e.summary,-length(p.end_snapshot)-1)=' '||p.end_snapshot WHERE p.task_id=t.id AND p.end_snapshot!='')
 ORDER BY seq DESC LIMIT 1),'') FROM tasks t WHERE id=?`, task).Scan(&d.RunDir, &d.Base, &d.End)
	return d, err
}
