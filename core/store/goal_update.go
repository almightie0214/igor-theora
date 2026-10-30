package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Attempt packets are snapshots; later attempts read the new values.
func (s *Store) UpdateGoal(ctx context.Context, data []byte, by string) (count int, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin goal update: %w", err)
	}
	defer rollback(tx, &err)
	count, err = UpdateGoalTx(ctx, tx, data, by)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit goal update: %w", err)
	}
	return count, nil
}

// Same JSON as UpdateGoal inside a caller-owned transaction, so registration can write the Goal and its own result together.
func UpdateGoalTx(ctx context.Context, tx *sql.Tx, data []byte, by string) (count int, err error) {
	return updateGoalTx(ctx, tx, data, by, true)
}

func updateGoalTx(ctx context.Context, tx *sql.Tx, data []byte, by string, autoSelect bool) (count int, err error) {
	if err := checkBy(by); err != nil {
		return 0, err
	}
	patch, err := graph.ParseGoalPatch(data)
	if err != nil {
		return 0, err
	}
	old, err := scanGoal(tx.QueryRowContext(ctx, "SELECT "+goalColumns+" FROM goals WHERE id=?", patch.ID))
	if errors.Is(err, ErrGoalNotFound) {
		return 0, &graph.SpecError{Rule: "goal_unregistered", Path: "$.id", Detail: "goal is not registered"}
	}
	if err != nil {
		return 0, fmt.Errorf("read goal for update: %w", err)
	}
	if err = rejectCompletedGoal(ctx, tx, patch.ID); err != nil {
		return 0, err
	}
	depsBefore, err := dropGoalEdges(ctx, tx, patch)
	if err != nil {
		return 0, err
	}
	goal, tasks, edges, paths, err := mergeGoalPatch(ctx, tx, old, patch)
	defer func() { err = goalPatchError(err, paths) }()
	if err != nil {
		return 0, err
	}
	if err := checkGoalDefectOf(ctx, tx, goal.DefectOf); err != nil {
		return 0, err
	}
	related, err := checkGoalRelated(ctx, tx, goal)
	if err != nil {
		return 0, err
	}
	if err := checkReviewDesign(ctx, tx, old, goal); err != nil {
		return 0, err
	}
	update, err := goalUpdateTasks(ctx, tx, goal.ID, tasks)
	if err != nil {
		return 0, err
	}
	update.depsBefore = depsBefore
	for i, task := range update.tasks {
		if _, ok := paths[fmt.Sprintf("$.tasks[%d]", i)]; !ok {
			paths[fmt.Sprintf("$.tasks[%d]", i)] = "$.tasks." + task.ID
		}
	}
	edges, err = checkGoalUpdateGraph(ctx, tx, goal.ID, edges, update)
	if err != nil {
		return 0, err
	}
	return writeGoalUpdate(ctx, tx, old, goal, update, edges, related, by, time.Now(), autoSelect)
}

func mergeGoalPatch(ctx context.Context, tx *sql.Tx, old graph.Goal, patch graph.GoalPatch) (graph.Goal, []graph.Task, []graph.Edge, map[string]string, error) {
	paths := map[string]string{}
	card := map[string]any{"id": old.ID, "title": old.Title, "spec": old.Spec, "summary": old.Summary, "defect_of": old.DefectOf, "design": old.Design, "related_goals": old.RelatedGoals}
	for key, value := range patch.Goal {
		card[key] = value
		paths["$."+key] = "$.goal." + key
	}
	stored, err := readGoalUpdateTasks(ctx, tx, old.ID)
	if err != nil {
		return graph.Goal{}, nil, nil, paths, err
	}
	deps, err := readGoalDeps(ctx, tx, old.ID)
	if err != nil {
		return graph.Goal{}, nil, nil, paths, err
	}
	defs, given, err := patchTaskDefinitions(patch, stored, deps, paths)
	if err != nil {
		return graph.Goal{}, nil, nil, paths, err
	}
	card["tasks"] = defs
	data, err := json.Marshal(card)
	if err != nil {
		return graph.Goal{}, nil, nil, paths, err
	}
	goal, tasks, edges, err := graph.ParseGoalSpec(data)
	// Re-encoding rewrites whitespace and escapes; definitions retain submitted or stored JSON bytes.
	for i := range tasks {
		if raw, ok := defs[i]["checks"].(json.RawMessage); ok {
			tasks[i].ChecksRaw = string(raw)
		}
		if raw, ok := given[tasks[i].ID]; ok {
			tasks[i].Brief = string(raw)
			if strings.TrimSpace(tasks[i].Brief) == "null" {
				tasks[i].Brief = ""
			}
		} else if old, ok := stored[tasks[i].ID]; ok {
			tasks[i].Brief = old.Brief
		}
	}
	return goal, tasks, edges, paths, err
}

