package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) briefPacket(ctx context.Context, b store.Briefing) (string, error) {
	var out strings.Builder
	now := e.deps.Clock.Now()
	fmt.Fprintf(&out, "# Briefing\n%s\nNow: %s\n\n# Snapshot\n", b.Text, now.UTC().Format(time.RFC3339))
	if err := e.briefStatus(ctx, &out); err != nil {
		return "", err
	}
	e.stateMu.Lock()
	state := briefJSON(e.state)
	e.stateMu.Unlock()
	fmt.Fprintf(&out, "\nEngine: running\nrun.state: %s\n", state)
	quotas, err := e.deps.Store.Quotas(ctx)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(&out, "quotas: %s\n", briefJSON(quotas))
	release, err := e.deps.Store.LatestReleaseRun(ctx)
	if err != nil && !errors.Is(err, store.ErrRunNotFound) {
		return "", err
	}
	if err == nil {
		fmt.Fprintf(&out, "Last release: run %d %s %s %s %s\n", release.ID, release.Status, release.Failure, release.FinishedAt.Format(time.RFC3339), release.Result)
	}
	history, err := e.deps.Store.RecentBriefings(ctx, b.ChatID, now)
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

func (e *Engine) briefStatus(ctx context.Context, out *strings.Builder) error {
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return err
	}
	out.WriteString("ID\tSTATUS\tATTEMPT\tSTAGE\tBLOCKED_REASON\tMERGED_COMMIT\n")
	closed := map[string]bool{}
	var inbox strings.Builder
	for _, goal := range goals {
		tasks, err := e.deps.Store.Tasks(ctx, goal.ID)
		if err != nil {
			return err
		}
		status := graph.GoalStatus(tasks)
		closed[goal.ID] = status == "closed"
		if status == "closed" || status == "done" {
			continue
		}
		fmt.Fprintf(out, "%s\t%s\t-\t-\t-\t-\n", goal.ID, status)
		if err := e.briefTaskRows(ctx, out, &inbox, tasks); err != nil {
			return err
		}
	}
	notices, err := e.deps.Store.MaestroNotices(ctx, "")
	if err != nil {
		return err
	}
	if err := briefMaestroInbox(ctx, e.deps.Store, &inbox, notices, closed); err != nil {
		return err
	}
	fmt.Fprintf(out, "\nInbox\n%s", inbox.String())
	return nil
}

func briefMaestroInbox(ctx context.Context, s *store.Store, inbox *strings.Builder, notices []store.MaestroNotice, closed map[string]bool) error {
	for _, n := range notices {
		if closed[n.Task.GoalID] || n.Action != "answer" && n.Action != "escalate" && !n.Limit {
			continue
		}
		visible, err := briefMaestroVisible(ctx, s, n)
		if err != nil {
			return err
		}
		if visible {
			fmt.Fprintf(inbox, "%s/%s %s %s limit=%t\n", n.Task.GoalID, n.Task.ID, n.Action, n.Text, n.Limit)
		}
	}
	return nil
}

func briefMaestroVisible(ctx context.Context, s *store.Store, n store.MaestroNotice) (bool, error) {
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
	return TaskHandedOver(ctx, s, task)
}

func (e *Engine) briefTaskRows(ctx context.Context, out, inbox *strings.Builder, tasks []graph.Task) error {
	for _, task := range tasks {
		if task.Status == graph.Done || strings.HasPrefix(task.BlockedReason, "closed: ") {
			continue
		}
		runs, err := e.deps.Store.OpenRuns(ctx, ref(task))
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
