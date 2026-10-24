package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type designReviewResult struct {
	Revision    int64         `json:"revision"`
	Goal        string        `json:"goal"`
	Review      *agent.Review `json:"review"`
	Reused      int64         `json:"reused,omitempty"`
	card        []byte
	action      string
	registering bool
}

type designReviewMismatch struct{ revision int64 }

func (err *designReviewMismatch) Error() string {
	return fmt.Sprintf(lang.Text(lang.Current(), "리뷰할 초안 r%d이 지금 초안과 달라 리뷰하지 않았습니다."), err.revision)
}

func (e *Engine) runDesignReview(ctx context.Context, a *attemptState, turn store.DesignTurn) (store.DesignTurnMeta, error) {
	chat, turns, err := e.deps.Store.DesignChat(ctx, turn.ChatID)
	if err != nil {
		return store.DesignTurnMeta{}, err
	}
	deliveries, err := e.deps.Store.DesignDeliveries(ctx, turn.ChatID)
	if err != nil {
		return store.DesignTurnMeta{}, err
	}
	request := designReviewSource(deliveries, turn.ID)
	proposal := request.DraftAction
	if err := e.designReviewDraft(ctx, &chat, proposal); err != nil {
		return store.DesignTurnMeta{}, err
	}
	if proposal.Action == "register" {
		value, err := e.reuseDesignReview(ctx, chat)
		if err != nil {
			return store.DesignTurnMeta{}, err
		}
		if value != nil {
			a.result = value
			return store.DesignTurnMeta{}, nil
		}
	}
	prior, err := e.designReviewPrior(ctx, turns, turn.ID, proposal.Goal)
	if err != nil {
		return store.DesignTurnMeta{}, err
	}
	history := append(designHistory(deliveries, request.ID), request)
	packet, err := e.designReviewPacket(ctx, a, chat, history, deliveries, request, prior)
	if err != nil {
		return store.DesignTurnMeta{}, err
	}
	spec := e.agentSpec(ctx, a, "reviewer")
	spec.Worktree = e.deps.ProjectPath
	spec.Packet, spec.PriorFindings, spec.OutputDir = packet, len(prior), ""
	spec.ChatBoundary = e.designBoundary(turn.ID)
	result, err := agent.Run(ctx, spec)
	a.result = &designReviewResult{Revision: chat.Revision, Goal: chat.DraftID, Review: result.Review, card: chat.Draft, action: proposal.Action}
	a.usage = store.Usage{Input: result.Usage.Input, Output: result.Usage.Output, CachedInput: result.Usage.CachedInput}
	if result.Kind == "steered" {
		a.result = designSteeredResult()
		return e.designContext(spec, result), err
	}
	if err == nil && result.Review == nil {
		err = &agent.RunError{Failure: string(graph.NoSubmit)}
	}
	return e.designContext(spec, result), err
}

func (e *Engine) designProposalNotice(ctx context.Context, chat int64, a *agent.DraftAction) (string, error) {
	code := lang.Current()
	switch a.Action {
	case "review":
		return fmt.Sprintf(lang.Text(code, "r%d 설계 리뷰를 시작합니다. PASS하면 지적 대응을 보이고 등록 요청을 기다립니다."), a.Revision), nil
	case "register":
		id, err := e.designReadyRun(ctx, chat, a.Goal, a.Revision)
		if err != nil {
			return "", err
		}
		if id != 0 {
			return fmt.Sprintf(lang.Text(code, "r%d은 리뷰 PASS한 판본이라 다시 리뷰하지 않고 등록합니다."), a.Revision), nil
		}
		return fmt.Sprintf(lang.Text(code, "r%d 설계 리뷰를 시작합니다. PASS하면 바로 등록하고, 지적이 있으면 설계자가 고친 뒤 다시 리뷰합니다."), a.Revision), nil
	default:
		return "", errors.New("draft action must be review or register")
	}
}

func (e *Engine) designReadyRun(ctx context.Context, chat int64, goal string, revision int64) (int64, error) {
	ready, err := e.deps.Store.DesignReady(ctx)
	if err != nil {
		return 0, err
	}
	for _, draft := range ready {
		if draft.ChatID == chat && draft.ID == goal && draft.Revision == revision {
			return draft.PassRun, nil
		}
	}
	return 0, nil
}

