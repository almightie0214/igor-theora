package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
)

type TaskOrigin struct {
	Conversation string      `json:"conversation_id"`
	Words        []HumanWord `json:"words"`
}

// Words before the first waiting one are settled: the assistant received them or they were withdrawn.
// A word sent later but delivered earlier waits with it, so no received word skips a registration.
const settledThrough = `coalesce((SELECT min(seq)-1 FROM human_words WHERE conversation_id=?1 AND delivery IN ('now','later')),
 (SELECT coalesce(max(seq),0) FROM human_words WHERE conversation_id=?1))`
const unregistered = "WHERE conversation_id=?1 AND delivery='delivered' AND seq>(SELECT registered_through FROM conversations WHERE id=?1) AND seq<=" + settledThrough

// UnregisteredWords uses the same cursor advanced by AddConversationTask.
func (s *Store) UnregisteredWords(id string) ([]HumanWord, error) {
	return readRows(s.db, wordColumns+unregistered+" ORDER BY seq", readWord, id)
}

// TaskRecord reads the model-facing summaries without materializing command logs or gate output.
func (s *Store) TaskRecord(ctx context.Context, id string) (map[string]any, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	origin, err := taskOrigin(tx, id)
	if err != nil {
		return nil, err
	}
	result := map[string]any{"task": id, "origin": origin}
	for _, entry := range []struct{ name, query string }{
		{"decisions", taskDecisions}, {"messages", taskMessages},
		{"rounds", `SELECT json_object('round',number,'pass',json(verdict->'Pass'),'reason',verdict->>'Reason','stage',intervention_stage) FROM rounds WHERE task_id=? ORDER BY number`},
		{"pieces", `SELECT json_object('id',id,'round',round,'status',status,'description',description,'summary',coalesce(report->>'summary',report->>'detail')) FROM pieces WHERE task_id=? ORDER BY round,rowid`},
	} {
		rows, err := jsonRows(tx, entry.query, id)
		if err != nil {
			return nil, err
		}
		result[entry.name] = rows
	}
	return result, nil
}

func (s *Store) AddConversationTask(id, repo, base string, spec any, seq []int) (string, error) {
	var task string
	err := s.write(func(tx *sql.Tx) error {
		var latest int
		var project string
		if err := tx.QueryRow(`SELECT repo,`+settledThrough+` FROM conversations WHERE id=?1`, id).Scan(&project, &latest); err != nil {
			return err
		}
		if project != fileio.NormalizedPath(repo) {
			return errors.New("Task 프로젝트가 다름")
		}
		words := slices.Clone(seq)
		if seq == nil {
			rows, err := readRows(tx, "SELECT seq FROM human_words "+unregistered+" ORDER BY seq", func(r *sql.Rows, n *int) error { return r.Scan(n) }, id)
			if err != nil {
				return err
			}
			words = rows
		} else {
			slices.Sort(words)
			words = slices.Compact(words)
			var received int
			if err := tx.QueryRow("SELECT count(*) FROM human_words WHERE conversation_id=? AND delivery='delivered' AND seq IN (SELECT value FROM json_each(?))", id, jsonText{words}).Scan(&received); err != nil {
				return err
			}
			if received != len(words) {
				return errors.New("도우미가 받지 않은 사람 원문 순번")
			}
		}
		var err error
		task, err = addTask(tx, project, base, spec, id, words)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE conversations SET registered_through=? WHERE id=?", latest, id); err != nil {
			return err
		}
		return conversationEvent(tx, id, "task", "turn", task+" 등록", stamp(), map[string]string{"task": task})
	})
	return task, err
}

func taskOrigin(tx *sql.Tx, id string) (*TaskOrigin, error) {
	var conversation *string
	var words []byte
	if err := tx.QueryRow("SELECT origin_conversation,origin_words FROM tasks WHERE id=?", id).Scan(&conversation, &words); err != nil {
		return nil, err
	}
	if conversation == nil {
		return nil, nil
	}
	rows, err := readRows(tx, wordColumns+"WHERE conversation_id=? AND seq IN (SELECT value FROM json_each(?)) ORDER BY seq", readWord, *conversation, string(words))
	return &TaskOrigin{Conversation: *conversation, Words: rows}, err
}
func (s *Store) Origin(task string) (*TaskOrigin, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	return taskOrigin(tx, task)
}
func (s *Store) ConversationTasks(id string) ([]TaskSummary, error) {
	return readRows(s.db, `SELECT id,status,coalesce(end_reason,''),repo,base,coalesce(spec->>'outcome','') FROM tasks WHERE origin_conversation=?1 OR id=(SELECT task_id FROM conversations WHERE id=?1) ORDER BY rowid`, func(r *sql.Rows, t *TaskSummary) error {
		return r.Scan(&t.ID, &t.Status, &t.Reason, &t.Repo, &t.Base, &t.Title)
	}, id)
}

