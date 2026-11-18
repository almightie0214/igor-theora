package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

const designRestartMessage = "# Restart\n엔진이 재시작돼 이 요청을 이어서 처리한다. 마지막 기록 뒤의 도구 호출은 실행되지 않았거나 실행됐지만 결과가 기록되지 않았을 수 있다. 파일 쓰기·명령·초안 저장은 현재 상태를 먼저 확인한 뒤 다시 할지 정하라. 같은 사용자 요청을 끝내고 reply로 답하라."

// A repeated delivery belongs to the earlier run that recorded it.
func continuedNote(events []store.Event) int64 {
	var id int64
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note struct {
			ContinuedFrom int64 `json:"continued_from"`
		}
		if json.Unmarshal([]byte(event.Payload), &note) == nil && note.ContinuedFrom != 0 {
			id = note.ContinuedFrom
		}
	}
	return id
}

type designChain struct {
	Start          int64   `json:"start"`
	Prior          int64   `json:"prior,omitempty"`
	Turns          []int64 `json:"turns"`
	Checkpoint     string  `json:"checkpoint"`
	ContextVersion int64   `json:"context_version,omitempty"`
}

func chatTurnAnswered(turn store.DesignTurn) bool {
	return chatTurnKind(turn.Kind) && turn.RunID != 0 && turn.Answer != "" && turn.Error == ""
}

func chatTurnKind(kind string) bool { return kind == "" || kind == "answer" || kind == "revise" }

func designCheckpointHash(text string) string {
	if text == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
}