func (e *Engine) reuseDesignReview(ctx context.Context, chat store.DesignChat) (*designReviewResult, error) {
	id, err := e.designReadyRun(ctx, chat.ID, chat.DraftID, chat.Revision)
	if err != nil || id == 0 {
		return nil, err
	}
	runs, err := e.deps.Store.Runs(ctx, designRef(), nil)
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		if run.ID != id {
			continue
		}
		var value designReviewResult
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			return nil, fmt.Errorf("read design review %d: %w", id, err)
		}
		value.Reused, value.card, value.action = id, chat.Draft, "register"
		return &value, nil
	}
	return nil, fmt.Errorf("design review %d not found", id)
}

func designReviewSource(turns []store.DesignDelivery, id int64) store.DesignTurn {
	var source int64
	for _, row := range turns {
		if row.ID == id && row.SourceTurnID != nil {
			source = *row.SourceTurnID
		}
	}
	for _, row := range turns {
		if row.ID != source || row.Error != "" || row.DraftAction == nil {
			continue
		}
		if row.Kind == "" || row.Kind == "revise" || (row.Kind == "answer" && row.DraftAction.Action == "review") {
			return row.DesignTurn
		}
	}
	return store.DesignTurn{}
}

func (e *Engine) designReviewPrior(ctx context.Context, turns []store.DesignTurn, before int64, goal string) ([]agent.Finding, error) {
	latest, err := e.designReviewLatest(ctx, turns, before, goal)
	if err != nil {
		return nil, err
	}
	if latest != nil && latest.Review != nil && latest.Review.Verdict == "changes_requested" {
		return latest.Review.Findings, nil
	}
	return nil, nil
}

func (e *Engine) designReviewLatest(ctx context.Context, turns []store.DesignTurn, before int64, goal string) (*designReviewResult, error) {
	if before > 0 {
		for i, turn := range turns {
			if turn.ID >= before {
				turns = turns[:i]
				break
			}
		}
	}
	rounds, err := e.designReviewRounds(ctx, turns, goal)
	if err != nil || len(rounds) == 0 {
		return nil, err
	}
	return &rounds[len(rounds)-1], nil
}

func (e *Engine) designReviewRounds(ctx context.Context, turns []store.DesignTurn, goal string) ([]designReviewResult, error) {
	runs, err := e.deps.Store.Runs(ctx, designRef(), nil)
	if err != nil {
		return nil, err
	}
	results := make(map[int64]string)
	for _, run := range runs {
		if run.Stage == "design_review" {
			results[run.ID] = run.Result
		}
	}
	var rounds []designReviewResult
	for _, turn := range turns {
		if turn.Kind != "review" {
			continue
		}
		var value designReviewResult
		if data := results[turn.RunID]; data != "" && data != "null" {
			if err := json.Unmarshal([]byte(data), &value); err != nil {
				return nil, fmt.Errorf("read design review %d: %w", turn.RunID, err)
			}
			if value.Goal == goal && value.Review != nil && value.Reused == 0 {
				rounds = append(rounds, value)
			}
		}
	}
	return rounds, nil
}

