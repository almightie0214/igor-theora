package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func statusOutput(ctx context.Context, s *store.Store, args []string, out io.Writer, project ...string) error {
	return statusOutputAll(ctx, s, args, false, out, project...)
}

func statusOutputAll(ctx context.Context, s *store.Store, args []string, all bool, out io.Writer, project ...string) error {
	numbers := goalNumbers(project...)
	if len(args) > 0 {
		id, err := resolveGoalArg(ctx, s, numbers, args[0])
		if err != nil {
			return err
		}
		args = []string{id}
	}
	if err := statusExecution(ctx, s, args, out); err != nil {
		return err
	}
	if len(project) > 0 {
		if _, err := fmt.Fprintln(out, engineLine(ctx, project[0])); err != nil {
			return err
		}
		lines, err := stateLines(ctx, project[0])
		if err != nil {
			return err
		}
		if _, err := io.WriteString(out, lines); err != nil {
			return err
		}
	}
	return statusTable(ctx, s, numbers, args, all, out)
}

func statusTable(ctx context.Context, s *store.Store, numbers goalNumberSet, args []string, all bool, out io.Writer) error {
	goals, err := s.Goals(ctx)
	if err != nil {
		return err
	}
	data, err := readStatusTasks(ctx, s)
	if err != nil {
		return err
	}
	table := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	found := len(args) == 0
	shown, done, closed := 0, 0, 0
	for _, goal := range goals {
		if len(args) > 0 && goal.ID != args[0] {
			continue
		}
		found = true
		tasks := data.goals[goal.ID]
		status := graph.GoalStatus(tasks)
		if !all && len(args) == 0 {
			switch status {
			case "done":
				done++
				continue
			case "closed":
				closed++
				continue
			}
		}
		if shown == 0 {
			fmt.Fprintln(table, "NO\tTITLE\tSTATUS\tATTEMPT\tSTAGE\tBLOCKED_REASON\tMERGED_COMMIT")
		}
		shown++
		if err := statusGoalRows(data, numbers, goal, tasks, status, table); err != nil {
			return err
		}
	}
	if !found {
		return fmt.Errorf("goal %q not found", args[0])
	}
	return statusTableEnd(table, out, shown, done, closed)
}

func statusTableEnd(table *tabwriter.Writer, out io.Writer, shown, done, closed int) error {
	if err := table.Flush(); err != nil {
		return err
	}
	if shown == 0 {
		if _, err := fmt.Fprintln(out, lang.Text(lang.Current(), "진행 중인 Goal 없음")); err != nil {
			return err
		}
	}
	return hiddenGoals(out, done, closed)
}

func statusGoalRows(data statusTasks, numbers goalNumberSet, goal graph.Goal, tasks []graph.Task, status string, out io.Writer) error {
	if _, err := fmt.Fprintf(out, "%s\t%s\t%s\t-\t-\t-\t-\n", numbers.Label(goal.Seq), titleCell(goal.Title), status); err != nil {
		return err
	}
	for _, task := range tasks {
		if err := taskRow(data, task, out); err != nil {
			return err
		}
	}
	return nil
}

func hiddenGoals(out io.Writer, done, closed int) error {
	var counts []string
	if done > 0 {
		counts = append(counts, fmt.Sprintf("done %d", done))
	}
	if closed > 0 {
		counts = append(counts, fmt.Sprintf("closed %d", closed))
	}
	if len(counts) == 0 {
		return nil
	}
	_, err := fmt.Fprintf(out, lang.Text(lang.Current(), "숨긴 Goal: %s (--all)\n"), strings.Join(counts, " · "))
	return err
}