func patchTaskDefinitions(patch graph.GoalPatch, stored map[string]graph.Task, deps map[string][]string, paths map[string]string) ([]map[string]any, map[string]json.RawMessage, error) {
	ordered := make([]graph.Task, 0, len(stored))
	for _, task := range stored {
		ordered = append(ordered, task)
	}
	slices.SortFunc(ordered, func(a, b graph.Task) int { return a.Seq - b.Seq })
	defs := make([]map[string]any, 0, len(stored)+len(patch.Add))
	given := map[string]json.RawMessage{}
	indices := map[string]int{}
	for i, task := range ordered {
		indices[task.ID] = i
		defs = append(defs, goalTaskDefinition(task, deps[task.ID]))
		paths[fmt.Sprintf("$.tasks[%d]", i)] = "$.tasks." + task.ID
		paths[task.ID], paths[task.ID+".deps"] = "$.tasks."+task.ID, "$.tasks."+task.ID+".deps"
	}
	for _, group := range []struct {
		name    string
		entries []map[string]json.RawMessage
	}{{"add", patch.Add}, {"update", patch.Update}} {
		for j, entry := range group.entries {
			next, err := patchTaskDefinition(group.name, j, entry, deps, indices, defs, given, paths)
			if err != nil {
				return nil, nil, err
			}
			defs = next
		}
	}
	return defs, given, nil
}

func patchTaskDefinition(group string, j int, entry map[string]json.RawMessage, deps map[string][]string, indices map[string]int, defs []map[string]any, given map[string]json.RawMessage, paths map[string]string) ([]map[string]any, error) {
	var id string
	if err := json.Unmarshal(entry["id"], &id); err != nil {
		return nil, err
	}
	path := fmt.Sprintf("$.%s[%d]", group, j)
	index, exists := indices[id]
	if group == "add" && exists {
		return nil, &graph.SpecError{Rule: "task_exists", Path: path + ".id", Detail: "task is already registered"}
	}
	if group == "update" && !exists {
		return nil, &graph.SpecError{Rule: "task_unregistered", Path: path + ".id", Detail: "task is not registered"}
	}
	if !exists {
		index = len(defs)
		defs = append(defs, map[string]any{})
	}
	base := fmt.Sprintf("$.tasks[%d]", index)
	depKey := ".deps"
	if group == "update" {
		depKey = ".add_deps"
	}
	paths[base], paths["$.tasks."+id], paths[id], paths[id+".deps"] = path, path, path, path+depKey
	for key, value := range entry {
		if key == "brief" {
			given[id] = value
		}
		if key != "add_deps" && key != "drop_deps" {
			defs[index][key] = value
		}
	}
	if group == "update" {
		return defs, patchTaskDeps(entry, defs[index], deps[id], base, path, paths)
	}
	return defs, patchDeclaredDeps(entry, base, path, paths)
}

func goalTaskDefinition(task graph.Task, deps []string) map[string]any {
	def := map[string]any{"id": task.ID, "title": task.Title, "spec": task.Spec, "touches": append([]string{}, task.Touches...), "allowed": append([]string{}, task.Allowed...), "deps": append([]string{}, deps...), "switch_on_merge": task.SwitchOnMerge}
	if task.Brief != "" {
		def["brief"] = json.RawMessage(task.Brief)
	}
	if task.ChecksRaw != "" {
		def["checks"] = json.RawMessage(task.ChecksRaw)
	}
	return def
}