func (e *Engine) designReviewPacket(ctx context.Context, a *attemptState, chat store.DesignChat, turns []store.DesignTurn, deliveries []store.DesignDelivery, request store.DesignTurn, prior []agent.Finding) (string, error) {
	goal, tasks, _, err := graph.ParseGoalSpec(chat.Draft)
	if err != nil {
		return "", err
	}
	var card map[string]json.RawMessage
	if err := json.Unmarshal(chat.Draft, &card); err != nil {
		return "", err
	}
	delete(card, "design")
	data, err := json.MarshalIndent(card, "", "  ")
	if err != nil {
		return "", err
	}
	var out strings.Builder
	fmt.Fprintf(&out, "# Design review\nREVIEW-PROTOCOL 0절의 설계 리뷰다. diff는 없다. 아래 판본만 판정한다.\nchat %d, Goal %s, 초안 r%d, main %.12s\n지금: %s\n\n# Design\n%s\n\n# Goal card\n%s\n\n# Open tasks\n", chat.ID, chat.DraftID, chat.Revision, a.base, e.deps.Clock.Now().Format(time.RFC3339), goal.Design, data)
	var paths []string
	for _, task := range tasks {
		paths = append(paths, task.Touches...)
		paths = append(paths, task.Allowed...)
	}
	if err := e.designReviewTasks(ctx, &out, paths); err != nil {
		return "", err
	}
	out.WriteString("\n# User messages\n")
	var blocks []string
	for _, turn := range turns {
		if turn.Kind != "" && turn.Kind != "answer" {
			continue
		}
		var names []string
		for _, file := range turn.Attachments {
			names = append(names, file.Name)
		}
		attached := ""
		if len(names) > 0 {
			attached = "\n(첨부: " + strings.Join(names, ", ") + ")"
		}
		blocks = append(blocks, fmt.Sprintf("## 사용자 %s\n%s%s\n\n", turn.CreatedAt.Format(time.RFC3339), designReviewMessage(turn, turns, deliveries), attached))
	}
	out.WriteString(designConversation(blocks))
	fmt.Fprintf(&out, "\n# Designer reply\n%s\n", request.Answer)
	if len(prior) > 0 {
		out.WriteString("\n# Prior findings\n")
		out.WriteString(designReviewFindings(prior))
	}
	return out.String(), nil
}

// An answer already starts each line with its question title, so no source-question prefix is added.
func designReviewMessage(turn store.DesignTurn, _ []store.DesignTurn, _ []store.DesignDelivery) string {
	return turn.Text
}

func (e *Engine) designReviewTasks(ctx context.Context, out *strings.Builder, paths []string) error {
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return err
	}
	for _, goal := range goals {
		tasks, err := e.deps.Store.Tasks(ctx, goal.ID)
		if err != nil {
			return err
		}
		edges, err := e.deps.Store.Edges(ctx, goal.ID)
		if err != nil {
			return err
		}
		heading := false
		for _, task := range tasks {
			if task.Status == graph.Done || (task.Status == graph.Blocked && strings.HasPrefix(task.BlockedReason, "closed: ")) {
				continue
			}
			if !heading {
				fmt.Fprintf(out, "G-%d %s (%s)\n", goal.Seq, goal.ID, goal.Title)
				heading = true
			}
			designReviewTask(out, task, edges, paths)
		}
	}
	return nil
}

func designReviewTask(out *strings.Builder, task graph.Task, edges []graph.Edge, paths []string) {
	var deps []string
	for _, edge := range edges {
		if edge.GoalID == task.GoalID && edge.To == task.ID {
			deps = append(deps, edge.SourceGoal()+"/"+edge.From)
		}
	}
	fmt.Fprintf(out, "%s %s — %s; touches [%s]; allowed [%s]; deps [%s]\n", task.ID, task.Status, task.Title, strings.Join(task.Touches, ", "), strings.Join(task.Allowed, ", "), strings.Join(deps, ", "))
	owned := append(append([]string(nil), task.Touches...), task.Allowed...)
	if len(task.Touches) == 0 || (len(paths) > 0 && graph.PrefixesOverlap(owned, paths)) {
		fmt.Fprintf(out, "%s\n", task.Spec)
	}
}

func designReviewFindings(findings []agent.Finding) string {
	code := lang.Current()
	var out strings.Builder
	for i, finding := range findings {
		file := finding.File
		if finding.Line > 0 {
			file += fmt.Sprintf(":%d", finding.Line)
		}
		fmt.Fprintf(&out, "%d. [%s] %s — %s\n", i+1, finding.Severity, file, finding.Summary)
		if finding.Rule != "" {
			fmt.Fprintf(&out, lang.Text(code, "규칙: %s\n"), finding.Rule)
		}
		fmt.Fprintf(&out, "%s\n", finding.Reason)
	}
	return out.String()
}

