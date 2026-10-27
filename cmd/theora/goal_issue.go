package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type issueHosting interface {
	CreateIssue(context.Context, string, string) (int, string, []gitops.CommandResult, error)
	CloseIssue(context.Context, int, string) ([]gitops.CommandResult, error)
	EditIssue(context.Context, int, string) ([]gitops.CommandResult, error)
}

type goalIssues struct {
	host         issueHosting
	wait         func(context.Context, time.Duration) error
	closeTimeout time.Duration
	project      string
	checkGh      func(context.Context, string) error
	open         func(context.Context, string, string) (hostingRepository, error)
}

func issueService(project string, supplied *goalIssues) *goalIssues {
	if supplied != nil {
		return supplied
	}
	return &goalIssues{project: project, checkGh: ghAuthStatus, host: gitops.GitHub{ProjectPath: project}, wait: clock{}.Wait,
		open: func(ctx context.Context, path, branch string) (hostingRepository, error) {
			return gitops.Open(ctx, path, branch)
		}}
}

func (g *goalIssues) hosting(ctx context.Context) (issueHosting, error) {
	if g.project == "" {
		return g.host, nil
	}
	cfg, err := config.Load(filepath.Join(g.project, ".theora", "config", "theora.json"))
	if err != nil {
		return nil, err
	}
	repo, err := g.open(ctx, g.project, cfg.Project.Branch)
	if err != nil {
		return nil, err
	}
	_, reason, err := hostingEnabled(ctx, repo, cfg, g.checkGh)
	if err != nil || reason != "" {
		return nil, err
	}
	return g.host, nil
}

// engine's issueCard is unexported, so cmd/theora keeps its own registration card.
func issueCard(goal graph.Goal, tasks []graph.Task) string {
	var b strings.Builder
	fmt.Fprintf(&b, "This is a backup copy; the local Theora Goal card is authoritative.\n\n# %s: %s\n\n## Summary\n\n%s\n\n## Specification\n\n%s\n\n## Tasks\n", goal.ID, goal.Title, goal.Summary, goal.Spec)
	for _, task := range tasks {
		mark := " "
		if task.Status == graph.Done {
			mark = "x"
		}
		fmt.Fprintf(&b, "- [%s] %s: %s\n", mark, task.ID, task.Title)
	}
	fmt.Fprintf(&b, "\n## Design\n\n%s\n", goal.Design)
	return b.String()
}

func issueExit(records []gitops.CommandResult) int {
	if len(records) == 0 {
		return -1
	}
	return records[len(records)-1].ExitCode
}

