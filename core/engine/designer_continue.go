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
	prior, missed := designPrevious(turns, turn.ID)
	conversation, target, base, reason := e.designPrior(ctx, prior)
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
		message, images, err := e.designTurnMessage(ctx, chat, turn, base, a.base, current, missed, spec.ContextTokens)
		if err != nil {
			reason = err.Error()
		} else if !designImagesFit(conversation.Items, images) {
			reason = "images over request limit"
		} else if !agent.ContinuationFits(append(append([]codex.Item(nil), conversation.Items...), codex.Item{Kind: "message", Role: "user", Text: message}), spec.ContextTokens) {
			reason = "continuation input does not fit"
		} else {
			spec.Prior, spec.PriorTarget, spec.Continued, spec.RoundMessage = conversation, target, true, message
			spec.RoundImages = images
			return e.continuationNote(ctx, a, prior.RunID)
		}
	}
	e.deps.Logger.Warn("design turn starts fresh", "task", store.DesignGoal+"/"+store.DesignTask, "run", a.runID, "stage", "design", "chat", turn.ChatID, "turn", turn.ID, "prior_run", prior.RunID, "reason", reason)
	spec.Packet, spec.Images, err = e.designPacket(ctx, turn, spec.ContextTokens)
	return err
}

func (e *Engine) designPrior(ctx context.Context, prior store.DesignTurn) (*agent.Conversation, codex.TargetAccount, string, string) {
	if prior.ID == 0 || prior.RunID <= 0 {
		return nil, codex.TargetAccount{}, "", "previous turn has no run"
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

func (e *Engine) designTurnMessage(ctx context.Context, chat store.DesignChat, turn store.DesignTurn, old, base string, files []store.DesignAttachment, missed []store.DesignTurn, window int) (string, []codex.Image, error) {
	var out strings.Builder
	fmt.Fprintf(&out, "# Turn\n지금: %s\n\n## Base\n", e.deps.Clock.Now().Format(time.RFC3339))
	if old == base {
		fmt.Fprintf(&out, "main 그대로 (%.12s)\n", base)
	} else {
		changed, err := e.deps.Git.ChangedFiles(ctx, old, base)
		if err != nil {
			return "", nil, fmt.Errorf("read changed design files: %w", err)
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
		return "", nil, err
	}
	if len(missed) > 0 {
		out.WriteString("\n## 답하지 못한 메시지\n")
		for _, row := range missed {
			fmt.Fprintf(&out, "- %s: %s", row.CreatedAt.Format(time.RFC3339), row.Text)
			if n := len(row.Attachments); n > 0 {
				fmt.Fprintf(&out, " (첨부 %d개는 다시 보내지 않았다)", n)
			}
			out.WriteString("\n")
		}
	}
	fmt.Fprintf(&out, "\n## Message\n%s\n", turn.Text)
	finish := strings.Replace(designFinish, "# Finish", "## Finish", 1)
	rest := utf8.RuneCountInString(out.String() + designAttachments(files, nil, true) + finish)
	included := designIncluded(files, designTextBudget(window, rest), max(0, window*27/25-rest))
	out.WriteString(designAttachments(files, included, false))
	out.WriteString(finish)
	var images []codex.Image
	for _, file := range files {
		if file.Mime != "text/plain" && included[file.ID] {
			images = append(images, codex.Image{Mime: file.Mime, Data: file.Data})
		}
	}
	return out.String(), images, nil
}

// DesignChat returns turns in id order; retain that order for missed messages.
func designPrevious(turns []store.DesignTurn, id int64) (store.DesignTurn, []store.DesignTurn) {
	var prior store.DesignTurn
	var missed []store.DesignTurn
	for _, row := range turns {
		if row.Kind == "review" || row.ID >= id {
			continue
		}
		if strings.HasPrefix(row.Error, "설계자가 답하지 못했습니다") {
			missed = append(missed, row)
		} else {
			prior, missed = row, nil
		}
	}
	return prior, missed
}

func designImagesFit(items []codex.Item, images []codex.Image) bool {
	count, size := len(images), 0
	for _, image := range images {
		size += len(image.Data)
	}
	for _, item := range items {
		count += len(item.Images)
		for _, image := range item.Images {
			size += len(image.Data)
		}
	}
	return count <= 20 && size <= designImageBytes
}
