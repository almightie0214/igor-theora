package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

const designConversationChars = 200000
const designImageBytes = 15 * 1024 * 1024
const designFinish = "\n## Finish\n초안을 바꿨으면 reply 전에 save_draft로 저장한다. reply는 바뀐 것과 사용자가 정해야 할 것을 짧게 적는다. 정확히 한 번 reply로 끝낸다.\n"
const designTextAbsent = " (본문은 이번 요청에 없음)\n"

func (e *Engine) designPacket(ctx context.Context, runID int64, turn store.DesignTurn, spec agent.Spec, name string) (string, []codex.Image, error) {
	chain := designChain{Start: runID}
	text, images, err := e.designMessage(ctx, runID, turn, spec, name, &chain, false)
	if err == nil {
		err = e.writeNote(ctx, runID, map[string]any{"chat_chain": chain})
	}
	return text, images, err
}

// Both forms carry the same live fields; only context already carried by the chain is omitted.
func (e *Engine) designMessage(ctx context.Context, runID int64, turn store.DesignTurn, spec agent.Spec, name string, chain *designChain, continuing bool) (string, []codex.Image, error) {
	chat, turns, err := e.deps.Store.DesignChatSnapshot(ctx, turn.ChatID)
	if err != nil {
		return "", nil, err
	}
	drafts, err := e.deps.Store.DesignDrafts(ctx, turn.ChatID)
	if err != nil {
		return "", nil, err
	}
	files, err := e.deps.Store.DesignAttachments(ctx, turn.ChatID)
	if err != nil {
		return "", nil, err
	}
	state, err := e.memoryState(ctx, turn, designTurns(turns))
	if err != nil {
		return "", nil, err
	}
	memory, err := e.pickMemory(ctx, runID, spec.Assistant.MemoryDir, state, !continuing)
	if err != nil {
		return "", nil, err
	}
	var out strings.Builder
	history, err := e.taskChatContext(ctx, runID, spec.Assistant, designTurns(turns), turn.ID)
	if err != nil {
		return "", nil, err
	}
	files = designHistoryFiles(files, history, turn.ID)
	heading := "#"
	var prior []codex.Item
	if continuing {
		heading = "##"
		files = designHistoryFiles(files, nil, turn.ID)
		prior = spec.Prior.Items
	}
	if err := writeDesignContext(&out, chat, history, turn.ID, chain, continuing, name); err != nil {
		return "", nil, err
	}
	out.WriteString(taskQuestionAnswers(designTurns(turns)))
	if err := e.designLiveGoals(ctx, &out, drafts, heading, prior); err != nil {
		return "", nil, err
	}
	if !continuing || memory != "" {
		out.WriteString("\n" + heading + " Memory\n")
		out.WriteString(memory)
	}
	if !continuing {
		out.WriteString("\n# Turn\n")
	}
	if err := e.writeDesignMessage(ctx, &out, chat, turn, spec, name, continuing); err != nil {
		return "", nil, err
	}
	rest := utf8.RuneCountInString(out.String() + designAttachments(files, nil, true) + designFinish)
	included := designIncluded(files, designTextBudget(spec.ContextTokens, rest), max(0, spec.ContextTokens*27/25-rest))
	out.WriteString(designAttachments(files, included, false))
	out.WriteString(designFinish)
	return out.String(), designImages(files, included), nil
}

func designImages(files []store.DesignAttachment, included map[int64]bool) []codex.Image {
	var images []codex.Image
	for _, file := range files {
		if file.Mime != "text/plain" && included[file.ID] {
			images = append(images, codex.Image{Mime: file.Mime, Data: file.Data})
		}
	}
	return images
}

func writeDesignContext(out *strings.Builder, chat store.DesignChat, history []store.DesignTurn, current int64, chain *designChain, continuing bool, name string) error {
	if continuing {
		out.WriteString("# Turn\n")
		history = designUncarried(history, chain.Turns)
		if len(history) > 0 {
			out.WriteString("\n## 그 사이 대화\n")
			out.WriteString(assistantConversation(history, current, name, chat))
		}
	} else {
		fmt.Fprintf(out, "# Chat\n%d — %s\n", chat.ID, chat.Title)
		if err := writeChatCheckpoint(out, chat.Checkpoint); err != nil {
			return err
		}
		chain.Checkpoint = designCheckpointHash(chat.Checkpoint)
		chain.ContextVersion = chat.ContextVersion
		out.WriteString("\n# Conversation\n")
		out.WriteString(assistantConversation(history, current, name, chat))
	}
	for _, row := range history {
		chain.Turns = append(chain.Turns, row.ID)
	}
	chain.Turns = append(chain.Turns, current)
	return nil
}

