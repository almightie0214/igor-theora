package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

const DesignGoal = "theora-designer"
const DesignTask = "designer"
const reservedGoals = "('theora-briefer','theora-babysitter','theora-designer','theora-retro','theora-lanes','theora-check','theora-wiki')"

var (
	ErrDesignTurnPending  = errors.New("design turn is pending")
	ErrDesignDraftChanged = errors.New("design draft changed or is absent")
	ErrDesignChatRunning  = errors.New("design chat has a running turn")
)

type DesignChat struct {
	Model                                                 string
	ID, Revision, GoalSeq, ContextVersion                 int64
	Title, DraftID, DraftTitle, GoalID, Error, Kind, Mode string
	Checkpoint, Preview                                   string
	PreviewMine                                           bool
	CheckpointTainted                                     bool
	Draft                                                 []byte
	TaskGoalID, TaskID                                    string
	Folders                                               []string
	RegisteringRevision                                   *int64
	Pending, Running                                      bool
	PendingChoiceID                                       int64
	CreatedAt, UpdatedAt, RegisteredAt                    time.Time
	UnreadAnswers, UnreadErrors                           int64
}

type DesignTurn struct {
	ID, ChatID, RunID                                  int64
	Kind, Text, Answer, Notice, Error                  string
	CreatedAt, AnsweredAt, CompactedAt, ChoiceClosedAt time.Time
	Uncached, Cached, Output                           int
	Model, AnsweredModel                               string
	ContextUsed, ContextWindow                         int64
	Attachments                                        []DesignAttachmentInfo
	DraftAction                                        *DraftAction
	Decision, Answers                                  json.RawMessage
	AcceptsChoices                                     bool
	Unread                                             bool
	TaskQuestionSeq, TaskAnswerInput                   int64
}

type DesignTurnInput struct {
	Text            string
	Model           string // Effective snapshot, separate from client intent.
	Attachments     []DesignAttachment
	Mode, RequestID string
	RequestedModel  json.RawMessage // nil means the client omitted model selection.
	AcceptsChoices  bool
	ScopeMode       string // New chat defaults supplied by the console.
	ScopeFolders    []string
}

type DesignTurnMeta struct {
	Decision                   json.RawMessage // Validated by the engine before publication.
	Notice                     string
	AnsweredModel              string
	ContextUsed, ContextWindow int64
}

func (t DesignTurn) Complete() bool {
	return t.Answer != "" || t.Notice != "" || t.Error != ""
}

func (t DesignTurn) DisplayAnswer() string {
	if t.Answer == "" {
		return t.Notice
	}
	if t.Notice == "" {
		return t.Answer
	}
	return t.Answer + "\n\n" + t.Notice
}

func addDesignTask(db *sql.DB) (err error) {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	at := timestamp(time.Now())
	if _, err = tx.Exec(`INSERT INTO goals(id,title,spec,created_at) VALUES(?,?,?,?) ON CONFLICT(id) DO NOTHING`, DesignGoal, "Design chats", "Reserved for design runs", at); err != nil {
		return err
	}
	if _, err = tx.Exec(`INSERT INTO tasks(goal_id,id,title,spec,status,blocked_reason,created_at,updated_at) VALUES(?,?,?,?,'blocked','closed: reserved for design runs',?,?) ON CONFLICT(goal_id,id) DO NOTHING`, DesignGoal, DesignTask, "Design chats", "Reserved for design runs", at, at); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) AddDesignTurn(ctx context.Context, chat int64, input DesignTurnInput, at time.Time) (chatID, turnID int64, err error) {
	turn, err := s.AcceptDesignTurn(ctx, chat, input, at)
	return turn.ChatID, turn.ID, err
}

func checkDesignUserRequest(id string) error {
	for _, prefix := range []string{"handover:", "forward:", "newchat:", "carried:", "task-question:"} {
		if strings.HasPrefix(id, prefix) {
			return errors.New("reserved design request_id prefix")
		}
	}
	return nil
}

