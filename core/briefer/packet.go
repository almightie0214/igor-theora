package briefer

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type PacketInput struct {
	Briefing   store.Briefing
	Now        time.Time
	State      string
	HandedOver func(context.Context, graph.Task) (bool, error)
}

func Packet(ctx context.Context, s *store.Store, in PacketInput) (string, error) {
	var out strings.Builder
	b, now := in.Briefing, in.Now
	fmt.Fprintf(&out, "# Briefing\n%s\nNow: %s\n\n", b.Text, now.UTC().Format(time.RFC3339))
	if err := briefStatus(ctx, s, &out, in.HandedOver); err != nil {
		return "", err
	}
	fmt.Fprintf(&out, "\nEngine: running\nrun.state: %s\n", in.State)
	quotas, err := s.Quotas(ctx)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(&out, "quotas: %s\n", briefJSON(quotas))
	history, err := s.RecentBriefings(ctx, b.ChatID, now)
	if err != nil {
		return "", err
	}
	out.WriteString("\n# Conversation\n")
	for _, old := range history {
		fmt.Fprintf(&out, "%s\nQuestion: %s\nAnswer: %s\n", old.CreatedAt.Format(time.RFC3339), briefExcerpt(old.Text, 1000), briefExcerpt(old.Answer, 1000))
	}
	out.WriteString("\n# Finish\nRead facts, forward only the user's unchanged instructions with tell, then end with reply(text). Do not change Task state.\n")
	return out.String(), nil
}

func briefStatus(ctx context.Context, s *store.Store, out *strings.Builder, handedOver func(context.Context, graph.Task) (bool, error)) error {
	goals, err := s.Goals(ctx)
	if err != nil {
		return err
	}
	out.WriteString("# Goal outcomes\n")
	var snapshot, inbox strings.Builder
	snapshot.WriteString("# Snapshot\nID\tSTATUS\tATTEMPT\tSTAGE\tBLOCKED_REASON\tMERGED_COMMIT\n")
	closed := map[string]bool{}
	for _, goal := range goals {
		tasks, err := s.Tasks(ctx, goal.ID)
		if err != nil {
			return err
		}
		status := graph.GoalStatus(tasks)
		closed[goal.ID] = status == "closed"
		if status == "closed" || status == "done" {
			continue
		}
		summary := goal.Summary
		if summary == "" {
			summary = "-"
		}
		fmt.Fprintf(out, "%s\t%s\t%s\n", goal.ID, goal.Title, summary)
		fmt.Fprintf(&snapshot, "%s\t%s\t-\t-\t-\t-\n", goal.ID, status)
		if err := briefTaskRows(ctx, s, &snapshot, &inbox, tasks); err != nil {
			return err
		}
	}
	notices, err := s.MaestroNotices(ctx, "")
	if err != nil {
		return err
	}
	if err := briefMaestroInbox(ctx, s, &inbox, notices, closed, handedOver); err != nil {
		return err
	}
	steps, err := s.LineSteps(ctx)
	if err != nil {
		return err
	}
	for _, step := range store.ActiveLineSteps(steps) {
		fmt.Fprintf(&inbox, "structure\t%s/%s\t%s\n", step.Task.GoalID, step.Task.ID, step.Text())
	}
	fmt.Fprintf(out, "\n%s\nInbox\n%s", snapshot.String(), inbox.String())
	return nil
}

func briefMaestroInbox(ctx context.Context, s *store.Store, inbox *strings.Builder, notices []store.MaestroNotice, closed map[string]bool, handedOver func(context.Context, graph.Task) (bool, error)) error {
	for _, n := range notices {
		if closed[n.Task.GoalID] || n.Action != "answer" && n.Action != "escalate" && !n.Limit {
			continue
		}
		visible, err := briefMaestroVisible(ctx, s, n, handedOver)
		if err != nil {
			return err
		}
		if visible {
			fmt.Fprintf(inbox, "%s/%s %s %s limit=%t\n", n.Task.GoalID, n.Task.ID, n.Action, n.Text, n.Limit)
		}
	}
	return nil
}

func briefMaestroVisible(ctx context.Context, s *store.Store, n store.MaestroNotice, handedOver func(context.Context, graph.Task) (bool, error)) (bool, error) {
	task, err := s.Task(ctx, n.Task)
	if err != nil {
		return false, err
	}
	if n.Action == "answer" && task.Status != graph.Done {
		return true, nil
	}
	if n.Action != "escalate" && !n.Limit {
		return false, nil
	}
	return handedOver(ctx, task)
}

func briefTaskRows(ctx context.Context, s *store.Store, out, inbox *strings.Builder, tasks []graph.Task) error {
	for _, task := range tasks {
		if task.Status == graph.Done || strings.HasPrefix(task.BlockedReason, "closed: ") {
			continue
		}
		runs, err := s.OpenRuns(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID, Touches: task.Touches})
		if err != nil {
			return err
		}
		stage := "-"
		if len(runs) > 0 {
			stage = runs[len(runs)-1].Stage
		}
		fmt.Fprintf(out, "%s/%s\t%s\t%d\t%s\t%q\t%q\n", task.GoalID, task.ID, task.Status, task.Attempt, stage, task.BlockedReason, task.MergedCommit)
		if task.Status == graph.Blocked {
			fmt.Fprintf(inbox, "%s/%s %s %s\n", task.GoalID, task.ID, task.Title, task.BlockedReason)
		}
	}
	return nil
}
