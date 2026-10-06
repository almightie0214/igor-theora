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
	goals, err := s.Goals(ctx)
	if err != nil {
		return err
	}
	table := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "ID\tSTATUS\tATTEMPT\tSTAGE\tBLOCKED_REASON\tMERGED_COMMIT")
	found := len(args) == 0
	for _, goal := range goals {
		if len(args) > 0 && goal.ID != args[0] {
			continue
		}
		found = true
		tasks, err := s.Tasks(ctx, goal.ID)
		if err != nil {
			return err
		}
		fmt.Fprintf(table, "%s\t%s\t-\t-\t-\t-\n", goal.ID, graph.GoalStatus(tasks))
		for _, task := range tasks {
			if err := taskRow(ctx, s, task, table); err != nil {
				return err
			}
		}
	}
	if !found {
		return fmt.Errorf("goal %q not found", args[0])
	}
	if err := table.Flush(); err != nil {
		return err
	}
	return maestroOutput(ctx, s, args, out, project...)
}

func maestroOutput(ctx context.Context, s *store.Store, args []string, out io.Writer, project ...string) error {
	goal := ""
	if len(args) > 0 {
		goal = args[0]
	}
	notices, err := s.MaestroNotices(ctx, goal)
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

func usageOutput(ctx context.Context, s *store.Store, args []string, out io.Writer) error {
	goal := ""
	if len(args) > 0 {
		goal = args[0]
	}
	rows, err := s.Usage(ctx, goal)
	if err != nil {
		return err
	}
	table := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "ID\tRUNS\tFAILED\tINPUT\tCACHED\tOUTPUT")
	total := store.UsageRow{ID: "TOTAL"}
	for _, row := range rows {
		fmt.Fprintf(table, "%s\t%d\t%d\t%d\t%d\t%d\n", row.ID, row.Runs, row.Failed, row.Input, row.Cached, row.Output)
		total.Runs += row.Runs
		total.Failed += row.Failed
		total.Input += row.Input
		total.Cached += row.Cached
		total.Output += row.Output
	}
	fmt.Fprintf(table, "%s\t%d\t%d\t%d\t%d\t%d\n", total.ID, total.Runs, total.Failed, total.Input, total.Cached, total.Output)
	return table.Flush()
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
	_, err = fmt.Fprintf(out, "%s/%s\t%s\t%d\t%s\t%s\t%s\n", task.GoalID, task.ID, task.Status, task.Attempt, stage, displayCell(task.BlockedReason), displayCell(task.MergedCommit))
	return err
}

func displayCell(value string) string {
	if value == "" {
		return "-"
	}
	return fmt.Sprintf("%q", value)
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
	ref, err := taskReference(a.values[0])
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
