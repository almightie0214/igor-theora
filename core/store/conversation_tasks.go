package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

type TaskOrigin struct {
	Conversation string      `json:"conversation_id"`
	Words        []HumanWord `json:"words"`
}

// Words before the first waiting one are settled: the assistant received them or they were withdrawn.
// A word sent later but delivered earlier waits with it, so no received word skips a registration. One that waits for a time
// holds up none, for it gets a new number when it goes.
const settledThrough = `coalesce((SELECT min(seq)-1 FROM human_words WHERE conversation_id=?1 AND delivery IN ('now','later') AND ` + untimed + `),
 (SELECT coalesce(max(seq),0) FROM human_words WHERE conversation_id=?1))`
const unregistered = "WHERE conversation_id=?1 AND delivery='delivered' AND seq>(SELECT registered_through FROM conversations WHERE id=?1) AND seq<=" + settledThrough

func (s *Store) RegistrationWords(id string) ([]HumanWord, error) {
	words, err := readRows(s.db, wordColumns+unregistered+" ORDER BY seq", readWord, id)
	if err != nil || len(words) != 0 {
		return words, err
	}
	// The last registration's approval card retains its word numbers even after the Task is archived.
	return readRows(s.db, wordColumns+`WHERE conversation_id=?1 AND seq IN (SELECT value FROM json_each((
 SELECT data->>'human_words' FROM events WHERE conversation_id=?1 AND role='ask' AND kind='permission' AND data->>'tool'='task_add'
 AND id<(SELECT max(id) FROM events WHERE conversation_id=?1 AND role='task' AND kind='turn')
 ORDER BY id DESC LIMIT 1))) ORDER BY seq`, readWord, id)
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
		{"pieces", `SELECT json_object('id',id,'rounds',` + pieceRounds + `,'status',status,'description',description,'summary',coalesce(report->>'summary',report->>'detail')) FROM pieces p WHERE task_id=? ORDER BY rowid`},
	} {
		rows, err := jsonRows(tx, entry.query, id)
		if err != nil {
			return nil, err
		}
		result[entry.name] = rows
	}
	return result, nil
}

func (s *Store) AddConversationTask(id, repo, base string, spec any, words []int) (string, error) {
	var task string
	err := s.write(func(tx *sql.Tx) error {
		var latest int
		if err := tx.QueryRow(`SELECT `+settledThrough+` FROM conversations WHERE id=?1`, id).Scan(&latest); err != nil {
			return err
		}
		var received int
		if err := tx.QueryRow("SELECT count(*) FROM human_words WHERE conversation_id=? AND delivery='delivered' AND seq IN (SELECT value FROM json_each(?))", id, jsonText{words}).Scan(&received); err != nil {
			return err
		}
		if received != len(words) {
			return lang.Errorf("도우미가 받지 않은 사람 원문 순번")
		}
		var err error
		task, err = addTask(tx, repo, base, spec, id, words)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE conversations SET registered_through=? WHERE id=?", latest, id); err != nil {
			return err
		}
		return conversationEvent(tx, id, "task", "turn", lang.Say("%s 등록", task), stamp(), map[string]string{"task": task})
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
	return s.summaries(s.db, "WHERE origin_conversation=?1 OR id=(SELECT task_id FROM conversations WHERE id=?1) ORDER BY created_at,id", id)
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
		before, err := readTodos(tx, id)
		if err != nil {
			return err
		}
		if err := putTodos(tx, id, items); err != nil {
			return err
		}
		role := "assistant"
		if human {
			role = "human"
			if _, err := tx.Exec("UPDATE conversations SET todos_changed=1 WHERE id=?", id); err != nil {
				return err
			}
		}
		if err := conversationEvent(tx, id, role, "todo", lang.Say("할 일 %d개", len(items)), stamp(), items); err != nil {
			return err
		}
		if title := begun(before, items); title != "" && !human {
			return conversationEvent(tx, id, "chapter", "turn", title, stamp(), struct{}{})
		}
		return nil
	})
}

// begun is the one of several things to do that the assistant turned to. The chat shows it as the title of what follows.
func begun(before, after []Todo) string {
	for _, t := range after {
		if len(after) > 1 && t.Status == "doing" && !slices.ContainsFunc(before, func(was Todo) bool { return was.Status == "doing" && was.Body == t.Body }) {
			return t.Body
		}
	}
	return ""
}

func putTodos(tx *sql.Tx, id string, items []Todo) error {
	if _, err := tx.Exec("DELETE FROM todos WHERE conversation_id=?", id); err != nil {
		return err
	}
	for i, item := range items {
		if strings.TrimSpace(item.Body) == "" {
			return lang.Errorf("할 일 본문이 비어 있음")
		}
		if _, err := tx.Exec("INSERT INTO todos(conversation_id,position,body,status,source_seq) VALUES(?,?,?,?,?)", id, i+1, item.Body, item.Status, item.SourceSeq); err != nil {
			return err
		}
	}
	return nil
}