// A retry returns the current snapshot, even after an edit.
func (s *Store) AcceptDesignTurn(ctx context.Context, chat int64, input DesignTurnInput, at time.Time) (turn DesignDelivery, err error) {
	if err := checkDesignUserRequest(input.RequestID); err != nil {
		return turn, err
	}
	hash, err := designRequestHash(chat, input)
	if err != nil {
		return turn, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return turn, err
	}
	defer rollback(tx, &err)
	if input.RequestID != "" {
		turn, err = designRequestTurn(ctx, tx, input.RequestID, hash)
		if err == nil {
			return turn, tx.Commit()
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return turn, err
		}
	}
	if err = checkDesignTurnInput(input); err != nil {
		return turn, err
	}
	id, err := insertDesignTurn(ctx, tx, chat, input, hash, at)
	if err != nil {
		return turn, err
	}
	turn, err = designDelivery(ctx, tx, id)
	if err != nil {
		return turn, err
	}
	return turn, tx.Commit()
}

func insertDesignTurn(ctx context.Context, tx *sql.Tx, chat int64, input DesignTurnInput, hash string, at time.Time) (int64, error) {
	var err error
	if chat == 0 {
		chat, err = createDesignInputChat(ctx, tx, input, at)
		if err != nil {
			return 0, err
		}
	}
	c, err := designChatForWrite(ctx, tx, chat)
	if err != nil {
		return 0, err
	}
	if err := checkDesignChoice(ctx, tx, chat); err != nil {
		return 0, err
	}
	// Registration is not an admission lock, so an accepted input clears its marker and processing answer.
	if err := cancelDesignRegistration(ctx, tx, chat); err != nil {
		return 0, err
	}
	// Queued rows alone do not occupy the composer, especially after Stop.
	if input.Mode == "" || input.Mode == "send" {
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM design_turns WHERE chat_id=? AND answer IS NULL AND error='' AND delivery IN ('ready','steer','running'))`, chat).Scan(&c.Pending); err != nil {
			return 0, err
		}
	}
	input.Model, err = designInputSnapshot(ctx, tx, c, input)
	if err != nil {
		return 0, err
	}
	delivery, err := designInputDelivery(c.Pending, input.Mode)
	if err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO design_turns(chat_id,text,model,created_at,delivery,request_id,request_hash,accepts_choices) VALUES(?,?,?,?,?,?,?,?)`, chat, input.Text, input.Model, timestamp(at), delivery, input.RequestID, hash, input.AcceptsChoices)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err = insertDesignAttachments(ctx, tx, id, input.Attachments); err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE design_chats SET updated_at=?,queue_paused=CASE WHEN ? THEN 0 ELSE queue_paused END WHERE id=?`, timestamp(at), input.Mode != "queue", chat)
	return id, err
}

func createDesignChat(ctx context.Context, tx *sql.Tx, text string, at time.Time) (int64, error) {
	line, _, _ := strings.Cut(text, "\n")
	title := []rune(line)
	if len(title) > 60 {
		title = title[:60]
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO design_chats(title,created_at,updated_at) VALUES(?,?,?)`, string(title), timestamp(at), timestamp(at))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func checkDesignTurnInput(input DesignTurnInput) error {
	if (strings.TrimSpace(input.Text) == "" && len(input.Attachments) == 0) || len(input.Text) > 32768 {
		return errors.New("design message requires text or attachments, text within 32 KiB")
	}
	return checkDesignAttachments(input.Attachments)
}

func designChatForWrite(ctx context.Context, tx *sql.Tx, id int64) (DesignChat, error) {
	return scanDesignChat(tx.QueryRowContext(ctx, `SELECT `+designChatColumns+` FROM design_chats c LEFT JOIN goals g ON g.id=c.goal_id WHERE c.id=?`, id), false)
}