func patchTaskDeps(entry map[string]json.RawMessage, def map[string]any, deps []string, base, path string, paths map[string]string) error {
	var added []string
	if raw, ok := entry["add_deps"]; ok {
		if err := json.Unmarshal(raw, &added); err != nil {
			return err
		}
	}
	paths[base+".deps"] = path + ".add_deps"
	for j, dep := range added {
		if slices.Contains(deps, dep) {
			continue
		}
		paths[fmt.Sprintf("%s.deps[%d]", base, len(deps))] = fmt.Sprintf("%s.add_deps[%d]", path, j)
		deps = append(deps, dep)
	}
	def["deps"] = append([]string{}, deps...)
	return nil
}

func patchDeclaredDeps(entry map[string]json.RawMessage, base, path string, paths map[string]string) error {
	var deps []string
	if raw, ok := entry["deps"]; ok {
		if err := json.Unmarshal(raw, &deps); err != nil {
			return err
		}
	}
	paths[base+".deps"] = path + ".deps"
	for j := range deps {
		paths[fmt.Sprintf("%s.deps[%d]", base, j)] = fmt.Sprintf("%s.deps[%d]", path, j)
	}
	return nil
}

func goalPatchError(err error, paths map[string]string) error {
	var se *graph.SpecError
	if !errors.As(err, &se) {
		return err
	}
	longest := ""
	for from := range paths {
		if (se.Path == from || strings.HasPrefix(se.Path, from+".") || strings.HasPrefix(se.Path, from+"[")) && len(from) > len(longest) {
			longest = from
		}
	}
	if longest != "" {
		return &graph.SpecError{Rule: se.Rule, Path: paths[longest] + strings.TrimPrefix(se.Path, longest), Detail: se.Detail}
	}
	// A cycle is reported against the whole task list; its detail names the tasks.
	if se.Rule == "cycle" {
		for _, label := range strings.Split(se.Detail, " -> ") {
			id := label[strings.LastIndex(label, "/")+1:]
			if at := paths[id+".deps"]; at != "" && at != "$.tasks."+id+".deps" {
				return &graph.SpecError{Rule: se.Rule, Path: at, Detail: se.Detail}
			}
		}
	}
	return err
}

func writeGoalUpdate(ctx context.Context, tx *sql.Tx, old, goal graph.Goal, update goalTaskUpdate, edges []graph.Edge, related, by string, now time.Time, autoSelect bool) (int, error) {
	count := len(update.changed) + len(update.added)
	for _, task := range update.added {
		if err := insertTask(ctx, tx, task, timestamp(now), autoSelect); err != nil {
			return 0, err
		}
	}
	for _, edge := range edges {
		if err := insertEdge(ctx, tx, edge); err != nil {
			return 0, err
		}
	}
	if err := checkAdditionCycles(ctx, tx, edges); err != nil {
		return 0, err
	}
	card := goalUpdateFields(old, goal)
	if card != nil {
		if _, err := tx.ExecContext(ctx, "UPDATE goals SET title=?,spec=?,summary=?,defect_of=?,design=?,related_goals=? WHERE id=?", goal.Title, goal.Spec, goal.Summary, goal.DefectOf, goal.Design, related, goal.ID); err != nil {
			return 0, fmt.Errorf("update goal: %w", err)
		}
		count++
	}
	taskChanges := make(map[string]map[string]any, len(update.changed))
	for _, task := range update.changed {
		allowed, err := encodeTaskPaths(task.Allowed)
		if err != nil {
			return 0, fmt.Errorf("encode updated allowed: %w", err)
		}
		touches, err := encodeTaskPaths(task.Touches)
		if err != nil {
			return 0, fmt.Errorf("encode updated touches: %w", err)
		}
		checks, err := encodeTaskChecks(task)
		if err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE tasks SET title=?,spec=?,brief=?,allowed=?,touches=?,checks=?,switch_on_merge=?,updated_at=? WHERE goal_id=? AND id=?", task.Title, task.Spec, task.Brief, string(allowed), string(touches), checks, task.SwitchOnMerge, timestamp(now), goal.ID, task.ID); err != nil {
			return 0, fmt.Errorf("update task %s: %w", task.ID, err)
		}
		taskChanges[task.ID] = map[string]any{"title": task.Title, "spec": task.Spec, "brief": task.Brief, "allowed": task.Allowed, "touches": task.Touches, "checks": task.Checks, "switch_on_merge": task.SwitchOnMerge}
	}
	depsAfter, err := readGoalDeps(ctx, tx, goal.ID)
	if err != nil {
		return 0, err
	}
	count += goalDependencyChanges(update.depsBefore, depsAfter, update.added, taskChanges)
	if err := recordGoalUpdate(ctx, tx, old, goal.ID, update, card, taskChanges, by, now); err != nil {
		return 0, err
	}
	return count, nil
}

