package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) designBoundary(turn int64) func(context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) {
		return e.deps.Store.DesignSteerPending(ctx, turn)
	}
}

func designSteeredResult() *agent.MaestroResult {
	return &agent.MaestroResult{Action: "steered", Text: store.DesignSteeredText}
}

// publishDesignTurn checks again after agent completion. Designer replies also
// repeat this check in their final writer transaction, including decision writes.
func (e *Engine) publishDesignTurn(ctx context.Context, turn store.DesignTurn, run int64, result any, meta store.DesignTurnMeta) error {
	steer, err := e.deps.Store.DesignSteerPending(ctx, turn.ID)
	if err != nil {
		return err
	}
	value, _ := result.(*agent.MaestroResult)
	if steer || (value != nil && value.Action == "steered") {
		meta.Decision = nil
		return e.deps.Store.AnswerDesignTurnThen(ctx, turn.ID, run, store.DesignSteeredText, meta, e.deps.Clock.Now(), nil)
	}
	if turn.Kind == "review" {
		return e.finishDesignReview(ctx, turn, run, result, meta, nil)
	}
	var next *store.DesignTurnNext
	if proposal := value.DraftAction; proposal != nil && proposal.Action == "register" {
		next = &store.DesignTurnNext{Kind: "review", Text: fmt.Sprintf("설계 리뷰 · %s r%d", proposal.Goal, proposal.Revision)}
	}
	return e.deps.Store.AnswerDesignTurnThen(ctx, turn.ID, run, value.Text, meta, e.deps.Clock.Now(), next)
}

func (e *Engine) designContinue(ctx context.Context, a *attemptState, turn store.DesignTurn, spec *agent.Spec) error {
	chat, _, err := e.deps.Store.DesignChat(ctx, turn.ChatID)
	if err != nil {
		return err
	}
	turns, err := e.deps.Store.DesignDeliveries(ctx, turn.ChatID)
	if err != nil {
		return err
	}
	runs, err := e.deps.Store.Runs(ctx, designRef(), nil)
	if err != nil {
		return err
	}
	prior, missed := designPrevious(turns, turn.ID, runs)
	conversation, target, base, reason := e.designPrior(ctx, prior)
	if reason == "" && conversation.CharsPerToken == 0 {
		answered, _ := designPrevious(turns, prior.ID, nil)
		if previous, _, _, why := e.designPrior(ctx, answered); why == "" {
			conversation.CharsPerToken = previous.CharsPerToken
		}
	}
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
		} else if !agent.ContinuationFits(append(append([]codex.Item(nil), conversation.Items...), codex.Item{Kind: "message", Role: "user", Text: message}), spec.ContextTokens, conversation.CharsPerToken) {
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
	conversation, target, err := designBoundaryConversation(events)
	if err != nil || conversation == nil || len(conversation.Items) == 0 {
		return nil, codex.TargetAccount{}, "", fmt.Sprintf("previous conversation unavailable: %v", err)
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

// A run steered before its first main request still owns a real input. Retain
// its assembled Turn without claiming a synthetic model_request or application.
func designBoundaryConversation(events []store.Event) (*agent.Conversation, codex.TargetAccount, error) {
	conversation, _, err := conversationFromEvents(events)
	target := designResponseTarget(events)
	if err != nil {
		return nil, target, err
	}
	for _, event := range events {
		if event.Kind != agent.Note {
			continue
		}
		var value struct {
			Conversation *agent.Conversation `json:"design_boundary"`
			Target       codex.TargetAccount `json:"design_target"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &value); err != nil {
			return nil, target, err
		}
		if value.Conversation != nil {
			conversation = value.Conversation
			if target.Provider == "" {
				target = value.Target
			}
		}
	}
	return conversation, target, nil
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
		fmt.Fprintf(&out, "main %.12s..%.12s\n", old, base)
		out.WriteString("main이 바뀌었다. 직전 턴까지 읽은 파일은 지금과 다를 수 있으니, 초안에 인용하기 전에 다시 읽는다.\n")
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
			for _, file := range row.Attachments {
				fmt.Fprintf(&out, " (첨부: %s, 본문은 다시 보내지 않았다)", file.Name)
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

// Walk durable execution links, not creation ids. Follow-up review results have
// explicit sources; they may accompany a revise but never supply its conversation.
func designHistory(turns []store.DesignDelivery, id int64) []store.DesignTurn {
	byID := make(map[int64]store.DesignDelivery, len(turns))
	for _, row := range turns {
		byID[row.ID] = row
	}
	var backwards []store.DesignTurn
	seen := make(map[int64]bool)
	for row := byID[id]; row.ID != 0 && !seen[row.ID]; {
		seen[row.ID] = true
		if row.ID != id {
			backwards = append(backwards, row.DesignTurn)
		}
		if row.Kind == "revise" && row.SourceTurnID != nil {
			if review := byID[*row.SourceTurnID]; review.Kind == "review" && review.RunID > 0 {
				backwards = append(backwards, review.DesignTurn)
			}
		}
		if row.PreviousTurnID == nil {
			break
		}
		row = byID[*row.PreviousTurnID]
	}
	for i, j := 0, len(backwards)-1; i < j; i, j = i+1, j-1 {
		backwards[i], backwards[j] = backwards[j], backwards[i]
	}
	return backwards
}

func designPrevious(turns []store.DesignDelivery, id int64, runs []store.Run) (store.DesignTurn, []store.DesignTurn) {
	failures := make(map[int64]graph.Failure, len(runs))
	for _, run := range runs {
		failures[run.ID] = run.Failure
	}
	var prior store.DesignTurn
	var missed []store.DesignTurn
	for _, row := range designHistory(turns, id) {
		if row.Kind == "review" {
			continue
		}
		if row.Answer == "" && row.Error != "" && failures[row.RunID] != graph.ProviderUnavailable {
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
