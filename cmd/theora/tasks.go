package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func databaseCommand(ctx context.Context, a arguments, project, cwd string, out io.Writer) (code int, err error) {
	s, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return 1, err
	}
	defer func() {
		err = errors.Join(err, s.Close())
		if err != nil && code == 0 {
			code = 1
		}
	}()
	a.project = project
	if a.stderr == nil {
		a.stderr = io.Discard
	}
	switch a.command {
	case "goal add", "goal update":
		path := a.values[0]
		if !filepath.IsAbs(path) {
			path = filepath.Join(cwd, path)
		}
		if a.command == "goal update" {
			return updateGoal(ctx, s, path, project, out, a.wakeAt)
		}
		return addGoal(ctx, s, path, project, a.stderr, a.wakeAt)
	case "goal stop", "goal start":
		return goalStopCommand(ctx, s, a, out)
	case "goal close":
		return closeGoalCommand(ctx, s, a, out)
	case "goal revert":
		return goalRevertCommand(ctx, s, a, out, openRevertRepository)
	case "task reopen", "task tell":
		return taskCommand(ctx, s, a)
	case "status":
		err = statusOutputAll(ctx, s, a.values, a.all, out, project)
	case "log":
		return logOutput(ctx, s, a, out)
	}
	return commandCode(err), err
}

func closeGoalCommand(ctx context.Context, s *store.Store, a arguments, out io.Writer) (int, error) {
	if strings.TrimSpace(a.values[0]) == "" || strings.TrimSpace(a.values[1]) == "" {
		return 2, errors.New("goal and close reason must not be blank")
	}
	id, err := resolveGoalArg(ctx, s, goalNumbers(a.project), a.values[0])
	if err != nil {
		return commandCode(err), err
	}
	count, err := s.CloseGoal(ctx, id, a.values[1], "human")
	if err != nil {
		return 1, err
	}
	// Close is already committed; Reset retries any failed cache cleanup.
	_ = engine.RemoveGoalWebCache(a.project, id)
	connectProjectWake(a.project, a.wakeAt)
	_, err = fmt.Fprintf(out, lang.Text(lang.Current(), "Closed %d tasks\n"), count)
	return resultCode(err), err
}

func addGoal(ctx context.Context, s *store.Store, path, project string, stderr io.Writer, addresses ...string) (int, error) {
	return addGoalFromGit(ctx, s, path, project, stderr, consoleGitMetadata, addresses...)
}

func addGoalFromGit(ctx context.Context, s *store.Store, path, project string, stderr io.Writer, metadata gitMetadata, addresses ...string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 1, fmt.Errorf("read goal: %w", err)
	}
	goal, tasks, edges, err := graph.ParseGoalSpec(data)
	if err != nil {
		return 2, goalSpecErrorFromGit(ctx, project, data, err, metadata)
	}
	if err := engine.CheckGateRunnable(project); err != nil {
		if errors.Is(err, engine.ErrGateUnrunnable) {
			return 2, err
		}
		return 1, err
	}
	err = s.AddGoal(ctx, goal, tasks, edges)
	var invalid *graph.SpecError
	if errors.As(err, &invalid) {
		return 2, err
	}
	if err == nil {
		injected := ""
		if len(addresses) > 0 {
			injected = addresses[0]
		}
		connectProjectWake(project, injected)
		enriched, reviewErr := enrichReviewEdges(ctx, s, goal.ID, edges)
		if reviewErr != nil {
			return 1, reviewErr
		}
		width := graph.GraphWidth(goal.ID, tasks, enriched)
		prefix := ""
		if width.Warn() {
			prefix = "WARN "
		}
		fmt.Fprintf(stderr, "%sGoal %s %s\n", prefix, goal.ID, width.String())
	}
	return resultCode(err), err
}

