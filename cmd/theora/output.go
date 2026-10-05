package main

import (
	"context"
	"fmt"
	"io"
	"sort"
	"text/tabwriter"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func statusOutput(ctx context.Context, s *store.Store, args []string, out io.Writer) error {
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
	found := a.run == 0
	for _, run := range runs {
		if a.run != 0 && run.ID != a.run {
			continue
		}
		found = true
		if err := writeRun(ctx, s, run, a.raw, out); err != nil {
			return 1, err
		}
	}
	if !found {
		return 1, fmt.Errorf("run %d not found for selected task and attempt", a.run)
	}
	return 0, nil
}

func writeRun(ctx context.Context, s *store.Store, run store.Run, raw bool, out io.Writer) error {
	if _, err := fmt.Fprintf(out, "run %d %s [%s]\n", run.ID, runLabel(run), run.Status); err != nil {
		return err
	}
	events, err := s.Events(ctx, run.ID)
	if err != nil {
		return err
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].At.Before(events[j].At) })
	for _, event := range events {
		line := event.Payload
		if !raw {
			line = fmt.Sprintf("%s %s %s", event.At.UTC().Format(time.RFC3339), event.Kind, line)
		}
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}
	return nil
}