func (s *Store) PendingDesignTurn(ctx context.Context) (*DesignTurn, error) {
	turns, err := s.pendingDesignTurns(ctx, `t.id=(`+designDispatchCandidate+`) ORDER BY t.id LIMIT 1`)
	if err != nil || len(turns) == 0 {
		return nil, err
	}
	return &turns[0], nil
}

func (s *Store) PendingDesignTurns(ctx context.Context) ([]DesignTurn, error) {
	return s.pendingDesignTurns(ctx, `t.id=(`+designDispatchCandidate+`) ORDER BY t.id`)
}

func (s *Store) SetDesignTurnRun(ctx context.Context, id, runID int64) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if err = recordDesignExecution(ctx, tx, id, runID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE design_turns SET run_id=? WHERE id=? AND answer IS NULL AND error=''`, runID, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrDesignTurnNotPending
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// The reply is durable before the turn is exposed; the run stays open for cleanup and a stopped turn cannot consume it.
func (s *Store) SetDesignRunResult(ctx context.Context, runID int64, result any, usage Usage) error {
	data, err := json.Marshal(result)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE runs SET result=?,input_tokens=?,output_tokens=?,cached_input_tokens=? WHERE id=? AND stage IN ('design','design_review') AND status='running'`, string(data), usage.Input, usage.Output, usage.CachedInput, runID)
	return affected(res, err, "save open design run result")
}

func (s *Store) AnswerDesignTurn(ctx context.Context, id, runID int64, text string, meta DesignTurnMeta, at time.Time) error {
	return s.AnswerDesignTurnThen(ctx, id, runID, text, meta, at, nil)
}