func recordGoalUpdate(ctx context.Context, tx *sql.Tx, old graph.Goal, goal string, update goalTaskUpdate, card map[string]any, taskChanges map[string]map[string]any, by string, now time.Time) error {
	goalBefore := goalBeforeFields(old, card)
	for _, task := range update.tasks {
		fields := make(map[string]any)
		before := make(map[string]any)
		if card != nil {
			fields["goal"] = card
			if len(goalBefore) > 0 {
				before["goal"] = goalBefore
			}
		}
		if value, ok := taskChanges[task.ID]; ok {
			fields["task"] = value
			taskBefore := taskBeforeFields(update.stored[task.ID], value)
			if _, ok := value["deps"]; ok {
				taskBefore["deps"] = append([]string{}, update.depsBefore[task.ID]...)
			}
			if len(taskBefore) > 0 {
				before["task"] = taskBefore
			}
		}
		if len(fields) == 0 {
			continue
		}
		action := map[string]any{"by": by, "action": "update_goal", "changed": fields, "before": before}
		if err := appendAction(ctx, tx, graph.TaskRef{GoalID: goal, ID: task.ID}, action, now); err != nil {
			return err
		}
	}
	return nil
}

func goalBeforeFields(old graph.Goal, card map[string]any) map[string]any {
	before := map[string]any{}
	for field, prev := range map[string]string{"title": old.Title, "spec": old.Spec, "summary": old.Summary, "defect_of": old.DefectOf, "design": old.Design} {
		if value, ok := card[field]; ok && value != prev {
			before[field] = prev
		}
	}
	if _, ok := card["related_goals"]; ok {
		before["related_goals"] = old.RelatedGoals
	}
	return before
}

func taskBeforeFields(old graph.Task, changes map[string]any) map[string]any {
	before := make(map[string]any)
	for field, prev := range map[string]string{"title": old.Title, "spec": old.Spec, "brief": old.Brief} {
		if value, ok := changes[field].(string); ok && value != prev {
			before[field] = prev
		}
	}
	if value, ok := changes["allowed"].([]string); ok && !samePrefixes(value, old.Allowed) {
		before["allowed"] = old.Allowed
	}
	if value, ok := changes["touches"].([]string); ok && !samePrefixes(value, old.Touches) {
		before["touches"] = old.Touches
	}
	if value, ok := changes["checks"].([][]string); ok && !sameChecks(value, old.Checks) {
		before["checks"] = old.Checks
	}
	if value, ok := changes["switch_on_merge"].(bool); ok && value != old.SwitchOnMerge {
		before["switch_on_merge"] = old.SwitchOnMerge
	}
	return before
}

func goalUpdateFields(old, goal graph.Goal) map[string]any {
	if old.Title == goal.Title && old.Spec == goal.Spec && old.Summary == goal.Summary && old.DefectOf == goal.DefectOf && old.Design == goal.Design && slices.Equal(old.RelatedGoals, goal.RelatedGoals) {
		return nil
	}
	fields := map[string]any{"title": goal.Title, "spec": goal.Spec}
	if old.Summary != goal.Summary {
		fields["summary"] = goal.Summary
	}
	if old.Design != goal.Design {
		fields["design"] = goal.Design
	}
	if old.DefectOf != goal.DefectOf {
		fields["defect_of"] = goal.DefectOf
	}
	if !slices.Equal(old.RelatedGoals, goal.RelatedGoals) {
		fields["related_goals"] = goal.RelatedGoals
	}
	return fields
}

