package main

import (
	"context"
	"io"
	"strings"

	"github.com/almightie0214/igor-theora/core/store"
)

func goalStopCommand(ctx context.Context, s *store.Store, a arguments, out io.Writer) (int, error) {
	id, err := resolveGoalArg(ctx, s, goalNumbers(a.project), a.values[0])
	if err != nil {
		return commandCode(err), err
	}
	return executionCommand(ctx, s, a.project, "goal", strings.TrimPrefix(a.command, "goal "), id, out)
}
