package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

type Event struct {
	ID           int64           `json:"id"`
	Task         string          `json:"task"`
	Conversation string          `json:"conversation,omitempty"`
	Data         json.RawMessage `json:"data,omitempty"`
	Round        *int            `json:"round"`
	Piece        *string         `json:"piece"`
	Role         string          `json:"role"`
	Kind         string          `json:"kind"`
	Summary      string          `json:"summary"`
	RecordedAt   string          `json:"recorded_at"`
}

func (s *Store) Events(after int64, limit int) ([]Event, error) {
	return s.events("id>? ORDER BY id LIMIT ?", after, limit)
}

func (s *Store) ConversationEvents(id string, before int64, limit int) ([]Event, error) {
	return s.events("conversation_id=?1 AND kind IN ('turn','permission','question','plan') AND (?2=0 OR id<?2) AND NOT (role='rewind' AND coalesce(data->>'bare',0)) ORDER BY id DESC LIMIT ?3", id, before, limit)
}

// ConversationToolSteps lists the tool calls of one handed-over work number in a conversation, newest first.
func (s *Store) ConversationToolSteps(id string, work int, limit int) ([]Event, error) {
	return s.events(`conversation_id=?1 AND kind='turn' AND role='tool' AND json_extract(data,'$.work')=?2 AND coalesce(data->>'name','')<>'delegate' AND coalesce(data->>'kind','')<>'think' ORDER BY id DESC LIMIT ?3`, id, work, limit)
}

// DrawnAndRead gives the calls of a conversation that drew something in it or read the web, the newest first.
func (s *Store) DrawnAndRead(id string) ([]Event, error) {
	return s.events(`conversation_id=? AND kind='turn' AND role='tool' AND (data->>'kind'='web' OR data->>'visual'<>'') ORDER BY id DESC LIMIT 300`, id)
}

// BlockedTool records the call before its wording is ready. Only that row may be amended, even on a repeated attempt.
func (s *Store) BlockedTool(id, name string, data any) (int64, error) {
	var event int64
	err := s.write(func(tx *sql.Tx) error {
		if err := conversationEvent(tx, id, "tool", "turn", name, stamp(), data); err != nil {
			return err
		}
		return tx.QueryRow("SELECT last_insert_rowid()").Scan(&event)
	})
	return event, err
}

// DescribeTool changes neither the conversation's activity time nor its unread state. The row may have been rewound.
func (s *Store) DescribeTool(id string, event int64, brief, failure string) error {
	_, err := s.exec(`UPDATE events SET data=json_set(data,'$.brief',?,'$.brief_error',?)
		WHERE conversation_id=? AND id=? AND role='tool' AND kind='turn'`, brief, failure, id, event)
	return err
}

// Join explicit choices to their cards. A permission denial rules an action out; allowing it once never
// counts as a request to do it again.
const (
	chosen = `r.role='answer' AND ((r.kind='question' AND r.data->>'decision'='answer') OR (r.kind='plan' AND r.data->>'decision'='approve') OR (r.kind='permission' AND r.data->>'decision'='deny'))`
	cardOf = ` LEFT JOIN events q ON r.role='answer' AND q.id=(SELECT max(a.id) FROM events a WHERE a.conversation_id=?1 AND a.role='ask' AND a.kind=r.kind AND a.id<r.id AND a.data->>'id'=r.data->>'id')`
)

// LastSaid is where the transcript has what the assistant said last, if it said anything since the person's last word.
func (s *Store) LastSaid(id string) (offset int64, found bool, err error) {
	err = s.db.QueryRow(`SELECT data->>'offset' FROM events WHERE conversation_id=?1 AND kind='turn' AND role='assistant'
 AND id>(SELECT max(id) FROM events WHERE conversation_id=?1 AND kind='turn' AND role='human') ORDER BY id DESC LIMIT 1`, id).Scan(&offset)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return offset, err == nil, err
}

// RecentWord is a delivered message, a reply offset, or both sides of an answered card.
type RecentWord struct {
	Role, Body string
	ThisTurn   bool
	Data, Card json.RawMessage
}

