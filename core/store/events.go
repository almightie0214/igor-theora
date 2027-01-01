package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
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

// DrawnAndRead gives the calls of a conversation that drew something in it or read the web, the newest first.
func (s *Store) DrawnAndRead(id string) ([]Event, error) {
	return s.events(`conversation_id=? AND kind='turn' AND role='tool' AND (data->>'kind'='web' OR data->>'visual'<>'') ORDER BY id DESC LIMIT 300`, id)
}

// RequestPart is a delivered message or the two sides of an answered card.
type RequestPart struct {
	Earlier      string
	ThisTurn     bool
	Card, Answer json.RawMessage
}

// Of the rows r, chosen are what the person answered to a question or the plans they accepted, and cardOf joins the card q
// of such an answer. A card they turned down or let go says nothing of what they want.
const (
	chosen = `r.role='answer' AND ((r.kind='question' AND r.data->>'decision'='answer') OR (r.kind='plan' AND r.data->>'decision'='approve'))`
	cardOf = ` LEFT JOIN events q ON r.role='answer' AND q.id=(SELECT max(a.id) FROM events a WHERE a.conversation_id=?1 AND a.role='ask' AND a.kind=r.kind AND a.id<r.id AND a.data->>'id'=r.data->>'id')`
)

// RequestContext reads only the current conversation's own history. Copied events
// predate its creation. Waiting words, tool output and notices are not user intent.
func (s *Store) RequestContext(id string, first int) ([]RequestPart, error) {
	return readRows(s.db, `WITH start AS (
 SELECT max(id) AS at FROM events WHERE conversation_id=?1 AND role='human' AND kind='turn' AND data->>'seq'=?2
), recent AS (
 SELECT r.id,r.id>=start.at AS current,r.role,r.kind,r.data FROM events r JOIN conversations c ON c.id=r.conversation_id CROSS JOIN start
 WHERE r.conversation_id=?1 AND start.at IS NOT NULL AND r.recorded_at>=c.created_at AND (
 (r.role='human' AND r.kind='turn' AND r.id<start.at) OR `+chosen+`)
 ORDER BY r.id DESC LIMIT 6
) SELECT coalesce(w.body,''), r.current, cast(q.data AS blob),cast(r.data AS blob)
 FROM recent r LEFT JOIN human_words w ON r.role='human' AND w.conversation_id=?1 AND w.seq=r.data->>'seq'`+cardOf+`
 ORDER BY r.id`, func(r *sql.Rows, p *RequestPart) error {
		return r.Scan(&p.Earlier, &p.ThisTurn, (*[]byte)(&p.Card), (*[]byte)(&p.Answer))
	}, id, first)
}

// LastSaid is where the transcript has what the assistant said last, if it said anything since the person's last word.
func (s *Store) LastSaid(id string) (offset int64, found bool, err error) {
	err = s.db.QueryRow(`SELECT data->>'offset' FROM events WHERE conversation_id=?1 AND kind='turn' AND role='assistant'
 AND id>(SELECT max(id) FROM events WHERE conversation_id=?1 AND kind='turn' AND role='human') ORDER BY id DESC LIMIT 1`, id).Scan(&offset)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return offset, err == nil, err
}

// RecentWord is where a message of the person or the assistant is, or with a card what the person said to it.
type RecentWord struct {
	Role       string
	Data, Card json.RawMessage
}

// RecentConversationWords keeps the last five human words, the final visible reply between each pair, and the last six
// cards that the person answered among them or since.
func (s *Store) RecentConversationWords(id string) ([]RecentWord, error) {
	return readRows(s.db, `WITH humans AS (
 SELECT id FROM events WHERE conversation_id=?1 AND kind='turn' AND role='human' ORDER BY id DESC LIMIT 5
), pairs AS (
 SELECT id, lead(id) OVER (ORDER BY id) AS next_id FROM humans
), cards AS (
 SELECT r.id FROM events r WHERE r.conversation_id=?1 AND r.id>(SELECT min(id) FROM humans) AND `+chosen+` ORDER BY r.id DESC LIMIT 6
), picked AS (
 SELECT id FROM humans UNION ALL SELECT id FROM cards UNION ALL
 SELECT (SELECT max(e.id) FROM events e WHERE e.conversation_id=?1 AND e.kind='turn' AND e.role='assistant' AND e.id>pairs.id AND e.id<pairs.next_id)
 FROM pairs WHERE next_id IS NOT NULL
) SELECT r.role, cast(r.data AS blob), cast(q.data AS blob) FROM events r`+cardOf+`
 WHERE r.id IN (SELECT id FROM picked) ORDER BY r.id`, func(r *sql.Rows, w *RecentWord) error {
		return r.Scan(&w.Role, (*[]byte)(&w.Data), (*[]byte)(&w.Card))
	}, id)
}

