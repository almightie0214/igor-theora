package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type consoleRow map[string]any

type consoleData struct {
	Project consoleRow     `json:"project"`
	Engine  consoleRow     `json:"engine"`
	Counts  map[string]int `json:"counts"`
	Goals   []consoleRow   `json:"goals"`
	Tasks   []consoleRow   `json:"tasks"`
	Inbox   []consoleRow   `json:"inbox"`
	// Release is historical data; current progress is on each Goal's landing row.
	Release consoleRow `json:"release"`
	// Judge is the sidebar Jev line; null when judge is neither configured nor used.
	Judge consoleRow `json:"judge"`
}

func consoleSnapshot(ctx context.Context, s *store.Store, project string) (consoleData, error) {
	d := consoleData{Counts: map[string]int{"blocked": 0, "running": 0, "ready": 0, "pending": 0, "done": 0}, Goals: []consoleRow{}, Tasks: []consoleRow{}, Inbox: []consoleRow{}}
	cfg, err := config.Load(filepath.Join(project, ".theora", "config", "theora.json"))
	if err != nil {
		return d, err
	}
	d.Project = consoleRow{"name": filepath.Base(project), "path": project, "branch": cfg.Project.Branch, "release_branch": cfg.Project.ReleaseBranch}
	d.Engine, err = consoleEngine(ctx, project)
	if err != nil {
		return d, err
	}
	goals, tasks, err := consoleTasks(ctx, s)
	if err != nil {
		return d, err
	}
	repo, err := consoleRepoURL(ctx, project, cfg.Project.Branch)
	if err != nil {
		return d, err
	}
	consoleLandingLinks(goals, repo)
	d.Goals = goals
	closed := map[string]bool{}
	for _, g := range goals {
		closed[g["id"].(string)] = g["closed"].(bool)
	}
	for _, t := range tasks {
		if t["status"] == graph.Done {
			d.Counts["done"]++
			continue
		}
		if closed[t["goal"].(string)] {
			continue
		}
		d.Tasks = append(d.Tasks, t)
		d.Counts[string(t["status"].(graph.Status))]++
		if t["status"] == graph.Blocked {
			d.Inbox = append(d.Inbox, consoleTaskNotice(t))
		}
	}
	notices, err := s.MaestroNotices(ctx, "")
	if err != nil {
		return d, err
	}
	if err := consoleMaestroInbox(ctx, s, &d, notices, closed); err != nil {
		return d, err
	}
	d.Release, err = consoleRelease(ctx, s)
	if err != nil {
		return d, err
	}
	if d.Judge, err = judgeView(ctx, s, cfg.Judge, project, time.Now()); err != nil {
		return d, err
	}
	consoleSystemInbox(&d)
	return d, nil
}

