package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func statusOutput(ctx context.Context, s *store.Store, args []string, out io.Writer, project ...string) error {
	return statusOutputAll(ctx, s, args, false, out, project...)
}

func statusOutputAll(ctx context.Context, s *store.Store, args []string, all bool, out io.Writer, project ...string) error {
	if len(args) > 0 {
		id, err := resolveGoalArg(ctx, s, args[0])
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
	}
	if err := statusTable(ctx, s, args, all, out); err != nil {
		return err
	}
	return maestroOutput(ctx, s, args, all, out, project...)
}

func statusTable(ctx context.Context, s *store.Store, args []string, all bool, out io.Writer) error {
	goals, err := s.Goals(ctx)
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
		tasks, err := s.Tasks(ctx, goal.ID)
		if err != nil {
			return err
		}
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
			fmt.Fprintln(table, "NO\tID\tSTATUS\tATTEMPT\tSTAGE\tBLOCKED_REASON\tMERGED_COMMIT")
		}
		shown++
		if err := statusGoalRows(ctx, s, goal, tasks, status, table); err != nil {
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
		if _, err := fmt.Fprintln(out, "진행 중인 Goal 없음"); err != nil {
			return err
		}
	}
	return hiddenGoals(out, done, closed)
}

func statusGoalRows(ctx context.Context, s *store.Store, goal graph.Goal, tasks []graph.Task, status string, out io.Writer) error {
	note := "-"
	if goalIssueWait(goal) {
		note = "issue 없음 — 대기"
	}
	if _, err := fmt.Fprintf(out, "G-%d\t%s\t%s\t-\t-\t%s\t-\n", goal.Seq, goal.ID, status, note); err != nil {
		return err
	}
	for _, task := range tasks {
		if err := taskRow(ctx, s, task, out); err != nil {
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
	_, err := fmt.Fprintf(out, "숨긴 Goal: %s (--all)\n", strings.Join(counts, " · "))
	return err
}

func maestroOutput(ctx context.Context, s *store.Store, args []string, all bool, out io.Writer, project ...string) error {
	goal := ""
	if len(args) > 0 {
		goal = args[0]
	}
	notices, err := s.MaestroNotices(ctx, goal)
	if err != nil {
		return err
	}
	notices, err = statusConsults(ctx, s, notices, goal)
	if err != nil {
		return err
	}
	notices, err = statusNotices(ctx, s, notices, all)
	if err != nil {
		return err
	}
	lines := ""
	if len(project) > 0 {
		lines, err = stateLines(ctx, project[0])
	}
	if err != nil || len(notices) == 0 && lines == "" {
		return err
	}
	var b strings.Builder
	b.WriteString("\nMAESTRO\n")
	b.WriteString(lines)
	for _, notice := range notices {
		if notice.Action != "" {
			line := strings.SplitN(strings.ReplaceAll(notice.Text, "\r", "\n"), "\n", 2)[0]
			fmt.Fprintf(&b, "%s/%s  %s: %s\n", notice.Task.GoalID, notice.Task.ID, notice.Action, line)
		}
		if notice.Limit {
			fmt.Fprintf(&b, "%s/%s  limit reached\n", notice.Task.GoalID, notice.Task.ID)
		}
	}
	_, err = io.WriteString(out, b.String())
	return err
}

func statusConsults(ctx context.Context, s *store.Store, notices []store.MaestroNotice, goal string) ([]store.MaestroNotice, error) {
	decisions, err := s.ConsultDecisions(ctx, goal)
	if err != nil {
		return nil, err
	}
	seen := map[int64]bool{}
	for _, decision := range decisions {
		seen[decision.RunID] = true
	}
	for i := range notices {
		n := &notices[i]
		if seen[n.RunID] {
			n.Action = "" // The durable decision below replaces the latest reply.
			continue
		}
		if n.Action != "escalate" {
			continue
		}
		events, err := s.Events(ctx, n.RunID)
		if err != nil {
			return nil, err
		}
		for _, event := range events {
			var note struct {
				Trigger struct{ Kind string } `json:"maestro_trigger"`
			}
			if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Trigger.Kind == "consult" {
				n.Action = "consult"
			}
		}
	}
	for _, decision := range decisions {
		notices = append(notices, store.MaestroNotice{Task: decision.Task, RunID: decision.RunID, Text: decision.Text, At: decision.At, Action: "consult"})
	}
	return notices, nil
}

func statusNotices(ctx context.Context, s *store.Store, notices []store.MaestroNotice, all bool) ([]store.MaestroNotice, error) {
	// Maestro answers belong to the inbox and Telegram; consultation decisions also appear here.
	visible := notices[:0]
	for _, notice := range notices {
		task, err := s.Task(ctx, notice.Task)
		if err != nil {
			return nil, err
		}
		closed := task.Status == graph.Blocked && strings.HasPrefix(task.BlockedReason, "closed: ")
		if !all && (task.Status == graph.Done || closed) {
			continue
		}
		// Keep archived --all entries and active-message replies; current blocked
		// escalations use the same human handover boundary as the inbox.
		if notice.Action == "escalate" && task.Status == graph.Blocked && !closed {
			handed, err := engine.TaskHandedOver(ctx, s, task)
			if err != nil {
				return nil, err
			}
			if !handed {
				notice.Action = ""
			}
		}
		if notice.Action == "answer" {
			notice.Action = ""
		}
		if notice.Action != "" || notice.Limit {
			visible = append(visible, notice)
		}
	}
	return visible, nil
}

func usageOutput(ctx context.Context, s *store.Store, args []string, out io.Writer, project string) error {
	goal := ""
	if len(args) > 0 {
		id, err := resolveGoalArg(ctx, s, args[0])
		if err != nil {
			return err
		}
		goal = id
	}
	rows, err := s.Usage(ctx, goal)
	if err != nil {
		return err
	}
	judge := projectJudge(project)
	view, err := judgeView(ctx, s, judge, project, time.Now())
	if err != nil {
		return err
	}
	jev, err := s.JudgeUsageBy(ctx, goal)
	if err != nil {
		return err
	}
	// The Jev column and table appear only once judge is configured or used.
	cell := func(input int64) string { return "" }
	if view != nil {
		cell = func(input int64) string { return "\t" + judgeCostText(judge.Cost(input)) }
	}
	table := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintf(table, "ID\tRUNS\tFAILED\tINPUT\tCACHED\tOUTPUT%s\n", map[bool]string{true: "\tJEV(EST)"}[view != nil])
	total := store.UsageRow{ID: "TOTAL"}
	var jevTotal int64
	for _, row := range rows {
		fmt.Fprintf(table, "%s\t%d\t%d\t%d\t%d\t%d%s\n", row.ID, row.Runs, row.Failed, row.Input, row.Cached, row.Output, cell(jev[row.ID].InputTokens))
		total.Runs += row.Runs
		total.Failed += row.Failed
		total.Input += row.Input
		total.Cached += row.Cached
		total.Output += row.Output
		jevTotal += jev[row.ID].InputTokens
	}
	fmt.Fprintf(table, "%s\t%d\t%d\t%d\t%d\t%d%s\n", total.ID, total.Runs, total.Failed, total.Input, total.Cached, total.Output, cell(jevTotal))
	if err := table.Flush(); err != nil || view == nil {
		return err
	}
	return judgeUsageOutput(out, view)
}

func taskRow(ctx context.Context, s *store.Store, task graph.Task, out io.Writer) error {
	runs, err := s.OpenRuns(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID})
	if err != nil {
		return err
	}
	stage := "-"
	if len(runs) > 0 {
		stage = runs[len(runs)-1].Stage
	}
	reason := task.BlockedReason
	if task.Status == graph.Pending {
		reason, err = taskWaits(ctx, s, task)
		if err != nil {
			return err
		}
	}
	label, err := taskExecutionLabel(ctx, s, task, runs)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "T-%d\t%s/%s\t%s\t%d\t%s\t%s\t%s\n", task.Seq, task.GoalID, task.ID, label, task.Attempt, stage, reasonCell(reason), commitCell(task.MergedCommit))
	return err
}

