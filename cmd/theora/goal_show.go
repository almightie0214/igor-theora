package main

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"slices"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func goalShowCommand(ctx context.Context, project, text string, design bool, out io.Writer) (code int, err error) {
	s, err := store.OpenReadOnly(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return 1, err
	}
	defer func() {
		err = errors.Join(err, s.Close())
		if code == 0 && err != nil {
			code = 1
		}
	}()
	id, err := resolveGoalArg(ctx, s, goalNumbers(project), text)
	if err != nil {
		return commandCode(err), err
	}
	goals, err := s.Goals(ctx)
	if err != nil {
		return 1, err
	}
	if !slices.ContainsFunc(goals, func(g graph.Goal) bool { return g.ID == id }) {
		return 2, &unknownSeq{message: "unknown goal " + text}
	}
	goal, tasks, edges, err := s.GoalCard(ctx, id)
	if err != nil {
		return 1, err
	}
	if design {
		_, err = io.WriteString(out, goal.Design)
		return resultCode(err), err
	}
	card, err := graph.FormatGoalCard(goal, tasks, edges)
	if err != nil {
		return 1, err
	}
	_, err = io.WriteString(out, card)
	return resultCode(err), err
}
