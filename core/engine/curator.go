package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// Lessons Goals are registered by the engine and implemented by the curator
// role (DESIGN 17.35-4).
const curatorPrefix = "theora-lessons-"

var (
	lessonsThrough = regexp.MustCompile(`^<!-- theora-lessons through=([0-9]+)\.([0-9]+) -->`)
	curatorGoalID  = regexp.MustCompile(`^theora-lessons-([0-9]+)-([0-9]+)$`)
)

func curatorTask(goal string) bool { return strings.HasPrefix(goal, curatorPrefix) }

func implementRole(goal string) string {
	if curatorTask(goal) {
		return "curator"
	}
	return "implementer"
}

// findingPos is <run id>.<index>, the index of a finding in that run's result.
type findingPos struct {
	run   int64
	index int
}

func (p findingPos) after(q findingPos) bool {
	return p.run > q.run || p.run == q.run && p.index > q.index
}

func (p findingPos) String() string { return fmt.Sprintf("%d.%d", p.run, p.index) }

type curatorFinding struct {
	pos        findingPos
	goal, task string
	base       string // the attempt's prepare base; empty for release findings
	finding    agent.Finding
}

// lessonType is one heading of the head lessons file, used as a choice option.
type lessonType struct{ id, when, dont string }

type curatorBatch struct {
	findings []curatorFinding
	types    []lessonType
}

// checkCurator runs right after completion collection. It reads the store and
// the head lessons file, then hands a copy to one tracked goroutine.
func (e *Engine) checkCurator(ctx context.Context) error {
	role := e.settings().Roles.Curator
	if role.Provider == "" && len(role.Fallback) == 0 {
		return nil
	}
	goals, finished, err := e.observeCuratorGoals(ctx)
	if err != nil || !e.curatorPending || e.curator != nil {
		return err
	}
	e.curatorPending = false
	start := findingPos{0, -1}
	for _, goal := range goals {
		if !curatorTask(goal.ID) {
			continue
		}
		if !finished[goal.ID] {
			return nil // one lessons Goal at a time
		}
		if pos, ok := curatorGoalPos(goal.ID); ok && pos.after(start) {
			start = pos
		}
	}
	through, types, err := e.headLessons(ctx)
	if err != nil {
		return err
	}
	if through.after(start) {
		start = through
	}
	findings, err := e.collectFindings(ctx, goals, start)
	if err != nil || len(findings) == 0 {
		return err
	}
	e.startCurator(ctx, curatorBatch{findings: findings, types: types})
	return nil
}

// observeCuratorGoals compares the done and closed Goals with the last tick.
// The first observation only records the set.
func (e *Engine) observeCuratorGoals(ctx context.Context) ([]graph.Goal, map[string]bool, error) {
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return nil, nil, err
	}
	finished := make(map[string]bool)
	for _, goal := range goals {
		tasks, err := e.deps.Store.Tasks(ctx, goal.ID)
		if err != nil {
			return nil, nil, err
		}
		if status := graph.GoalStatus(tasks); status != "done" && status != "closed" {
			continue
		}
		finished[goal.ID] = true
		if e.curatorGoals != nil && !e.curatorGoals[goal.ID] {
			e.curatorPending = true
		}
	}
	e.curatorGoals = finished
	return goals, finished, nil
}

func curatorGoalPos(id string) (findingPos, bool) {
	m := curatorGoalID.FindStringSubmatch(id)
	if m == nil {
		return findingPos{}, false
	}
	run, err1 := strconv.ParseInt(m[1], 10, 64)
	index, err2 := strconv.Atoi(m[2])
	return findingPos{run, index}, err1 == nil && err2 == nil
}

// headLessons reads through and the types from the integration head. A
// missing or malformed file starts before every finding.
func (e *Engine) headLessons(ctx context.Context) (findingPos, []lessonType, error) {
	start := findingPos{0, -1}
	head, err := e.deps.Git.Head(ctx)
	if err != nil {
		return start, nil, err
	}
	data, err := e.deps.Git.FileAt(ctx, head, lessonsFile)
	if err != nil {
		if !errors.Is(err, gitops.ErrFileNotFound) {
			e.deps.Logger.Warn("curator lessons unreadable", "goal", curatorPrefix, "reason", err.Error())
		}
		return start, nil, nil
	}
	body, reason := parseLessons(string(data))
	if reason != "" {
		return start, nil, nil
	}
	if m := lessonsThrough.FindStringSubmatch(string(data)); m != nil {
		run, err1 := strconv.ParseInt(m[1], 10, 64)
		index, err2 := strconv.Atoi(m[2])
		if err1 == nil && err2 == nil {
			start = findingPos{run, index}
		}
	}
	return start, parseLessonTypes(body), nil
}

var lessonHeading = regexp.MustCompile(`^## ([a-z0-9_]+) \([0-9]+\)$`)

func parseLessonTypes(body string) []lessonType {
	var types []lessonType
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimRight(line, "\r")
		if m := lessonHeading.FindStringSubmatch(line); m != nil {
			types = append(types, lessonType{id: m[1]})
			continue
		}
		if len(types) == 0 {
			continue
		}
		last := &types[len(types)-1]
		if text, ok := strings.CutPrefix(line, "- When: "); ok {
			last.when = text
		} else if text, ok := strings.CutPrefix(line, "- Don't: "); ok {
			last.dont = text
		}
	}
	return types
}

