package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// DesignTurnNext is an engine-generated message, never a user input.
type DesignTurnNext struct {
	Kind, Text, Model string
}

func checkDesignReply(text string, meta DesignTurnMeta, next *DesignTurnNext) error {
	if strings.TrimSpace(text) == "" && strings.TrimSpace(meta.Notice) == "" {
		return errors.New("design answer must not be empty")
	}
	if meta.Decision != nil && (next != nil || !json.Valid(meta.Decision) || string(meta.Decision) == "null") {
		return errors.New("design question requires a validated decision and no follow-up action")
	}
	if next != nil && (next.Kind != "review" && next.Kind != "revise" || strings.TrimSpace(next.Text) == "") {
		return errors.New("next design turn requires review or revise kind and nonempty text")
	}
	return nil
}

// AnswerDesignTurnThen keeps the reply, decision and next message indivisible.
// Source initialization takes writer authority before testing admission state.
func (s *Store) AnswerDesignTurnThen(ctx context.Context, turn, run int64, text string, meta DesignTurnMeta, at time.Time, next *DesignTurnNext) (err error) {
	if err = checkDesignReply(text, meta, next); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if err = fillDesignSources(ctx, tx); err != nil {
		return err
	}
	steer, err := designReplySteered(ctx, tx, turn, next)
	if err != nil {
		return err
	}
	if steer {
		if err = finishDesignSteered(ctx, tx, turn, run, meta, at); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		return ErrDesignSteered
	}
	if next != nil {
		if err = checkDesignFollowup(ctx, tx, turn); err != nil {
			return err
		}
	}
	if err = recordDesignExecution(ctx, tx, turn, run); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE design_turns SET delivery='done',answer=?,notice=?,answered_at=?,run_id=?,answered_model=?,context_used=?,context_window=?,decision=? WHERE id=? AND answer IS NULL AND error='' AND (? IS NULL OR (accepts_choices=1 AND kind<>'review'))`, text, meta.Notice, timestamp(at), run, meta.AnsweredModel, meta.ContextUsed, meta.ContextWindow, nullableDesignChoice(meta.Decision), turn, nullableDesignChoice(meta.Decision))
	if err = affected(res, err, "answer design turn"); err != nil {
		return err
	}
	if next != nil {
		if err = insertDesignFollowup(ctx, tx, turn, *next, at); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func insertDesignFollowup(ctx context.Context, tx *sql.Tx, turn int64, next DesignTurnNext, at time.Time) error {
	if next.Kind == "revise" {
		if _, err := tx.ExecContext(ctx, `UPDATE design_chats SET model=? WHERE id=(SELECT chat_id FROM design_turns WHERE id=?) AND model=''`, next.Model, turn); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO design_turns(chat_id,kind,text,created_at,source_turn_id,accepts_choices,model) SELECT chat_id,?,?,?,id,accepts_choices,CASE WHEN ?='revise' THEN (SELECT model FROM design_chats WHERE id=chat_id) ELSE '' END FROM design_turns WHERE id=?`, next.Kind, next.Text, timestamp(at), next.Kind, turn); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE design_chats SET updated_at=? WHERE id=(SELECT chat_id FROM design_turns WHERE id=?)`, timestamp(at), turn)
	return err
}

func checkDesignFollowup(ctx context.Context, tx *sql.Tx, turn int64) error {
	var chat int64
	if err := tx.QueryRowContext(ctx, `SELECT chat_id FROM design_turns WHERE id=?`, turn).Scan(&chat); err != nil {
		return err
	}
	return checkDesignChoice(ctx, tx, chat)
}

// BeginDesignReviewRegistration admits the external body without holding a DB
// transaction across it. Input acceptance and registration have one writer winner.
func (s *Store) BeginDesignReviewRegistration(ctx context.Context, chat, turn, run, revision int64, goal string, meta DesignTurnMeta, at time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	c, err := designChatForWrite(ctx, tx, chat)
	if err != nil {
		return err
	}
	if err = fillDesignSources(ctx, tx); err != nil {
		return err
	}
	if err = pendingDesignTurnForWrite(ctx, tx, chat, turn); err != nil {
		return err
	}
	if err = checkDesignChoice(ctx, tx, chat); err != nil {
		return err
	}
	if err = checkReviewRegistrationSource(ctx, tx, chat, turn, run, revision, goal); err != nil {
		return err
	}
	if c.Revision != revision || c.DraftID != goal || len(c.Draft) == 0 {
		return ErrDesignDraftChanged
	}
	waiting, err := designInputWaiting(ctx, tx, turn)
	if err != nil {
		return err
	}
	if waiting {
		if err = finishDesignSteered(ctx, tx, turn, run, meta, at); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		return ErrDesignSteered
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET registering_turn_id=? WHERE id=?`, turn, chat); err != nil {
		return err
	}
	return tx.Commit()
}