type goalTaskUpdate struct {
	tasks, changed, added []graph.Task
	stored                map[string]graph.Task
	reviewEdges           []graph.Edge
	depsBefore            map[string][]string
}

func goalUpdateTasks(ctx context.Context, tx *sql.Tx, goal string, tasks []graph.Task) (goalTaskUpdate, error) {
	var update goalTaskUpdate
	stored, err := readGoalUpdateTasks(ctx, tx, goal)
	if err != nil {
		return update, err
	}
	newTasks := false
	for i, task := range tasks {
		old, exists := stored[task.ID]
		if !exists {
			newTasks = true
			continue
		}
		if !task.BriefSet {
			task.Brief = old.Brief
		}
		if !task.AllowedSet {
			task.Allowed = old.Allowed
		}
		task.Compare = old.Compare
		task.Status = old.Status
		tasks[i] = task
	}
	if newTasks {
		var started bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM runs WHERE goal_id=? AND stage='goal_review')", goal).Scan(&started); err != nil {
			return update, err
		}
		if started {
			return update, &graph.SpecError{Rule: "review_started", Path: "$.add", Detail: "Goal review has started; register a new Goal to add Tasks"}
		}
		tasks, update.reviewEdges = extendGoalReview(tasks, stored)
	}
	update.tasks = tasks
	update.stored = stored
	update.changed, update.added, err = changedGoalTasks(tasks, stored)
	return update, err
}

func readGoalUpdateTasks(ctx context.Context, tx *sql.Tx, goal string) (map[string]graph.Task, error) {
	rows, err := tx.QueryContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=?", goal)
	if err != nil {
		return nil, fmt.Errorf("read tasks for update: %w", err)
	}
	defer rows.Close()
	stored := make(map[string]graph.Task)
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		stored[task.ID] = task
	}
	return stored, rows.Err()
}

func extendGoalReview(tasks []graph.Task, stored map[string]graph.Task) ([]graph.Task, []graph.Edge) {
	review, exists := stored["goal-review"]
	if !exists {
		return graph.WithGoalReview(tasks, nil, lang.Text(lang.Current(), "Goal 최종 검토"))
	}
	if review.Status == graph.Done {
		return tasks, nil
	}
	var others []graph.Task
	var edges []graph.Edge
	index := 0
	for i, task := range tasks {
		if task.ID == "goal-review" {
			index = i
			continue
		}
		others = append(others, task)
		if _, exists := stored[task.ID]; !exists {
			edges = append(edges, graph.Edge{GoalID: task.GoalID, FromGoal: task.GoalID, From: task.ID, To: "goal-review"})
		}
	}
	tasks[index].Touches, tasks[index].Allowed = graph.GoalReviewPaths(others)
	return tasks, edges
}

func changedGoalTasks(tasks []graph.Task, stored map[string]graph.Task) (changed, added []graph.Task, err error) {
	for i, task := range tasks {
		if err := checkUpdatedPaths(i, task); err != nil {
			return nil, nil, err
		}
		old, exists := stored[task.ID]
		if !exists {
			added = append(added, task)
			continue
		}
		if old.Title == task.Title && old.Spec == task.Spec && old.Brief == task.Brief && samePrefixes(old.Allowed, task.Allowed) && samePrefixes(old.Touches, task.Touches) && sameChecks(old.Checks, task.Checks) && old.SwitchOnMerge == task.SwitchOnMerge {
			continue
		}
		if old.Status == graph.Done {
			return nil, nil, &graph.SpecError{Rule: "done_task_changed", Path: task.ID, Detail: "done task changes are not allowed"}
		}
		changed = append(changed, task)
	}
	return changed, added, nil
}

func checkUpdatedPaths(index int, task graph.Task) error {
	for j, touch := range task.Touches {
		if len(task.Allowed) > 0 && !graph.CoversPath(task.Allowed, touch) {
			return &graph.SpecError{Rule: "touches_outside_allowed", Path: fmt.Sprintf("$.tasks[%d].touches[%d]", index, j), Detail: "touch is outside allowed paths"}
		}
	}
	return nil
}

