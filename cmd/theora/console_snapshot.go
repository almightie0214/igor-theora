package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

var consolePageHash, consoleStyleHash, consoleHashError = func() (string, string, error) {
	var page []byte
	var style string
	err := fs.WalkDir(consoleFiles, "console", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := consoleFiles.ReadFile(path)
		if err != nil {
			return err
		}
		if path == "console/console.css" {
			style = fmt.Sprintf("%x", sha256.Sum256(data))
		} else {
			page = append(append(page, path...), data...)
		}
		return nil
	})
	return fmt.Sprintf("%x", sha256.Sum256(page)), style, err
}()

type consoleRow map[string]any

type consoleData struct {
	Project    consoleRow     `json:"project"`
	Engine     consoleRow     `json:"engine"`
	Control    consoleRow     `json:"control"`
	Execution  consoleRow     `json:"execution"`
	Counts     map[string]int `json:"counts"`
	Providers  []consoleRow   `json:"providers"`
	Goals      []consoleRow   `json:"goals"`
	Tasks      []consoleRow   `json:"tasks"`
	GraphTasks []consoleRow   `json:"graph_tasks"`
	Inbox      []consoleRow   `json:"inbox"`
	// Judge is the sidebar Jev line; null when judge is neither configured nor used.
	Judge consoleRow `json:"judge"`
	// dismissed holds hidden inbox keys; not part of the JSON.
	dismissed []string
	allTasks  []consoleRow // Full rows for SSE, before board filtering.
}

func consoleSnapshot(ctx context.Context, s *store.Store, project string) (consoleData, error) {
	d := consoleData{Counts: map[string]int{"blocked": 0, "running": 0, "ready": 0, "pending": 0, "done": 0}, Goals: []consoleRow{}, Tasks: []consoleRow{}, GraphTasks: []consoleRow{}, Inbox: []consoleRow{}}
	// connected hides a provider with no saved account from group lists; the add dialog still offers it.
	dir := filepath.Join(project, ".theora", "config")
	for _, p := range codex.Providers {
		d.Providers = append(d.Providers, consoleRow{"id": p.ID, "name": p.Name, "login": p.Login, "key": p.Key, "connected": len(readAccountOrder(dir, p.ID, nil)) > 0})
	}
	cfg, err := config.Load(filepath.Join(project, ".theora", "config", "theora.json"))
	if err != nil {
		return d, err
	}
	source := consoleProjectSources(project).Sources[0] // The startup source is always first.
	d.Project = consoleRow{"id": source.ID, "name": filepath.Base(project), "path": project, "branch": cfg.Project.Branch}
	d.Engine, err = consoleEngine(ctx, project)
	if err != nil {
		return d, err
	}
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return d, err
	}
	d.Execution = consoleExecutionControl(control)
	goals, tasks, stored, err := consoleTasks(ctx, s)
	if err != nil {
		return d, err
	}
	d.allTasks = tasks
	repo, err := consoleRepoURL(ctx, project, cfg.Project.Branch)
	if err != nil {
		return d, err
	}
	consoleIssueLinks(goals, repo)
	consoleTaskWaits(tasks, d.Engine)
	delete(d.Engine, "touch_waits") // internal input; the public observation is tasks[].waits
	consoleGoalWaitsFor(goals, tasks)
	d.Goals = goals
	closed, open := map[string]bool{}, map[string]bool{}
	for _, g := range goals {
		id := g["id"].(string)
		closed[id] = g["closed"].(bool)
		open[id] = g["status"] != "done" && g["status"] != "closed"
	}
	consoleBoardRows(&d, tasks, open, closed)
	d.Control, err = consoleRunControl(ctx, s, tasks, stored, goals)
	if err != nil {
		return d, err
	}
	d.GraphTasks = consoleGraphSources(d.Tasks, d.GraphTasks, tasks)
	consoleDepths(d.Tasks, d.GraphTasks)
	if err := consoleActionInbox(ctx, s, &d, stored, closed); err != nil {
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
		if t["status"] == graph.Blocked {
			d.Inbox = append(d.Inbox, consoleTaskNotice(t))
		}
	}
	sort.Slice(d.Tasks, func(i, j int) bool { return d.Tasks[i]["seq"].(int) < d.Tasks[j]["seq"].(int) })
}

