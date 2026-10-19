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
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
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

func (e *Engine) runAssistant(ctx context.Context, a *attemptState, turn store.DesignTurn) (store.DesignTurnMeta, error) {
	return e.runAssistantTurn(ctx, a, turn, e.openDesignMCP)
}

func (e *Engine) runAssistantTurn(ctx context.Context, a *attemptState, turn store.DesignTurn, openMCP func(context.Context, bool) (*agent.MCPSession, error)) (meta store.DesignTurnMeta, err error) {
	cfg, err := config.Load(filepath.Join(e.deps.ProjectPath, ".theora", "config", "theora.json"))
	if err != nil {
		return store.DesignTurnMeta{}, err
	}
	if cfg.Assistant == nil {
		writeErr := e.deps.Store.FailDesignTurn(ctx, turn.ID, a.runID, assistantDisabled, store.DesignTurnMeta{})
		return store.DesignTurnMeta{}, errors.Join(errors.New(assistantDisabled), writeErr)
	}
	memory := filepath.Join(e.deps.ProjectPath, ".theora", "assistant", "memory")
	if err := os.MkdirAll(memory, 0700); err != nil {
		return store.DesignTurnMeta{}, err
	}
	if err := e.pruneAssistantUndo(); err != nil {
		return store.DesignTurnMeta{}, err
	}
	spec, err := e.designSpec(ctx, a, turn, "")
	if err != nil {
		return store.DesignTurnMeta{}, err
	}
	spec.Role, spec.Design, spec.AcceptsChoices = "assistant", nil, false
	policy := agent.AssistantPolicy{Mode: cfg.Assistant.Mode, Folders: append(append([]string{}, cfg.Assistant.Folders...), memory)}
	for _, rule := range cfg.Assistant.Rules {
		policy.Rules = append(policy.Rules, agent.AssistantRule{Kind: rule.Kind, Target: append([]string{}, rule.Target...), Outside: rule.Outside, Action: rule.Action})
	}
	spec.Assistant = &agent.Assistant{Policy: policy, MemoryDir: memory, UndoDir: assistantUndo(e.deps.ProjectPath, turn.ID), ProjectDir: e.deps.ProjectPath, TmpDir: filepath.Join(e.deps.ProjectPath, ".theora", "assistant", "tmp")}
	e.assistantCallbacks(a.runID, spec.Assistant, turn)
	spec.MCP, err = openMCP(ctx, true)
	if err != nil {
		return store.DesignTurnMeta{}, err
	}
	defer func() { err = errors.Join(err, spec.MCP.Close()) }()
	// Both request build and start taint need the finished conversation context.
	if spec.Packet, spec.Images, err = e.assistantMessage(ctx, turn, spec, cfg.Assistant.Name); err != nil {
		return store.DesignTurnMeta{}, err
	}
	if err := e.assistantStartTaint(ctx, a.runID, spec.Assistant, turn.ChatID, turn.ID); err != nil {
		return store.DesignTurnMeta{}, err
	}
	result, err := agent.Run(ctx, spec)
	a.result, a.usage = result.Maestro, store.Usage{Input: result.Usage.Input, Output: result.Usage.Output, CachedInput: result.Usage.CachedInput}
	if err == nil && result.Kind == "steered" {
		a.result = designSteeredResult()
	}
	if err == nil && result.Kind != "steered" && result.Maestro == nil {
		err = &agent.RunError{Failure: string(graph.NoSubmit)}
	}
	return e.designContext(spec, result), err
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
	_, turns, err := e.deps.Store.DesignChat(ctx, chat)
	if err != nil {
		return err
	}
	kept, _ := assistantContextTurns(turns, id)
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

// assistantContextTurns returns the completed earlier turns whose blocks fit the
// conversation budget and how many blocks were dropped. The current turn and
// incomplete turns are not conversation blocks.
func assistantContextTurns(turns []store.DesignTurn, id int64) ([]store.DesignTurn, int) {
	var blocks []store.DesignTurn
	total := 0
	for _, turn := range turns {
		if turn.ID == id || !turn.Complete() {
			continue
		}
		blocks = append(blocks, turn)
		total += utf8.RuneCountInString(assistantTurnBlock(turn))
	}
	start := 0
	for total > 39900 && start < len(blocks) {
		total -= utf8.RuneCountInString(assistantTurnBlock(blocks[start]))
		start++
	}
	return blocks[start:], start
}

func assistantTurnBlock(turn store.DesignTurn) string {
	block := fmt.Sprintf("\n사용자: %s\n", turn.Text)
	for _, file := range turn.Attachments {
		block += "첨부: " + file.Name + "\n"
	}
	if turn.Answer != "" {
		block += "비서: " + turn.Answer + "\n"
	}
	return block
}

func assistantConversation(turns []store.DesignTurn, id int64) string {
	kept, omitted := assistantContextTurns(turns, id)
	prefix := ""
	if omitted > 0 {
		prefix = fmt.Sprintf("앞 대화 %d턴 생략, 메모리를 본다\n", omitted)
	}
	var blocks []string
	for _, turn := range kept {
		blocks = append(blocks, assistantTurnBlock(turn))
	}
	return prefix + strings.Join(blocks, "")
}

func (e *Engine) assistantMessage(ctx context.Context, turn store.DesignTurn, spec agent.Spec, name string) (string, []codex.Image, error) {
	_, turns, err := e.deps.Store.DesignChat(ctx, turn.ChatID)
	if err != nil {
		return "", nil, err
	}
	memory, err := os.ReadFile(filepath.Join(spec.Assistant.MemoryDir, "MEMORY.md"))
	if err != nil && !os.IsNotExist(err) {
		return "", nil, err
	}
	text := []rune(string(memory))
	out := "# Conversation\n" + assistantConversation(turns, turn.ID) + "\n# Memory\n" + string(text[:min(8000, len(text))])
	if name == "" {
		name = "비서"
	}
	out += fmt.Sprintf("\n# Turn\n이름: %s\n지금: %s\n모드: %s\n지정 폴더: %s\n메모리 폴더: %s\n프로젝트 경로: %s\n\n%s\n", name, e.deps.Clock.Now().Format(time.RFC3339), spec.Assistant.Policy.Mode, strings.Join(spec.Assistant.Policy.Folders, ", "), spec.Assistant.MemoryDir, e.deps.ProjectPath, turn.Text)
	files, err := e.deps.Store.DesignAttachments(ctx, turn.ChatID)
	if err != nil {
		return "", nil, err
	}
	var current []store.DesignAttachment
	for _, file := range files {
		if file.TurnID == turn.ID {
			current = append(current, file)
		}
	}
	rest := utf8.RuneCountInString(out + designAttachments(current, nil, true))
	included := designIncluded(current, designTextBudget(spec.ContextTokens, rest), max(0, spec.ContextTokens*27/25-rest))
	out += designAttachments(current, included, false)
	var images []codex.Image
	for _, file := range current {
		if file.Mime != "text/plain" && included[file.ID] {
			images = append(images, codex.Image{Mime: file.Mime, Data: file.Data})
		}
	}
	return out, images, nil
}
