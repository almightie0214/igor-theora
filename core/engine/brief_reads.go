package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type briefActions struct {
	ctx context.Context
	e   *Engine
	id  int64
}

func briefTaskRef(name string) (graph.TaskRef, error) {
	parts := strings.Split(name, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return graph.TaskRef{}, fmt.Errorf("ref must be goal/task")
	}
	if parts[0] == store.BriefGoal {
		return graph.TaskRef{}, fmt.Errorf("reserved briefing Task is not a work Task")
	}
	return graph.TaskRef{GoalID: parts[0], ID: parts[1]}, nil
}

func briefJSON(value any) string { data, _ := json.Marshal(value); return string(data) }
func briefCut(text string, n int) string {
	r := []rune(text)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return text
}

func (b briefActions) Task(name string) (string, error) {
	ref, err := briefTaskRef(name)
	if err != nil {
		return "", err
	}
	task, err := b.e.deps.Store.Task(b.ctx, ref)
	if err != nil {
		return "", err
	}
	task.Spec = briefExcerpt(task.Spec, 2000)
	edges, err := b.e.deps.Store.Edges(b.ctx, ref.GoalID)
	if err != nil {
		return "", err
	}
	before, after := []string{}, []string{}
	for _, edge := range edges {
		if edge.To == ref.ID {
			before = append(before, edge.From)
		}
		if edge.From == ref.ID {
			after = append(after, edge.To)
		}
	}
	runs, err := b.e.deps.Store.Runs(b.ctx, ref, nil)
	if err != nil {
		return "", err
	}
	return b.taskView(task, before, after, runs)
}

func (b briefActions) Log(name string, limit int) (string, error) {
	ref, err := briefTaskRef(name)
	if err != nil {
		return "", err
	}
	if _, err := b.e.deps.Store.Task(b.ctx, ref); err != nil {
		return "", err
	}
	runs, err := b.e.deps.Store.Runs(b.ctx, ref, nil)
	if err != nil {
		return "", err
	}
	attempt := 0
	for _, run := range runs {
		attempt = max(attempt, run.Attempt)
	}
	entries, err := b.e.deps.Store.TaskLog(b.ctx, ref, attempt, 0, 0)
	if err != nil {
		return "", err
	}
	events := []store.Event{}
	for _, entry := range entries {
		events = append(events, entry.Events...)
	}
	if limit < 1 || limit > 100 {
		return "", fmt.Errorf("limit must be between 1 and 100")
	}
	sort.Slice(events, func(i, j int) bool { return events[i].Seq < events[j].Seq })
	var out strings.Builder
	for _, event := range events[max(0, len(events)-limit):] {
		label, text := BriefEventSummary(event)
		fmt.Fprintf(&out, "%d %s %s %s\n", event.Seq, event.At.Format("2006-01-02T15:04:05Z07:00"), label, text)
	}
	return out.String(), nil
}

func (b briefActions) Usage(goal string) (string, error) {
	rows, err := b.e.deps.Store.Usage(b.ctx, goal)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	table := tabwriter.NewWriter(&out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "ID\tRUNS\tFAILED\tINPUT\tCACHED\tOUTPUT")
	var total store.UsageRow
	for _, r := range rows {
		fmt.Fprintf(table, "%s\t%d\t%d\t%d\t%d\t%d\n", r.ID, r.Runs, r.Failed, r.Input, r.Cached, r.Output)
		total.Runs += r.Runs
		total.Failed += r.Failed
		total.Input += r.Input
		total.Cached += r.Cached
		total.Output += r.Output
	}
	fmt.Fprintf(table, "TOTAL\t%d\t%d\t%d\t%d\t%d\n", total.Runs, total.Failed, total.Input, total.Cached, total.Output)
	if err := table.Flush(); err != nil {
		return "", err
	}
	return out.String(), nil
}

func (b briefActions) Tell(name, text string) (string, error) {
	ref, err := briefTaskRef(name)
	if err != nil {
		return "", err
	}
	added, err := b.e.deps.Store.TellOnce(b.ctx, ref, text, "human", fmt.Sprintf("briefing:%d", b.id))
	if err != nil {
		return "", err
	}
	if !added {
		return "이미 전달됨", nil
	}
	b.e.Wake()
	return "전달했습니다", nil
}