func (e *Engine) writeDesignMessage(ctx context.Context, out *strings.Builder, chat store.DesignChat, turn store.DesignTurn, spec agent.Spec, name string, continuing bool) error {
	folders := "없음"
	if len(chat.Folders) > 0 {
		folders = strings.Join(chat.Folders, ", ")
	}
	base := e.designBase(ctx)
	if continuing {
		base += designReadNotice(ctx, spec)
	}
	message, err := e.assistantRequest(ctx, turn)
	if err != nil {
		return err
	}
	writeDesignTurn(out, e.deps.Clock.Now(), name, chat.Mode, folders, spec.Assistant.MemoryDir, e.deps.ProjectPath, message, base)
	return nil
}

func writeDesignTurn(out *strings.Builder, now time.Time, name, mode, folders, memory, project, text, base string) {
	fmt.Fprintf(out, "네 이름: %s\n지금: %s\n모드: %s\n지정 폴더: %s\n메모리 폴더: %s\n프로젝트 경로: %s\n## Base: %s\n\n## Message\n%s\n", name, now.Format(time.RFC3339), mode, folders, memory, project, base, text)
}

// A read failure is written into the packet and never blocks the turn.
func (e *Engine) designBase(ctx context.Context) string {
	head, err := e.deps.Git.WorktreeHead(ctx, e.deps.ProjectPath)
	if err != nil {
		return fmt.Sprintf("확인 실패 (%v)", err)
	}
	status, err := e.deps.Git.Local(ctx, e.deps.ProjectPath, "status", "--porcelain")
	if err != nil {
		return fmt.Sprintf("확인 실패 (%v)", err)
	}
	count := 0
	for _, line := range strings.Split(status, "\n") {
		if strings.TrimSpace(line) != "" {
			count++
		}
	}
	return fmt.Sprintf("%.12s, 미커밋 변경 %d건", head, count)
}

const designBodyUnchanged = "본문은 앞에 실린 그대로다\n"

func designPriorContains(prior []codex.Item, block string) bool {
	for _, item := range prior {
		if item.Kind == "message" && item.Role == "user" && strings.Contains(item.Text, block) {
			return true
		}
	}
	return false
}

// Only a single goal-show invocation establishes the provenance of a card result.
func designShownGoalCards(prior []codex.Item) []string {
	calls := make(map[string]bool)
	for _, item := range prior {
		if item.Kind != "function_call" || item.Name != "run" || item.CallID == "" {
			continue
		}
		var args struct {
			Argv []string `json:"argv"`
		}
		if json.Unmarshal([]byte(item.Arguments), &args) == nil && len(args.Argv) == 4 && args.Argv[0] == "theora" && args.Argv[1] == "goal" && args.Argv[2] == "show" {
			calls[item.CallID] = true
		}
	}
	var outputs []string
	for _, item := range prior {
		if item.Kind == "function_call_output" && calls[item.CallID] {
			outputs = append(outputs, item.Output)
		}
	}
	return outputs
}

func designPriorSaved(prior []codex.Item, body []byte) bool {
	for _, item := range prior {
		if item.Kind != "function_call" || item.Name != "save_draft" {
			continue
		}
		var args struct {
			Design *string         `json:"design"`
			Goal   json.RawMessage `json:"goal"`
		}
		if json.Unmarshal([]byte(item.Arguments), &args) != nil || args.Design == nil || len(args.Goal) == 0 {
			continue
		}
		card, err := designDraftCard(*args.Design, args.Goal)
		if err == nil && string(card) == string(body) {
			return true
		}
	}
	return false
}