func (s *Store) FailDesignTurn(ctx context.Context, id, runID int64, line string, meta DesignTurnMeta) (err error) {
	if strings.TrimSpace(line) == "" || strings.ContainsAny(line, "\r\n") {
		return errors.New("design error must be one nonempty line")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if err = recordDesignExecution(ctx, tx, id, runID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE design_turns SET delivery='done',error=?,notice=?,run_id=?,answered_model=?,context_used=?,context_window=? WHERE id=? AND answer IS NULL AND error=''`, line, meta.Notice, runID, meta.AnsweredModel, meta.ContextUsed, meta.ContextWindow, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 0 {
		var chat int64
		if err = tx.QueryRowContext(ctx, `SELECT chat_id FROM design_turns WHERE id=?`, id).Scan(&chat); err != nil {
			return err
		}
		if err = pauseDesignQueue(ctx, tx, chat); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) SaveDesignDraft(ctx context.Context, chat int64, card []byte, at time.Time) (int64, error) {
	return s.saveDesignDraft(ctx, chat, 0, card, at)
}

func (s *Store) saveDesignDraft(ctx context.Context, chat, turn int64, card []byte, at time.Time) (revision int64, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollback(tx, &err)
	_, err = designChatForWrite(ctx, tx, chat)
	if err != nil {
		return 0, err
	}
	if err = checkDesignChoice(ctx, tx, chat); err != nil {
		return 0, err
	}
	if turn != 0 {
		if err = pendingDesignTurnForWrite(ctx, tx, chat, turn); err != nil {
			return 0, err
		}
		steer, checkErr := designSteerPending(ctx, tx, turn)
		if checkErr != nil {
			return 0, checkErr
		}
		if steer {
			return 0, ErrDesignSteered
		}
	}
	var identity struct {
		ID string `json:"id"`
	}
	if err = json.Unmarshal(card, &identity); err != nil {
		return 0, err
	}
	revision, err = putDesignDraft(ctx, tx, chat, identity.ID, card, at)
	if err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET draft=?,draft_revision=?,updated_at=? WHERE id=?`, string(card), revision, timestamp(at), chat); err != nil {
		return 0, err
	}
	return revision, tx.Commit()
}

func (s *Store) BeginDesignRegistration(ctx context.Context, chat, revision int64) (card []byte, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx, &err)
	c, err := designChatForWrite(ctx, tx, chat)
	if err != nil {
		return nil, err
	}
	if err = checkDesignChoice(ctx, tx, chat); err != nil {
		return nil, err
	}
	if c.Pending {
		return nil, ErrDesignTurnPending
	}
	if len(c.Draft) == 0 || c.Revision != revision {
		return nil, ErrDesignDraftChanged
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET registering_revision=? WHERE id=?`, revision, chat); err != nil {
		return nil, err
	}
	return c.Draft, tx.Commit()
}

func (s *Store) FinishDesignRegistration(ctx context.Context, chat int64, goalID string, at time.Time) error {
	if goalID == "" {
		return errors.New("design registration requires goal id")
	}
	res, err := s.db.ExecContext(ctx, `UPDATE design_chats SET goal_id=?,registered_at=?,registering_revision=NULL WHERE id=? AND registering_revision IS NOT NULL AND goal_id IS NULL`, goalID, timestamp(at), chat)
	return affected(res, err, "finish design registration")
}

func (s *Store) CancelDesignRegistration(ctx context.Context, chat int64) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if err = cancelDesignRegistration(ctx, tx, chat); err != nil {
		return err
	}
	return tx.Commit()
}

// Only the first user turn identifies the card; a numeric continuation is not a match.
func (s *Store) DesignChatGoalsByPrefix(ctx context.Context, prefix string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT d.goal_id FROM design_drafts d JOIN design_chats c ON c.id=d.chat_id JOIN design_turns t ON t.id=(SELECT MIN(id) FROM design_turns WHERE chat_id=c.id) WHERE d.goal_id IS NOT NULL AND substr(t.text,1,length(?))=? AND (length(t.text)=length(?) OR substr(t.text,length(?)+1,1) NOT GLOB '[0-9.]') ORDER BY d.registered_at,c.id,d.id`, prefix, prefix, prefix, prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var goals []string
	for rows.Next() {
		var goal string
		if err := rows.Scan(&goal); err != nil {
			return nil, err
		}
		goals = append(goals, goal)
	}
	return goals, rows.Err()
}

const designChatRunning = `EXISTS(SELECT 1 FROM design_turns t LEFT JOIN runs r ON r.id=t.run_id WHERE t.chat_id=c.id AND t.run_id IS NOT NULL AND ((t.answer IS NULL AND t.error='') OR r.status='running'))`

const designChatColumns = `c.model,c.kind,c.id,c.title,c.draft,c.draft_revision,COALESCE(c.goal_id,''),COALESCE(g.seq,0),COALESCE(c.registered_at,''),c.registering_revision,c.created_at,c.updated_at,
 COALESCE(json_extract(NULLIF(c.draft,''),'$.id'),''),COALESCE(json_extract(NULLIF(c.draft,''),'$.title'),''),
 EXISTS(SELECT 1 FROM design_turns t WHERE t.chat_id=c.id AND t.answer IS NULL AND t.error='' AND t.delivery NOT IN ('cancelled','done','steered')),` + designChatRunning + `,
 COALESCE((SELECT error FROM design_turns t WHERE t.chat_id=c.id ORDER BY t.id DESC LIMIT 1),''),
 COALESCE((SELECT q.id FROM design_turns q WHERE q.chat_id=c.id AND ` + designChoicePending + ` LIMIT 1),0),c.mode,c.folders,c.checkpoint,c.checkpoint_tainted,c.context_version,
 (SELECT count(*) FROM design_turns t WHERE t.chat_id=c.id AND t.unread=1 AND t.error=''),
 (SELECT count(*) FROM design_turns t WHERE t.chat_id=c.id AND t.unread=1 AND t.error<>''),c.task_goal_id,c.task_id`

const designChatPreviewColumns = `,
 COALESCE((SELECT substr(CASE WHEN COALESCE(t.answer,'')<>'' THEN t.answer WHEN t.error<>'' THEN t.error ELSE t.text END,1,1000) FROM design_turns t WHERE t.chat_id=c.id AND t.delivery<>'cancelled' ORDER BY t.id DESC LIMIT 1),''),
 COALESCE((SELECT COALESCE(t.answer,'')='' AND t.error='' FROM design_turns t WHERE t.chat_id=c.id AND t.delivery<>'cancelled' ORDER BY t.id DESC LIMIT 1),0)`

func scanDesignChat(row interface{ Scan(...any) error }, preview bool) (DesignChat, error) {
	var c DesignChat
	var draft, created, updated, registered, folders string
	fields := []any{&c.Model, &c.Kind, &c.ID, &c.Title, &draft, &c.Revision, &c.GoalID, &c.GoalSeq, &registered, &c.RegisteringRevision, &created, &updated, &c.DraftID, &c.DraftTitle, &c.Pending, &c.Running, &c.Error, &c.PendingChoiceID, &c.Mode, &folders, &c.Checkpoint, &c.CheckpointTainted, &c.ContextVersion, &c.UnreadAnswers, &c.UnreadErrors, &c.TaskGoalID, &c.TaskID}
	if preview {
		fields = append(fields, &c.Preview, &c.PreviewMine)
	}
	err := row.Scan(fields...)
	if err != nil {
		return c, err
	}
	c.Draft = []byte(draft)
	if err = json.Unmarshal([]byte(folders), &c.Folders); err != nil {
		return c, err
	}
	c.Pending = c.Pending || c.PendingChoiceID != 0
	for _, entry := range []struct {
		text   string
		target *time.Time
	}{{created, &c.CreatedAt}, {updated, &c.UpdatedAt}, {registered, &c.RegisteredAt}} {
		if entry.text == "" {
			continue
		}
		*entry.target, err = time.Parse(time.RFC3339, entry.text)
		if err != nil {
			return c, err
		}
	}
	return c, nil
}

func (s *Store) DesignChats(ctx context.Context) ([]DesignChat, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+designChatColumns+designChatPreviewColumns+` FROM design_chats c LEFT JOIN goals g ON g.id=c.goal_id ORDER BY c.updated_at DESC,c.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	chats := []DesignChat{}
	for rows.Next() {
		c, err := scanDesignChat(rows, true)
		if err != nil {
			return nil, err
		}
		chats = append(chats, c)
	}
	return chats, rows.Err()
}

func (s *Store) DesignChat(ctx context.Context, id int64) (chat DesignChat, turns []DesignTurn, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return chat, nil, err
	}
	defer rollback(tx, &err)
	chat, err = scanDesignChat(tx.QueryRowContext(ctx, `SELECT `+designChatColumns+` FROM design_chats c LEFT JOIN goals g ON g.id=c.goal_id WHERE c.id=?`, id), false)
	if err != nil {
		return chat, nil, err
	}
	turns, err = designTurns(ctx, tx, `t.chat_id=? ORDER BY t.id`, id)
	if err != nil {
		return chat, nil, err
	}
	return chat, turns, tx.Commit()
}

// The checkpoint and its turn markers must describe one version of chat context.
func (s *Store) DesignChatSnapshot(ctx context.Context, id int64) (chat DesignChat, turns []DesignDelivery, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return chat, nil, err
	}
	defer rollback(tx, &err)
	chat, err = designChatForWrite(ctx, tx, id)
	if err != nil {
		return chat, nil, err
	}
	turns, err = designDeliveries(ctx, tx, id)
	if err != nil {
		return chat, nil, err
	}
	return chat, turns, tx.Commit()
}

const designTurnColumns = `t.id,t.chat_id,t.kind,t.text,t.created_at,COALESCE(t.run_id,0),COALESCE(t.answer,''),t.notice,COALESCE(t.answered_at,''),t.error,COALESCE(r.input_tokens-r.cached_input_tokens,0),COALESCE(r.output_tokens,0),COALESCE(r.cached_input_tokens,0),t.model,t.answered_model,t.context_used,t.context_window,CASE WHEN t.answer<>'' AND t.error='' THEN COALESCE(r.result,'') ELSE '' END,COALESCE(t.decision,''),t.accepts_choices,COALESCE(t.compacted_at,''),t.unread,COALESCE(t.answers,''),COALESCE(t.choice_closed_at,''),COALESCE(t.task_question_seq,0),
 COALESCE((SELECT i.id FROM design_chats c JOIN task_inputs i ON i.goal_id=c.task_goal_id AND i.task_id=c.task_id
 WHERE c.id=t.chat_id AND i.source_question=t.task_question_seq AND i.kind='human_answer'),0)`

func designTurns(ctx context.Context, q designQuery, where string, args ...any) ([]DesignTurn, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+designTurnColumns+` FROM design_turns t LEFT JOIN runs r ON r.id=t.run_id WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	turns := []DesignTurn{}
	for rows.Next() {
		var t DesignTurn
		var created, answered, result, decision, compacted, answers, closed string
		if err := rows.Scan(&t.ID, &t.ChatID, &t.Kind, &t.Text, &created, &t.RunID, &t.Answer, &t.Notice, &answered, &t.Error, &t.Uncached, &t.Output, &t.Cached, &t.Model, &t.AnsweredModel, &t.ContextUsed, &t.ContextWindow, &result, &decision, &t.AcceptsChoices, &compacted, &t.Unread, &answers, &closed, &t.TaskQuestionSeq, &t.TaskAnswerInput); err != nil {
			return nil, err
		}
		t.CreatedAt, err = time.Parse(time.RFC3339, created)
		if err != nil {
			return nil, err
		}
		for _, entry := range []struct {
			text   string
			target *time.Time
		}{{answered, &t.AnsweredAt}, {compacted, &t.CompactedAt}, {closed, &t.ChoiceClosedAt}} {
			if entry.text == "" {
				continue
			}
			*entry.target, err = time.Parse(time.RFC3339, entry.text)
			if err != nil {
				return nil, err
			}
		}
		if decision != "" {
			t.Decision = json.RawMessage(decision)
		}
		if answers != "" {
			t.Answers = json.RawMessage(answers)
		}
		t.readDraftAction(result)
		turns = append(turns, t)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	for i := range turns {
		turns[i].Attachments, err = designTurnAttachments(ctx, q, turns[i].ID)
		if err != nil {
			return nil, err
		}
	}
	return turns, nil
}

// DesignTurn reads a turn regardless of chat kind for console undo.
func (s *Store) DesignTurn(ctx context.Context, id int64) (DesignTurn, error) {
	turns, err := designTurns(ctx, s.db, "t.id=?", id)
	if err != nil {
		return DesignTurn{}, err
	}
	if len(turns) == 0 {
		return DesignTurn{}, sql.ErrNoRows
	}
	return turns[0], nil
}

func createDesignInputChat(ctx context.Context, tx *sql.Tx, input DesignTurnInput, at time.Time) (int64, error) {
	chat, err := createDesignChat(ctx, tx, input.Text, at)
	if err != nil {
		return 0, err
	}
	parts := strings.Split(input.RequestID, ":")
	if len(parts) == 3 && parts[0] == "handover" {
		goal, task, found := strings.Cut(parts[1], "/")
		run, runErr := strconv.ParseInt(parts[2], 10, 64)
		if found && goal != "" && task != "" && !strings.Contains(task, "/") && runErr == nil && run > 0 {
			_, err = tx.ExecContext(ctx, `INSERT INTO chat_marks(key,goal_id,task_id,at) VALUES(?,?,?,?)`, "handover-chat:"+strconv.FormatInt(chat, 10), goal, task, timestamp(at))
			if err != nil {
				return 0, err
			}
		}
	}
	if input.ScopeMode == "" {
		return chat, nil
	}
	if err := checkDesignChatScope(input.ScopeMode, input.ScopeFolders); err != nil {
		return 0, err
	}
	folders, err := designScopeFolders(input.ScopeFolders)
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE design_chats SET mode=?,folders=? WHERE id=?`, input.ScopeMode, folders, chat)
	return chat, err
}