type Todo struct {
	Body      string `json:"body"`
	Status    string `json:"status"`
	SourceSeq *int   `json:"source_seq,omitempty"`
}

func readTodos(db queryer, id string) ([]Todo, error) {
	return readRows(db, "SELECT body,status,source_seq FROM todos WHERE conversation_id=? ORDER BY position", func(r *sql.Rows, t *Todo) error { return r.Scan(&t.Body, &t.Status, &t.SourceSeq) }, id)
}
func (s *Store) Todos(id string) ([]Todo, error) { return readTodos(s.db, id) }
func (s *Store) SetTodos(id string, items []Todo, human bool) error {
	return s.write(func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM todos WHERE conversation_id=?", id); err != nil {
			return err
		}
		for i, item := range items {
			if strings.TrimSpace(item.Body) == "" {
				return errors.New("할 일 본문이 비어 있음")
			}
			if _, err := tx.Exec("INSERT INTO todos(conversation_id,position,body,status,source_seq) VALUES(?,?,?,?,?)", id, i+1, item.Body, item.Status, item.SourceSeq); err != nil {
				return err
			}
		}
		role := "assistant"
		if human {
			role = "human"
			if _, err := tx.Exec("UPDATE conversations SET todos_changed=1 WHERE id=?", id); err != nil {
				return err
			}
		}
		return conversationEvent(tx, id, role, "todo", fmt.Sprintf("할 일 %d개", len(items)), stamp(), nil)
	})
}

func recordNotice(tx *sql.Tx, id, text string) error {
	return conversationEvent(tx, id, "notice", "turn", text, stamp(), map[string]string{"text": text})
}

func (d Decision) recordTaskNotice(tx *sql.Tx, conversation, task string) error {
	kind := "착륙"
	if d.Kind == "stop" {
		kind = "멈춤"
	}
	text := strings.Join(strings.Fields(task+" "+kind+": "+d.Choice+" · "+d.Reason), " ")
	return recordNotice(tx, conversation, text)
}

// A conversation opened after the Task ended includes its earlier notices from the start.
func recordPriorTaskNotices(tx *sql.Tx, conversation, task string) error {
	decisions, err := readRows(tx, `SELECT kind,choice,reason FROM decisions
 WHERE task_id=? AND kind IN ('landing','stop') ORDER BY rowid`, func(r *sql.Rows, d *Decision) error {
		return r.Scan(&d.Kind, &d.Choice, &d.Reason)
	}, task)
	if err != nil {
		return err
	}
	for _, d := range decisions {
		if err := d.recordTaskNotice(tx, conversation, task); err != nil {
			return err
		}
	}
	return nil
}

type Notice struct {
	ID   int64
	Text string
}

// Notices folds pending human to-do edits into one snapshot just before the next model request.
func (s *Store) Notices(id string, after int64) ([]Notice, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var changed bool
	if err := tx.QueryRow("SELECT todos_changed FROM conversations WHERE id=?", id).Scan(&changed); err != nil {
		return nil, err
	}
	if changed {
		items, err := readTodos(tx, id)
		if err != nil {
			return nil, err
		}
		data, err := json.Marshal(items)
		if err != nil {
			return nil, err
		}
		if err := recordNotice(tx, id, "사람이 바꾼 할 일 목록: "+string(data)); err != nil {
			return nil, err
		}
		if _, err := tx.Exec("UPDATE conversations SET todos_changed=0 WHERE id=?", id); err != nil {
			return nil, err
		}
	}
	notices, err := readRows(tx, `SELECT id,data->>'text' FROM events WHERE conversation_id=? AND role='notice' AND kind='turn' AND id>? ORDER BY id`,
		func(r *sql.Rows, n *Notice) error { return r.Scan(&n.ID, &n.Text) }, id, after)
	if err != nil {
		return nil, err
	}
	if changed {
		if err := s.commit(tx); err != nil {
			return nil, err
		}
	}
	return notices, nil
}