func consoleMaestroInbox(ctx context.Context, s *store.Store, d *consoleData, notices []store.MaestroNotice, closed map[string]bool) error {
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

func consoleTasks(ctx context.Context, s *store.Store) ([]consoleRow, []consoleRow, error) {
	goals, err := s.Goals(ctx)
	if err != nil {
		return nil, nil, err
	}
	times, err := s.TaskTimes(ctx)
	if err != nil {
		return nil, nil, err
	}
	runs, err := s.LatestTaskRuns(ctx)
	if err != nil {
		return nil, nil, err
	}
	active := map[string]store.Run{}
	for _, run := range runs {
		active[run.GoalID+"/"+run.TaskID] = run
	}
	gs, ts := []consoleRow{}, []consoleRow{}
	for _, g := range goals {
		tasks, err := s.Tasks(ctx, g.ID)
		if err != nil {
			return nil, nil, err
		}
		edges, err := s.Edges(ctx, g.ID)
		if err != nil {
			return nil, nil, err
		}
		sources, err := consoleEdgeSources(ctx, s, g.ID, edges)
		if err != nil {
			return nil, nil, err
		}
		status := graph.GoalDisplay(tasks, g.LandedCommit != "")
		landing, err := goalLanding(ctx, s, g, tasks)
		if err != nil {
			return nil, nil, err
		}
		done := 0
		for _, t := range tasks {
			if t.Status == graph.Done {
				done++
			}
			row := consoleTaskRow(t, edges, append(sources, tasks...))
			row["goal_title"], row["goal_seq"], row["closed"] = g.Title, g.Seq, status == "closed"
			row["updated_at"] = times[g.ID+"/"+t.ID]
			if run, ok := active[g.ID+"/"+t.ID]; ok && t.Status == graph.Running {
				row["stage"], row["round"] = run.Stage, run.Round
				if mergedTreeGate(run) {
					row["stage"] = "merge"
				}
			}
			ts = append(ts, row)
		}
		gs = append(gs, consoleRow{"id": g.ID, "title": g.Title, "seq": g.Seq, "summary": g.Summary, "status": status, "closed": status == "closed", "done": done, "total": len(tasks), "pr": g.PR, "issue": g.Issue, "issue_wait": goalIssueWait(g), "landed_commit": g.LandedCommit, "landing": landing})
	}
	sort.Slice(gs, func(i, j int) bool { return consoleGoalLess(gs[i], gs[j]) })
	return gs, ts, nil
}

func goalIssueWait(g graph.Goal) bool {
	return g.Issue == 0 && !strings.HasPrefix(g.ID, "theora-")
}

func consoleEdgeSources(ctx context.Context, s *store.Store, goal string, edges []graph.Edge) ([]graph.Task, error) {
	var tasks []graph.Task
	seen := map[string]bool{}
	for _, edge := range edges {
		key := edge.SourceGoal() + "/" + edge.From
		if edge.GoalID != goal || edge.SourceGoal() == goal || seen[key] {
			continue
		}
		task, err := s.Task(ctx, graph.TaskRef{GoalID: edge.SourceGoal(), ID: edge.From})
		if err != nil {
			return nil, err
		}
		seen[key] = true
		tasks = append(tasks, task)
	}
	return tasks, nil
}

func consoleGoalLess(a, b consoleRow) bool {
	open := func(g consoleRow) bool {
		return g["status"] != "done" && g["status"] != "closed" && g["status"] != "landed"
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
	for _, key := range []string{"auth_paused", "push_failed"} {
		if value := d.Engine[key]; value != nil {
			text, _ := json.Marshal(value)
			var observation struct{ Since string }
			_ = json.Unmarshal(text, &observation)
			d.Inbox = append(d.Inbox, consoleRow{"kind": key, "goal": "", "task": "", "title": key, "text": string(text), "at": observation.Since, "url": ""})
		}
	}
}

func consoleEngine(ctx context.Context, project string) (consoleRow, error) {
	state, err := readRunState(project)
	if err != nil {
		return nil, err
	}
	var parent struct {
		PID, Restarts int
		LastExit      int `json:"last_exit"`
	}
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
	row := consoleRow{"state": status, "pid": pid, "restarting": restarting, "revision": revision, "ui_revision": engine.BinaryRevision(), "next_ready": false, "restarts": parent.Restarts, "last_exit": parent.LastExit, "auth_paused": nil, "push_failed": nil}
	for _, key := range []string{"auth_paused", "push_failed"} {
		if raw := state[key]; len(raw) > 0 && string(raw) != "null" {
			row[key] = raw
		}
	}
	if status == "running" && revision != "" && revision != engine.BinaryRevision() {
		row["next_ready"] = consoleNextReady(ctx, project, revision)
	}
	return row, nil
}

func consoleNextReady(ctx context.Context, project, revision string) bool {
	return consoleNextReadyFrom(ctx, project, engine.BinaryRevision(), revision)
}

func consoleNextReadyFrom(ctx context.Context, project, current, revision string) bool {
	if current == "" || revision == "" || current == revision {
		return false
	}
	if _, err := nextChildBinary(project, nil); err != nil {
		return false
	}
	return exec.CommandContext(ctx, "git", "-C", project, "merge-base", "--is-ancestor", current, revision).Run() == nil
}

func consoleRelease(ctx context.Context, s *store.Store) (consoleRow, error) {
	run, err := s.LatestReleaseRun(ctx)
	if errors.Is(err, store.ErrRunNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	view, steps, err := releaseRunView(ctx, s, run)
	if err != nil {
		return nil, err
	}
	text := releaseOutcome(run, view)
	state, detail := text, ""
	switch {
	case run.Status == "interrupted":
		state, detail = "interrupted", ""
	case run.Failure != "":
		state, detail = "failed", string(run.Failure)
	case view.MergedCommit != "":
		state, detail = "merged", strings.TrimPrefix(text, "merged ")
	case view.FixGoal != "":
		state, detail = "fix_goal", view.FixGoal
	}
	fixStatus, err := releaseFixStatus(ctx, s, view.FixGoal)
	if err != nil {
		return nil, err
	}
	at := run.FinishedAt
	if run.Status == "running" {
		at = run.StartedAt
	}
	var finished any
	if run.Status != "running" {
		finished = run.FinishedAt
	}
	number := ""
	if view.PR > 0 {
		number = fmt.Sprintf("#%d", view.PR)
	}
	return consoleRow{
		"run": run.ID, "pr": view.PR, "url": view.URL, "state": state, "detail": detail, "at": at,
		"text":  fmt.Sprintf("PR %s %s  %s", number, view.URL, releaseLabel(run, view, steps)),
		"steps": steps, "step": releaseCurrentStep(steps),
		"started_at": run.StartedAt, "finished_at": finished,
		"goal": run.GoalID, "task": run.TaskID, "fix_status": fixStatus,
	}, nil
}

func releaseFixStatus(ctx context.Context, s *store.Store, goal string) (string, error) {
	if goal == "" {
		return "", nil
	}
	tasks, err := s.Tasks(ctx, goal)
	if err != nil {
		return "", err
	}
	return graph.GoalStatus(tasks), nil
}

func projectBranches(project string) (string, string, error) {
	cfg, err := config.Load(filepath.Join(project, ".theora", "config", "theora.json"))
	if err != nil {
		return "", "", err
	}
	return cfg.Project.Branch, cfg.Project.ReleaseBranch, nil
}