func checkReviewRegistrationSource(ctx context.Context, tx *sql.Tx, chat, turn, run, revision int64, goal string) error {
	var proposal string
	err := tx.QueryRowContext(ctx, `SELECT r.result FROM design_turns t JOIN design_turns p ON p.id=t.source_turn_id AND p.chat_id=t.chat_id JOIN runs r ON r.id=p.run_id WHERE t.id=? AND t.chat_id=? AND t.kind='review' AND t.run_id=? AND p.kind IN ('','revise') AND p.answer IS NOT NULL AND p.error='' AND r.stage='design'`, turn, chat, run).Scan(&proposal)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrDesignProposalAbsent
	}
	if err != nil {
		return err
	}
	a := designDraftAction(proposal)
	if a == nil || a.Action != "register" || a.Revision != revision || a.Goal != goal {
		return ErrDesignProposalAbsent
	}
	return nil
}

const designRegisteredMessage = "Goal이 등록되어 이 메시지는 처리하지 않았습니다. 바뀐 점은 Goal 화면이나 goal update로 반영하세요."

// FinishDesignReviewRegistration records the outcome even if a stop arrived
// during registration. An empty goalID denotes failure, leaving new input open.
func (s *Store) FinishDesignReviewRegistration(ctx context.Context, chat, turn, run int64, goalID, answer string, meta DesignTurnMeta, at time.Time) (err error) {
	if strings.TrimSpace(answer) == "" {
		return errors.New("design review registration requires a final answer")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET id=id WHERE id=?`, chat); err != nil {
		return err
	}
	var registered string
	var owner, oldLock sql.NullInt64
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(goal_id,''),registering_turn_id,registering_revision FROM design_chats WHERE id=?`, chat).Scan(&registered, &owner, &oldLock); err != nil {
		return err
	}
	if registered != "" {
		return ErrDesignChatRegistered
	}
	if oldLock.Valid || (owner.Valid && owner.Int64 != turn) {
		return ErrDesignRegistering
	}
	if err = fillDesignSources(ctx, tx); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE design_turns SET delivery='done',answer=?,notice=?,answered_at=?,run_id=?,answered_model=?,context_used=?,context_window=?,error='' WHERE id=? AND chat_id=? AND kind='review' AND answer IS NULL AND error IN ('',?)`, answer, meta.Notice, timestamp(at), run, meta.AnsweredModel, meta.ContextUsed, meta.ContextWindow, turn, chat, DesignTurnStopped)
	if err = affected(res, err, "finish design review registration"); err != nil {
		return err
	}
	if goalID != "" {
		if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET goal_id=?,registered_at=?,updated_at=? WHERE id=?`, goalID, timestamp(at), timestamp(at), chat); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE design_turns SET delivery='done',error=?,answered_at=? WHERE chat_id=? AND answer IS NULL AND error=''`, designRegisteredMessage, timestamp(at), chat); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET registering_turn_id=NULL WHERE id=? AND registering_turn_id=?`, chat, turn); err != nil {
		return err
	}
	return tx.Commit()
}