func (g *goalIssues) create(ctx context.Context, goal graph.Goal, tasks []graph.Task) (number int, warning string, err error) {
	if strings.HasPrefix(goal.ID, "theora-") {
		return 0, "", nil
	}
	host, err := g.hosting(ctx)
	if err != nil || host == nil {
		return 0, "", err
	}
	file, err := os.CreateTemp("", "theora-issue-*.md")
	if err != nil {
		return 0, "", fmt.Errorf("create issue card: %w", err)
	}
	defer func() { err = errors.Join(err, os.Remove(file.Name())) }()
	_, err = io.WriteString(file, issueCard(goal, tasks))
	err = errors.Join(err, file.Close())
	if err != nil {
		return 0, "", fmt.Errorf("write issue card: %w", err)
	}
	exit := -1
	for attempt := 0; attempt < 5; attempt++ {
		if err := ctx.Err(); err != nil {
			return 0, "", err
		}
		n, _, records, callErr := host.CreateIssue(ctx, goal.Title, file.Name())
		if callErr == nil {
			return n, "", nil
		}
		exit = issueExit(records)
		if attempt < 4 {
			if err := g.wait(ctx, 12*time.Second); err != nil {
				return 0, "", err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return 0, "", err
	}
	return 0, fmt.Sprintf(lang.Text(lang.Current(), "issue not created (exit %d); issue 없이 진행한다. 나중에 `theora goal issue %s`로 만든다"), exit, goal.ID), nil
}

func (g *goalIssues) close(ctx context.Context, goal string, n int, out io.Writer) error {
	limit := g.closeTimeout
	if limit <= 0 {
		limit = 30 * time.Second
	}
	// Try cleanup even after request cancellation, but never leave gh unbounded.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), limit)
	defer cancel()
	records, err := g.host.CloseIssue(cleanup, n, "")
	if err == nil {
		return nil
	}
	_, writeErr := fmt.Fprintf(out, "WARN Goal %s issue close (exit %d)\n", goal, issueExit(records))
	return writeErr
}

type goalExistsError struct{ id string }

func (e *goalExistsError) Error() string { return "Goal already exists: " + e.id }

// Shared by the CLI and the console, so every creation attempt uses this path.
func (g *goalIssues) register(ctx context.Context, s *store.Store, goal graph.Goal, tasks []graph.Task, edges []graph.Edge, out io.Writer) error {
	_, err := s.Goal(ctx, goal.ID)
	if err == nil {
		return &goalExistsError{id: goal.ID}
	}
	if !errors.Is(err, store.ErrGoalNotFound) {
		return err
	}
	n, warning, err := g.create(ctx, goal, tasks)
	goal.Issue = n
	if err != nil {
		if goal.Issue != 0 {
			err = errors.Join(err, g.close(ctx, goal.ID, goal.Issue, out))
		}
		return err
	}
	if warning != "" {
		if _, err := fmt.Fprintf(out, "WARN Goal %s registration: %s\n", goal.ID, warning); err != nil {
			return err
		}
	}
	if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
		if goal.Issue != 0 {
			err = errors.Join(err, g.close(ctx, goal.ID, goal.Issue, out))
		}
		return err
	}
	return nil
}

func issueOpenTasks(ctx context.Context, s *store.Store, id string) ([]graph.Task, error) {
	tasks, err := s.Tasks(ctx, id)
	if err != nil {
		return nil, err
	}
	if status := graph.GoalStatus(tasks); status == "done" || status == "closed" {
		return nil, errors.New("cannot create issue for a completed Goal")
	}
	return tasks, nil
}

func goalIssueCommand(ctx context.Context, s *store.Store, a arguments, project string, out, stderr io.Writer) (int, error) {
	id, err := resolveGoalArg(ctx, s, goalNumbers(project), a.values[0])
	if err != nil {
		return commandCode(err), err
	}
	goal, err := s.Goal(ctx, id)
	if err != nil {
		return 1, err
	}
	tasks, err := s.Tasks(ctx, id)
	if err != nil {
		return 1, err
	}
	if goal.Issue == 0 {
		tasks, err = issueOpenTasks(ctx, s, id)
		if err != nil {
			return 1, err
		}
	}
	service := issueService(project, a.issues)
	n, warning, err := service.sync(ctx, s, goal, tasks, stderr)
	if err != nil {
		return 1, err
	}
	if n != 0 {
		connectProjectWake(project, a.wakeAt)
	}
	if warning != "" {
		_, writeErr := fmt.Fprintf(stderr, "WARN Goal %s issue: %s\n", id, warning)
		return 1, errors.Join(err, writeErr)
	}
	if err == nil && n != 0 {
		_, err = fmt.Fprintln(out, n)
	}
	return resultCode(err), err
}

// sync changes only the issue copy; the Goal transaction is already committed.
func (g *goalIssues) sync(ctx context.Context, s *store.Store, goal graph.Goal, tasks []graph.Task, stderr io.Writer) (int, string, error) {
	if goal.Issue != 0 {
		return goal.Issue, "", g.edit(ctx, goal, tasks)
	}
	n, warning, err := g.create(ctx, goal, tasks)
	if err != nil {
		if n != 0 {
			err = errors.Join(err, g.close(ctx, goal.ID, n, stderr))
		}
		return 0, warning, err
	}
	if n == 0 {
		return 0, warning, nil
	}
	written, err := s.SetGoalIssueIfMissing(ctx, goal.ID, n)
	if !written || err != nil {
		err = errors.Join(err, g.close(ctx, goal.ID, n, stderr))
	}
	if err != nil {
		return 0, warning, err
	}
	current, err := s.Goal(ctx, goal.ID)
	return current.Issue, warning, err
}

func (g *goalIssues) edit(ctx context.Context, goal graph.Goal, tasks []graph.Task) (err error) {
	host, err := g.hosting(ctx)
	if err != nil || host == nil {
		return err
	}
	file, err := os.CreateTemp("", "theora-issue-*.md")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.Remove(file.Name())) }()
	_, err = io.WriteString(file, issueCard(goal, tasks))
	err = errors.Join(err, file.Close())
	if err != nil {
		return err
	}
	_, err = host.EditIssue(ctx, goal.Issue, file.Name())
	return err
}

func syncGoalIssue(ctx context.Context, project string, issues *goalIssues, s *store.Store, card []byte) (string, error) {
	parsed, _, _, err := graph.ParseGoalSpec(card)
	if err != nil {
		return "", err
	}
	goal, err := s.Goal(ctx, parsed.ID)
	if err != nil {
		return "", err
	}
	tasks, err := s.Tasks(ctx, goal.ID)
	if err != nil {
		return "", err
	}
	var output strings.Builder
	_, warning, err := issueService(project, issues).sync(ctx, s, goal, tasks, &output)
	if output.Len() != 0 {
		err = errors.Join(err, errors.New(strings.TrimSpace(output.String())))
	}
	return warning, err
}
