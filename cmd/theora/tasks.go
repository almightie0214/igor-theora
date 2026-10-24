package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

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
		return addGoal(ctx, s, path, project, a.issues, a.stderr, a.wakeAt)
	case "goal stop", "goal start":
		return goalStopCommand(ctx, s, a, out)
	case "goal issue":
		return goalIssueCommand(ctx, s, a, project, out, a.stderr)
	case "goal close":
		return closeGoalCommand(ctx, s, a, out)
	case "goal revert":
		return goalRevertCommand(ctx, s, a, out, openRevertRepository)
	case "task approve":
		return taskApproveCommand(ctx, s, a, out)
	case "task retry", "task answer", "task tell", "task grant":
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
	connectProjectWake(a.project, a.wakeAt)
	_, err = fmt.Fprintf(out, lang.Text(lang.Current(), "Closed %d tasks\n"), count)
	return resultCode(err), err
}

func addGoal(ctx context.Context, s *store.Store, path, project string, issues *goalIssues, stderr io.Writer, addresses ...string) (int, error) {
	return addGoalFromGit(ctx, s, path, project, issues, stderr, consoleGitMetadata, addresses...)
}

func addGoalFromGit(ctx context.Context, s *store.Store, path, project string, issues *goalIssues, stderr io.Writer, metadata gitMetadata, addresses ...string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 1, fmt.Errorf("read goal: %w", err)
	}
	goal, tasks, edges, err := graph.ParseGoalSpec(data)
	if err != nil {
		return 2, goalSpecErrorFromGit(ctx, project, data, err, metadata)
	}
	err = issueService(project, issues).register(ctx, s, goal, tasks, edges, stderr)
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
	}
	return resultCode(err), err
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

func taskApproveCommand(ctx context.Context, s *store.Store, a arguments, out io.Writer) (int, error) {
	ref, err := resolveTaskArg(ctx, s, a.values[0])
	if err != nil {
		return 2, err
	}
	if a.seq < 0 {
		return 2, errors.New("seq must be positive")
	}
	if a.seq == 0 {
		requests, err := s.RunRequests(ctx, ref)
		if err != nil {
			return 1, err
		}
		for _, request := range requests {
			if request.Approval == nil && request.Result == nil {
				argv, _ := json.Marshal(request.Argv)
				if _, err := fmt.Fprintf(out, "seq: %d\nargv: %s\n%s\n", request.Seq, argv, request.Reason); err != nil {
					return 1, err
				}
			}
		}
		return 1, nil // Display is not consent; require the displayed seq explicitly.
	}
	err = s.ApproveRun(ctx, ref, a.seq, !a.deny, "human")
	if err == nil {
		connectProjectWake(a.project, a.wakeAt)
	}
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
	if a.command == "task tell" {
		err = s.Tell(ctx, ref, a.values[1], "human")
	} else if a.command == "task grant" {
		err = s.GrantBudget(ctx, ref, a.values[1], "human")
	} else if a.command == "task answer" {
		err = s.Answer(ctx, ref, a.values[1], "human")
	} else {
		err = s.Retry(ctx, ref, "human")
	}
	if err == nil {
		connectProjectWake(a.project, a.wakeAt)
		return 0, nil
	}
	code := resultCode(err)
	if errors.Is(err, store.ErrTellEmpty) || errors.Is(err, store.ErrAnswerEmpty) {
		code = 2
	}
	return code, taskCommandMessage{cause: err, text: lang.Text(lang.Current(), err.Error())}
}