// Keep the entire current turn and its corrections in event order. A card never
// displaces the request it clarifies. Copied events predate the conversation.
func (s *Store) RecentConversationWords(id string, first int, replies bool) ([]RecentWord, error) {
	return readRows(s.db, `WITH start AS (
 SELECT max(id) AS at FROM events WHERE conversation_id=?1 AND kind='turn' AND role='human' AND data->>'seq'=?2
), earlier AS (
 SELECT e.id FROM events e JOIN conversations c ON c.id=e.conversation_id
 WHERE e.conversation_id=?1 AND e.kind='turn' AND e.role='human' AND e.recorded_at>=c.created_at AND e.id<(SELECT at FROM start)
 ORDER BY e.id DESC LIMIT 4
), humans AS (
 SELECT id FROM earlier UNION ALL
 SELECT id FROM events WHERE conversation_id=?1 AND kind='turn' AND role='human' AND id>=(SELECT at FROM start)
), pairs AS (
 SELECT id, lead(id) OVER (ORDER BY id) AS next_id FROM humans
), picked AS (
 SELECT id FROM humans UNION ALL
 SELECT r.id FROM events r WHERE r.conversation_id=?1 AND r.id>(SELECT min(id) FROM humans) AND `+chosen+` UNION ALL
 SELECT (SELECT max(e.id) FROM events e WHERE e.conversation_id=?1 AND e.kind='turn' AND e.role='assistant' AND e.id>pairs.id AND e.id<pairs.next_id)
 FROM pairs WHERE ?3 AND next_id IS NOT NULL
) SELECT r.role, coalesce(w.body,''), r.id>=(SELECT at FROM start), cast(r.data AS blob), cast(q.data AS blob)
 FROM events r LEFT JOIN human_words w ON r.role='human' AND w.conversation_id=?1 AND w.seq=r.data->>'seq'`+cardOf+`
 WHERE r.id IN (SELECT id FROM picked) ORDER BY r.id`, func(r *sql.Rows, w *RecentWord) error {
		return r.Scan(&w.Role, &w.Body, &w.ThisTurn, (*[]byte)(&w.Data), (*[]byte)(&w.Card))
	}, id, first, replies)
}

type PermissionDecline struct {
	Data, Card json.RawMessage
	LaterInput bool
}

// PermissionDeclines keeps a refusal from falling out of the judge's short
// context just because other topics intervened. Never inherit a fork's cards.
func (s *Store) PermissionDeclines(id string) ([]PermissionDecline, error) {
	return readRows(s.db, `WITH last_word AS (
 SELECT max(r.id) AS at FROM events r WHERE r.conversation_id=?1 AND
 ((r.kind='turn' AND r.role='human') OR (r.kind!='permission' AND `+chosen+`))
) SELECT cast(r.data AS blob), cast(q.data AS blob), r.id<coalesce((SELECT at FROM last_word),0)
 FROM events r JOIN conversations c ON c.id=r.conversation_id`+cardOf+`
 WHERE r.conversation_id=?1 AND r.kind='permission' AND r.role='answer' AND r.data->>'decision'='deny'
 AND r.recorded_at>=c.created_at AND q.id IS NOT NULL ORDER BY r.id DESC`, func(r *sql.Rows, w *PermissionDecline) error {
		return r.Scan((*[]byte)(&w.Data), (*[]byte)(&w.Card), &w.LaterInput)
	}, id)
}

// RecentAttempts reads only the last few operations since the latest delivered message, without tool output or file contents.
func (s *Store) RecentAttempts(id string) ([]json.RawMessage, error) {
	return readRows(s.db, `SELECT cast(data AS blob) FROM events WHERE conversation_id=?1 AND kind='turn' AND role='tool'
 AND id>(SELECT max(id) FROM events WHERE conversation_id=?1 AND kind='turn' AND role='human')
 AND (data->>'kind' IN ('shell','edit','browser','mcp','computer') OR data->>'name'='git_push')
 ORDER BY id DESC LIMIT 6`, func(r *sql.Rows, data *json.RawMessage) error { return r.Scan((*[]byte)(data)) }, id)
}

// Allowance is something a person let a conversation do when it asked.
type Allowance struct {
	ID         string `json:"id"` // the question's
	Action     string `json:"action"`
	Tool       string `json:"tool"`
	Target     string `json:"target"`
	Decision   string `json:"decision"` // allow_once, conversation or rule
	RecordedAt string `json:"recorded_at"`
	Name       string `json:"-"`
	// What else a shell command was given, which tells apart commands of the same words, as the question said it.
	Stdin   string          `json:"stdin,omitempty"`
	Env     json.RawMessage `json:"env,omitempty"`
	Dir     string          `json:"dir,omitempty"`
	Scope   string          `json:"scope,omitempty"`
	Summary string          `json:"summary,omitempty"`
	Request string          `json:"-"` // what makes it the same when it comes again
	Rule    json.RawMessage `json:"-"` // what it covers, when a rule says so
}