func usageOutput(ctx context.Context, s *store.Store, args []string, out io.Writer, project string) error {
	goal := ""
	if len(args) > 0 {
		if store.ReservedGoal(args[0]) {
			goal = args[0]
		} else {
			id, err := resolveGoalArg(ctx, s, goalNumbers(project), args[0])
			if err != nil {
				return err
			}
			goal = id
		}
	}
	report, err := readUsage(ctx, s, project, goal)
	if err != nil {
		return err
	}
	// The Jev column and table appear only once judge is configured or used.
	table := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintf(table, "ID\tRUNS\tFAILED\tINPUT\tCACHED\tOUTPUT%s\n", map[bool]string{true: "\tJEV(EST)"}[report.View != nil])
	total := store.UsageRow{ID: "TOTAL"}
	for _, row := range report.Rows {
		fmt.Fprintf(table, "%s\t%d\t%d\t%d\t%d\t%d%s\n", usageRowLabel(goal, row.ID), row.Runs, row.Failed, row.Input, row.Cached, row.Output, usageCell(report, report.Cost[row.ID]))
		total.Runs += row.Runs
		total.Failed += row.Failed
		total.Input += row.Input
		total.Cached += row.Cached
		total.Output += row.Output
	}
	fmt.Fprintf(table, "%s\t%d\t%d\t%d\t%d\t%d%s\n", total.ID, total.Runs, total.Failed, total.Input, total.Cached, total.Output, usageCell(report, report.Total))
	if err := table.Flush(); err != nil || report.View == nil {
		return err
	}
	return judgeUsageOutput(out, report.View)
}

func usageCell(report usageReport, cost string) string {
	if report.View == nil {
		return ""
	}
	return "\t" + cost
}

type statusTasks struct {
	goals      map[string][]graph.Task
	tasks      map[string]store.ConsoleTask
	edges      map[string][]graph.Edge
	runs       map[string][]store.Run
	stopped    map[string]string
	control    store.ExecutionControl
	engineLive bool
}

func readStatusTasks(ctx context.Context, s *store.Store) (statusTasks, error) {
	data := statusTasks{goals: map[string][]graph.Task{}, tasks: map[string]store.ConsoleTask{}, edges: map[string][]graph.Edge{}, runs: map[string][]store.Run{}}
	tasks, err := s.ConsoleTasks(ctx, "")
	if err != nil {
		return data, err
	}
	edges, err := s.GraphEdges(ctx)
	if err != nil {
		return data, err
	}
	runs, err := s.RunningRuns(ctx)
	if err != nil {
		return data, err
	}
	data.control, err = s.ExecutionControl(ctx)
	if err != nil {
		return data, err
	}
	data.stopped, err = stoppedGoalReviews(ctx, s, tasks)
	if err != nil {
		return data, err
	}
	parent, _ := readParentState()
	pid, _ := consoleEngineProcess(parent)
	data.engineLive = pid > 0
	for _, task := range tasks {
		data.goals[task.GoalID] = append(data.goals[task.GoalID], task.Task)
		data.tasks[task.GoalID+"/"+task.ID] = task
	}
	for _, edge := range edges {
		key := edge.GoalID + "/" + edge.To
		data.edges[key] = append(data.edges[key], edge)
	}
	for _, run := range runs {
		key := run.GoalID + "/" + run.TaskID
		data.runs[key] = append(data.runs[key], run)
	}
	return data, nil
}