func sameChecks(a, b [][]string) bool {
	return slices.EqualFunc(a, b, func(x, y []string) bool { return slices.Equal(x, y) })
}

func samePrefixes(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

func checkGoalUpdateGraph(ctx context.Context, tx *sql.Tx, goal string, edges []graph.Edge, update goalTaskUpdate) ([]graph.Edge, error) {
	// Validate the merged edges so a dependency failure keeps the position in the final deps list the patch paths map.
	if err := checkGoalDependencies(ctx, tx, update.tasks, edges); err != nil {
		return nil, err
	}
	return goalUpdateEdges(ctx, tx, goal, edges, update)
}

func goalUpdateEdges(ctx context.Context, tx *sql.Tx, goal string, edges []graph.Edge, update goalTaskUpdate) ([]graph.Edge, error) {
	wanted := make(map[graph.Edge]bool, len(edges))
	for _, edge := range edges {
		edge.FromGoal = edge.SourceGoal()
		wanted[edge] = true
	}
	automatic := make(map[graph.Edge]bool)
	for _, edge := range update.reviewEdges {
		edge.FromGoal = edge.SourceGoal()
		wanted[edge], automatic[edge] = true, true
	}
	rows, err := tx.QueryContext(ctx, "SELECT goal_id,from_goal,from_task,to_task FROM task_edges WHERE goal_id=?", goal)
	if err != nil {
		return nil, fmt.Errorf("read edges for update: %w", err)
	}
	defer rows.Close()
	var final []graph.Edge
	for rows.Next() {
		var edge graph.Edge
		if err := rows.Scan(&edge.GoalID, &edge.FromGoal, &edge.From, &edge.To); err != nil {
			return nil, fmt.Errorf("read edge for update: %w", err)
		}
		final = append(final, edge)
		delete(wanted, edge)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read edges for update: %w", err)
	}
	added := make(map[string]bool, len(update.added))
	for _, task := range update.added {
		added[task.ID] = true
	}
	targets := make(map[string]graph.Task, len(update.tasks))
	for _, task := range update.tasks {
		targets[task.ID] = task
	}
	var insertions []graph.Edge
	for edge := range wanted {
		if err := checkPrerequisiteTarget(targets[edge.To], added[edge.To], automatic[edge]); err != nil {
			return nil, err
		}
		insertions = append(insertions, edge)
		final = append(final, edge)
	}
	if err := graph.Validate(update.tasks, final); err != nil {
		return nil, err
	}
	return insertions, nil
}

func checkPrerequisiteTarget(task graph.Task, added, automatic bool) error {
	if added || automatic {
		return nil
	}
	if task.ID == "goal-review" || (task.Status != graph.Pending && task.Status != graph.Blocked) {
		return &graph.SpecError{Rule: "deps_changed", Path: task.ID + ".deps", Detail: fmt.Sprintf("cannot change dependencies of %s (%s)", task.ID, task.Status)}
	}
	return nil
}

func checkAdditionCycles(ctx context.Context, tx *sql.Tx, edges []graph.Edge) error {
	for _, edge := range edges {
		var cycle bool
		err := tx.QueryRowContext(ctx, `WITH RECURSIVE deps(goal,id) AS (
			VALUES(?,?) UNION
			SELECT e.from_goal,e.from_task FROM task_edges e JOIN deps d ON e.goal_id=d.goal AND e.to_task=d.id
		) SELECT EXISTS(SELECT 1 FROM deps WHERE goal=? AND id=?)`, edge.SourceGoal(), edge.From, edge.GoalID, edge.To).Scan(&cycle)
		if err != nil {
			return fmt.Errorf("check addition cycle: %w", err)
		}
		if cycle {
			return &graph.SpecError{Rule: "cycle", Path: edge.To + ".deps", Detail: edge.SourceGoal() + "/" + edge.From + " depends on " + edge.GoalID + "/" + edge.To}
		}
	}
	return nil
}
