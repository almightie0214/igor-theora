package engine

import (
	"context"
	"crypto/sha256"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

const (
	// Reviewer packet caps scale with the reviewer model's context window (in runes).
	// Mixed Korean and code tokenizes around ~1.3 runes/token; capping the initial packet
	// at 50% of ContextTokens in runes keeps the first request (including instructions and
	// tool definitions) under half of the reviewer context window with room for tool reads.
	goalReviewPacketNum = 1
	goalReviewPacketDen = 2

	// Completed-Task decisions across a Goal share 10% of ContextTokens in runes (20% of
	// the packet budget) so decision volume cannot crowd out Task merges and file lists.
	goalDecisionsBudgetNum = 1
	goalDecisionsBudgetDen = 10
)

func goalReviewPacketLimit(contextTokens int) int {
	if contextTokens <= 0 {
		return 0
	}
	return contextTokens * goalReviewPacketNum / goalReviewPacketDen
}

func goalDecisionsBudget(contextTokens int) int {
	if contextTokens <= 0 {
		return 0
	}
	return contextTokens * goalDecisionsBudgetNum / goalDecisionsBudgetDen
}

func (e *Engine) reviewerContextTokens(ctx context.Context, a *attemptState) int {
	model, _, _ := e.attemptRole(a, e.attemptSettings(ctx, a), "reviewer")
	return model.ContextTokens
}

func checkGoalReviewPacketSize(packet string, contextTokens int) error {
	limit := goalReviewPacketLimit(contextTokens)
	if limit <= 0 {
		return nil
	}
	runes := utf8.RuneCountInString(packet)
	if runes > limit {
		return &agent.RunError{
			Failure: string(graph.ContextOverflow),
			Cause:   fmt.Errorf("Goal review packet (%d runes) exceeds limit (%d runes for %d context tokens)", runes, limit, contextTokens),
		}
	}
	return nil
}

func reviewAssetSpec(a *attemptState, spec *agent.Spec) {
	spec.AssetRoot = a.assetRoot
	if a.reviewAssetRoot != "" {
		spec.AssetRoot = a.reviewAssetRoot
	}
	spec.Packet += a.goalAssetText
	if spec.Prior != nil {
		spec.RoundMessage += a.goalAssetText
	}
}

type goalTaskDecisions struct {
	task  graph.Task
	items []store.Decision
}

func (e *Engine) goalReviewAssetFiles(ctx context.Context, a *attemptState) (string, map[string][]byte, error) {
	files := make(map[string][]byte)
	var manifests strings.Builder
	var decisions []goalTaskDecisions
	for _, merge := range a.goalMerges {
		task := merge.Task
		items, err := e.deps.Store.Decisions(ctx, ref(task))
		if err != nil {
			return "", nil, err
		}
		if len(items) > 0 {
			decisions = append(decisions, goalTaskDecisions{task: task, items: items})
		}
		runs, err := e.deps.Store.Runs(ctx, ref(task), &task.Attempt)
		if err != nil {
			return "", nil, err
		}
		item := &attemptState{task: task}
		if err := loadAssetCapture(item, runs); err != nil {
			return "", nil, err
		}
		captured, err := e.reviewAssetSnapshot(item)
		if err != nil {
			return "", nil, err
		}
		if len(captured) == 0 {
			continue
		}
		for name, data := range captured {
			files[path.Join(task.ID, fmt.Sprintf("a%d", task.Attempt), name)] = data
		}
		manifest := strings.ReplaceAll(item.assetManifest, "{assets}/", fmt.Sprintf("{assets}/%s/a%d/", task.ID, task.Attempt))
		fmt.Fprintf(&manifests, "\n# Asset manifest: %s\n\n%s\n", task.ID, manifest)
	}
	goalID := a.task.GoalID
	if goalID == "" && len(a.goalMerges) > 0 {
		goalID = a.goalMerges[0].Task.GoalID
	}
	budget := goalDecisionsBudget(e.reviewerContextTokens(ctx, a))
	return e.renderGoalDecisions(goalID, decisions, budget) + manifests.String(), files, nil
}

func (e *Engine) renderGoalDecisions(goalID string, groups []goalTaskDecisions, budget int) string {
	if len(groups) == 0 {
		return ""
	}
	full := make([]string, len(groups))
	lines := make([][]string, len(groups))
	need := make([]int, len(groups))
	total := 0
	for i, g := range groups {
		full[i], lines[i] = formatGoalTaskDecisions(g)
		need[i] = utf8.RuneCountInString(full[i])
		total += need[i]
	}
	if budget <= 0 || total <= budget {
		return strings.Join(full, "")
	}
	return e.trimGoalDecisions(goalID, groups, full, lines, need, budget)
}

func (e *Engine) trimGoalDecisions(goalID string, groups []goalTaskDecisions, full []string, lines [][]string, need []int, budget int) string {
	dir := filepath.Join(e.deps.ProjectPath, ".theora", "decisions", goalID)
	reserve := utf8.RuneCountInString(goalDecisionSummary(len(groups), countGoalDecisions(groups), dir))
	avail := max(0, budget-reserve)
	shares := allocateGoalDecisionShares(need, avail)
	var b strings.Builder
	skippedTasks, skippedDecisions := 0, 0
	for i, g := range groups {
		if need[i] <= shares[i] {
			b.WriteString(full[i])
			continue
		}
		filePath := filepath.Join(dir, g.task.ID+".md")
		section, omitted := trimGoalTaskDecisions(g, lines[i], shares[i], filePath)
		if section == "" {
			skippedTasks++
			skippedDecisions += omitted
			continue
		}
		b.WriteString(section)
	}
	if skippedTasks > 0 {
		b.WriteString(goalDecisionSummary(skippedTasks, skippedDecisions, dir))
	}
	return b.String()
}

func formatGoalTaskDecisions(g goalTaskDecisions) (string, []string) {
	lines := make([]string, len(g.items))
	var b strings.Builder
	fmt.Fprintf(&b, "\n# Decisions: %s\n\n", g.task.ID)
	for i, d := range g.items {
		lines[i] = fmt.Sprintf("- D%d | 상황: %s | 선택: %s\n", d.Seq, compactDecisionField(d.Situation), compactDecisionField(d.Choice))
		b.WriteString(lines[i])
	}
	return b.String(), lines
}

func compactDecisionField(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func allocateGoalDecisionShares(need []int, budget int) []int {
	order := make([]int, len(need))
	for i := range need {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return need[a] - need[b] })
	shares := make([]int, len(need))
	remaining := budget
	for k, idx := range order {
		fair := remaining / (len(order) - k)
		if need[idx] <= fair {
			shares[idx] = need[idx]
		} else {
			shares[idx] = fair
		}
		remaining -= shares[idx]
	}
	return shares
}

func trimGoalTaskDecisions(g goalTaskDecisions, lines []string, limit int, filePath string) (string, int) {
	header := fmt.Sprintf("\n# Decisions: %s\n\n", g.task.ID)
	used := utf8.RuneCountInString(header)
	minNotice := utf8.RuneCountInString(decisionOmissionNotice(g.items, filePath))
	if used+minNotice > limit {
		return "", len(g.items)
	}
	var b strings.Builder
	b.WriteString(header)
	kept := 0
	for i, line := range lines {
		lineRunes := utf8.RuneCountInString(line)
		noticeRunes := 0
		if i+1 < len(lines) {
			noticeRunes = utf8.RuneCountInString(decisionOmissionNotice(g.items[i+1:], filePath))
		}
		if used+lineRunes+noticeRunes > limit {
			break
		}
		b.WriteString(line)
		used += lineRunes
		kept++
	}
	if kept < len(g.items) {
		b.WriteString(decisionOmissionNotice(g.items[kept:], filePath))
	}
	return b.String(), len(g.items) - kept
}

func decisionOmissionNotice(omitted []store.Decision, filePath string) string {
	first, last := omitted[0].Seq, omitted[len(omitted)-1].Seq
	ids := fmt.Sprintf("D%d", first)
	if len(omitted) > 1 {
		ids = fmt.Sprintf("D%d..D%d", first, last)
	}
	return fmt.Sprintf("... %d건 생략 (%s; 전체 결정은 read_file로 %s 조회)\n", len(omitted), ids, filePath)
}

func goalDecisionSummary(tasks, decisions int, dir string) string {
	return fmt.Sprintf("\n# Decisions (생략)\n\n%d개 Task의 결정 %d건 생략 (전체 결정은 read_file로 %s 아래 <task>.md 조회)\n", tasks, decisions, dir)
}

func countGoalDecisions(groups []goalTaskDecisions) int {
	total := 0
	for _, g := range groups {
		total += len(g.items)
	}
	return total
}

// Completed Tasks supply historical evidence, never this fix's publication manifest.
func (e *Engine) goalFixAssets(ctx context.Context, a *attemptState) error {
	merges, err := e.goalReviewMerges(ctx, a.task.GoalID)
	if err != nil {
		return err
	}
	state := *a
	state.goalMerges = merges
	text, files, err := e.goalReviewAssetFiles(ctx, &state)
	if err != nil {
		return err
	}
	a.goalAssetText = ""
	if text != "" {
		a.goalAssetText = "\n# Goal review evidence\n\n기존 Task의 고정 검토 자료다. 현재 수정 Task의 게시 대상이 아니다.\n" + text
	}
	own, err := e.reviewAssetSnapshot(a)
	if err != nil {
		return err
	}
	for name, data := range own {
		files[name] = data
	}
	if len(files) == 0 {
		return nil
	}
	sum := sha256.Sum256([]byte(text + "\n" + a.assetDigest))
	base := filepath.Join(e.deps.ProjectPath, ".theora", "agent-assets", a.task.GoalID)
	root := filepath.Join(base, "goal-review", "reviews", fmt.Sprintf("%x", sum))
	if _, err := agent.WriteAsset(base, "goal-review/reviews", fmt.Sprintf("%x", sum), files, nil); err != nil {
		return err
	}
	a.reviewAssetRoot = root
	return nil
}