func stoppedGoalReviews(ctx context.Context, s *store.Store, tasks []store.ConsoleTask) (map[string]string, error) {
	notices, err := s.FailureChoiceNotices(ctx)
	if err != nil {
		return nil, err
	}
	byTask := make(map[string]map[int64]store.FailureChoiceNotice)
	for _, n := range notices {
		if n.Choice != "goal_review_stopped" {
			continue
		}
		key := n.GoalID + "/" + n.TaskID
		if byTask[key] == nil {
			byTask[key] = make(map[int64]store.FailureChoiceNotice)
		}
		byTask[key][n.SourceRun] = n
	}
	reasons := make(map[string]string)
	for _, task := range tasks {
		key := task.GoalID + "/" + task.ID
		if !task.GoalReview || task.Status == graph.Done || len(byTask[key]) == 0 {
			continue
		}
		last, err := s.LastRun(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, "goal_review")
		if errors.Is(err, store.ErrRunNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if n, ok := byTask[key][last.ID]; ok && last.Status != "running" {
			reasons[key] = fmt.Sprintf("goal_review stopped: %s run %d", n.Failure, n.SourceRun)
		}
	}
	return reasons, nil
}

func taskRow(data statusTasks, task graph.Task, out io.Writer) error {
	key := task.GoalID + "/" + task.ID
	runs := data.runs[key]
	stage := "-"
	if len(runs) > 0 {
		stage = runs[len(runs)-1].Stage
	}
	reason := task.BlockedReason
	if task.Status == graph.Pending {
		reason = taskWaits(data, task)
	} else if reason == "" {
		reason = data.stopped[key]
	}
	label := taskExecutionLabel(data.control, task, data.tasks[key].Execution, runs, data.engineLive)
	_, err := fmt.Fprintf(out, "T-%d\t%s\t%s\t%d\t%s\t%s\t%s\n", task.Seq, titleCell(task.Title), label, task.Attempt, stage, reasonCell(reason), commitCell(task.MergedCommit))
	return err
}

func titleCell(value string) string {
	value = strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(strings.TrimSpace(value))
	if value == "" {
		return "-"
	}
	runes := []rune(value)
	if len(runes) > 40 {
		return string(runes[:39]) + "…"
	}
	return value
}

func taskWaits(data statusTasks, task graph.Task) string {
	var waiting []string
	for _, edge := range data.edges[task.GoalID+"/"+task.ID] {
		if data.tasks[edge.SourceGoal()+"/"+edge.From].Status != graph.Done {
			name := edge.From
			if edge.SourceGoal() != task.GoalID {
				name = edge.SourceGoal() + "/" + name
			}
			waiting = append(waiting, name)
		}
	}
	if len(waiting) == 0 {
		return ""
	}
	return "waits " + strings.Join(waiting, ", ")
}

func reasonCell(value string) string {
	if value == "" {
		return "-"
	}
	value = strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(value)
	runes := []rune(value)
	if len(runes) > 80 {
		return string(runes[:79]) + "…"
	}
	return value
}

func commitCell(value string) string {
	if value == "" {
		return "-"
	}
	if len(value) > 12 {
		return value[:12]
	}
	return value
}

func runLabel(run store.Run) string {
	label := fmt.Sprintf("%s/%s/a%d/%s", run.GoalID, run.TaskID, run.Attempt, run.Stage)
	if store.ReservedGoal(run.GoalID) {
		label = run.Stage
	}
	if run.Round > 0 {
		label += fmt.Sprintf("-r%d", run.Round)
	}
	return label
}

type logEntry struct {
	run store.Run
	store.Event
}

func logOutput(ctx context.Context, s *store.Store, a arguments, out io.Writer) (int, error) {
	ref, err := resolveTaskArg(ctx, s, goalNumbers(a.project), a.values[0])
	if err != nil {
		return 2, err
	}
	if _, err := s.Task(ctx, ref); err != nil {
		return 1, err
	}
	var attempt *int
	if a.attempt != 0 {
		attempt = &a.attempt
	}
	runs, err := s.Runs(ctx, ref, attempt)
	if err != nil {
		return 1, err
	}
	var entries []logEntry
	for _, run := range runs {
		if a.run != 0 && run.ID != a.run {
			continue
		}
		events, err := s.Events(ctx, run.ID)
		if err == nil && !a.raw {
			events, err = engine.RunRequestEvents(events)
		}
		if err != nil {
			return 1, err
		}
		if len(events) == 0 {
			events = []store.Event{{At: run.StartedAt}}
		}
		for _, event := range events {
			entries = append(entries, logEntry{run: run, Event: event})
		}
	}
	if a.run != 0 && len(entries) == 0 {
		return 1, fmt.Errorf("run %d not found for selected task and attempt", a.run)
	}
	err = writeLog(entries, a.raw, out)
	return resultCode(err), err
}

func writeLog(entries []logEntry, raw bool, out io.Writer) error {
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].At.Equal(entries[j].At) {
			return entries[i].Seq < entries[j].Seq
		}
		return entries[i].At.Before(entries[j].At)
	})
	var lastRun int64
	requests := make(map[int64][]json.RawMessage)
	ends := make(map[int64]bool)
	var modelLines map[int64]string
	if !raw {
		modelLines = runModelLines(entries)
	}
	for _, event := range entries {
		if event.run.ID != lastRun {
			if _, err := fmt.Fprintf(out, "run %d %s [%s]\n", event.run.ID, runLabel(event.run), event.run.Status); err != nil {
				return err
			}
			lastRun = event.run.ID
		}
		if !raw && !ends[event.run.ID] {
			if err := writeRunMeta(out, event.run, modelLines[event.run.ID]); err != nil {
				return err
			}
			ends[event.run.ID] = true
		}
		if event.Seq == 0 {
			continue
		}
		line := event.Payload
		if !raw {
			if event.Kind == "model_request" {
				line = compactRequest(line, event.run.ID, requests)
			}
			line = responseTargetPrefix(event.Event) + line
			line = fmt.Sprintf("%s %s %s", event.At.UTC().Format(time.RFC3339), event.Kind, line)
		}
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}
	return nil
}

