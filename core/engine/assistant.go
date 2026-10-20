package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/store"
)

const assistantInterrupted = "이 요청은 중간에 멈췄습니다(엔진 재시작·연결 오류 등). 이미 한 일은 위 기록을 보고, 필요하면 다시 말해 주세요."
const assistantDisabled = "비서가 꺼져 있습니다. 콘솔 설정에서 켜세요."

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

// assistantRequest keeps a question and its answer together without including
// earlier replies or external tool results in the action judge's request.
func (e *Engine) assistantRequest(ctx context.Context, turn store.DesignTurn) (string, error) {
	if turn.Kind != "answer" {
		return turn.Text, nil
	}
	_, turns, err := e.deps.Store.DesignChat(ctx, turn.ChatID)
	if err != nil {
		return "", err
	}
	deliveries, err := e.deps.Store.DesignDeliveries(ctx, turn.ChatID)
	if err != nil {
		return "", err
	}
	return designReviewMessage(turn, turns, deliveries), nil
}

// assistantStartTaint marks a turn whose conversation still carries an earlier
// exposed answer, inspecting only the runs of the turns actually kept.
func (e *Engine) assistantStartTaint(ctx context.Context, runID int64, a *agent.Assistant, chat int64, id int64) error {
	c, turns, err := e.deps.Store.DesignChat(ctx, chat)
	if err != nil {
		return err
	}
	if c.CheckpointTainted {
		a.Tainted = true
		return e.writeNote(ctx, runID, map[string]any{"assistant_taint": "checkpoint"})
	}
	kept := assistantContextTurns(turns, id)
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

func (e *Engine) assistantContinuedTaint(ctx context.Context, run int64, a *agent.Assistant, prior *designContinuation) error {
	a.Tainted = prior.tainted || prior.exposed
	if prior.tainted {
		return e.writeNote(ctx, run, map[string]any{"assistant_taint": "continued"})
	}
	return nil
}

// assistantContextTurns keeps every completed, unmarked turn. Compaction, not
// silent truncation, owns the conversation budget.
func assistantContextTurns(turns []store.DesignTurn, id int64) []store.DesignTurn {
	var blocks []store.DesignTurn
	for _, turn := range turns {
		if turn.ID != id && turn.Complete() && turn.CompactedAt.IsZero() {
			blocks = append(blocks, turn)
		}
	}
	return blocks
}

// assistantTurnBlock is the conversation block for one answered turn: the user's
// own words with attachment names and the answer. Notices and error lines stay
// out of every model context.
func assistantTurnBlock(turn store.DesignTurn) string {
	block := fmt.Sprintf("\n사용자: %s\n", turn.Text)
	for _, file := range turn.Attachments {
		block += "첨부: " + file.Name + "\n"
	}
	if turn.Answer != "" {
		block += "비서: " + turn.Answer + "\n"
	}
	if len(turn.Decision) != 0 {
		block += "결정 카드: " + string(turn.Decision) + "\n"
	}
	return block
}

func assistantConversation(turns []store.DesignTurn, id int64) string {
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
		blocks = append(blocks, assistantTurnBlock(turn))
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