func (e *Engine) finishDesignReview(ctx context.Context, turn store.DesignTurn, runID int64, result any, meta store.DesignTurnMeta, err error) error {
	code := lang.Current()
	if err != nil {
		if failure(err) == graph.Interrupted {
			return nil // A resultless pending review can be retried after restart.
		}
		text := fmt.Sprintf(lang.Text(code, "리뷰어가 답하지 못했습니다 (%s)."), failure(err))
		var mismatch *designReviewMismatch
		if errors.As(err, &mismatch) {
			text = mismatch.Error()
		} else if failure(err) == graph.BudgetExhausted {
			text = lang.Text(code, "리뷰가 한도를 넘어 끊겼습니다. 다시 등록을 요청하면 리뷰를 새로 합니다.")
		}
		return e.deps.Store.FailDesignTurn(ctx, turn.ID, runID, text, meta)
	}
	value := result.(*designReviewResult)
	review := value.Review
	if review.Verdict == "pass" {
		if value.action == "register" {
			return e.registerDesignReview(ctx, turn, runID, value, meta)
		}
		answer, err := e.designPassAnswer(ctx, turn, value)
		if err != nil {
			return err
		}
		meta.Notice = designReadyNotice(value.Revision)
		return e.deps.Store.AnswerDesignTurn(ctx, turn.ID, runID, answer, meta, e.deps.Clock.Now())
	}
	answer := ""
	var next *store.DesignTurnNext
	if review.Verdict == "changes_requested" {
		blocking, minor := 0, 0
		for _, finding := range review.Findings {
			if finding.Severity == "blocking" {
				blocking++
			} else {
				minor++
			}
		}
		body := designReviewFindings(review.Findings) + lang.Text(code, "리뷰 요약: ") + review.Summary
		answer = fmt.Sprintf("설계 리뷰 r%d: 수정 요청 — blocking %d, minor %d\n%s", value.Revision, blocking, minor, body)
		model, err := e.designReviseModel(ctx, turn.ChatID)
		if err != nil {
			return err
		}
		next = &store.DesignTurnNext{Kind: "revise", Model: model, Text: fmt.Sprintf("# Review findings\n반영한 판본은 draft_action %s으로 다시 제안한다.\n설계 리뷰 r%d (run %d)의 지적을 반영한다.\n%s", value.action, value.Revision, runID, body)}
	}
	return e.deps.Store.AnswerDesignTurnThen(ctx, turn.ID, runID, answer, meta, e.deps.Clock.Now(), next)
}

// A room without a selection uses the reviewer first entry, not its chain.
func (e *Engine) designReviseModel(ctx context.Context, chat int64) (string, error) {
	room, _, err := e.deps.Store.DesignChat(ctx, chat)
	if err != nil || room.Model != "" {
		return room.Model, err
	}
	cfg, err := config.Load(filepath.Join(e.deps.ProjectPath, ".theora", "config", "theora.json"))
	if err != nil {
		return "", err
	}
	role := cfg.Roles.Reviewer.Entries()[0]
	role.Fallback = nil
	catalog := map[string]int{}
	for _, key := range cfg.Models.Shown {
		if key == role.Provider+":"+role.Model {
			catalog[role.Model] = cfg.Models.Capabilities[key].ContextTokens
		}
	}
	window, _, err := config.ResolveContextTokens("reviewer", role, catalog)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(config.NewRoleWindow(role, window))
	return string(data), err
}

func (e *Engine) registerDesignReview(ctx context.Context, turn store.DesignTurn, runID int64, value *designReviewResult, meta store.DesignTurnMeta) error {
	code := lang.Current()
	stopped, err := e.designStopped(ctx, turn.ChatID, turn.ID)
	if err != nil || stopped {
		return err
	}
	answer, err := e.designPassAnswer(ctx, turn, value)
	if err != nil {
		return err
	}
	// Admission repeats the send checks under the same writer authority; the external call owns no transaction.
	if err := e.deps.Store.BeginDesignReviewRegistration(ctx, turn.ChatID, turn.ID, runID, value.Revision, value.Goal, meta, e.deps.Clock.Now()); err != nil {
		if errors.Is(err, store.ErrDesignDraftChanged) || errors.Is(err, store.ErrDesignProposalAbsent) {
			meta.Notice = lang.Text(code, "등록할 초안 또는 요청 출처가 바뀌어 등록하지 않았습니다. 다시 등록을 요청하세요.")
			return e.deps.Store.FailDesignTurn(ctx, turn.ID, runID, meta.Notice, meta)
		}
		if errors.Is(err, store.ErrDesignSteered) {
			return err
		}
		if errors.Is(err, store.ErrDesignAlreadyRegistered) {
			meta.Notice = fmt.Sprintf(lang.Text(code, "r%d은 이미 등록했습니다 (Goal %s)."), value.Revision, value.Goal)
			return e.deps.Store.AnswerDesignTurn(ctx, turn.ID, runID, answer, meta, e.deps.Clock.Now())
		}
		meta.Notice = lang.Text(code, "Goal을 등록하지 못했습니다: ") + err.Error()
		return e.deps.Store.AnswerDesignTurn(ctx, turn.ID, runID, answer, meta, e.deps.Clock.Now())
	}
	value.registering = true
	meta.Notice = fmt.Sprintf(lang.Text(code, "Goal %s를 등록했습니다. [Goal 확인](/projects)."), value.Goal)
	if e.deps.RegisterGoal != nil {
		bodyCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
		warning, callErr := e.deps.RegisterGoal(bodyCtx, value.card)
		cancel()
		if callErr != nil {
			warning = callErr.Error()
		}
		if warning != "" {
			meta.Notice += fmt.Sprintf(lang.Text(code, " issue 경고: %s theora goal issue %s로 다시 동기화하세요."), warning, value.Goal)
		}
	}
	finish, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	return e.deps.Store.FinishDesignReviewRegistration(finish, turn.ChatID, turn.ID, runID, answer, meta, e.deps.Clock.Now())
}