func writeRunMeta(out io.Writer, run store.Run, modelLine string) error {
	if err := writeAttemptEnd(out, run); err != nil {
		return err
	}
	if modelLine == "" {
		return nil
	}
	_, err := fmt.Fprintln(out, modelLine)
	return err
}

func writeAttemptEnd(out io.Writer, run store.Run) error {
	var value struct {
		End *struct {
			Loop     string          `json:"loop"`
			Evidence json.RawMessage `json:"evidence"`
		} `json:"attempt_end"`
	}
	if json.Unmarshal([]byte(run.Result), &value) != nil || value.End == nil || value.End.Loop == "" {
		return nil
	}
	_, err := fmt.Fprintf(out, "attempt_end loop=%s evidence=%s\n", value.End.Loop, value.End.Evidence)
	return err
}

type runModelSummary struct {
	planned     string
	skipPlanned string
	skipped     []codex.Skipped
	responded   []string
}

func runModelLines(entries []logEntry) map[int64]string {
	byRun := make(map[int64]*runModelSummary)
	for _, entry := range entries {
		if entry.Seq == 0 {
			continue
		}
		summary := byRun[entry.run.ID]
		if summary == nil {
			summary = &runModelSummary{}
			byRun[entry.run.ID] = summary
		}
		summary.observe(entry.Event)
	}
	lines := make(map[int64]string, len(byRun))
	for id, summary := range byRun {
		if line := summary.line(); line != "" {
			lines[id] = line
		}
	}
	return lines
}

func (s *runModelSummary) observe(event store.Event) {
	switch event.Kind {
	case "note":
		s.observeNote(event.Payload)
	case "model_response":
		s.observeResponse(event.Payload)
	}
}

func (s *runModelSummary) observeNote(payload string) {
	var note struct {
		ModelStart *codex.Target `json:"model_start"`
		Planned    *struct {
			Provider string `json:"provider"`
			Model    string `json:"model"`
		} `json:"planned"`
		Skipped []codex.Skipped `json:"provider_skipped"`
	}
	if json.Unmarshal([]byte(payload), &note) != nil {
		return
	}
	if note.ModelStart != nil && note.ModelStart.Model != "" && s.planned == "" {
		s.planned = formatModelTarget(note.ModelStart.Provider, note.ModelStart.Model, "")
	}
	if len(note.Skipped) > 0 && note.Planned != nil && note.Planned.Model != "" && s.skipPlanned == "" {
		s.skipPlanned = formatModelTarget(note.Planned.Provider, note.Planned.Model, "")
	}
	for _, skip := range note.Skipped {
		s.addSkipped(skip)
	}
}

