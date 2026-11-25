package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
)

func specMinContextTokens(spec agent.Spec) int {
	minTokens := 0
	if spec.ProviderName != "agy" && spec.ContextTokens > 0 {
		minTokens = spec.ContextTokens
	}
	for _, target := range spec.Fallback {
		if target.Provider == "agy" || target.ContextTokens <= 0 {
			continue
		}
		if minTokens <= 0 || target.ContextTokens < minTokens {
			minTokens = target.ContextTokens
		}
	}
	return minTokens
}

const (
	goalSpecSizeErrorPrefix = "Goal review request ("
	goalSpecSizeErrorSuffix = ") exceeds compaction low-water"
)

func goalSpecSizeError(protected, itemWin, window int) error {
	return fmt.Errorf("%s%d protected chars, item window %d of %d context tokens%s",
		goalSpecSizeErrorPrefix, protected, itemWin, window, goalSpecSizeErrorSuffix)
}

func isGoalSpecSizeResult(raw string) bool {
	if raw == "" {
		return false
	}
	var result struct {
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(raw), &result) != nil {
		return false
	}
	msg := strings.TrimPrefix(result.Error, string(graph.ContextOverflow)+": ")
	return strings.HasPrefix(msg, goalSpecSizeErrorPrefix) && strings.HasSuffix(msg, goalSpecSizeErrorSuffix)
}

func (e *Engine) checkGoalSpecSize(a *attemptState, spec agent.Spec) error {
	if a.task.ID != "goal-review" || spec.Prior != nil {
		return nil
	}
	window := specMinContextTokens(spec)
	if window <= 0 {
		return nil
	}
	probe := spec
	if probe.Role == "implementer" {
		q := e.bindAdvisors(&probe, a)
		q.bindProducers(&probe)
		e.bindAnswerWait(&probe, a, q)
	}
	fits, protected, itemWin, err := agent.InitialRequestFits(probe, window, agent.AgentDefaultCharsPerToken)
	if err != nil {
		return err
	}
	if !fits {
		return &agent.RunError{
			Failure: string(graph.ContextOverflow),
			Cause:   goalSpecSizeError(protected, itemWin, window),
		}
	}
	return nil
}

func goalMergeRanges(merges []goalReviewMerge) []agent.DiffRange {
	ranges := make([]agent.DiffRange, 0, len(merges))
	for _, merge := range merges {
		ranges = append(ranges, merge.DiffRange)
	}
	return ranges
}

func (e *Engine) goalDecisionTaskSet(ctx context.Context, goalID string) (map[string]bool, error) {
	refs, err := e.deps.Store.DecisionTasks(ctx)
	if err != nil {
		return nil, err
	}
	has := make(map[string]bool)
	for _, r := range refs {
		if r.GoalID == goalID {
			has[r.ID] = true
		}
	}
	return has, nil
}

func (e *Engine) renderGoalReviewIndexFile(goalID string, merges []goalReviewMerge, hasDecision map[string]bool) string {
	var allFiles []string
	for _, merge := range merges {
		allFiles = append(allFiles, merge.Files...)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Goal review index: %s\n\n# Changed files\n\n%s\n\n# Task details\n", goalID, strings.Join(sortedPaths(allFiles), "\n"))
	for _, merge := range merges {
		task, span := merge.Task, merge.DiffRange
		fmt.Fprintf(&b, "\n## %s: %s\nRange: %s..%s\n", task.ID, compactIndexField(task.Title), span.From, span.To)
		if hasDecision[task.ID] {
			fmt.Fprintf(&b, "Decisions: %s\n", e.decisionFilePath(ref(task)))
		}
		fmt.Fprintf(&b, "\nSpec:\n%s\n\nFiles:\n%s\n", task.Spec, strings.Join(merge.Files, "\n"))
	}
	return b.String()
}

func (e *Engine) publishGoalReviewIndex(goalID string, merges []goalReviewMerge, hasDecision map[string]bool) (string, error) {
	content := e.renderGoalReviewIndexFile(goalID, merges, hasDecision)
	return e.publishGoalArtifact("goal-review", goalID, "index.md", ".index-*", content)
}

func goalInspectDiffGuide(role string) string {
	if role == "implementer" {
		return "- Task diff: `run` 도구에 `[\"git\",\"diff\",\"<from>..<to>\"]`(필요하면 경로 추가)를 넘겨 위 색인의 병합 범위를 읽는다."
	}
	return "- Task diff: `diff` 도구에 위 색인의 `from`·`to`(필요하면 `path`)를 넘겨 읽는다."
}

func (e *Engine) buildGoalReviewIndex(ctx context.Context, goalID string, merges []goalReviewMerge, role string) (string, error) {
	if len(merges) == 0 {
		return "\n# Task index\n\n(없음)\n", nil
	}
	hasDecision, err := e.goalDecisionTaskSet(ctx, goalID)
	if err != nil {
		return "", err
	}
	indexPath, err := e.publishGoalReviewIndex(goalID, merges, hasDecision)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("\n# Task index\n\n")
	for _, merge := range merges {
		task, span := merge.Task, merge.DiffRange
		fmt.Fprintf(&b, "- %s %s..%s | %s | files: %d", task.ID, span.From, span.To, compactIndexField(task.Title), len(merge.Files))
		if hasDecision[task.ID] {
			fmt.Fprintf(&b, " | decisions: %s", e.decisionFilePath(ref(task)))
		}
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "\n# How to inspect\n\n%s\n- Task 결정 기록: 색인에 표시된 `decisions:` 경로를 `read_file`로 읽는다.\n- Task 사양·바뀐 파일 목록: `read_file`로 `%s`를 읽는다(필요하면 `offset`·`limit` 사용).\n", goalInspectDiffGuide(role), indexPath)
	return b.String(), nil
}

func compactIndexField(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// Each range is that Task's successful merge, never a continuous Goal diff.
func (e *Engine) goalReviewPacket(ctx context.Context, goal graph.Goal, head string, allowed []string) (string, []goalReviewMerge, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "# Goal review\n\n# Goal\n\nGoal %s: %s\n\n%s\n\n%s\n\n# Task\n\nID: goal-review\nTitle: Goal 전체 리뷰\n", goal.ID, goal.Title, goal.Spec, goal.Design)
	if len(allowed) > 0 {
		data, _ := json.Marshal(allowed)
		fmt.Fprintf(&b, "\nAllowed paths: %s\n", data)
	}
	fmt.Fprintf(&b, "\n# Repository\n\nMain branch: %s\nHead: %s\n", e.deps.Branch, head)
	ranges, err := e.goalReviewMerges(ctx, goal.ID)
	if err != nil {
		return "", nil, err
	}
	index, err := e.buildGoalReviewIndex(ctx, goal.ID, ranges, "reviewer")
	if err != nil {
		return "", nil, err
	}
	b.WriteString(index)
	b.WriteString("\n# Finish\n\n검토가 끝나면 `submit_review`를 호출한다.\n")
	return b.String(), ranges, nil
}

func sortedPaths(files []string) []string {
	set := map[string]bool{}
	for _, file := range files {
		if file != "" {
			set[file] = true
		}
	}
	out := make([]string, 0, len(set))
	for file := range set {
		out = append(out, file)
	}
	sort.Strings(out)
	return out
}