func taskWaits(ctx context.Context, s *store.Store, task graph.Task) (string, error) {
	edges, err := s.Edges(ctx, task.GoalID)
	if err != nil {
		return "", err
	}
	var waiting []string
	for _, edge := range edges {
		if edge.GoalID != task.GoalID || edge.To != task.ID {
			continue
		}
		dep, err := s.Task(ctx, graph.TaskRef{GoalID: edge.SourceGoal(), ID: edge.From})
		if err != nil {
			return "", err
		}
		if dep.Status != graph.Done {
			name := dep.ID
			if dep.GoalID != task.GoalID {
				name = dep.GoalID + "/" + name
			}
			waiting = append(waiting, name)
		}
	}
	if len(waiting) == 0 {
		return "", nil
	}
	return "waits " + strings.Join(waiting, ", "), nil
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
	ref, err := resolveTaskArg(ctx, s, a.values[0])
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
	for _, event := range entries {
		if event.run.ID != lastRun {
			if _, err := fmt.Fprintf(out, "run %d %s [%s]\n", event.run.ID, runLabel(event.run), event.run.Status); err != nil {
				return err
			}
			lastRun = event.run.ID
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
	// Only items after the shared prefix are new; a rewritten earlier item
	// (elided tool output) is shown again from that point.
	shared := 0
	for shared < len(previous) && shared < len(items) && bytes.Equal(previous[shared], items[shared]) {
		shared++
	}
	fields["Items"], _ = json.Marshal(items[shared:])
	delete(fields, "Instructions")
	data, _ := json.Marshal(fields)
	return fmt.Sprintf("instructions: same as first request (%d chars) %s", utf8.RuneCountInString(instructions), data)
}
