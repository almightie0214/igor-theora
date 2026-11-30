package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/cmd/theora/console"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

var consolePageHash, consoleStyleHash, consoleHashError = console.PageHashes()

type consoleRow map[string]any

type consoleData struct {
	Project       consoleRow      `json:"project"`
	Engine        consoleRow      `json:"engine"`
	Execution     consoleRow      `json:"execution"`
	Counts        map[string]int  `json:"counts"`
	Providers     []consoleRow    `json:"providers"`
	Goals         []consoleRow    `json:"goals"`
	Finished      consoleRow      `json:"finished"`
	Tasks         []consoleRow    `json:"tasks"`
	GraphTasks    []consoleRow    `json:"graph_tasks"`
	Inbox         []consoleRow    `json:"inbox"`
	DesignUnread  map[int64]int64 `json:"design_unread"`
	DesignChoices []int64         `json:"design_choices"`
	// Sidebar Jev line; null when judge is neither configured nor used.
	Judge     consoleRow `json:"judge"`
	dismissed []string
}

func consoleSnapshotRoutes() []consoleRoute {
	return []consoleRoute{{path: "/api/snapshot", method: http.MethodGet, api: func(r *http.Request, s *store.Store, project string) (any, error, int) {
		data, err := consoleSnapshot(r.Context(), s, project)
		return consoleRouteResult(consoleSnapshotList(data), err)
	}}}
}

func consoleProviderRows() ([]consoleRow, error) {
	var agy *agySlot
	if codex.CLISlotSupported {
		agy = newAgySlot(secretsDir())
	}
	return consoleProviderRowsWithSlot(agy)
}

