package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
)

func addAssistantKind(db *sql.DB) error {
	found, err := columnExists(db, "design_chats", "kind")
	if err != nil || found {
		return err
	}
	_, err = db.Exec(`ALTER TABLE design_chats ADD COLUMN kind TEXT NOT NULL DEFAULT ''`)
	if err != nil && !strings.Contains(err.Error(), "duplicate column name: kind") {
		return fmt.Errorf("add design chat kind: %w", err)
	}
	return nil
}

func (s *Store) TelegramChat(ctx context.Context, mode string, folders []string, at time.Time) (id int64, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT id FROM design_chats WHERE kind='telegram' ORDER BY id LIMIT 1`).Scan(&id)
	if !errors.Is(err, sql.ErrNoRows) {
		return id, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollback(tx, &err)
	id, err = telegramChat(ctx, tx, mode, folders, at)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func telegramChat(ctx context.Context, tx *sql.Tx, mode string, folders []string, at time.Time) (id int64, err error) {
	err = tx.QueryRowContext(ctx, `SELECT id FROM design_chats WHERE kind='telegram' ORDER BY id LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		if err = checkDesignChatScope(mode, folders); err != nil {
			return 0, err
		}
		stored, encodeErr := designScopeFolders(folders)
		if encodeErr != nil {
			return 0, encodeErr
		}
		var res sql.Result
		res, err = tx.ExecContext(ctx, `INSERT INTO design_chats(kind,title,mode,folders,created_at,updated_at) VALUES('telegram','Telegram',?,?,?,?)`, mode, stored, timestamp(at), timestamp(at))
		if err == nil {
			id, err = res.LastInsertId()
		}
	}
	return id, err
}