// collectFindings gathers findings after start from finished review runs of
// non-reserved Goals and from all release runs, below the smallest running one.
func (e *Engine) collectFindings(ctx context.Context, goals []graph.Goal, start findingPos) ([]curatorFinding, error) {
	var found []curatorFinding
	limit := int64(math.MaxInt64)
	for _, goal := range goals {
		tasks, err := e.deps.Store.Tasks(ctx, goal.ID)
		if err != nil {
			return nil, err
		}
		for _, task := range tasks {
			runs, err := e.deps.Store.Runs(ctx, graph.TaskRef{GoalID: goal.ID, ID: task.ID}, nil)
			if err != nil {
				return nil, err
			}
			part, running := runFindings(runs, start)
			found, limit = append(found, part...), min(limit, running)
		}
	}
	kept := found[:0]
	for _, f := range found {
		if f.pos.run < limit {
			kept = append(kept, f)
		}
	}
	sort.Slice(kept, func(i, j int) bool { return kept[j].pos.after(kept[i].pos) })
	return kept, nil
}

// runFindings returns one Task's findings after start and its smallest
// running review or release run id.
func runFindings(runs []store.Run, start findingPos) ([]curatorFinding, int64) {
	bases := map[int]string{}
	for _, run := range runs {
		if run.Stage == "prepare" {
			var value attemptRunResult
			_ = json.Unmarshal([]byte(run.Result), &value)
			if base := value.BaseCommit; base != "" {
				bases[run.Attempt] = base
			} else if run.BaseCommit != "" {
				bases[run.Attempt] = run.BaseCommit
			}
		}
	}
	var found []curatorFinding
	running := int64(math.MaxInt64)
	for _, run := range runs {
		if run.Stage != "review" && run.Stage != "release" {
			continue
		}
		if run.Status == "running" {
			running = min(running, run.ID)
			continue
		}
		if run.Stage == "review" && strings.HasPrefix(run.GoalID, "theora-") {
			continue // reviews of reserved Goals, including lessons Goals
		}
		var result struct {
			Findings []agent.Finding `json:"findings"`
		}
		_ = json.Unmarshal([]byte(run.Result), &result)
		for i, finding := range result.Findings {
			item := curatorFinding{pos: findingPos{run.ID, i}, goal: run.GoalID, task: run.TaskID, finding: finding}
			if run.Stage == "review" {
				item.base = bases[run.Attempt]
			}
			if item.pos.after(start) {
				found = append(found, item)
			}
		}
	}
	return found, running
}

func (e *Engine) startCurator(ctx context.Context, batch curatorBatch) {
	workCtx, cancel := context.WithCancel(ctx)
	j := &maestroJob{cancel: cancel, done: make(chan error, 1)}
	e.curator = j
	go func() {
		defer cancel()
		e.runCurator(workCtx, batch)
		j.done <- nil
		e.Wake()
	}()
}

func (e *Engine) collectCurator() {
	if e.curator == nil {
		return
	}
	select {
	case <-e.curator.done:
		e.curator = nil
	default:
	}
}

// registerCurator rechecks for an open lessons Goal and the same id right
// before registration, as goal add would validate it.
func (e *Engine) registerCurator(ctx context.Context, spec string, last findingPos, count int) {
	id := fmt.Sprintf("%s%d-%d", curatorPrefix, last.run, last.index)
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		e.deps.Logger.Warn("curator goal not registered", "goal", id, "reason", err.Error())
		return
	}
	for _, goal := range goals {
		if goal.ID != id && !curatorTask(goal.ID) {
			continue
		}
		tasks, err := e.deps.Store.Tasks(ctx, goal.ID)
		if err != nil {
			e.deps.Logger.Warn("curator goal not registered", "goal", id, "reason", err.Error())
			return
		}
		status := graph.GoalStatus(tasks)
		if goal.ID == id || status != "done" && status != "closed" {
			e.deps.Logger.Warn("curator goal not registered", "goal", goal.ID, "status", status)
			return
		}
	}
	data, err := json.Marshal(map[string]any{
		"id":    id,
		"title": fmt.Sprintf("교훈 갱신 (finding ≤ %s)", last),
		"spec":  curatorGoalSpec,
		"tasks": []map[string]any{{"id": "lessons", "title": "theora.lessons.md를 갱신한다", "touches": []string{lessonsFile}, "spec": spec}},
	})
	if err == nil {
		var goal graph.Goal
		var tasks []graph.Task
		var edges []graph.Edge
		if goal, tasks, edges, err = graph.ParseGoalSpec(data); err == nil {
			err = e.deps.Store.AddGoal(ctx, goal, tasks, edges)
		}
	}
	if err != nil {
		e.deps.Logger.Warn("curator goal not registered", "goal", id, "reason", err.Error())
		return
	}
	e.deps.Logger.Info("curator goal registered", "goal", id, "findings", count)
}

const curatorGoalSpec = "review·release finding을 theora.lessons.md의 실패 방식 유형에 대응시켜 교훈을 갱신한다. " +
	"모든 finding은 정확히 한 유형의 count를 올린다(기타 없음). 기존 유형을 다듬어 담을 수 있으면 새 유형을 만들지 않고, " +
	"새 유형은 가장 가까운 기존 유형과의 차이를 summary에 적는다. 유형을 합치거나 이름을 바꾸면 사라지는 id를 남는 유형의 Merged 줄에 누적한다. " +
	"재발(받은 교훈에 있던 유형의 finding)이면 그 유형의 Don't·Fix를 고친다. 첫 줄 through를 Task spec의 값으로 바꾸고 theora.lessons.md 밖은 바꾸지 않는다. " +
	"설계는 DESIGN §17.35-4"