func (e *Engine) designPassAnswer(ctx context.Context, turn store.DesignTurn, value *designReviewResult) (string, error) {
	if value.Reused != 0 {
		return fmt.Sprintf("설계 리뷰 r%d: PASS (run %d 재사용).", value.Revision, value.Reused), nil
	}
	_, turns, err := e.deps.Store.DesignChat(ctx, turn.ChatID)
	if err != nil {
		return "", err
	}
	for i, row := range turns {
		if row.ID >= turn.ID {
			turns = turns[:i]
			break
		}
	}
	rounds, err := e.designReviewRounds(ctx, turns, value.Goal)
	if err != nil {
		return "", err
	}
	for i := len(rounds) - 1; i >= 0; i-- {
		if rounds[i].Review.Verdict == "pass" {
			rounds = rounds[i+1:]
			break
		}
	}
	rounds = append(rounds, *value)
	return fmt.Sprintf("설계 리뷰 r%d: PASS. %s\n\n%s", value.Revision, value.Review.Summary, designReviewTable(rounds)), nil
}

func designReviewTable(rounds []designReviewResult) string {
	code := lang.Current()
	var out strings.Builder
	cell := strings.NewReplacer("|", "\\|", "\r\n", " ", "\n", " ", "\r", " ")
	for i, round := range rounds {
		for n, finding := range round.Review.Findings {
			if out.Len() == 0 {
				out.WriteString(lang.Text(code, "| 지적 | 심각도 | 내용 | 대응 | 결과 |\n| --- | --- | --- | --- | --- |\n"))
			}
			reason, fix := lang.Text(code, "다음 리뷰가 판정하지 않음"), ""
			if round.Review.Verdict == "pass" {
				reason, fix = finding.Reason, lang.Text(code, "미해결 (PASS minor)")
			} else if i+1 < len(rounds) {
				reason, fix = designFindingResponse(rounds[i+1], n+1)
			}
			fmt.Fprintf(&out, "| r%d-%d | %s | %s | %s | %s |\n", round.Revision, n+1, cell.Replace(finding.Severity), cell.Replace(finding.Summary), cell.Replace(reason), fix)
		}
	}
	if out.Len() == 0 {
		return lang.Text(code, "지적 없이 PASS")
	}
	return strings.TrimSuffix(out.String(), "\n")
}

func designFindingResponse(next designReviewResult, index int) (string, string) {
	code := lang.Current()
	for _, prior := range next.Review.Prior {
		if prior.Finding != index {
			continue
		}
		if !prior.Resolved {
			for n, finding := range next.Review.Findings {
				if finding.Reraises == index {
					return prior.Reason, fmt.Sprintf(lang.Text(code, "미해결 (r%d-%d 재지적)"), next.Revision, n+1)
				}
			}
			return prior.Reason, lang.Text(code, "미해결")
		}
		return prior.Reason, lang.Text(code, "해결")
	}
	return lang.Text(code, "다음 리뷰가 판정하지 않음"), ""
}