// Allowance is something a person let a conversation do when it asked, or a call they let through after the judge blocked it.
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

// leave is the answer that lets one blocked call pass, for as long as it names the request. The assistant hears of it as of
// a notice, which marks it heard.
const leave = "role='answer' AND kind='permission' AND data->>'request' IS NOT NULL"

// spendLeave takes from leave what only that call and the assistant read, so that no call can use it any more.
const spendLeave = "UPDATE events SET data=json_remove(data,'$.request','$.text','$.heard') WHERE id="

// UseLeave uses up leave for the request, if the assistant has heard of any.
func (s *Store) UseLeave(id, request string) (bool, error) {
	res, err := s.exec(spendLeave+"(SELECT min(id) FROM events WHERE conversation_id=? AND "+leave+" AND data->>'heard' AND data->>'request'=?)", id, request)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// EndLeave ends the leave nobody used: what the assistant has heard of, which was for the turn that ends, or all of it.
func (s *Store) EndLeave(id string, all bool) error {
	return s.write(func(tx *sql.Tx) error {
		return endLeave(tx, stamp(), "conversation_id=? AND (? OR data->>'heard')", id, all)
	})
}

// endLeave adds a row that says so, whereupon the person may give the leave again. Only an assistant that heard of the
// leave hears of its end, for it was told to make the call.
func endLeave(tx *sql.Tx, at, where string, args ...any) error {
	type given struct {
		row, step              int64
		id, conversation, name string
		heard                  bool
	}
	left, err := readRows(tx, "SELECT id,data->>'step',data->>'id',conversation_id,summary,coalesce(data->>'heard',0) FROM events WHERE "+leave+" AND "+where+" ORDER BY id",
		func(r *sql.Rows, g *given) error {
			return r.Scan(&g.row, &g.step, &g.id, &g.conversation, &g.name, &g.heard)
		}, args...)
	if err != nil {
		return err
	}
	for _, g := range left {
		if _, err := tx.Exec(spendLeave+"?", g.row); err != nil {
			return err
		}
		data := map[string]any{"id": g.id, "step": g.step, "decision": "lapsed"}
		if g.heard {
			data["text"] = lang.Say("앞에서 알린 한 번 허용이 쓰이지 않은 채 응답이 끝나 사라짐: %s\n그 호출을 다시 하라는 말은 더 따르지 않는다. 지금 하는 일에 필요하면 다시 하되, 그때는 판정을 받는다.", g.name)
		}
		if err := conversationEvent(tx, g.conversation, "answer", "permission", g.name, at, data); err != nil {
			return err
		}
	}
	return nil
}

// LetThrough records that the person lets the call of a blocked step pass once: a question like a card's, and its answer.
func (s *Store) LetThrough(id string, step int64, summary string, ask any, answer map[string]any) error {
	answer["step"] = step
	return s.write(func(tx *sql.Tx) error {
		var done bool
		if err := tx.QueryRow("SELECT coalesce((SELECT data->>'decision' FROM events WHERE conversation_id=? AND role='answer' AND kind='permission' AND data->>'step'=? ORDER BY id DESC LIMIT 1)='allow_once',0)", id, step).Scan(&done); err != nil {
			return err
		}
		if done {
			return lang.Errorf("이미 허용한 호출")
		}
		if err := conversationEvent(tx, id, "ask", "permission", summary, stamp(), ask); err != nil {
			return err
		}
		return conversationEvent(tx, id, "answer", "permission", summary, stamp(), answer)
	})
}

func (s *Store) LastActionDenials(id string) (int, error) {
	var denials int
	err := s.db.QueryRow(`SELECT coalesce((SELECT data->>'judge_denials' FROM events
		WHERE conversation_id=? AND role='tool' AND kind='turn' AND data->>'judge_denials' IS NOT NULL
		ORDER BY id DESC LIMIT 1),0)`, id).Scan(&denials)
	return denials, err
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
