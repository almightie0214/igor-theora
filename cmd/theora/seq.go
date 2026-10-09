package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type unknownSeq struct {
	kind string
	seq  int
}

func (e *unknownSeq) Error() string {
	prefix := "G"
	if e.kind == "task" {
		prefix = "T"
	}
	return fmt.Sprintf("unknown %s %s-%d", e.kind, prefix, e.seq)
}

func commandCode(err error) int {
	var miss *unknownSeq
	if errors.As(err, &miss) {
		return 2
	}
	return resultCode(err)
}

func displayNumber(text, prefix string) (int, bool) {
	if len(text) < 3 || !strings.EqualFold(text[:1], prefix) || text[1] != '-' {
		return 0, false
	}
	rest := text[2:]
	if rest[0] < '1' || rest[0] > '9' {
		return 0, false
	}
	for _, c := range rest {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(rest)
	return n, err == nil
}

func resolveGoalArg(ctx context.Context, s *store.Store, text string) (string, error) {
	goal, err := s.Goal(ctx, text)
	if err == nil {
		return goal.ID, nil
	}
	if !errors.Is(err, store.ErrGoalNotFound) {
		return "", err
	}
	seq, numbered := displayNumber(text, "G")
	if !numbered {
		return text, nil
	}
	goal, err = s.GoalBySeq(ctx, seq)
	if errors.Is(err, store.ErrGoalNotFound) {
		return "", &unknownSeq{kind: "goal", seq: seq}
	}
	return goal.ID, err
}

func resolveTaskArg(ctx context.Context, s *store.Store, text string) (graph.TaskRef, error) {
	seq, numbered := displayNumber(text, "T")
	if !numbered {
		return taskReference(text)
	}
	task, err := s.TaskBySeq(ctx, seq)
	if errors.Is(err, store.ErrTaskNotFound) {
		return graph.TaskRef{}, &unknownSeq{kind: "task", seq: seq}
	}
	return graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, err
}