func designChainFromEvents(events []store.Event) (*designChain, error) {
	var chain *designChain
	for _, event := range events {
		if event.Kind != agent.Note {
			continue
		}
		var note struct {
			Chain *designChain `json:"chat_chain"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
			return nil, err
		}
		if note.Chain != nil {
			chain = note.Chain
		}
	}
	return chain, nil
}

func designChainValid(chat store.DesignChat, turns []store.DesignDelivery, chain *designChain) bool {
	if chain == nil || chain.Start == 0 || chain.ContextVersion != chat.ContextVersion || designCheckpointHash(chat.Checkpoint) != chain.Checkpoint {
		return false
	}
	for _, id := range chain.Turns {
		found := false
		for _, row := range turns {
			if row.ID == id {
				if !row.CompactedAt.IsZero() {
					return false
				}
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// Checkpoint and refresh responses do not identify the model that owns the main conversation.
func designLastFrame(events []store.Event) (codex.Request, codex.TargetAccount, error) {
	requests, err := RunRequests(events)
	if err != nil {
		return codex.Request{}, codex.TargetAccount{}, err
	}
	var last codex.Request
	var target codex.TargetAccount
	index, auxiliary := 0, false
	for _, event := range events {
		switch event.Kind {
		case agent.ModelRequest:
			req := requests[index]
			index++
			auxiliary = req.Refresh || agent.CheckpointRequest(req)
			if !auxiliary {
				last = req
			}
		case agent.ModelResponse:
			if auxiliary {
				continue
			}
			var response codex.Response
			if err := json.Unmarshal([]byte(event.Payload), &response); err != nil {
				return last, target, err
			}
			if !response.Refresh {
				target = response.Target()
			}
		}
	}
	return last, target, nil
}

func designUncarried(turns []store.DesignTurn, carried []int64) []store.DesignTurn {
	var remaining []store.DesignTurn
	for _, turn := range turns {
		if !slices.Contains(carried, turn.ID) {
			remaining = append(remaining, turn)
		}
	}
	return remaining
}

func designReadNotice(ctx context.Context, spec agent.Spec) string {
	changed := agent.ChangedReads(ctx, spec, spec.Prior.Items)
	text := "\n검색·명령·웹·MCP 결과는 다시 확인하지 않았다."
	if len(changed) > 0 {
		text = "\n" + strings.Join(changed, "\n") + "\n전에 읽은 결과가 지금과 다르다. 이 경로는 근거로 쓰기 전에 다시 읽는다." + text
	}
	return text
}

type designContinuation struct {
	conversation *agent.Conversation
	tainted      bool
	exposed      bool
	chain        *designChain
	target       codex.TargetAccount
	cache        *agent.CacheBasis
}

// The latest actual request owns the conversation; every linked run keeps its exposure evidence, including calls removed by compaction.
func (e *Engine) designContinuation(ctx context.Context, id int64) (*designContinuation, error) {
	prior := &designContinuation{}
	var runs []int64
	seen := make(map[int64]bool)
	for id != 0 {
		if seen[id] {
			return nil, fmt.Errorf("design continuation cycle at run %d", id)
		}
		seen[id] = true
		runs = append(runs, id)
		events, err := e.deps.Store.Events(ctx, id)
		if err != nil {
			return nil, err
		}
		if prior.conversation == nil {
			prior.chain, err = designChainFromEvents(events)
			if err != nil {
				return nil, err
			}
			_, prior.target, err = designLastFrame(events)
			if err != nil {
				return nil, err
			}
			prior.cache, err = e.runCacheBasis(ctx, id)
			if err != nil {
				return nil, err
			}
			prior.conversation, _, err = conversationFromEvents(events)
			if err != nil {
				return nil, err
			}
		}
		exposed, err := designCallsExposed(events)
		if err != nil {
			return nil, err
		}
		prior.exposed = prior.exposed || exposed
		id = continuedNote(events)
	}
	tainted, err := e.deps.Store.AssistantExposedRuns(ctx, runs)
	if err != nil {
		return nil, err
	}
	for _, id := range runs {
		prior.tainted = prior.tainted || tainted[id]
	}
	if prior.conversation == nil {
		return nil, nil
	}
	return prior, nil
}

// Claims establish execution order; the dispatch snapshot predates that link.
func (e *Engine) continueDesignChat(ctx context.Context, a *attemptState, turn store.DesignTurn, spec *agent.Spec, name string) (bool, error) {
	if !chatTurnKind(turn.Kind) {
		e.designFresh(turn, 0, "turn kind cannot continue")
		return false, nil
	}
	chat, turns, err := e.deps.Store.DesignChatSnapshot(ctx, turn.ChatID)
	if err != nil {
		return false, err
	}
	current := designDeliveryAt(turns, turn.ID)
	var previous store.DesignDelivery
	if current.PreviousTurnID != nil {
		previous = designDeliveryAt(turns, *current.PreviousTurnID)
	}
	if a.designPrior != nil {
		return e.restartDesignChat(ctx, a, turn, spec, chat, turns)
	}
	prior, reason, err := e.designTurnPrior(ctx, chat, turns, previous.DesignTurn, spec)
	if err != nil {
		return false, err
	}
	if reason != "" {
		e.designFresh(turn, previous.RunID, reason)
		return false, nil
	}
	candidate := *spec
	candidate.Prior, candidate.PriorTarget = prior.conversation, prior.target
	candidate.PriorCache = prior.cache
	chain := *prior.chain
	chain.Turns = append([]int64(nil), chain.Turns...)
	chain.Prior = previous.RunID
	candidate.RoundMessage, candidate.RoundImages, err = e.designMessage(ctx, a.runID, turn, candidate, name, &chain, true)
	if err != nil {
		return false, err
	}
	if !agent.ContinuationFits(candidate) {
		e.designFresh(turn, previous.RunID, "continuation exceeds context or image limits")
		return false, nil
	}
	if prior.cache.Expired(e.deps.Clock.Now()) {
		e.designFresh(turn, previous.RunID, "prior cache expired")
		return false, nil
	}
	if err := e.writeNote(ctx, a.runID, map[string]any{"chat_chain": chain}); err != nil {
		return false, err
	}
	*spec = candidate
	_, inputTainted := untrustedInput(current.RequestID)
	prior.tainted = prior.tainted || chat.CheckpointTainted || inputTainted
	return true, e.assistantContinuedTaint(ctx, a.runID, spec.Assistant, prior)
}

func designDeliveryAt(turns []store.DesignDelivery, id int64) store.DesignDelivery {
	for _, row := range turns {
		if row.ID == id {
			return row
		}
	}
	return store.DesignDelivery{}
}

func designCallsExposed(events []store.Event) (bool, error) {
	for _, event := range events {
		if event.Kind != agent.ToolCall {
			continue
		}
		var call struct{ Name, Type string }
		if err := json.Unmarshal([]byte(event.Payload), &call); err != nil {
			return false, err
		}
		if call.Type == "cli_tool_call" {
			return true, nil
		}
		switch call.Name {
		case "reply", "save_draft", "update_card", "skill":
		default:
			return true, nil
		}
	}
	return false, nil
}

func (e *Engine) restartDesignChat(ctx context.Context, a *attemptState, turn store.DesignTurn, spec *agent.Spec, chat store.DesignChat, turns []store.DesignDelivery) (bool, error) {
	prior := a.designPrior
	if !designChainValid(chat, turns, prior.chain) {
		e.designFresh(turn, turn.RunID, "interrupted chain changed")
		return false, nil
	}
	spec.Prior, spec.PriorTarget = prior.conversation, prior.target
	spec.PriorCache = prior.cache
	chatTurns := designTurns(turns)
	var message strings.Builder
	message.WriteString(designRestartMessage + "\n\n## Base: " + e.designBase(ctx) + designReadNotice(ctx, *spec) + taskQuestionAnswers(chatTurns))
	questionMaterial, err := e.designGoals(ctx, &message, "##", chat.GoalID, chatTurns, 0)
	if err != nil {
		return false, err
	}
	spec.RoundMessage = message.String()
	if err := e.writeNote(ctx, a.runID, map[string]any{"chat_chain": prior.chain}); err != nil {
		return false, err
	}
	// The room block may also carry a question posted after the interrupted request.
	prior.tainted = prior.tainted || chat.CheckpointTainted || questionMaterial
	for _, row := range turns {
		if row.Kind == "task_question" && slices.Contains(prior.chain.Turns, row.ID) {
			prior.tainted = true
		}
	}
	return true, e.assistantContinuedTaint(ctx, a.runID, spec.Assistant, prior)
}

func (e *Engine) designFresh(turn store.DesignTurn, run int64, reason string) {
	e.deps.Logger.Warn("design turn starts fresh", "chat", turn.ChatID, "turn", turn.ID, "prior_run", run, "reason", reason)
}

func (e *Engine) designTurnPrior(ctx context.Context, chat store.DesignChat, turns []store.DesignDelivery, previous store.DesignTurn, spec *agent.Spec) (*designContinuation, string, error) {
	if !chatTurnAnswered(previous) {
		return nil, "prior turn has no normal answer", nil
	}
	events, err := e.deps.Store.Events(ctx, previous.RunID)
	if err != nil {
		return nil, "", err
	}
	chain, err := designChainFromEvents(events)
	if err != nil {
		return nil, fmt.Sprintf("prior chain invalid: %v", err), nil
	}
	if !designChainValid(chat, turns, chain) {
		return nil, "prior chain absent or changed", nil
	}
	conversation, _, err := conversationFromEvents(events)
	if err != nil {
		return nil, fmt.Sprintf("prior conversation invalid: %v", err), nil
	}
	if conversation == nil {
		return nil, "prior conversation absent", nil
	}
	last, target, err := designLastFrame(events)
	if err != nil {
		return nil, fmt.Sprintf("prior response invalid: %v", err), nil
	}
	if target.Provider != spec.ProviderName || target.Model != spec.Model {
		return nil, "provider or model changed", nil
	}
	frame, err := agent.RequestFrame(spec)
	if err != nil {
		return nil, "", err
	}
	if frame.Instructions != last.Instructions || !reflect.DeepEqual(frame.Tools, last.Tools) {
		return nil, "instructions or tools changed", nil
	}
	basis, err := e.runCacheBasis(ctx, previous.RunID)
	if err != nil {
		return nil, "", err
	}
	if basis.Expired(e.deps.Clock.Now()) {
		return nil, "prior cache expired", nil
	}
	exposed, err := e.deps.Store.AssistantExposedRuns(ctx, []int64{previous.RunID})
	return &designContinuation{conversation: conversation, chain: chain, target: target, cache: basis, tainted: exposed[previous.RunID]}, "", err
}

func (e *Engine) designBoundary(turn int64) func(context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) {
		return e.deps.Store.DesignSteerPending(ctx, turn)
	}
}

func designSteeredResult() *agent.ReplyResult {
	return &agent.ReplyResult{Action: "steered"}
}

// Checked again after the agent finishes, including in the final writer transaction for decision writes.
func (e *Engine) publishDesignTurn(ctx context.Context, turn store.DesignTurn, run int64, result any, meta store.DesignTurnMeta) error {
	steer, err := e.deps.Store.DesignSteerPending(ctx, turn.ID)
	if err != nil {
		return err
	}
	value, _ := result.(*agent.ReplyResult)
	if steer || (value != nil && value.Action == "steered") {
		meta.Decision = nil
		meta.TaskAnswers = nil
		meta.Notice = lang.Text(lang.Current(), store.DesignSteeredText)
		return e.deps.Store.AnswerDesignTurnThen(ctx, turn.ID, run, "", meta, e.deps.Clock.Now(), nil)
	}
	if turn.Kind == "review" {
		return e.finishDesignReview(ctx, turn, run, result, meta, nil)
	}
	var next *store.DesignTurnNext
	if proposal := value.DraftAction; proposal != nil && (proposal.Action == "review" || proposal.Action == "register") {
		next = &store.DesignTurnNext{Kind: "review", Text: fmt.Sprintf("설계 검토 · %s r%d", proposal.Goal, proposal.Revision)}
	}
	meta.TaskAnswers = taskAnswers(value.TaskAnswers)
	if err := e.deps.Store.AnswerDesignTurnThen(ctx, turn.ID, run, value.Text, meta, e.deps.Clock.Now(), next); err != nil {
		return err
	}
	if len(meta.TaskAnswers) > 0 {
		e.Wake()
	}
	return nil
}

// Walk durable execution links, not creation ids; a follow-up review may accompany a revise but never supplies its conversation.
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