func enrichReviewEdges(ctx context.Context, s *store.Store, goalID string, edges []graph.Edge) ([]graph.Edge, error) {
	var refs []graph.TaskRef
	for _, edge := range edges {
		if src := edge.SourceGoal(); src != goalID {
			refs = append(refs, graph.TaskRef{GoalID: src, ID: edge.From})
		}
	}
	if len(refs) == 0 {
		return edges, nil
	}
	review, err := s.ReviewTasks(ctx, refs)
	if err != nil {
		return nil, err
	}
	out := append([]graph.Edge(nil), edges...)
	for i := range out {
		if src := out[i].SourceGoal(); src != goalID && review[src+"/"+out[i].From] {
			out[i].FromReview = true
		}
	}
	return out, nil
}

func goalSpecError(ctx context.Context, project string, data []byte, err error) error {
	return goalSpecErrorFromGit(ctx, project, data, err, consoleGitMetadata)
}

func goalSpecErrorFromGit(ctx context.Context, project string, data []byte, err error, metadata gitMetadata) error {
	var invalid *graph.SpecError
	if !errors.As(err, &invalid) || invalid.Rule != "touches_required" {
		return err
	}
	hooks, listErr := os.MkdirTemp("", "theora-hooks-")
	if listErr != nil {
		return fmt.Errorf("%w (cannot create empty hooks directory for touches candidates)", err)
	}
	files, listErr := metadata(ctx, project,
		"-C", ".", "-c", "core.hooksPath="+hooks, "-c", "commit.gpgsign=false", "-c", "advice.detachedHead=false",
		"ls-tree", "-r", "--name-only", "-z", "HEAD")
	listErr = errors.Join(listErr, os.Remove(hooks))
	if listErr != nil {
		return fmt.Errorf("%w (cannot list repository head for touches candidates)", err)
	}
	suggested := graph.SuggestTouches(err, data, strings.Split(strings.TrimSuffix(string(files), "\x00"), "\x00"))
	var touches *graph.TouchesError
	if errors.As(suggested, &touches) {
		return fmt.Errorf(lang.Text(lang.Current(), "%w; 후보: %s"), err, strings.Join(touches.Candidates, ", "))
	}
	return suggested
}

func updateGoal(ctx context.Context, s *store.Store, path, project string, out io.Writer, addresses ...string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 1, fmt.Errorf("read goal: %w", err)
	}
	count, err := s.UpdateGoal(ctx, data, "human")
	if err != nil {
		var invalid *graph.SpecError
		if errors.As(err, &invalid) {
			return 2, err
		}
		return 1, err
	}
	injected := ""
	if len(addresses) > 0 {
		injected = addresses[0]
	}
	connectProjectWake(project, injected)
	_, err = fmt.Fprintf(out, lang.Text(lang.Current(), "Updated %d items\n"), count)
	return resultCode(err), err
}

func taskReference(text string) (graph.TaskRef, error) {
	parts := strings.Split(text, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return graph.TaskRef{}, errors.New("expected <goal>/<task>")
	}
	return graph.TaskRef{GoalID: parts[0], ID: parts[1]}, nil
}

type taskCommandMessage struct {
	cause error
	text  string
}

func (e taskCommandMessage) Error() string { return e.text }
func (e taskCommandMessage) Unwrap() error { return e.cause }

func taskCommand(ctx context.Context, s *store.Store, a arguments) (int, error) {
	ref, err := resolveTaskArg(ctx, s, a.values[0])
	if err != nil {
		return 2, err
	}
	switch a.command {
	case "task tell":
		err = s.Tell(ctx, ref, a.values[1], "human")
	case "task reopen":
		err = s.Reopen(ctx, ref, "human")
	default:
		return 2, fmt.Errorf("invalid task command %q", a.command)
	}
	if err == nil {
		connectProjectWake(a.project, a.wakeAt)
		return 0, nil
	}
	code := resultCode(err)
	if errors.Is(err, store.ErrTellEmpty) {
		code = 2
	}
	return code, taskCommandMessage{cause: err, text: lang.Text(lang.Current(), err.Error())}
}