func consoleRunControl(ctx context.Context, s *store.Store, rows []consoleRow, tasks []graph.Task, goals []consoleRow) (consoleRow, error) {
	ctl, err := s.RunControl(ctx)
	if err != nil {
		return nil, err
	}
	row := consoleRow{"mode": ctl.Mode, "target": ctl.Target, "boundary": 0, "scope": []string{}}
	if ctl.Mode != store.ControlUntil {
		return row, nil
	}
	stopped := make(map[string]bool)
	for _, g := range goals {
		stopped[g["id"].(string)] = g["stopped"].(bool)
	}
	var edges []graph.Edge
	for _, r := range rows {
		task := graph.Task{GoalID: r["goal"].(string), ID: r["id"].(string)}
		for _, before := range r["before"].([]string) {
			fromGoal, from := task.GoalID, before
			if parts := strings.SplitN(before, "/", 2); len(parts) == 2 {
				fromGoal, from = parts[0], parts[1]
			}
			edges = append(edges, graph.Edge{GoalID: task.GoalID, FromGoal: fromGoal, From: from, To: task.ID})
		}
	}
	boundary := 0
	for _, task := range tasks {
		if task.GoalID+"/"+task.ID == ctl.Target || task.GoalID == ctl.Target {
			if task.Seq > boundary {
				boundary = task.Seq
			}
		}
	}
	row["boundary"] = boundary
	if boundary > 0 {
		for _, ref := range graph.LiveScope(graph.UpTo(tasks, edges, boundary), tasks, stopped) {
			row["scope"] = append(row["scope"].([]string), ref.GoalID+"/"+ref.ID)
		}
	}
	return row, nil
}

// consoleGraphSources selects direct sources, including same-Goal search context.
// Filtering the full list retains the same Goal and Task order as tasks.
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

// consoleDepths memoizes depths after fixing every cycle member at zero.
// Rows outside a damaged cycle still use its depth as a source.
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

// consoleCycleRows uses strongly connected components so overlapping cycles
// are classified together, independently of map or dependency traversal order.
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

func consoleMaestroInbox(ctx context.Context, s *store.Store, d *consoleData, notices []store.MaestroNotice, closed map[string]bool) error {
	if err := consoleInboxHandover(ctx, s, d); err != nil {
		return err
	}
	for _, n := range notices {
		if err := consoleMaestroNotice(ctx, s, d, n, closed); err != nil {
			return err
		}
	}
	return nil
}

func consoleMaestroNotice(ctx context.Context, s *store.Store, d *consoleData, n store.MaestroNotice, closed map[string]bool) error {
	if closed[n.Task.GoalID] || n.Action != "escalate" && n.Action != "answer" && !n.Limit {
		return nil
	}
	task, err := s.Task(ctx, n.Task)
	if err != nil {
		return err
	}
	if n.Action == "answer" && task.Status != graph.Done {
		d.Inbox = append(d.Inbox, consoleDecisionRow(n, task))
	}
	if n.Action == "answer" && !n.Limit {
		return nil
	}
	handed, err := engine.TaskHandedOver(ctx, s, task)
	if err != nil || !handed {
		return err
	}
	d.Inbox = append(d.Inbox, consoleMaestroRow(n, task))
	return nil
}

func consoleDecisionRow(n store.MaestroNotice, task graph.Task) consoleRow {
	return consoleRow{"kind": "decision", "goal": n.Task.GoalID, "task": n.Task.ID, "seq": task.Seq, "task_title": task.Title, "title": "🧭 Maestro 결정", "text": strings.SplitN(n.Text, "\n", 2)[0], "at": n.At, "url": "", "run": n.RunID}
}