func designDrafts(drafts []store.DesignDraft, prior []codex.Item) string {
	var out strings.Builder
	for _, draft := range drafts {
		header := fmt.Sprintf("## %s revision %d\n", draft.ID, draft.Revision)
		block := header + string(draft.Body) + "\n"
		if designPriorContains(prior, block) || designPriorSaved(prior, draft.Body) {
			out.WriteString(header + designBodyUnchanged)
		} else {
			out.WriteString(block)
		}
	}
	if len(drafts) == 0 {
		return "아직 없음\n"
	}
	return out.String()
}

func designHistoryFiles(files []store.DesignAttachment, history []store.DesignTurn, current int64) []store.DesignAttachment {
	byTurn := make(map[int64][]store.DesignAttachment)
	for _, file := range files {
		byTurn[file.TurnID] = append(byTurn[file.TurnID], file)
	}
	var selected []store.DesignAttachment
	for _, turn := range history {
		selected = append(selected, byTurn[turn.ID]...)
	}
	return append(selected, byTurn[current]...)
}

func designTextBudget(window, rest int) int {
	return max(0, min(262144, window*3/10, window*27/25-rest))
}

// Newest turns first, attachment id order within a turn; a file that does not fit does not block a later smaller file.
func designIncluded(files []store.DesignAttachment, textBudget, packetBudget int) map[int64]bool {
	ordered := append([]store.DesignAttachment(nil), files...)
	rank := make(map[int64]int)
	for i, file := range files {
		rank[file.TurnID] = i
	}
	sort.SliceStable(ordered, func(i, j int) bool { return rank[ordered[i].TurnID] > rank[ordered[j].TurnID] })
	included := make(map[int64]bool)
	imageBytes, imageCount := 0, 0
	for _, file := range ordered {
		if file.Mime == "text/plain" {
			size := utf8.RuneCount(file.Data)
			// The omitted-body line is already in rest; also charge the block's net growth, including both delimiters.
			growth := max(0, size+2*len(designTextMark(file.Data))+4-utf8.RuneCountInString(designTextAbsent))
			if size <= textBudget && growth <= packetBudget {
				included[file.ID] = true
				textBudget -= size
				packetBudget -= growth
			}
		} else if imageCount < 20 && imageBytes+len(file.Data) <= designImageBytes {
			included[file.ID] = true
			imageBytes += len(file.Data)
			imageCount++
		}
	}
	return included
}

func designAttachments(files []store.DesignAttachment, included map[int64]bool, rest bool) string {
	if len(files) == 0 {
		return ""
	}
	var out strings.Builder
	out.WriteString("\n# Attachments\n")
	for _, file := range files {
		fmt.Fprintf(&out, "## %d %s", file.TurnID, file.Name)
		switch {
		case rest || file.Mime == "text/plain" && !included[file.ID]:
			out.WriteString(designTextAbsent)
		case file.Mime == "text/plain":
			mark := designTextMark(file.Data)
			fmt.Fprintf(&out, "\n%s\n%s\n%s\n", mark, file.Data, mark)
		case included[file.ID]:
			out.WriteString(" (이미지, 요청에 첨부)\n")
		default:
			out.WriteString(" (이미지, 이번 요청에 없음)\n")
		}
	}
	return out.String()
}

func designTextMark(data []byte) string {
	longest, run := [2]int{2, 2}, [2]int{}
	for _, b := range data {
		for i, mark := range []byte{'`', '~'} {
			if b == mark {
				run[i]++
				longest[i] = max(longest[i], run[i])
			} else {
				run[i] = 0
			}
		}
	}
	if longest[1] < longest[0] {
		return strings.Repeat("~", longest[1]+1)
	}
	return strings.Repeat("`", longest[0]+1)
}

func designConversation(blocks []string) string {
	total := 0
	for _, block := range blocks {
		total += utf8.RuneCountInString(block)
	}
	if total <= designConversationChars || len(blocks) <= 2 {
		return strings.Join(blocks, "")
	}
	// Keep complete turns, retaining the first and the newest suffix.
	used := utf8.RuneCountInString(blocks[0]) + 64
	start := len(blocks) - 1
	used += utf8.RuneCountInString(blocks[start])
	for start > 1 && used+utf8.RuneCountInString(blocks[start-1]) <= designConversationChars {
		start--
		used += utf8.RuneCountInString(blocks[start])
	}
	return blocks[0] + fmt.Sprintf("(중간 %d턴 생략)\n\n", start-1) + strings.Join(blocks[start:], "")
}

