package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func writeChatCheckpoint(out *strings.Builder, text string) error {
	if text == "" {
		return nil
	}
	var fields map[string][]string
	if err := json.Unmarshal([]byte(text), &fields); err != nil {
		return err
	}
	out.WriteString("\n# Checkpoint\n")
	for _, key := range []string{"decisions", "open_findings", "blockers", "remaining_work", "notes"} {
		fmt.Fprintf(out, "## %s\n", key)
		for _, value := range fields[key] {
			fmt.Fprintf(out, "- %s\n", value)
		}
	}
	return nil
}

func (e *Engine) runChatCompact(ctx context.Context, a *attemptState, turn store.DesignTurn) (store.DesignTurnMeta, error) {
	code := lang.Current()
	spec, err := e.designSpec(ctx, a, turn)
	if err != nil {
		return store.DesignTurnMeta{}, err
	}
	cfg, err := config.Load(filepath.Join(e.deps.ProjectPath, ".theora", "config", "theora.json"))
	if err != nil {
		return store.DesignTurnMeta{}, err
	}
	n, err := e.compactChat(ctx, a, turn, &spec, true, config.AssistantDisplayName(cfg.Assistant))
	text := fmt.Sprintf(lang.Text(code, "압축했습니다 (%d턴)"), n)
	if n < 0 {
		text = lang.Text(code, "압축하지 못했습니다.")
	}
	a.result = &agent.MaestroResult{Action: "reply", Text: text}
	return store.DesignTurnMeta{}, err
}

func chatCompactCount(turns []store.DesignTurn, all bool, name string, chat store.DesignChat) (int, int) {
	before := utf8.RuneCountInString(assistantConversation(turns, 0, name, chat))
	if all {
		return len(turns), before
	}
	n := 0
	if before > 39900 {
		for n < len(turns)-1 && utf8.RuneCountInString(assistantConversation(turns[n:], 0, name, chat)) > before/2 {
			n++
		}
	}
	return n, before
}

// One attempt per starting turn; a failed summary leaves the conversation intact so the next turn still proceeds.
func (e *Engine) compactChat(ctx context.Context, a *attemptState, turn store.DesignTurn, spec *agent.Spec, all bool, name string) (int, error) {
	chat, turns, err := e.deps.Store.DesignChat(ctx, turn.ChatID)
	if err != nil {
		return 0, err
	}
	kept := assistantContextTurns(turns, turn.ID)
	n, before := chatCompactCount(kept, all, name, chat)
	if n == 0 {
		return 0, nil // The newest completed turn must remain.
	}
	resp, err := e.chatCheckpointCall(ctx, a, spec, agent.ChatCheckpointRequest(*spec, []byte(chat.Checkpoint), assistantConversation(kept[:n], 0, name, chat)))
	var data []byte
	if err == nil {
		data, err = agent.MergeChatCheckpoint([]byte(chat.Checkpoint), resp)
	}
	var previous, next strings.Builder
	if err == nil {
		err = errors.Join(writeChatCheckpoint(&previous, chat.Checkpoint), writeChatCheckpoint(&next, string(data)))
	}
	after := utf8.RuneCountInString(assistantConversation(kept[n:], 0, name, chat)) + utf8.RuneCountInString(next.String())
	charsBefore := before + utf8.RuneCountInString(previous.String())
	if err == nil && after >= charsBefore {
		err = errors.New("compaction did not reduce input")
	}
	if err != nil {
		return e.failChatCompaction(ctx, a.runID, turn.ChatID, spec, err)
	}
	ids, runs := make([]int64, n), make([]int64, n)
	for i, t := range kept[:n] {
		ids[i], runs[i] = t.ID, t.RunID
	}
	tainted, err := e.deps.Store.AssistantTaintedRuns(ctx, runs)
	if err != nil {
		return e.failChatCompaction(ctx, a.runID, turn.ChatID, spec, err)
	}
	isTainted := chat.CheckpointTainted || len(tainted) > 0 || taskQuestionsInContext(kept[:n])
	if err := e.deps.Store.CompactDesignChat(ctx, turn.ChatID, string(data), ids, isTainted, chat.ContextVersion, e.deps.Clock.Now()); err != nil {
		return e.failChatCompaction(ctx, a.runID, turn.ChatID, spec, err)
	}
	return n, e.writeNote(ctx, a.runID, map[string]any{"compaction": map[string]any{"chat": turn.ChatID, "removed_turns": n, "chars_before": charsBefore, "chars_after": after, "tainted": isTainted}})
}

func (e *Engine) failChatCompaction(ctx context.Context, run, chat int64, spec *agent.Spec, cause error) (int, error) {
	noteErr := e.writeNote(ctx, run, map[string]any{"compaction_failed": map[string]any{"chat": chat, "error": cause.Error()}})
	if spec.Limits.MaxTotalTokens <= 0 || spec.Limits.MaxRunDuration <= 0 || ctx.Err() != nil {
		return -1, errors.Join(cause, noteErr)
	}
	return -1, noteErr
}

func (e *Engine) chatCheckpointCall(ctx context.Context, a *attemptState, spec *agent.Spec, req codex.Request) (codex.Response, error) {
	data, err := json.Marshal(req)
	if err != nil {
		return codex.Response{}, err
	}
	if err := spec.Sink(agent.ModelRequest, data); err != nil {
		return codex.Response{}, err
	}
	started := e.deps.Clock.Now()
	bounded, cancel := e.deps.Clock.WithTimeout(ctx, spec.Limits.MaxRunDuration)
	defer cancel()
	resp, err := spec.Provider.Complete(bounded, req)
	spec.Limits.MaxRunDuration -= e.deps.Clock.Now().Sub(started)
	usage := codex.Usage{}
	if err == nil {
		usage = resp.Usage
		spec.Limits.MaxTotalTokens -= resp.Usage.Output
	}
	for _, tried := range resp.Tried {
		usage.Input += tried.Usage.Input
		usage.CachedInput += tried.Usage.CachedInput
		usage.Output += tried.Usage.Output
	}
	a.usage.Input += usage.Input
	a.usage.CachedInput += usage.CachedInput
	a.usage.Output += usage.Output
	if err != nil {
		return resp, errors.Join(err, e.writeNote(ctx, a.runID, map[string]any{"provider_error": err.Error(), "provider_tried": resp.Tried}))
	}
	data, err = json.Marshal(resp)
	if err == nil {
		err = spec.Sink(agent.ModelResponse, data)
	}
	if err == nil && (spec.Limits.MaxTotalTokens <= 0 || spec.Limits.MaxRunDuration <= 0) {
		err = &agent.RunError{Failure: string(graph.BudgetExhausted), Cause: errors.New("chat checkpoint used turn allowance")}
	}
	return resp, err
}