func consoleMaestroRow(n store.MaestroNotice, task graph.Task) consoleRow {
	text := ""
	if n.Action == "escalate" {
		text = n.Text
	}
	if n.Limit {
		text += " limit reached"
	}
	return consoleRow{"kind": "maestro", "goal": n.Task.GoalID, "task": n.Task.ID, "seq": task.Seq, "task_title": task.Title, "title": "Maestro", "text": strings.TrimSpace(text), "at": n.At, "url": "", "run": n.RunID, "limit_seq": n.LimitSeq}
}

func consoleTasks(ctx context.Context, s *store.Store) ([]consoleRow, []consoleRow, []graph.Task, error) {
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	goals, err := s.Goals(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	times, err := s.TaskTimes(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	runs, err := s.LatestTaskRuns(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	active := map[string]store.Run{}
	for _, run := range runs {
		active[run.GoalID+"/"+run.TaskID] = run
	}
	all, err := s.ConsoleTasks(ctx, control.Contract == 1)
	if err != nil {
		return nil, nil, nil, err
	}
	relations, err := s.ConsoleEdges(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	notes, err := s.IssueCloseNotes(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	var stored []graph.Task
	byGoal := map[string][]graph.Task{}
	states := map[string]store.TaskExecution{}
	for _, task := range all {
		stored = append(stored, task.Task)
		byGoal[task.GoalID] = append(byGoal[task.GoalID], task.Task)
		states[task.GoalID+"/"+task.ID] = task.Execution
	}
	gs, ts := []consoleRow{}, []consoleRow{}
	for _, g := range goals {
		tasks := byGoal[g.ID]
		status := graph.GoalStatus(tasks)
		issueFailure := goalIssueCloseFailure(g, tasks, notes)
		done := 0
		for _, t := range tasks {
			if t.Status == graph.Done {
				done++
			}
			row := consoleTaskRow(t, relations, stored)
			row["goal_title"], row["goal_seq"], row["closed"] = g.Title, g.Seq, status == "closed"
			row["goal_stopped"] = g.Stopped
			row["updated_at"] = times[g.ID+"/"+t.ID]
			run, ok := active[g.ID+"/"+t.ID]
			consoleRunStage(row, t, run, ok)
			consoleExecutionRow(control, row, t, states[g.ID+"/"+t.ID], run, ok)
			ts = append(ts, row)
		}
		gs = append(gs, consoleRow{"id": g.ID, "title": g.Title, "seq": g.Seq, "summary": g.Summary, "status": status, "closed": status == "closed", "stopped": g.Stopped, "done": done, "total": len(tasks), "issue": g.Issue, "issue_wait": goalIssueWait(g), "issue_close_failed": issueFailure})
	}
	consoleLinks(ts)
	sort.Slice(gs, func(i, j int) bool { return consoleGoalLess(gs[i], gs[j]) })
	return gs, ts, stored, consoleExecutionUnchanged(ctx, s, control)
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

func goalIssueWait(graph.Goal) bool { return false }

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

func consoleTaskRow(t graph.Task, edges []graph.Edge, tasks []graph.Task) consoleRow {
	deps, before, after := []string{}, []string{}, []string{}
	done := map[string]bool{}
	for _, task := range tasks {
		done[task.GoalID+"/"+task.ID] = task.Status == graph.Done
	}
	for _, edge := range edges {
		from, to := edge.From, edge.To
		if edge.SourceGoal() != t.GoalID {
			from = edge.SourceGoal() + "/" + from
		}
		if edge.GoalID != t.GoalID {
			to = edge.GoalID + "/" + to
		}
		if edge.GoalID == t.GoalID && edge.To == t.ID {
			before = append(before, from)
			if !done[edge.SourceGoal()+"/"+edge.From] {
				deps = append(deps, from)
			}
		}
		if edge.SourceGoal() == t.GoalID && edge.From == t.ID {
			after = append(after, to)
		}
	}
	return consoleRow{"goal": t.GoalID, "id": t.ID, "seq": t.Seq, "title": t.Title, "spec": t.Spec, "status": t.Status, "attempt": t.Attempt, "blocked_reason": t.BlockedReason, "touches": t.Touches, "deps": deps, "before": before, "after": after, "merged_commit": t.MergedCommit, "stage": "", "round": 0}
}

func consoleTaskNotice(t consoleRow) consoleRow {
	kind, text := "blocked", t["blocked_reason"].(string)
	if strings.HasPrefix(text, "needs_input: ") {
		kind, text = "needs_input", strings.TrimPrefix(text, "needs_input: ")
	}
	return consoleRow{"kind": kind, "goal": t["goal"], "task": t["id"], "seq": t["seq"], "title": t["title"], "text": text, "at": t["updated_at"], "url": ""}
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
	at, _ := row["stopped_at"].(string)
	reason, _ := row["stop_reason"].(string)
	if row["state"] != "stopped" || at == "" {
		return nil
	}
	switch reason {
	case "exit", "maestro", "port":
	default:
		return nil
	}
	title := "🛑 엔진이 멈췄다"
	text := fmt.Sprintf("이유: %s\n마지막 exit code: %v\nrestarts: %v\n멈춘 시각: %s\n콘솔에서 다시 시작", reason, row["last_exit"], row["restarts"], at)
	return consoleRow{"kind": "engine_stopped", "key": "engine-stopped:" + at, "goal": "", "task": "", "title": title, "text": text, "at": at, "url": ""}
}

func consoleEngine(ctx context.Context, project string) (consoleRow, error) {
	if consoleHashError != nil {
		return nil, fmt.Errorf("hash console files: %w", consoleHashError)
	}
	state, err := readRunState(project)
	if err != nil {
		return nil, err
	}
	var parent parentState
	_ = json.Unmarshal(state["parent"], &parent)
	var revision string
	_ = json.Unmarshal(state["binary_revision"], &revision)
	pid := 0
	_, _ = fmt.Sscanf(uiRunState(project), "running %d", &pid)
	status, restarting := "stopped", false
	if pid > 0 || parent.PID > 0 && processAlive(parent.PID) {
		status = "running"
		if pid == 0 {
			pid, restarting = parent.PID, true
		}
	}
	row := consoleRow{"rebuild": nil, "state": status, "pid": pid, "restarting": restarting, "revision": revision, "ui_revision": engine.BinaryRevision(), "ui_page": consolePageHash, "ui_style": consoleStyleHash, "next_ready": false, "restarts": parent.Restarts, "last_exit": parent.LastExit, "stopped_at": parent.StoppedAt, "stop_reason": parent.StopReason, "auth_paused": nil, "push_failed": nil}
	for _, key := range []string{"auth_paused", "push_failed"} {
		if raw := state[key]; len(raw) > 0 && string(raw) != "null" {
			row[key] = raw
		}
	}
	var waits map[string][]string
	if err := json.Unmarshal(state["touch_waits"], &waits); len(state["touch_waits"]) > 0 && err != nil {
		return nil, fmt.Errorf("decode touch_waits: %w", err)
	}
	row["touch_waits"] = waits
	consoleEngineUpdate(ctx, project, state, row)
	return row, nil
}

func consoleEngineUpdate(ctx context.Context, project string, state map[string]json.RawMessage, row consoleRow) {
	var writer int
	_ = json.Unmarshal(state["writer_pid"], &writer)
	if row["state"] != "running" || row["restarting"] == true || writer != row["pid"] {
		return
	}
	if raw := state["rebuild"]; len(raw) > 0 {
		row["rebuild"] = raw
	}
	revision, _ := row["revision"].(string)
	row["next_ready"] = consoleNextReady(ctx, project, revision)
}

func consoleNextReady(ctx context.Context, project, revision string) bool {
	return consoleNextReadyFrom(ctx, project, engine.BinaryRevision(), revision)
}

func consoleNextReadyFrom(ctx context.Context, project, current, revision string) bool {
	if current == "" || revision == "" || current == revision {
		return false
	}
	next, err := nextChildBinary(project, nil)
	if err != nil {
		return false
	}
	head, ok := engine.BinaryRevisionOf(next)
	if !ok || head != revision {
		return false
	}
	return exec.CommandContext(ctx, "git", "-C", project, "merge-base", "--is-ancestor", current, revision).Run() == nil
}