func (e *Engine) designGoals(ctx context.Context, out *strings.Builder) error {
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return err
	}
	sort.Slice(goals, func(i, j int) bool { return goals[i].Seq > goals[j].Seq })
	goals = goals[:min(40, len(goals))]
	ids := make([]string, 0, len(goals))
	for _, goal := range goals {
		ids = append(ids, goal.ID)
	}
	tasks, err := e.deps.Store.GoalTasks(ctx, ids)
	if err != nil {
		return err
	}
	byGoal := make(map[string][]graph.Task)
	for _, task := range tasks {
		byGoal[task.GoalID] = append(byGoal[task.GoalID], task)
	}
	for _, goal := range goals {
		fmt.Fprintf(out, "G-%d %s (%s) —", goal.Seq, goal.ID, goal.Title)
		for _, task := range byGoal[goal.ID] {
			fmt.Fprintf(out, " %s:%s", task.ID, task.Status)
		}
		out.WriteByte('\n')
	}
	return nil
}

func (e *Engine) designSpec(ctx context.Context, a *attemptState, turn store.DesignTurn, mcp ...*agent.MCPSession) (agent.Spec, error) {
	spec := e.agentSpec(ctx, a, "designer")
	if len(mcp) > 0 {
		spec.MCP = mcp[0]
	}
	if turn.Model == "" {
		return spec, errors.New("design turn model snapshot is required")
	}
	var model struct {
		Provider, Model, Effort string
		ContextTokens           int            `json:"context_tokens"`
		ServiceTier             string         `json:"service_tier"`
		Fallback                []codex.Target `json:"fallback"`
	}
	if err := json.Unmarshal([]byte(turn.Model), &model); err != nil {
		return spec, fmt.Errorf("read design turn model: %w", err)
	}
	if model.Provider == "" || model.Model == "" || model.ContextTokens <= 0 {
		return spec, errors.New("design turn model requires provider, model and positive context_tokens")
	}
	spec.ProviderName, spec.Model, spec.Effort = model.Provider, model.Model, model.Effort
	spec.ContextTokens, spec.ServiceTier, spec.Fallback = model.ContextTokens, model.ServiceTier, model.Fallback
	a.designModel = &Role{Provider: spec.ProviderName, Model: spec.Model, Effort: spec.Effort, ServiceTier: spec.ServiceTier, ContextTokens: spec.ContextTokens, Fallback: spec.Fallback}
	spec.Provider = observedProvider{engine: e, task: store.DesignGoal + "/" + store.DesignTask, run: a.runID, stage: a.stage, model: a.designModel, chatWait: a.designWait}
	spec.CacheKey = fmt.Sprintf("design-chat:%d", turn.ChatID)
	spec.AcceptsChoices = turn.AcceptsChoices && turn.Kind != "review"
	spec.Design = designActions{ctx: ctx, e: e, chat: turn.ChatID, turn: turn.ID}
	spec.ChatBoundary = e.designBoundary(turn.ID)
	if turn.Kind == "compact" {
		return spec, nil
	}
	if err := e.bindTaskAnswer(ctx, &spec, turn, a.runID); err != nil {
		return spec, err
	}
	spec.Detect = func(ctx context.Context, text string) (float64, error) { return e.detectAssistant(ctx, a.runID, text) }
	if err := e.designChatContext(ctx, a, turn, &spec); err != nil {
		return spec, err
	}
	sink := spec.Sink
	spec.Sink = func(kind string, payload json.RawMessage) error {
		var note struct {
			Stream json.RawMessage `json:"design_stream"`
		}
		if kind != agent.Note {
			return sink(kind, payload)
		}
		if err := json.Unmarshal(payload, &note); err != nil {
			return err
		}
		if len(note.Stream) == 0 || string(note.Stream) == "null" {
			return sink(kind, payload)
		}
		writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		return e.deps.Store.AppendEvent(writeCtx, a.runID, kind, string(payload), e.deps.Clock.Now())
	}
	return spec, nil
}