// DesignCardRegistered compares registration content in one read snapshot, not
// lifecycle fields. Expand the expected graph with its exact engine-added final
// review Task and dependencies; an explicit custom review is not interchangeable.
func (s *Store) DesignCardRegistered(ctx context.Context, card []byte) (same bool, err error) {
	goal, tasks, edges, err := graph.ParseGoalSpec(card)
	if err != nil {
		return false, err
	}
	tasks, edges = graph.WithGoalReview(tasks, edges)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer rollback(tx, &err)
	stored, err := scanGoal(tx.QueryRowContext(ctx, "SELECT "+goalColumns+" FROM goals WHERE id=?", goal.ID))
	if errors.Is(err, ErrGoalNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if stored.Title != goal.Title || stored.Summary != goal.Summary || stored.Spec != goal.Spec || stored.Design != goal.Design {
		return false, nil
	}
	found, err := readGoalUpdateTasks(ctx, tx, goal.ID)
	if err != nil {
		return false, err
	}
	if !designCardTasks(found, tasks) {
		return false, nil
	}
	same, err = designCardEdges(ctx, tx, goal.ID, edges)
	if err != nil {
		return false, err
	}
	return same, tx.Commit()
}

func designCardTasks(found map[string]graph.Task, tasks []graph.Task) bool {
	for _, task := range tasks {
		old, ok := found[task.ID]
		if !ok || old.Title != task.Title || old.Spec != task.Spec || old.Brief != task.Brief || !samePrefixes(old.Touches, task.Touches) || !samePrefixes(old.Allowed, task.Allowed) {
			return false
		}
		delete(found, task.ID)
	}
	return len(found) == 0
}

func designCardEdges(ctx context.Context, tx *sql.Tx, goal string, edges []graph.Edge) (bool, error) {
	wanted := make(map[graph.Edge]bool, len(edges))
	for _, edge := range edges {
		edge.FromGoal = edge.SourceGoal()
		wanted[edge] = true
	}
	rows, err := tx.QueryContext(ctx, `SELECT goal_id,from_goal,from_task,to_task FROM task_edges WHERE goal_id=?`, goal)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var edge graph.Edge
		if err := rows.Scan(&edge.GoalID, &edge.FromGoal, &edge.From, &edge.To); err != nil {
			return false, err
		}
		if !wanted[edge] {
			return false, nil
		}
		delete(wanted, edge)
	}
	return len(wanted) == 0, rows.Err()
}

// ExpireDesignRegisterProposals invalidates only still-consumable old offers.
// Writer authority precedes the snapshot so an old UI cannot consume one midway.
func (s *Store) ExpireDesignRegisterProposals(ctx context.Context, at time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET id=id WHERE goal_id IS NULL`); err != nil {
		return err
	}
	if err = fillDesignSources(ctx, tx); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+designChatColumns+` FROM design_chats c LEFT JOIN goals g ON g.id=c.goal_id WHERE c.goal_id IS NULL AND c.registering_revision IS NULL AND c.registering_turn_id IS NULL`)
	if err != nil {
		return err
	}
	var chats []DesignChat
	for rows.Next() {
		c, readErr := scanDesignChat(rows)
		if readErr != nil {
			return errors.Join(readErr, rows.Close())
		}
		chats = append(chats, c)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, c := range chats {
		if err = expireDesignProposal(ctx, tx, c, at); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func expireDesignProposal(ctx context.Context, tx *sql.Tx, c DesignChat, at time.Time) error {
	a, err := designDecisionAction(ctx, tx, c, "")
	if errors.Is(err, ErrDesignConfirmation) {
		if a.Action == "register" {
			_, err = tx.ExecContext(ctx, `UPDATE design_chats SET draft_revision=draft_revision+1,updated_at=? WHERE id=?`, timestamp(at), c.ID)
			return err
		}
		return nil
	}
	if errors.Is(err, ErrDesignTurnPending) || errors.Is(err, ErrDesignProposalAbsent) || errors.Is(err, ErrDesignDraftChanged) {
		return nil
	}
	return err
}
