package engine

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) designContinue(ctx context.Context, a *attemptState, turn store.DesignTurn, spec *agent.Spec) error {
	chat, turns, err := e.deps.Store.DesignChat(ctx, turn.ChatID)
	if err != nil {
		return err
	}
	var prior store.DesignTurn
	for _, row := range turns {
		if row.Kind != "review" && row.ID < turn.ID && row.ID > prior.ID {
			prior = row
		}
	}
	conversation, target, base, reason := e.designPrior(ctx, prior, turn, spec.ProviderName)
	if reason == "" {
		files, err := e.deps.Store.DesignAttachments(ctx, turn.ChatID)
		if err != nil {
			return err
		}
		var current []store.DesignAttachment
		for _, file := range files {
			if file.TurnID == turn.ID {
				current = append(current, file)
			}
		}
		message, err := e.designTurnMessage(ctx, chat, turn, base, a.base, current, spec.ContextTokens)
		if err != nil {
			reason = err.Error()
		} else if !agent.ContinuationFits(append(append([]codex.Item(nil), conversation.Items...), codex.Item{Kind: "message", Role: "user", Text: message}), spec.ContextTokens) {
			reason = "continuation input does not fit"
		} else {
			spec.Prior, spec.PriorTarget, spec.Continued, spec.RoundMessage = conversation, target, true, message
			return e.continuationNote(ctx, a, prior.RunID)
		}
	}
	e.deps.Logger.Warn("design turn starts fresh", "task", store.DesignGoal+"/"+store.DesignTask, "run", a.runID, "stage", "design", "chat", turn.ChatID, "turn", turn.ID, "prior_run", prior.RunID, "reason", reason)
	spec.Packet, spec.Images, err = e.designPacket(ctx, turn, spec.ContextTokens)
	return err
}

func (e *Engine) designPrior(ctx context.Context, prior, turn store.DesignTurn, provider string) (*agent.Conversation, codex.TargetAccount, string, string) {
	if prior.ID == 0 || prior.RunID <= 0 {
		return nil, codex.TargetAccount{}, "", "previous turn has no run"
	}
	if strings.HasPrefix(prior.Error, "설계자가 답하지 못했습니다") {
		return nil, codex.TargetAccount{}, "", "previous turn failed"
	}
	for _, file := range turn.Attachments {
		if file.Mime != "text/plain" {
			return nil, codex.TargetAccount{}, "", "current turn has an image"
		}
	}
	events, err := e.deps.Store.Events(ctx, prior.RunID)
	if err != nil {
		return nil, codex.TargetAccount{}, "", err.Error()
	}
	conversation, found, err := conversationFromEvents(events)
	if err != nil || !found || len(conversation.Items) == 0 {
		return nil, codex.TargetAccount{}, "", fmt.Sprintf("previous conversation unavailable: %v", err)
	}
	target := designResponseTarget(events)
	if target.Provider != provider {
		return nil, target, "", "previous response provider differs"
	}
	runs, err := e.deps.Store.Runs(ctx, designRef(), nil)
	if err != nil {
		return nil, target, "", err.Error()
	}
	for _, run := range runs {
		if run.ID == prior.RunID && run.BaseCommit != "" {
			return conversation, target, run.BaseCommit, ""
		}
	}
	return nil, target, "", "previous base is absent"
}

// Use the same main/delta boundary as conversationFromEvents, then reuse the
// existing target reader on main responses only.
func designResponseTarget(events []store.Event) codex.TargetAccount {
	requests, err := RunRequests(events)
	if err != nil {
		return codex.TargetAccount{}
	}
	var responses []store.Event
	index, delta := 0, false
	for _, event := range events {
		if event.Kind == agent.ModelRequest {
			delta = requests[index].Instructions == agent.CheckpointInstructions
			index++
		}
		if event.Kind == agent.ModelResponse && !delta {
			responses = append(responses, event)
		}
	}
	return lastResponseTarget(responses, codex.TargetAccount{})
}

func (e *Engine) designTurnMessage(ctx context.Context, chat store.DesignChat, turn store.DesignTurn, old, base string, files []store.DesignAttachment, window int) (string, error) {
	var out strings.Builder
	fmt.Fprintf(&out, "# Turn\n지금: %s\n\n## Base\n", e.deps.Clock.Now().Format(time.RFC3339))
	if old == base {
		fmt.Fprintf(&out, "main 그대로 (%.12s)\n", base)
	} else {
		changed, err := e.deps.Git.ChangedFiles(ctx, old, base)
		if err != nil {
			return "", fmt.Errorf("read changed design files: %w", err)
		}
		fmt.Fprintf(&out, "main %.12s..%.12s\n", old, base)
		for _, file := range changed {
			fmt.Fprintf(&out, "%s\n", file)
		}
		out.WriteString("직전 턴에 읽은 이 파일들의 내용은 지금과 다를 수 있다.\n")
	}
	out.WriteString("\n## Draft\n" + designDraft(chat))
	out.WriteString("\n## Goals\n")
	if err := e.designGoals(ctx, &out); err != nil {
		return "", err
	}
	fmt.Fprintf(&out, "\n## Message\n%s\n", turn.Text)
	finish := strings.Replace(designFinish, "# Finish", "## Finish", 1)
	rest := utf8.RuneCountInString(out.String() + designAttachments(files, nil, true) + finish)
	included := designIncluded(files, designTextBudget(window, rest), max(0, window*27/25-rest))
	out.WriteString(designAttachments(files, included, false))
	out.WriteString(finish)
	return out.String(), nil
}
