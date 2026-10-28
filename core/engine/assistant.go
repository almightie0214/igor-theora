package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

const assistantInterrupted = "이 요청은 중간에 멈췄습니다(엔진 재시작·연결 오류 등). 이미 한 일은 위 기록을 보고, 필요하면 다시 말해 주세요."

func assistantUndo(project string, turn int64) string {
	return filepath.Join(project, ".theora", "assistant", "undo", strconv.FormatInt(turn, 10))
}

func RestoreAssistantTurn(projectPath string, turnID int64) ([]string, error) {
	if turnID <= 0 {
		return nil, errors.New("assistant turn id must be positive")
	}
	return agent.RestoreAssistantTurn(assistantUndo(projectPath, turnID))
}

func (e *Engine) pruneAssistantUndo() error {
	dir := filepath.Join(e.deps.ProjectPath, ".theora", "assistant", "undo")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if e.deps.Clock.Now().Sub(info.ModTime()) > 30*24*time.Hour {
			if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// The action judge sees what the user read and chose, not surrounding replies or tool results.
func (e *Engine) assistantRequest(ctx context.Context, turn store.DesignTurn) (string, error) {
	if turn.Kind != "answer" || len(turn.Answers) == 0 {
		return turn.Text, nil
	}
	deliveries, err := e.deps.Store.DesignDeliveries(ctx, turn.ChatID)
	if err != nil {
		return "", err
	}
	var source *int64
	for _, row := range deliveries {
		if row.ID == turn.ID {
			source = row.SourceTurnID
		}
	}
	for _, row := range deliveries {
		if source != nil && row.ID == *source {
			return assistantChoiceRequest(turn, row.Decision)
		}
	}
	return "", fmt.Errorf("answer turn %d has no source question", turn.ID)
}

func assistantChoiceRequest(turn store.DesignTurn, raw json.RawMessage) (string, error) {
	choice, err := agent.ParseDesignChoice(raw)
	if err != nil {
		return "", fmt.Errorf("read answer question: %w", err)
	}
	var answers []store.DesignAnswer
	if err := json.Unmarshal(turn.Answers, &answers); err != nil {
		return "", fmt.Errorf("read turn answers: %w", err)
	}
	if len(answers) != len(choice.Questions) {
		return "", errors.New("turn answers do not match question count")
	}
	var out strings.Builder
	out.WriteString("# 사용자가 답한 질문과 고른 선택지\n설계자가 쓴 질문과 사용자가 고른 선택지다. 사용자는 이것을 읽고 골랐다.\n")
	for i, question := range choice.Questions {
		answer := answers[i]
		selected := "직접 입력"
		if answer.OptionID != "" {
			selected = ""
			for _, option := range question.Options {
				if option.ID != answer.OptionID {
					continue
				}
				selected = "고른 선택지: " + option.Label
				if option.Description != "" {
					selected += " — " + option.Description
				}
			}
			if selected == "" {
				return "", errors.New("turn answer option is absent from question")
			}
		}
		fmt.Fprintf(&out, "\n## %s\n%s\n%s\n", question.Title, question.Description, selected)
		if answer.Text != "" {
			fmt.Fprintf(&out, "덧붙인 글: %s\n", answer.Text)
		}
	}
	fmt.Fprintf(&out, "\n# 사용자 답\n%s", turn.Text)
	return out.String(), nil
}

func untrustedInput(requestID string) (string, bool) {
	for _, kind := range []string{"handover", "forward", "carried"} {
		if strings.HasPrefix(requestID, kind+":") {
			return kind, true
		}
	}
	return "", false
}

// Other agents' material starts untrusted; later turns inherit only the context still kept.
func (e *Engine) assistantStartTaint(ctx context.Context, runID int64, a *agent.Assistant, chat int64, id int64) error {
	c, _, err := e.deps.Store.DesignChat(ctx, chat)
	if err != nil {
		return err
	}
	deliveries, err := e.deps.Store.DesignDeliveries(ctx, chat)
	if err != nil {
		return err
	}
	if err := e.assistantHandover(ctx, a, chat, id, deliveries); err != nil {
		return err
	}
	for _, turn := range deliveries {
		if kind, ok := untrustedInput(turn.RequestID); turn.ID == id && ok {
			a.Tainted = true
			return e.writeNote(ctx, runID, map[string]any{"assistant_taint": kind})
		}
	}
	if c.CheckpointTainted {
		a.Tainted = true
		return e.writeNote(ctx, runID, map[string]any{"assistant_taint": "checkpoint"})
	}
	kept := assistantContextTurns(designTurns(deliveries), id)
	included := make([]int64, len(kept))
	for i, turn := range kept {
		included[i] = turn.RunID
	}
	tainted, err := e.deps.Store.AssistantTaintedRuns(ctx, included)
	if err != nil {
		return err
	}
	for _, run := range included {
		if tainted[run] {
			a.Tainted = true
			return e.writeNote(ctx, runID, map[string]any{"assistant_taint": "history"})
		}
	}
	return nil
}

func (e *Engine) assistantHandover(ctx context.Context, a *agent.Assistant, chat, id int64, turns []store.DesignDelivery) error {
	for _, turn := range turns {
		if turn.ChatID != chat || !strings.HasPrefix(turn.RequestID, "handover:") {
			continue
		}
		key := strings.Split(turn.RequestID, ":")
		if len(key) != 3 {
			continue
		}
		task := strings.Split(key[1], "/")
		run, err := strconv.ParseInt(key[2], 10, 64)
		if len(task) != 2 || task[0] == "" || task[1] == "" || err != nil || run <= 0 {
			continue
		}
		owned, err := e.deps.Store.HasChatMark(ctx, fmt.Sprintf("handover-chat:%d", chat))
		if err != nil || !owned {
			return err
		}
		a.Handover = turn.RequestID
		a.Told = func(ctx context.Context) error {
			writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancel()
			return e.deps.Store.SaveChatMark(writeCtx, fmt.Sprintf("handover-told:%d", id), graph.TaskRef{GoalID: task[0], ID: task[1]}, e.deps.Clock.Now())
		}
		return nil
	}
	return nil
}

func (e *Engine) assistantContinuedTaint(ctx context.Context, run int64, a *agent.Assistant, prior *designContinuation) error {
	a.Tainted = a.Tainted || prior.tainted || prior.exposed
	if a.Tainted {
		return e.writeNote(ctx, run, map[string]any{"assistant_taint": "continued"})
	}
	return nil
}

// Compaction, not silent truncation, owns the conversation budget.
func assistantContextTurns(turns []store.DesignTurn, id int64) []store.DesignTurn {
	var blocks []store.DesignTurn
	for _, turn := range turns {
		if turn.ID != id && turn.Complete() && turn.CompactedAt.IsZero() {
			blocks = append(blocks, turn)
		}
	}
	return blocks
}

func assistantTurnBlock(turn store.DesignTurn, name string, chat store.DesignChat) string {
	if turn.Kind == "task_question" {
		return taskQuestionBlock(turn, chat)
	}
	block := fmt.Sprintf("\n사용자: %s\n", turn.Text)
	for _, file := range turn.Attachments {
		block += "첨부: " + file.Name + "\n"
	}
	if turn.Answer != "" {
		block += name + ": " + turn.Answer + "\n"
	}
	if len(turn.Decision) != 0 {
		block += "결정 카드: " + string(turn.Decision) + "\n"
	}
	return block
}

func assistantConversation(turns []store.DesignTurn, id int64, name string, chat store.DesignChat) string {
	kept := assistantContextTurns(turns, id)
	prefix := ""
	var blocks, missed []string
	for _, turn := range kept {
		if turn.Answer == "" && turn.Error != "" {
			line := fmt.Sprintf("- %s: %s\n", turn.CreatedAt.Format(time.RFC3339), turn.Text)
			if len(turn.Attachments) > 0 {
				line = strings.TrimSuffix(line, "\n") + fmt.Sprintf(" (첨부 %d개는 다시 보내지 않았다)\n", len(turn.Attachments))
			}
			missed = append(missed, line)
			continue
		}
		blocks = append(blocks, assistantTurnBlock(turn, name, chat))
	}
	if len(missed) > 0 {
		prefix += "## 답하지 못한 메시지\n" + strings.Join(missed, "")
	}
	return prefix + strings.Join(blocks, "")
}

// designTurns drops admission metadata so packet history uses the chat order.
func designTurns(turns []store.DesignDelivery) []store.DesignTurn {
	out := make([]store.DesignTurn, len(turns))
	for i, turn := range turns {
		out[i] = turn.DesignTurn
	}
	return out
}