// Allowances reads those still given, the latest first. What the person took back is not among them.
func (s *Store) Allowances(id string) ([]Allowance, error) {
	return readRows(s.db, `SELECT q.data->>'id',q.data->>'action',q.data->>'tool',coalesce(q.data->>'$.spec.title',q.data->>'target'),a.data->>'decision',a.recorded_at,a.summary,
		coalesce(q.data->>'stdin',''),cast(q.data->'env' AS blob),coalesce(q.data->>'dir',''),coalesce(q.data->>'scope',''),
		CASE WHEN q.data->>'action'='shell' THEN q.data->>'summary' ELSE '' END,coalesce(q.data->>'request',''),cast(a.data->'rule' AS blob)
		FROM events a JOIN events q ON q.id=(SELECT max(e.id) FROM events e WHERE e.conversation_id=a.conversation_id AND e.id<a.id AND e.kind='permission' AND e.role='ask' AND e.data->>'id'=a.data->>'id')
		WHERE a.conversation_id=? AND a.kind='permission' AND a.role='answer' AND a.data->>'decision' IN ('allow_once','conversation','rule')
		AND NOT EXISTS(SELECT 1 FROM events t WHERE t.conversation_id=a.conversation_id AND t.id>a.id AND t.kind='permission' AND t.role='answer' AND t.data->>'id'=a.data->>'id')
		ORDER BY a.id DESC`, func(r *sql.Rows, a *Allowance) error {
		return r.Scan(&a.ID, &a.Action, &a.Tool, &a.Target, &a.Decision, &a.RecordedAt, &a.Name, &a.Stdin, (*[]byte)(&a.Env), &a.Dir, &a.Scope, &a.Summary, &a.Request, (*[]byte)(&a.Rule))
	}, id)
}

func (s *Store) events(where string, args ...any) ([]Event, error) {
	return readRows(s.db, "SELECT id,coalesce(task_id,''),coalesce(conversation_id,''),round,piece_id,role,kind,summary,recorded_at,cast(data as blob) FROM events WHERE "+where, func(r *sql.Rows, e *Event) error {
		return r.Scan(&e.ID, &e.Task, &e.Conversation, &e.Round, &e.Piece, &e.Role, &e.Kind, &e.Summary, &e.RecordedAt, (*[]byte)(&e.Data))
	}, args...)
}
func (s *Store) LastEventID() (int64, error) {
	var id int64
	err := s.db.QueryRow("SELECT coalesce((SELECT seq FROM sqlite_sequence WHERE name='events'),0)").Scan(&id)
	return id, err
}

func (s *Store) LastAssistantOffset(id string) (int64, error) {
	var offset int64
	err := s.db.QueryRow(`SELECT coalesce((SELECT data->>'offset' FROM events
 WHERE conversation_id=? AND role='assistant' AND kind='turn' AND data->>'offset' IS NOT NULL ORDER BY id DESC LIMIT 1),-1)`, id).Scan(&offset)
	return offset, err
}

func (s *Store) exec(query string, args ...any) (sql.Result, error) {
	res, err := s.db.Exec(query, args...)
	return res, s.written(err)
}
func (s *Store) commit(tx *sql.Tx) error { return s.written(tx.Commit()) }
func (s *Store) write(fn func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return s.commit(tx)
}

const insertEvent = `INSERT INTO events(task_id,round,piece_id,role,kind,summary,transcript_path,recorded_at,data,sequence)
 SELECT ?1,coalesce(nullif(?2,0),(SELECT max(number) FROM rounds WHERE task_id=?1 AND ?3!='')),nullif(?3,''),?4,?5,?6,nullif(?7,''),?8,?9,coalesce(max(sequence),0)+1 FROM events WHERE task_id=?1`

func harnessEvent(tx *sql.Tx, task string, round int, piece, kind, summary string) error {
	return changedOne(tx.Exec(insertEvent, task, round, piece, "harness", kind, strings.Join(strings.Fields(summary), " "), "", stamp(), nil))
}

const insertPieceRound = `INSERT OR IGNORE INTO piece_rounds(task_id,round,piece_id)
	VALUES(?1,coalesce(?3,(SELECT max(number) FROM rounds WHERE task_id=?1)),?2)`

func (s *Store) JoinPieceRound(task, piece string, round int) error {
	_, err := s.exec(insertPieceRound, task, piece, round)
	return err
}

func (s *Store) updateStatus(task, piece, status, query string, args ...any) error {
	return s.write(func(tx *sql.Tx) error {
		if err := changedOne(tx.Exec(query, args...)); err != nil {
			return err
		}
		if piece == "" {
			return harnessEvent(tx, task, 0, "", "task_status", status)
		}
		return pieceStatusEvent(tx, task, piece, status)
	})
}

func pieceStatusEvent(tx *sql.Tx, task, piece, status string) error {
	if status == "running" {
		if _, err := tx.Exec(insertPieceRound, task, piece, nil); err != nil {
			return err
		}
	}
	return harnessEvent(tx, task, 0, piece, "piece", status)
}