func (s *runModelSummary) addSkipped(skip codex.Skipped) {
	for _, seen := range s.skipped {
		if sameSkipped(seen, skip) {
			return
		}
	}
	s.skipped = append(s.skipped, skip)
}

func (s *runModelSummary) observeResponse(payload string) {
	var resp struct {
		Provider, Model, Account string
		Refresh                  bool
	}
	if json.Unmarshal([]byte(payload), &resp) != nil || resp.Refresh || resp.Provider == "" || resp.Model == "" {
		return
	}
	target := formatModelTarget(resp.Provider, resp.Model, resp.Account)
	for _, seen := range s.responded {
		if seen == target {
			return
		}
	}
	s.responded = append(s.responded, target)
}

func (s *runModelSummary) line() string {
	if len(s.skipped) == 0 {
		return ""
	}
	planned := s.planned
	if planned == "" {
		planned = s.skipPlanned
	}
	if planned == "" {
		planned = formatModelTarget(s.skipped[0].Provider, s.skipped[0].Model, "")
	}
	actual := "-"
	if len(s.responded) > 0 {
		actual = strings.Join(s.responded, ", ")
	}
	return fmt.Sprintf("model %s → %s → %s", planned, formatSkippedList(s.skipped), actual)
}

func formatModelTarget(provider, model, account string) string {
	name := model
	if provider != "" {
		name = provider + "/" + model
	}
	if account != "" {
		name += "@" + account
	}
	return name
}

func formatSkippedList(skipped []codex.Skipped) string {
	parts := make([]string, 0, len(skipped))
	for _, skip := range skipped {
		parts = append(parts, formatSkippedEntry(skip))
	}
	return strings.Join(parts, ", ")
}

func formatSkippedEntry(skip codex.Skipped) string {
	detail := []string{skip.Reason}
	if skip.Window != "" {
		detail = append(detail, quotaLabelText(skip.Window))
	}
	if !skip.ResetsAt.IsZero() {
		detail = append(detail, skip.ResetsAt.UTC().Format(time.RFC3339))
	}
	return fmt.Sprintf("%s(%s)", formatModelTarget(skip.Provider, skip.Model, skip.Account), strings.Join(detail, " "))
}

func formatSkippedNote(payload string) string {
	var note struct {
		Skipped []codex.Skipped `json:"provider_skipped"`
	}
	if json.Unmarshal([]byte(payload), &note) != nil || len(note.Skipped) == 0 {
		return ""
	}
	return formatSkippedList(note.Skipped)
}

// Track items by run, not by the last printed header: events can interleave.
func compactRequest(payload string, runID int64, requests map[int64][]json.RawMessage) string {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(payload), &fields); err != nil {
		return payload
	}
	var instructions string
	var items []json.RawMessage
	if fields["Instructions"] == nil || fields["Items"] == nil {
		return payload
	}
	if json.Unmarshal(fields["Instructions"], &instructions) != nil || json.Unmarshal(fields["Items"], &items) != nil {
		return payload
	}
	previous, seen := requests[runID]
	requests[runID] = items
	if !seen {
		return payload
	}
	// A rewritten earlier item, such as elided tool output, is shown again from that point.
	shared := 0
	for shared < len(previous) && shared < len(items) && bytes.Equal(previous[shared], items[shared]) {
		shared++
	}
	fields["Items"], _ = json.Marshal(items[shared:])
	delete(fields, "Instructions")
	data, _ := json.Marshal(fields)
	return fmt.Sprintf("instructions: same as first request (%d chars) %s", utf8.RuneCountInString(instructions), data)
}