func consoleProviderRowsWithSlot(agy *agySlot) ([]consoleRow, error) {
	rows := make([]consoleRow, 0, len(config.Providers))
	dir := secretsDir()
	for _, p := range codex.Providers {
		rows = append(rows, consoleRow{"id": p.ID, "name": p.Name, "login": p.Login, "key": p.Key, "connected": len(accountFiles(dir, p.ID)) > 0})
	}
	names := map[string]string{"agy": "Antigravity CLI", "claudecode": "Claude Code CLI"}
	for _, provider := range config.CLIProviders {
		row := consoleRow{"id": provider, "name": names[provider], "cli": true, "command": cliBinary(provider), "connected": cliInPath(provider) == nil}
		if provider == "agy" {
			row["accounts"], row["adding"] = agy != nil, false
			if agy != nil {
				state, err := agy.snapshot()
				if err != nil {
					return nil, localizeAgyError(lang.Current(), err)
				}
				row["adding"] = state.Adding
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// The screen source supplies its last repository metadata without blocking the base on Git.
func consoleSnapshotRepo(ctx context.Context, s *store.Store, project, repo string) (consoleData, error) {
	d := consoleData{Counts: map[string]int{"blocked": 0, "running": 0, "ready": 0, "pending": 0, "done": 0}, Goals: []consoleRow{}, Tasks: []consoleRow{}, GraphTasks: []consoleRow{}, Inbox: []consoleRow{}}
	var err error
	if d.Providers, err = consoleProviderRows(); err != nil {
		return d, err
	}
	cfg, err := config.Load(projectConfigPath(project))
	if err != nil {
		return d, err
	}
	source := consoleProjectSources(project).Sources[0] // The startup source is always first.
	d.Project = consoleRow{"id": source.ID, "name": source.Name, "path": project, "branch": cfg.Project.Branch, "repo": repo}
	d.Engine = consoleEngineView(project)
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return d, err
	}
	d.Execution = consoleExecutionControl(control)
	if d.DesignUnread, err = s.DesignUnreadByChat(ctx); err != nil {
		return d, err
	}
	if d.DesignChoices, err = s.DesignChoiceChats(ctx); err != nil {
		return d, err
	}
	goals, tasks, _, err := consoleTasks(ctx, s, "")
	if err != nil {
		return d, err
	}
	consoleTaskWaits(tasks, d.Engine)
	delete(d.Engine, "touch_waits") // internal inputs; public observations belong to Task rows
	delete(d.Engine, "switch_held")
	d.Goals, d.Finished, err = consoleScreenGoals(goals)
	if err != nil {
		return d, err
	}
	consoleGoalWaitsFor(goals, tasks)
	open, closed := consoleProjectGoals(goals)
	consoleBoardRows(&d, tasks, open, closed)
	if err := consoleQuestionLinks(ctx, s, d.Tasks, true); err != nil {
		return d, err
	}
	d.GraphTasks = consoleGraphSources(d.Tasks, d.GraphTasks, tasks)
	consoleDepths(d.Tasks, d.GraphTasks)
	if err := consoleActionInbox(ctx, s, &d, closed); err != nil {
		return d, err
	}
	if d.Judge, err = judgeView(ctx, s, cfg.Judge, project, time.Now()); err != nil {
		return d, err
	}
	if err := consoleRetroInbox(&d, project, repo); err != nil {
		return d, err
	}
	consoleSystemInbox(&d)
	if err := consoleInboxHide(ctx, s, &d, project); err != nil {
		return d, err
	}
	return d, consoleExecutionUnchanged(ctx, s, control)
}

// Hash the complete finished headers before adding screen-only waits or source metadata.
func consoleScreenGoals(goals []consoleRow) ([]consoleRow, consoleRow, error) {
	open, finished := []consoleRow{}, []consoleRow{}
	done, total := 0, 0
	for _, goal := range goals {
		if goal["status"] != "done" && goal["status"] != "closed" {
			open = append(open, goal)
			continue
		}
		finished = append(finished, goal)
		done += goal["done"].(int)
		total += goal["total"].(int)
	}
	data, err := json.Marshal(finished)
	if err != nil {
		return nil, nil, err
	}
	return open, consoleRow{"goals": len(finished), "done": done, "total": total, "rev": fmt.Sprintf("%x", sha256.Sum256(data))}, nil
}

func consoleSnapshot(ctx context.Context, s *store.Store, project string) (consoleData, error) {
	cfg, err := config.Load(projectConfigPath(project))
	if err != nil {
		return consoleData{}, err
	}
	repo, err := consoleRepoURL(ctx, project, cfg.Project.Branch)
	if err != nil {
		return consoleData{}, err
	}
	return consoleSnapshotRepo(ctx, s, project, repo)
}

func consoleBoardRows(d *consoleData, tasks []consoleRow, open, closed map[string]bool) {
	for _, t := range tasks {
		if t["status"] == graph.Done {
			d.Counts["done"]++
			if open[t["goal"].(string)] {
				d.GraphTasks = append(d.GraphTasks, t)
			}
			continue
		}
		if closed[t["goal"].(string)] {
			continue
		}
		d.Tasks = append(d.Tasks, t)
		d.Counts[consoleCountStatus(t)]++
		if t["status"] == graph.Blocked && !strings.HasPrefix(t["blocked_reason"].(string), "closed: ") {
			d.Inbox = append(d.Inbox, consoleTaskNotice(t))
		}
	}
	sort.Slice(d.Tasks, func(i, j int) bool { return d.Tasks[i]["seq"].(int) < d.Tasks[j]["seq"].(int) })
}

// Filtering the full list keeps Goal and Task order; wanted rows include same-Goal sources not already present.
func consoleGraphSources(tasks, graphTasks, all []consoleRow) []consoleRow {
	present, wanted := map[string]bool{}, map[string]bool{}
	for _, row := range tasks {
		present[row["goal"].(string)+"/"+row["id"].(string)] = true
	}
	for _, row := range graphTasks {
		key := row["goal"].(string) + "/" + row["id"].(string)
		present[key], wanted[key] = true, true
	}
	for _, row := range append(append([]consoleRow{}, tasks...), graphTasks...) {
		for _, before := range row["before"].([]string) {
			if !strings.Contains(before, "/") {
				before = row["goal"].(string) + "/" + before
			}
			if !present[before] {
				wanted[before] = true
			}
		}
	}
	rows := []consoleRow{}
	for _, row := range all {
		if wanted[row["goal"].(string)+"/"+row["id"].(string)] {
			rows = append(rows, row)
		}
	}
	return rows
}

// Cycle members are fixed at zero so rows outside a damaged cycle still use that depth as a source.
func consoleDepths(tasks, graphTasks []consoleRow) {
	rows := map[string]consoleRow{}
	for _, row := range append(append([]consoleRow{}, tasks...), graphTasks...) {
		rows[row["goal"].(string)+"/"+row["id"].(string)] = row
	}
	before := map[string][]string{}
	for key, row := range rows {
		before[key] = []string{}
		for _, source := range row["before"].([]string) {
			if !strings.Contains(source, "/") {
				source = row["goal"].(string) + "/" + source
			}
			if _, exists := rows[source]; exists {
				before[key] = append(before[key], source)
			}
		}
	}
	depths := map[string]int{}
	for key := range consoleCycleRows(before) {
		depths[key] = 0
	}
	var depth func(string) int
	depth = func(key string) int {
		if value, ok := depths[key]; ok {
			return value
		}
		value := 0
		for _, source := range before[key] {
			value = max(value, depth(source)+1)
		}
		depths[key] = value
		return value
	}
	for key, row := range rows {
		row["depth"] = depth(key)
	}
}

// Overlapping cycles are one component, independent of map or traversal order.
func consoleCycleRows(before map[string][]string) map[string]bool {
	indices, low := map[string]int{}, map[string]int{}
	stacked, cyclic := map[string]bool{}, map[string]bool{}
	stack := []string{}
	next := 0
	var visit func(string)
	visit = func(key string) {
		next++
		indices[key], low[key] = next, next
		stack = append(stack, key)
		stacked[key] = true
		self := false
		for _, source := range before[key] {
			self = self || source == key
			if indices[source] == 0 {
				visit(source)
				low[key] = min(low[key], low[source])
			} else if stacked[source] {
				low[key] = min(low[key], indices[source])
			}
		}
		if low[key] != indices[key] {
			return
		}
		component := []string{}
		for {
			source := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			stacked[source] = false
			component = append(component, source)
			if source == key {
				break
			}
		}
		if len(component) > 1 || self {
			for _, source := range component {
				cyclic[source] = true
			}
		}
	}
	for key := range before {
		if indices[key] == 0 {
			visit(key)
		}
	}
	return cyclic
}

func consoleTasks(ctx context.Context, s *store.Store, goal string) ([]consoleRow, []consoleRow, []graph.Task, error) {
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	var goals []graph.Goal
	if goal == "" {
		goals, err = s.Goals(ctx)
	} else {
		var head graph.Goal
		head, err = s.Goal(ctx, goal)
		goals = []graph.Goal{head}
	}
	if err != nil {
		return nil, nil, nil, err
	}
	rows, stored, _, err := consoleTaskRows(ctx, s, goal)
	if err != nil {
		return nil, nil, nil, err
	}
	issueFailures, err := s.IssueCloseFailures(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	byGoal, tasksByGoal := map[string][]consoleRow{}, map[string][]graph.Task{}
	for _, row := range rows {
		id := row["goal"].(string)
		byGoal[id] = append(byGoal[id], row)
	}
	for _, task := range stored {
		tasksByGoal[task.GoalID] = append(tasksByGoal[task.GoalID], task)
	}
	gs := []consoleRow{}
	for _, head := range goals {
		gs = append(gs, consoleGoalRows(head, byGoal[head.ID], tasksByGoal[head.ID], issueFailures[head.ID]))
	}
	sort.Slice(gs, func(i, j int) bool { return consoleGoalLess(gs[i], gs[j]) })
	return gs, rows, stored, consoleExecutionUnchanged(ctx, s, control)
}

// Task projection is shared by full snapshots, Goal details, and the body-free Goal expansion.
func consoleTaskRows(ctx context.Context, s *store.Store, goal string) ([]consoleRow, []graph.Task, store.ExecutionControl, error) {
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return nil, nil, control, err
	}
	runs, err := s.LatestTaskRuns(ctx)
	if err != nil {
		return nil, nil, control, err
	}
	active := map[string]store.Run{}
	for _, run := range runs {
		active[run.GoalID+"/"+run.TaskID] = run
	}
	all, err := s.ConsoleTasks(ctx, goal)
	if err != nil {
		return nil, nil, control, err
	}
	relations, err := s.ConsoleEdges(ctx, goal)
	if err != nil {
		return nil, nil, control, err
	}
	before, after := map[string][]graph.Edge{}, map[string][]graph.Edge{}
	for _, edge := range relations {
		to, from := edge.GoalID+"/"+edge.To, edge.SourceGoal()+"/"+edge.From
		before[to] = append(before[to], edge)
		after[from] = append(after[from], edge)
	}
	doneTasks := map[string]bool{}
	for _, task := range all {
		doneTasks[task.GoalID+"/"+task.ID] = task.Status == graph.Done
	}
	questions, err := s.HumanQuestionsByTask(ctx)
	if err != nil {
		return nil, nil, control, err
	}
	inputs, err := s.PendingTaskInputsByTask(ctx)
	if err != nil {
		return nil, nil, control, err
	}
	// Engine observation errors must not hide readable project data.
	parent, _ := readParentState()
	pid, _ := consoleEngineProcess(parent)
	rows, stored := []consoleRow{}, []graph.Task{}
	for _, task := range all {
		t := task.Task
		if goal == "" || t.GoalID == goal {
			stored = append(stored, t)
		}
		key := t.GoalID + "/" + t.ID
		row := consoleTaskRow(t, before[key], after[key], doneTasks)
		consoleTaskQuestions(row, questions[key])
		row["pending_inputs"] = append([]store.TaskInputState{}, inputs[key]...)
		row["updated_at"] = task.UpdatedAt
		run, ok := active[key]
		consoleRunStage(row, t, run, ok)
		consoleExecutionRow(control, row, t, task.Execution, run, ok, pid > 0)
		rows = append(rows, row)
	}
	// Reduce only paths proven by the supplied edges; a scoped read does not load external ancestors.
	consoleLinks(rows)
	rows = slices.DeleteFunc(rows, func(row consoleRow) bool { return goal != "" && row["goal"] != goal })
	return rows, stored, control, consoleExecutionUnchanged(ctx, s, control)
}

func consoleRunStage(row consoleRow, t graph.Task, run store.Run, ok bool) {
	if !ok || !(t.Status == graph.Running || t.Status == graph.ReadyStatus && run.Stage == "goal_review") {
		return
	}
	row["status"], row["stage"], row["round"] = graph.Running, run.Stage, run.Round
	if mergedTreeGate(run) {
		row["stage"] = "merge"
	}
}

func consoleGoalLess(a, b consoleRow) bool {
	open := func(g consoleRow) bool {
		return g["status"] != "done" && g["status"] != "closed"
	}
	if open(a) != open(b) {
		return open(a)
	}
	if a["seq"] != b["seq"] {
		return a["seq"].(int) > b["seq"].(int)
	}
	return a["id"].(string) < b["id"].(string)
}

func consoleTaskRow(t graph.Task, beforeEdges, afterEdges []graph.Edge, done map[string]bool) consoleRow {
	deps, before, after := []string{}, []string{}, []string{}
	for _, edge := range beforeEdges {
		from := edge.From
		if edge.SourceGoal() != t.GoalID {
			from = edge.SourceGoal() + "/" + from
		}
		before = append(before, from)
		if !done[edge.SourceGoal()+"/"+edge.From] {
			deps = append(deps, from)
		}
	}
	for _, edge := range afterEdges {
		to := edge.To
		if edge.GoalID != t.GoalID {
			to = edge.GoalID + "/" + to
		}
		after = append(after, to)
	}
	return consoleRow{"goal": t.GoalID, "id": t.ID, "seq": t.Seq, "title": t.Title, "status": t.Status, "attempt": t.Attempt, "blocked_reason": t.BlockedReason, "pause_reason": t.PauseReason, "touches": t.Touches, "deps": deps, "before": before, "after": after, "merged_commit": t.MergedCommit, "stage": "", "round": 0, "compare": t.Compare != "", "goal_review": t.GoalReview}
}

func consoleTaskSpecs(ctx context.Context, s *store.Store, rows []consoleRow) error {
	refs := make([]graph.TaskRef, 0, len(rows))
	for _, row := range rows {
		refs = append(refs, graph.TaskRef{GoalID: row["goal"].(string), ID: row["id"].(string)})
	}
	specs, err := s.TaskSpecs(ctx, refs)
	if err != nil {
		return err
	}
	for _, row := range rows {
		row["spec"] = specs[row["goal"].(string)+"/"+row["id"].(string)]
	}
	return nil
}

func consoleTaskNotice(t consoleRow) consoleRow {
	return consoleRow{"kind": "blocked", "goal": t["goal"], "task": t["id"], "seq": t["seq"], "title": t["title"], "text": t["blocked_reason"], "at": t["updated_at"], "url": ""}
}

func consoleSystemInbox(d *consoleData) {
	if notice := consoleStopNotice(d.Engine); notice != nil {
		d.Inbox = append(d.Inbox, notice)
	}
	for _, key := range []string{"auth_paused", "push_failed"} {
		if value := d.Engine[key]; value != nil {
			text, _ := json.Marshal(value)
			var observation struct{ Since string }
			_ = json.Unmarshal(text, &observation)
			d.Inbox = append(d.Inbox, consoleRow{"kind": key, "goal": "", "task": "", "title": key, "text": string(text), "at": observation.Since, "url": ""})
		}
	}
}

func consoleStopNotice(row consoleRow) consoleRow {
	if row["state"] == "stopped" && row["parent_restart_required"] == true {
		return consoleRow{"kind": "engine_stopped", "key": "parent-restart-required", "title": lang.Text(lang.Current(), "엔진을 다시 켜야 합니다"), "text": ""}
	}
	at, _ := row["stopped_at"].(string)
	reason, _ := row["stop_reason"].(string)
	if row["state"] != "stopped" || at == "" {
		return nil
	}
	switch reason {
	case "exit", "port":
	default:
		return nil
	}
	code := lang.Current()
	title := lang.Text(code, "🛑 엔진이 멈췄다")
	text := fmt.Sprintf(lang.Text(code, "이유: %s\n마지막 exit code: %v\nrestarts: %v\n멈춘 시각: %s\n콘솔에서 다시 시작"), consoleRoleName(code, reason), row["last_exit"], row["restarts"], at)
	return consoleRow{"kind": "engine_stopped", "key": "engine-stopped:" + at, "goal": "", "task": "", "title": title, "text": text, "at": at, "url": ""}
}

// Read models keep engine failures separate from readable project data; commands still fail closed.
func consoleEngineView(project string) consoleRow {
	row, _, err := consoleEngineObservation(project, engine.BinaryRevision())
	if err != nil {
		return consoleRow{"error": err.Error(), "ui_revision": engine.BinaryRevision(), "ui_page": consolePageHash, "ui_style": consoleStyleHash}
	}
	return row
}

func consoleEngine(ctx context.Context, project string) (consoleRow, error) {
	return consoleEngineFromGit(ctx, project, engine.BinaryRevision(), consoleGitMetadata)
}

func consoleEngineFromGit(ctx context.Context, project, current string, metadata gitMetadata) (consoleRow, error) {
	binary, err := binaryEntry()
	if err != nil {
		return nil, err
	}
	return consoleEngineAt(ctx, project, current, binary, metadata)
}

func consoleEngineAt(ctx context.Context, project, current, binary string, metadata gitMetadata) (consoleRow, error) {
	row, parent, err := consoleEngineObservation(project, current)
	if err != nil {
		return nil, err
	}
	var source string
	_ = json.Unmarshal(row["source_project"].(json.RawMessage), &source)
	row["next_ready"] = consoleNextReady(ctx, source, current, binary, parent, metadata)
	return row, nil
}

func consoleEngineObservation(project, current string) (consoleRow, parentState, error) {
	if consoleHashError != nil {
		return nil, parentState{}, fmt.Errorf("hash console files: %w", consoleHashError)
	}
	state, err := readEngineState()
	if err != nil {
		return nil, parentState{}, err
	}
	parent, err := readParentState()
	if err != nil {
		return nil, parentState{}, err
	}
	var revision string
	_ = json.Unmarshal(state["binary_revision"], &revision)
	pid, restarting := consoleEngineProcess(parent)
	status := "stopped"
	if pid > 0 {
		status = "running"
	}
	row := consoleRow{"rebuild": nil, "state": status, "pid": pid, "restarting": restarting, "revision": revision, "ui_revision": current, "ui_page": consolePageHash, "ui_style": consoleStyleHash, "restarts": parent.Restarts, "last_exit": parent.LastExit, "stopped_at": parent.StoppedAt, "stop_reason": parent.StopReason, "auth_paused": nil, "push_failed": nil}
	if raw := state["auth_paused"]; len(raw) > 0 && string(raw) != "null" {
		row["auth_paused"] = raw
	}
	setup := []string{}
	_ = json.Unmarshal(state["setup_needed"], &setup)
	row["setup_needed"] = setup
	row["parent_restart_required"] = string(state["parent_restart_required"]) == "true"
	row["projects"] = state["projects"]
	if raw := state["preparing"]; status == "running" && len(raw) > 0 {
		row["preparing"] = raw
	}
	local, err := readRunState(project)
	if err != nil {
		return nil, parentState{}, err
	}
	if raw := local["push_failed"]; len(raw) > 0 && string(raw) != "null" {
		row["push_failed"] = raw
	}
	var waits map[string][]string
	if err := json.Unmarshal(local["touch_waits"], &waits); len(local["touch_waits"]) > 0 && err != nil {
		return nil, parentState{}, fmt.Errorf("decode touch_waits: %w", err)
	}
	row["touch_waits"] = waits
	var held []string
	if err := json.Unmarshal(local["switch_held"], &held); len(local["switch_held"]) > 0 && err != nil {
		return nil, parentState{}, fmt.Errorf("decode switch_held: %w", err)
	}
	row["switch_held"] = held
	row["source_project"] = state["source_project"]
	consoleEngineUpdate(state, row)
	return row, parent, nil
}

// A live parent owns execution even while its child is restarting.
func consoleEngineProcess(parent parentState) (pid int, restarting bool) {
	if endpoint, err := readExecutionEndpoint(); err == nil {
		return endpoint.PID, false
	}
	if parent.PID > 0 && processAlive(parent.PID) {
		return parent.PID, true
	}
	return 0, false
}

func consoleEngineUpdate(state map[string]json.RawMessage, row consoleRow) {
	var writer int
	_ = json.Unmarshal(state["writer_pid"], &writer)
	if row["state"] != "running" || row["restarting"] == true || writer != row["pid"] {
		return
	}
	if raw := state["rebuild"]; len(raw) > 0 {
		row["rebuild"] = raw
	}
}

func consoleNextReady(ctx context.Context, project, current, binary string, parent parentState, metadata gitMetadata) bool {
	if current == "" || parent.Installed == "" || current == parent.Installed {
		return false
	}
	binary, err := filepath.EvalSymlinks(binary)
	if err != nil {
		return false
	}
	installed, err := filepath.EvalSymlinks(parent.Binary)
	if err != nil || !sameProjectPath(binary, installed) {
		return false
	}
	if project == "" {
		return true
	}
	if consoleProjectPathError(project) != nil {
		return false
	}
	_, err = metadata(ctx, project, "merge-base", "--is-ancestor", current, parent.Installed)
	return err == nil
}
