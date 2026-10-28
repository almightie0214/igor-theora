package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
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
		inserted, err := insertChatMark(ctx, tx, key, graph.TaskRef{}, at)
		if err != nil {
			return 0, 0, err
		}
		if !inserted {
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
	_, err = insertChatMark(ctx, tx, fmt.Sprintf("delivery:%d:%d", chat, turn), graph.TaskRef{}, at)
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
	inserted, err := insertChatMark(ctx, tx, key, graph.TaskRef{}, at)
	if err != nil || !inserted {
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