// A retried message does not unpause the queue or change chat state.
func (s *Store) AcceptAssistantTelegram(ctx context.Context, chat, message int64, text, model, mode string, folders []string, at time.Time, target ...int64) (turnID int64, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollback(tx, &err)
	var id int64
	if len(target) > 0 {
		id = target[0]
		_, err = designChatForWrite(ctx, tx, id)
	} else {
		id, err = telegramChat(ctx, tx, mode, folders, at)
	}
	if err != nil {
		return 0, err
	}
	request := fmt.Sprintf("tg:%d:%d", chat, message)
	err = tx.QueryRowContext(ctx, `SELECT id FROM design_turns WHERE request_id=? AND chat_id=?`, request, id).Scan(&turnID)
	if errors.Is(err, sql.ErrNoRows) {
		input := DesignTurnInput{Text: text, Model: model, Mode: "queue", RequestID: request}
		if text == "/compact" {
			input.Text = lang.Text(lang.Current(), "압축")
		}
		if err = checkDesignTurnInput(input); err != nil {
			return 0, err
		}
		var hash string
		hash, err = designRequestHash(id, input)
		if err != nil {
			return 0, err
		}
		turnID, err = insertDesignTurn(ctx, tx, id, input, hash, at)
		if err == nil && text == "/compact" {
			_, err = tx.ExecContext(ctx, `UPDATE design_turns SET kind='compact' WHERE id=?`, turnID)
		}
		if err == nil {
			_, err = tx.ExecContext(ctx, `UPDATE design_chats SET queue_paused=0 WHERE id=?`, id)
		}
	}
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO telegram_messages(key,chat_id,message_id,goal_id,task_id,sent_at) VALUES(?,?,?,'','',?) ON CONFLICT(key) DO NOTHING`, fmt.Sprintf("assistant-in:%d", turnID), chat, message, timestamp(at))
	if err != nil {
		return 0, err
	}
	return turnID, tx.Commit()
}

var ErrForwardDeleted = errors.New("forwarded chat was deleted")

// The key identifies a forwarded answer, even when its source metadata later changes.
func (s *Store) AddForwardChat(ctx context.Context, key string, input DesignTurnInput, at time.Time, keep bool) (chat int64, turn int64, err error) {
	input.RequestID = key
	return s.addInputChat(ctx, key, key, input, at, keep)
}

// Creation identity stays fixed even if a later call changes the input's trust.
func (s *Store) AddTopicChat(ctx context.Context, chat, turn int64, tainted bool, input DesignTurnInput, at time.Time) (chatID int64, turnID int64, err error) {
	key := fmt.Sprintf("newchat:%d:%d", chat, turn)
	carried := fmt.Sprintf("carried:%d:%d", chat, turn)
	input.RequestID = key
	if tainted {
		input.RequestID = carried
	}
	input.Mode, input.ScopeFolders = "queue", nil
	return s.addInputChat(ctx, key, carried, input, at, true)
}

func (s *Store) addInputChat(ctx context.Context, key, alternate string, input DesignTurnInput, at time.Time, keep bool) (chat int64, turn int64, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer rollback(tx, &err)
	err = tx.QueryRowContext(ctx, `SELECT chat_id,id FROM design_turns WHERE request_id IN (?,?)`, key, alternate).Scan(&chat, &turn)
	if err == nil {
		return chat, turn, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, 0, err
	}
	if keep {
		res, err := tx.ExecContext(ctx, `INSERT INTO telegram_messages(key,chat_id,message_id,goal_id,task_id,sent_at) VALUES(?,0,0,'','',?) ON CONFLICT(key) DO NOTHING`, key, timestamp(at))
		if err != nil {
			return 0, 0, err
		}
		count, err := res.RowsAffected()
		if err != nil {
			return 0, 0, err
		}
		if count == 0 {
			return 0, 0, ErrForwardDeleted
		}
	}
	if err = checkDesignChatScope(input.ScopeMode, input.ScopeFolders); err != nil {
		return 0, 0, err
	}
	if err = checkDesignTurnInput(input); err != nil {
		return 0, 0, err
	}
	chat, err = createDesignInputChat(ctx, tx, input, at)
	if err != nil {
		return 0, 0, err
	}
	hash, err := designRequestHash(chat, input)
	if err != nil {
		return 0, 0, err
	}
	turn, err = insertDesignTurn(ctx, tx, chat, input, hash, at)
	if err != nil {
		return 0, 0, err
	}
	return chat, turn, tx.Commit()
}

func (s *Store) AddHandoverChat(ctx context.Context, task graph.TaskRef, run int64, key, text string, attachment DesignAttachment, model, mode string, folders []string, at time.Time) (id int64, err error) {
	if run == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollback(tx, &err)
	current, err := handoverChatCurrent(ctx, tx, task, run)
	if err != nil || current != run {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO telegram_messages(key,chat_id,message_id,goal_id,task_id,sent_at) VALUES(?,0,0,'','',?) ON CONFLICT(key) DO NOTHING`, key, timestamp(at))
	if err != nil {
		return 0, err
	}
	count, err := res.RowsAffected()
	if err != nil || count == 0 {
		return 0, err
	}
	if err = checkDesignChatScope(mode, folders); err != nil {
		return 0, err
	}
	input := DesignTurnInput{Text: text, Attachments: []DesignAttachment{attachment}, Model: model, Mode: "queue", RequestID: key, ScopeMode: mode, ScopeFolders: folders}
	if err = checkDesignTurnInput(input); err != nil {
		return 0, err
	}
	id, err = createDesignInputChat(ctx, tx, input, at)
	if err != nil {
		return 0, err
	}
	hash, err := designRequestHash(id, input)
	if err != nil {
		return 0, err
	}
	if _, err = insertDesignTurn(ctx, tx, id, input, hash, at); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func handoverChatCurrent(ctx context.Context, tx *sql.Tx, task graph.TaskRef, run int64) (int64, error) {
	var blocking int64
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(`+requestBlockingSQL+`,0) FROM runs r
 JOIN tasks t ON t.goal_id=r.goal_id AND t.id=r.task_id
 WHERE r.id=? AND r.goal_id=? AND r.task_id=? AND r.stage='maestro'
 AND t.status='blocked' AND substr(COALESCE(t.blocked_reason,''),1,8)!='closed: '`, run, task.GoalID, task.ID).Scan(&blocking)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read handover blocking run: %w", err)
	}
	if blocking == 0 {
		return 0, nil
	}
	return maestroHandover(tx.QueryRowContext(ctx, maestroHandoverSQL, task.GoalID, task.ID, blocking))
}

func (s *Store) HandoverTurn(ctx context.Context, key string) (DesignTurn, error) {
	turns, err := designTurns(ctx, s.db, `t.request_id=?`, key)
	if err != nil {
		return DesignTurn{}, err
	}
	if len(turns) == 0 {
		return DesignTurn{}, sql.ErrNoRows
	}
	return turns[0], nil
}

// chat이 0이면 연결 상태와 무관한 seed를 위해 모든 Telegram 입력의 완료 턴을 읽는다.
func (s *Store) AssistantTelegramTurns(ctx context.Context, chat int64) ([]DesignTurn, error) {
	return designTurns(ctx, s.db, `(t.answer IS NOT NULL OR t.error<>'') AND EXISTS(SELECT 1 FROM telegram_messages m WHERE m.key='assistant-in:'||t.id AND (?=0 OR m.chat_id=?)) ORDER BY t.id`, chat, chat)
}

func (s *Store) AssistantBlockedEvents(ctx context.Context) ([]Event, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT e.seq,e.run_id,e.payload
 FROM (SELECT DISTINCT run_id FROM design_turns WHERE run_id IS NOT NULL) r
 CROSS JOIN events e ON e.run_id=r.run_id AND e.kind='note'
 WHERE json_valid(e.payload) AND json_type(e.payload,'$.assistant_blocked')='object' ORDER BY e.seq`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []Event
	for rows.Next() {
		var event Event
		if err := rows.Scan(&event.Seq, &event.RunID, &event.Payload); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

// Fresh packets carry answers, not the external tool results that exposed a run.
func (s *Store) AssistantTaintedRuns(ctx context.Context, runs []int64) (map[int64]bool, error) {
	return s.assistantMarkedRuns(ctx, runs, false)
}

func (s *Store) AssistantExposedRuns(ctx context.Context, runs []int64) (map[int64]bool, error) {
	return s.assistantMarkedRuns(ctx, runs, true)
}

func (s *Store) assistantMarkedRuns(ctx context.Context, runs []int64, exposed bool) (map[int64]bool, error) {
	tainted := map[int64]bool{}
	if len(runs) == 0 {
		return tainted, nil
	}
	args := make([]any, len(runs))
	for i, run := range runs {
		args[i] = run
	}
	args = append(args, exposed)
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT run_id FROM events WHERE run_id IN (`+placeholders(len(runs))+`) AND kind='note' AND json_valid(payload) AND (json_type(payload,'$.assistant_blocked')='object' OR json_type(payload,'$.assistant_taint')='text' OR (? AND json_type(payload,'$.assistant_exposed')='object'))`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var run int64
		if err := rows.Scan(&run); err != nil {
			return nil, err
		}
		tainted[run] = true
	}
	return tainted, rows.Err()
}

func placeholders(count int) string {
	marks := make([]string, count)
	for i := range marks {
		marks[i] = "?"
	}
	return strings.Join(marks, ",")
}