func designReadyNotice(revision int64) string {
	return fmt.Sprintf(lang.Text(lang.Current(), "r%d은 등록 준비가 됐습니다. 등록 요청 전에는 등록하지 않습니다."), revision)
}

func designPassedRuns(runs []store.Run) (map[int64]designReviewResult, error) {
	values := make(map[int64]designReviewResult)
	for _, run := range runs {
		if run.Stage != "design_review" || run.Result == "" {
			continue
		}
		var value designReviewResult
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			return nil, fmt.Errorf("read design review %d: %w", run.ID, err)
		}
		if value.Review != nil && value.Review.Verdict == "pass" {
			values[run.ID] = value
		}
	}
	return values, nil
}

func (e *Engine) resetDesignRegistrations(ctx context.Context, runs []store.Run) error {
	values, err := designPassedRuns(runs)
	if err != nil {
		return err
	}
	if len(values) == 0 {
		return nil
	}
	chats, err := e.deps.Store.DesignChats(ctx)
	if err != nil {
		return err
	}
	for _, chat := range chats {
		deliveries, err := e.deps.Store.DesignDeliveries(ctx, chat.ID)
		if err != nil {
			return err
		}
		// Only the latest unfinished PASS can be the interrupted registration; an older stopped review must not consume a newer outcome.
		for i := len(deliveries) - 1; i >= 0; i-- {
			turn := deliveries[i].DesignTurn
			value, ok := values[turn.RunID]
			if !ok || turn.Kind != "review" || (turn.Complete() && (turn.Answer != "" || turn.Notice != "" || turn.Error != store.DesignTurnStopped)) {
				continue
			}
			request := designReviewSource(deliveries, turn.ID)
			if request.DraftAction != nil {
				value.action = request.DraftAction.Action
			}
			if err := e.resetDesignRegistration(ctx, chat, turn, value); err != nil {
				return err
			}
			break
		}
	}
	return nil
}

func (e *Engine) resetDesignRegistration(ctx context.Context, chat store.DesignChat, turn store.DesignTurn, value designReviewResult) error {
	code := lang.Current()
	meta := store.DesignTurnMeta{AnsweredModel: turn.AnsweredModel, ContextUsed: turn.ContextUsed, ContextWindow: turn.ContextWindow}
	answer, err := e.designPassAnswer(ctx, turn, &value)
	if err != nil {
		return err
	}
	if value.action == "review" {
		meta.Notice = designReadyNotice(value.Revision)
		return e.deps.Store.FinishDesignReviewRegistration(ctx, chat.ID, turn.ID, turn.RunID, answer, meta, e.deps.Clock.Now())
	}
	notice := lang.Text(code, "등록 결과를 확인하지 못해 등록하지 않은 것으로 봅니다. 다시 등록을 요청하세요.")
	drafts, err := e.deps.Store.DesignDrafts(ctx, chat.ID)
	if err != nil {
		return err
	}
	for _, draft := range drafts {
		if draft.ID == value.Goal && draft.RegisteredRevision == value.Revision {
			notice = fmt.Sprintf(lang.Text(code, "Goal %s 등록을 재시작 뒤 확인했습니다. [Goal 확인](/projects)."), draft.GoalID)
		}
	}
	meta.Notice = notice
	return e.deps.Store.FinishDesignReviewRegistration(ctx, chat.ID, turn.ID, turn.RunID, answer, meta, e.deps.Clock.Now())
}

func (e *Engine) designReviewDraft(ctx context.Context, chat *store.DesignChat, proposal *store.DraftAction) error {
	drafts, err := e.deps.Store.DesignDrafts(ctx, chat.ID)
	if err != nil {
		return err
	}
	chat.Draft, chat.DraftID, chat.Revision = nil, "", 0
	for _, draft := range drafts {
		if proposal != nil && draft.ID == proposal.Goal {
			chat.Draft, chat.DraftID, chat.Revision = draft.Body, draft.ID, draft.Revision
		}
	}
	if proposal == nil || (proposal.Action != "review" && proposal.Action != "register") || proposal.Revision != chat.Revision || len(chat.Draft) == 0 {
		revision := chat.Revision
		if proposal != nil {
			revision = proposal.Revision
		}
		return &designReviewMismatch{revision}
	}
	return nil
}