func recordNotice(tx *sql.Tx, id, text string) error {
	return conversationEvent(tx, id, "notice", "turn", text, stamp(), map[string]string{"text": text})
}

func (d Decision) recordTaskNotice(tx *sql.Tx, conversation, task string) error {
	_, failed := applyFailure(d.Kind, d.Choice)
	text := task
	var labels []string
	if d.Kind == "stop" {
		text = lang.Say("%s 멈춤", task)
	} else if d.Kind == "landing" && !failed {
		var codes string
		var unchanged bool
		if err := tx.QueryRow("SELECT coalesce("+lastExceptions("?1")+",''), EXISTS(SELECT 1 FROM landings WHERE task_id=?1 AND complete AND push_result='unchanged')", task).Scan(&codes, &unchanged); err != nil {
			return err
		}
		if !unchanged {
			text = lang.Say("%s 반영됨", task)
		}
		labels = ExceptionLabels(exceptionCodes(codes, unchanged))
	}
	if d.Choice != "canceled" {
		text = strings.Join(strings.Fields(text+": "+ChoiceText(d.Kind, d.Choice)+" · "+d.Reason), " ")
		text = strings.Join(append([]string{text}, labels...), " · ")
	}
	return conversationEvent(tx, conversation, "notice", "turn", text, stamp(), map[string]string{"text": text, "task": task})
}

// A notice that a Task's changes were applied or the Task stopped is news the assistant reports without waiting for a human word.
const taskNotice = "role='notice' AND kind='turn' AND data->>'task' IS NOT NULL"

// NewsAfter reports whether something that starts a turn by itself came after the last notice the assistant received:
// a Task notice, the person's leave for a call the judge blocked, or the browser that they give back.
func (s *Store) NewsAfter(id string, after int64) (bool, error) {
	var found bool
	err := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM events WHERE conversation_id=? AND id>? AND ("+taskNotice+" OR role='notice' AND kind='turn' AND data->>'browser' OR "+leave+"))", id, after).Scan(&found)
	return found, err
}

// UnansweredTaskNotices lists conversations with a Task notice newer than the cursor and no
// assistant reply after it, and moves the cursor to the newest Task notice.
func (s *Store) UnansweredTaskNotices(after int64) ([]string, int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, after, err
	}
	defer tx.Rollback()
	var newest int64
	if err := tx.QueryRow("SELECT coalesce(max(id),?) FROM events WHERE id>? AND conversation_id IS NOT NULL AND "+taskNotice, after, after).Scan(&newest); err != nil || newest == after {
		return nil, after, err
	}
	ids, err := readRows(tx, `SELECT DISTINCT n.conversation_id FROM events n WHERE n.id>?1 AND n.id<=?2 AND n.conversation_id IS NOT NULL AND `+taskNotice+`
 AND NOT EXISTS(SELECT 1 FROM events a WHERE a.conversation_id=n.conversation_id AND a.role='assistant' AND a.kind='turn' AND a.id>n.id)`,
		func(r *sql.Rows, id *string) error { return r.Scan(id) }, after, newest)
	return ids, newest, err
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
	// From here on the conversation reports them.
	_, err = tx.Exec("UPDATE decisions SET notified=1 WHERE task_id=? AND notified=0", task)
	return err
}

type Notice struct {
	ID   int64
	Text string
}

// Notices is what the assistant hears next. It folds pending human to-do edits into one snapshot just before the next model
// request, and marks the leave it tells of as heard.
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
		if err := recordNotice(tx, id, lang.Say("사람이 바꾼 할 일 목록: %s", data)); err != nil {
			return nil, err
		}
		if _, err := tx.Exec("UPDATE conversations SET todos_changed=0 WHERE id=?", id); err != nil {
			return nil, err
		}
	}
	notices, err := readRows(tx, `SELECT id,data->>'text' FROM events WHERE conversation_id=? AND id>? AND (role='notice' AND kind='turn' OR role='answer' AND kind='permission' AND data->>'text' IS NOT NULL) ORDER BY id`,
		func(r *sql.Rows, n *Notice) error { return r.Scan(&n.ID, &n.Text) }, id, after)
	if err != nil {
		return nil, err
	}
	res, err := tx.Exec("UPDATE events SET data=json_set(data,'$.heard',json('true')) WHERE conversation_id=? AND id>? AND "+leave, id, after)
	if err != nil {
		return nil, err
	}
	if heard, err := res.RowsAffected(); err != nil {
		return nil, err
	} else if changed || heard > 0 {
		if err := s.commit(tx); err != nil {
			return nil, err
		}
	}
	return notices, nil
}
