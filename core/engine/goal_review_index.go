package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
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
	if !a.task.GoalReview || spec.Prior != nil {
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

type goalReviewAnswers struct {
	byTask map[string][]store.TaskInput
	extra  []store.GoalTaskInput
	total  int
}

func groupGoalReviewAnswers(merges []goalReviewMerge, inputs []store.GoalTaskInput) goalReviewAnswers {
	merged := make(map[string]bool, len(merges))
	for _, merge := range merges {
		merged[merge.Task.ID] = true
	}
	grouped := goalReviewAnswers{byTask: make(map[string][]store.TaskInput), total: len(inputs)}
	for _, item := range inputs {
		if merged[item.TaskID] {
			grouped.byTask[item.TaskID] = append(grouped.byTask[item.TaskID], item.TaskInput)
		} else {
			grouped.extra = append(grouped.extra, item)
		}
	}
	return grouped
}

func joinInputIDs(inputs []store.TaskInput) string {
	ids := make([]string, len(inputs))
	for i, item := range inputs {
		ids[i] = strconv.FormatInt(item.ID, 10)
	}
	return strings.Join(ids, ",")
}

func joinGoalInputRefs(inputs []store.GoalTaskInput) string {
	refs := make([]string, len(inputs))
	for i, item := range inputs {
		refs[i] = fmt.Sprintf("%s:%d", item.TaskID, item.ID)
	}
	return strings.Join(refs, ",")
}

func (e *Engine) renderGoalReviewIndexFile(goalID string, merges []goalReviewMerge, hasDecision map[string]bool, answers goalReviewAnswers) string {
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
		if taskAnswers := answers.byTask[task.ID]; len(taskAnswers) > 0 {
			fmt.Fprintf(&b, "Human answers: %s\n", joinInputIDs(taskAnswers))
		}
		fmt.Fprintf(&b, "\nSpec:\n%s\n\nFiles:\n%s\n", task.Spec, strings.Join(merge.Files, "\n"))
		if taskAnswers := answers.byTask[task.ID]; len(taskAnswers) > 0 {
			b.WriteString("\n### Human answers (read-only context)\n\n")
			writeChatAnswerInputs(&b, taskAnswers)
		}
	}
	if len(answers.extra) > 0 {
		b.WriteString("\n# Other Human answers (read-only context)\n\n")
		for _, item := range answers.extra {
			fmt.Fprintf(&b, "Task %s / Task input %d (%s):\n%s\n\n", item.TaskID, item.ID, item.Kind, item.Body)
		}
	}
	return b.String()
}

func (e *Engine) publishGoalReviewIndex(goalID string, merges []goalReviewMerge, hasDecision map[string]bool, answers goalReviewAnswers) (string, error) {
	content := e.renderGoalReviewIndexFile(goalID, merges, hasDecision, answers)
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
	answerInputs, err := e.deps.Store.GoalChatAnswerInputs(ctx, goalID)
	if err != nil {
		return "", err
	}
	answers := groupGoalReviewAnswers(merges, answerInputs)
	indexPath, err := e.publishGoalReviewIndex(goalID, merges, hasDecision, answers)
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
		if taskAnswers := answers.byTask[task.ID]; len(taskAnswers) > 0 {
			fmt.Fprintf(&b, " | human_answers: %s", joinInputIDs(taskAnswers))
		}
		b.WriteByte('\n')
	}
	if len(answers.extra) > 0 {
		fmt.Fprintf(&b, "- other human_answers: %s\n", joinGoalInputRefs(answers.extra))
	}
	fmt.Fprintf(&b, "\n# How to inspect\n\n%s\n- Task 결정 기록: 색인에 표시된 `decisions:` 경로를 `read_file`로 읽는다.\n- Task 사양·바뀐 파일 목록: `read_file`로 `%s`를 읽는다(필요하면 `offset`·`limit` 사용).\n", goalInspectDiffGuide(role), indexPath)
	if answers.total > 0 {
		fmt.Fprintf(&b, "- Goal 대화 사람 답(설계자 해석·원천 위치): `read_file`로 `%s`의 `Human answers` 절을 읽고, 사람 원문은 `read_goal_chat`으로 확인한다.\n", indexPath)
	}
	return b.String(), nil
}

func compactIndexField(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// Each range is that Task's successful merge, never a continuous Goal diff.
func (e *Engine) goalReviewPacket(ctx context.Context, goal graph.Goal, task graph.Task, head string) (string, []goalReviewMerge, error) {
	title := task.Title
	if title == "" {
		title = "Goal 전체 리뷰"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Goal review\n\n# Goal\n\nGoal %s: %s\n\n%s\n\n%s\n\n# Task\n\nID: %s\nTitle: %s\n", goal.ID, goal.Title, goal.Spec, goal.Design, task.ID, title)
	if len(task.Allowed) > 0 {
		data, _ := json.Marshal(task.Allowed)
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
