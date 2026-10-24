package briefer

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type Actions struct {
	Ctx   context.Context
	Store *store.Store
	ID    int64
	Wake  func()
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

func (b Actions) Task(name string) (string, error) {
	ref, err := briefTaskRef(name)
	if err != nil {
		return "", err
	}
	task, err := b.Store.Task(b.Ctx, ref)
	if err != nil {
		return "", err
	}
	task.Spec = briefExcerpt(task.Spec, 2000)
	edges, err := b.Store.Edges(b.Ctx, ref.GoalID)
	if err != nil {
		return "", err
	}
	before, after := []string{}, []string{}
	for _, edge := range edges {
		from, to := edge.From, edge.To
		if edge.SourceGoal() != ref.GoalID {
			from = edge.SourceGoal() + "/" + from
		}
		if edge.GoalID != ref.GoalID {
			to = edge.GoalID + "/" + to
		}
		if edge.GoalID == ref.GoalID && edge.To == ref.ID {
			before = append(before, from)
		}
		if edge.SourceGoal() == ref.GoalID && edge.From == ref.ID {
			after = append(after, to)
		}
	}
	runs, err := b.Store.Runs(b.Ctx, ref, nil)
	if err != nil {
		return "", err
	}
	return b.taskView(task, before, after, runs)
}

func (b Actions) Log(name string, limit int) (string, error) {
	ref, err := briefTaskRef(name)
	if err != nil {
		return "", err
	}
	if _, err := b.Store.Task(b.Ctx, ref); err != nil {
		return "", err
	}
	entries, err := b.Store.LatestTaskLog(b.Ctx, ref)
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
		label, text := EventSummary(event)
		fmt.Fprintf(&out, "%d %s %s %s\n", event.Seq, event.At.Format("2006-01-02T15:04:05Z07:00"), label, text)
	}
	return out.String(), nil
}

func (b Actions) Usage(goal string) (string, error) {
	rows, err := b.Store.Usage(b.Ctx, goal)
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

func (b Actions) Tell(name, text string) (string, error) {
	ref, err := briefTaskRef(name)
	if err != nil {
		return "", err
	}
	added, err := b.Store.TellOnce(b.Ctx, ref, text, "human", fmt.Sprintf("briefing:%d", b.ID))
	if err != nil {
		return "", err
	}
	if !added {
		return lang.Text(lang.Current(), "이미 전달됨"), nil
	}
	b.Wake()
	return lang.Text(lang.Current(), "전달했습니다"), nil
}
