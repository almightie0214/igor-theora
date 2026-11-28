package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

func copyDesignChats(ctx context.Context, src *sql.DB, tx *sql.Tx, plan *migrationPlan) error {
	latestDraft, err := loadChatDraftLookup(ctx, src, plan)
	if err != nil {
		return err
	}
	rows, err := src.QueryContext(ctx, `SELECT id,model,kind,title,draft,draft_revision,goal_id,registered_at,registering_revision,last_design_turn_id,queue_paused,registering_turn_id,mode,folders,checkpoint,checkpoint_tainted,context_version,created_at,updated_at FROM design_chats ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, draftRev, ctxVer int64
		var model, kind, title, draftBody, mode, folders, checkpoint, createdAt, updatedAt string
		var goalID, registeredAt sql.NullString
		var regRev, lastTurn, regTurn sql.NullInt64
		var queuePaused, tainted int
		if err := rows.Scan(&id, &model, &kind, &title, &draftBody, &draftRev, &goalID, &registeredAt, &regRev, &lastTurn, &queuePaused, &regTurn, &mode, &folders, &checkpoint, &tainted, &ctxVer, &createdAt, &updatedAt); err != nil {
			return err
		}
		if goalID.Valid && goalID.String != "" {
			mapped, ok := plan.goalMap[goalID.String]
			if !ok {
				return fmt.Errorf("design_chat %d: unknown goal_id %q", id, goalID.String)
			}
			goalID.String = mapped
		}
		draftID := ""
		convertedBody := draftBody
		if strings.TrimSpace(draftBody) != "" {
			oldDraftID := draftBodyID(draftBody)
			if mapped, ok := plan.draftMap[draftKey{id, oldDraftID}]; ok {
				draftID = mapped
			} else if fallback := latestDraft[id]; fallback != "" {
				draftID = fallback
			}
			convertedBody, err = convertDraftBody(draftBody, "", plan)
			if err != nil {
				return fmt.Errorf("design_chat %d draft: %w", id, err)
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO design_chats(id,model,kind,title,draft,draft_id,draft_revision,goal_id,registered_at,registering_revision,last_design_turn_id,queue_paused,registering_turn_id,mode,folders,checkpoint,checkpoint_tainted,context_version,created_at,updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, model, kind, title, convertedBody, draftID, draftRev, goalID, registeredAt, regRev, lastTurn, queuePaused, regTurn, mode, folders, checkpoint, tainted, ctxVer, createdAt, updatedAt)
		if err != nil {
			return fmt.Errorf("insert design_chat %d: %w", id, err)
		}
	}
	return rows.Err()
}

func loadChatDraftLookup(ctx context.Context, src *sql.DB, plan *migrationPlan) (map[int64]string, error) {
	rows, err := src.QueryContext(ctx, `SELECT chat_id, id FROM design_drafts ORDER BY chat_id, updated_at, rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	latest := map[int64]string{}
	for rows.Next() {
		var chatID int64
		var oldID string
		if err := rows.Scan(&chatID, &oldID); err != nil {
			return nil, err
		}
		latest[chatID] = plan.draftMap[draftKey{chatID, oldID}]
	}
	return latest, rows.Err()
}

func copyDesignDrafts(ctx context.Context, src *sql.DB, tx *sql.Tx, plan *migrationPlan) error {
	rows, err := src.QueryContext(ctx, `SELECT chat_id,id,title,revision,body,goal_id,registered_at,registered_run,updated_at FROM design_drafts ORDER BY chat_id, rowid`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var chatID, revision int64
		var oldID, title, body, updatedAt string
		var goalID, registeredAt sql.NullString
		var registeredRun sql.NullInt64
		if err := rows.Scan(&chatID, &oldID, &title, &revision, &body, &goalID, &registeredAt, &registeredRun, &updatedAt); err != nil {
			return err
		}
		key := draftKey{chatID, oldID}
		newID := plan.draftMap[key]
		seq := plan.draftSeq[key]
		regGoal := ""
		if goalID.Valid && goalID.String != "" {
			mapped, ok := plan.goalMap[goalID.String]
			if !ok {
				return fmt.Errorf("design_draft %d/%s: unknown goal_id %q", chatID, oldID, goalID.String)
			}
			regGoal = goalID.String
			goalID.String = mapped
		}
		converted, err := convertDraftBody(body, regGoal, plan)
		if err != nil {
			return fmt.Errorf("design_draft %d/%s body: %w", chatID, oldID, err)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO design_drafts(chat_id,id,seq,title,revision,body,goal_id,registered_at,registered_run,updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?)`, chatID, newID, seq, title, revision, converted, goalID, registeredAt, registeredRun, updatedAt)
		if err != nil {
			return fmt.Errorf("insert design_draft %d/%s->%s: %w", chatID, oldID, newID, err)
		}
	}
	return rows.Err()
}

type registerCardSync struct {
	oldTitle, newTitle string
}

func copyDesignTurns(ctx context.Context, src *sql.DB, tx *sql.Tx, plan *migrationPlan) error {
	reviewDraftByRun, err := loadV3ReviewRunDrafts(ctx, src, plan)
	if err != nil {
		return err
	}
	rows, err := src.QueryContext(ctx, `SELECT id,chat_id,kind,delivery,request_id,request_hash,accepts_choices,edit_version,previous_turn_id,source_turn_id,task_question_seq,decision,answers,choice_closed_at,text,created_at,run_id,answer,notice,answered_at,model,answered_model,context_used,context_window,compacted_at,error,unread FROM design_turns ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	syncMap := map[int64]registerCardSync{}
	for rows.Next() {
		var id, chatID int64
		var kind, delivery, reqID, reqHash, text, createdAt, notice, model, ansModel, errText string
		var acceptsChoices, editVer, ctxUsed, ctxWin, unread int
		var prevTurn, srcTurn, taskQSeq, runID sql.NullInt64
		var decision, answers, choiceClosed, answer, answeredAt, compactedAt sql.NullString
		if err := rows.Scan(&id, &chatID, &kind, &delivery, &reqID, &reqHash, &acceptsChoices, &editVer, &prevTurn, &srcTurn, &taskQSeq, &decision, &answers, &choiceClosed, &text, &createdAt, &runID, &answer, &notice, &answeredAt, &model, &ansModel, &ctxUsed, &ctxWin, &compactedAt, &errText, &unread); err != nil {
			return err
		}
		if decision.Valid && decision.String != "" {
			nextDec, oldTitle, newTitle, err := convertRegisterDecision(decision.String, chatID, runID.Int64, reviewDraftByRun, plan)
			if err != nil {
				return fmt.Errorf("design_turn %d decision: %w", id, err)
			}
			if oldTitle != "" && newTitle != "" {
				decision.String = nextDec
				syncMap[id] = registerCardSync{oldTitle: oldTitle, newTitle: newTitle}
			}
		}
		if kind == "answer" && srcTurn.Valid {
			if sync, ok := syncMap[srcTurn.Int64]; ok {
				text = syncRegisterAnswerText(text, sync.oldTitle, sync.newTitle)
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO design_turns(id,chat_id,kind,delivery,request_id,request_hash,accepts_choices,edit_version,previous_turn_id,source_turn_id,task_question_seq,decision,answers,choice_closed_at,text,created_at,run_id,answer,notice,answered_at,model,answered_model,context_used,context_window,compacted_at,error,unread)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, chatID, kind, delivery, reqID, reqHash, acceptsChoices, editVer, prevTurn, srcTurn, taskQSeq, decision, answers, choiceClosed, text, createdAt, runID, answer, notice, answeredAt, model, ansModel, ctxUsed, ctxWin, compactedAt, errText, unread)
		if err != nil {
			return fmt.Errorf("insert design_turn %d: %w", id, err)
		}
	}
	return rows.Err()
}

func loadV3ReviewRunDrafts(ctx context.Context, src *sql.DB, plan *migrationPlan) (map[int64]string, error) {
	rows, err := src.QueryContext(ctx, `SELECT id, result FROM runs WHERE stage='design_review' AND result IS NOT NULL AND result<>''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var runID int64
		var result string
		if err := rows.Scan(&runID, &result); err != nil {
			return nil, err
		}
		var wire struct {
			Goal string `json:"goal"`
		}
		if json.Unmarshal([]byte(result), &wire) == nil && wire.Goal != "" {
			if draftID, err := resolveDraftIDForRun(runID, wire.Goal, plan); err == nil {
				out[runID] = draftID
			}
		}
	}
	return out, rows.Err()
}

func draftBodyID(raw string) string {
	var card struct {
		ID string `json:"id"`
	}
	if json.Unmarshal([]byte(raw), &card) != nil {
		return ""
	}
	return card.ID
}

func convertDraftBody(raw, registeredGoal string, plan *migrationPlan) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return raw, nil
	}
	var card map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &card); err != nil {
		return "", err
	}
	oldGoal := registeredGoal
	if oldGoal == "" {
		if idRaw, ok := card["id"]; ok {
			_ = json.Unmarshal(idRaw, &oldGoal)
		}
	}
	mappedGoal, registered := plan.goalMap[oldGoal]
	if err := rewriteDraftGoalRefs(card, plan); err != nil {
		return "", err
	}
	if registered {
		card["id"], _ = json.Marshal(mappedGoal)
	} else {
		delete(card, "id")
	}
	if rawTasks, ok := card["tasks"]; ok {
		if err := rewriteDraftTasks(card, rawTasks, oldGoal, registered, plan); err != nil {
			return "", err
		}
	}
	out, err := json.Marshal(card)
	return string(out), err
}

func rewriteDraftGoalRefs(card map[string]json.RawMessage, plan *migrationPlan) error {
	if raw, ok := card["defect_of"]; ok {
		var defect string
		if err := json.Unmarshal(raw, &defect); err != nil {
			return err
		}
		if defect != "" {
			mapped, err := mapOptionalTaskRef(defect, plan)
			if err != nil {
				return fmt.Errorf("defect_of: %w", err)
			}
			card["defect_of"], _ = json.Marshal(mapped)
		}
	}
	if raw, ok := card["related_goals"]; ok {
		mapped, err := mapRelatedGoalsJSON(string(raw), plan)
		if err != nil {
			return fmt.Errorf("related_goals: %w", err)
		}
		card["related_goals"] = json.RawMessage(mapped)
	}
	return nil
}

func rewriteDraftTasks(card map[string]json.RawMessage, rawTasks json.RawMessage, oldGoal string, registered bool, plan *migrationPlan) error {
	var tasks []map[string]json.RawMessage
	if err := json.Unmarshal(rawTasks, &tasks); err != nil {
		return err
	}
	localMap := map[string]string{}
	for i, task := range tasks {
		var oldTID string
		if idRaw, ok := task["id"]; ok {
			_ = json.Unmarshal(idRaw, &oldTID)
		}
		if registered {
			if newTID, exists := plan.taskMap[taskKey{oldGoal, oldTID}]; exists {
				localMap[oldTID] = newTID
				task["id"], _ = json.Marshal(newTID)
				continue
			}
		}
		if oldTID != "" {
			localMap[oldTID] = strconv.Itoa(i + 1)
		}
		delete(task, "id")
	}
	for _, task := range tasks {
		if err := rewriteTaskDepsField(task, oldGoal, localMap, plan); err != nil {
			return err
		}
	}
	card["tasks"], _ = json.Marshal(tasks)
	return nil
}

func rewriteTaskDepsField(task map[string]json.RawMessage, oldGoal string, localMap map[string]string, plan *migrationPlan) error {
	rawDeps, ok := task["deps"]
	if !ok {
		return nil
	}
	var deps []string
	if err := json.Unmarshal(rawDeps, &deps); err != nil {
		return err
	}
	for i, dep := range deps {
		mapped, err := mapDraftDep(dep, oldGoal, localMap, plan)
		if err != nil {
			return err
		}
		deps[i] = mapped
	}
	task["deps"], _ = json.Marshal(deps)
	return nil
}

func mapDraftDep(dep, oldGoal string, localMap map[string]string, plan *migrationPlan) (string, error) {
	if g, t, cross := strings.Cut(dep, "/"); cross {
		if g == oldGoal {
			if mapped, ok := localMap[t]; ok {
				return mapped, nil
			}
		}
		return mapOptionalTaskRef(dep, plan)
	}
	if mapped, ok := localMap[dep]; ok {
		return mapped, nil
	}
	if oldGoal != "" {
		if mapped, ok := plan.taskMap[taskKey{oldGoal, dep}]; ok {
			return mapped, nil
		}
	}
	return "", fmt.Errorf("unknown dependency %q", dep)
}

type registerTitlePattern struct {
	prefix, suffix, format string
}

var registerPatterns = []registerTitlePattern{
	{"Goal ", "를 등록할까요?", "%s 초안을 등록할까요?"},
	{"Register Goal ", "?", "Register draft %s?"},
	{"Goal ", " を登録しますか？", "下書き %s を登録しますか？"},
	{"要注册 Goal ", " 吗？", "要注册草稿 %s 吗？"},
	{"要註冊 Goal ", " 嗎？", "要註冊草稿 %s 嗎？"},
}

func convertRegisterDecision(raw string, chatID, runID int64, reviewDraftByRun map[int64]string, plan *migrationPlan) (string, string, string, error) {
	var card map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &card); err != nil || card == nil {
		return raw, "", "", nil
	}
	var kind string
	if json.Unmarshal(card["kind"], &kind) != nil || kind != "register" {
		return raw, "", "", nil
	}
	var questions []map[string]json.RawMessage
	if err := json.Unmarshal(card["questions"], &questions); err != nil || len(questions) == 0 {
		return raw, "", "", nil
	}
	var oldTitle string
	if err := json.Unmarshal(questions[0]["title"], &oldTitle); err != nil {
		return raw, "", "", nil
	}
	newTitle := matchRegisterTitle(oldTitle, chatID, reviewDraftByRun[runID], plan)
	if newTitle == "" || newTitle == oldTitle {
		return raw, "", "", nil
	}
	questions[0]["title"], _ = json.Marshal(newTitle)
	card["questions"], _ = json.Marshal(questions)
	out, err := json.Marshal(card)
	return string(out), oldTitle, newTitle, err
}

func matchRegisterTitle(oldTitle string, chatID int64, draftID string, plan *migrationPlan) string {
	for _, pat := range registerPatterns {
		if !strings.HasPrefix(oldTitle, pat.prefix) || !strings.HasSuffix(oldTitle, pat.suffix) {
			continue
		}
		if draftID == "" {
			oldDraft := strings.TrimSuffix(strings.TrimPrefix(oldTitle, pat.prefix), pat.suffix)
			draftID = plan.draftMap[draftKey{chatID, oldDraft}]
		}
		if draftID != "" {
			return fmt.Sprintf(pat.format, draftID)
		}
		return ""
	}
	if draftID != "" {
		return fmt.Sprintf("%s 초안을 등록할까요?", draftID)
	}
	return ""
}

func syncRegisterAnswerText(text, oldTitle, newTitle string) string {
	if strings.HasPrefix(text, oldTitle+":") {
		return newTitle + text[len(oldTitle):]
	}
	return text
}
