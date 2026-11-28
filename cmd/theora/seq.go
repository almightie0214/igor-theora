package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// goalDefaultPrefix labels Goals of a project that has no registered prefix.
const goalDefaultPrefix = "G"

type goalNumberSet struct {
	prefix string
	others map[string]string
	err    error
}

func goalNumbers(project ...string) goalNumberSet {
	registry, err := projectRegistryRead()
	numbers := goalNumberSet{prefix: goalDefaultPrefix, others: map[string]string{}, err: err}
	for _, entry := range registry.Projects {
		if len(project) > 0 && sameProjectPath(project[0], entry.Path) {
			numbers.prefix = entry.Prefix
		} else {
			numbers.others[entry.Prefix] = entry.Name
		}
	}
	return numbers
}

func (n goalNumberSet) Label(seq int) string {
	return fmt.Sprintf("%s-%d", n.prefix, seq)
}

type unknownSeq struct{ message string }

func (e *unknownSeq) Error() string { return e.message }

func commandCode(err error) int {
	var miss *unknownSeq
	if errors.As(err, &miss) {
		return 2
	}
	return resultCode(err)
}

func displayNumber(text, prefix string) (int, bool) {
	if len(text) < len(prefix)+2 || !strings.EqualFold(text[:len(prefix)], prefix) || text[len(prefix)] != '-' {
		return 0, false
	}
	rest := text[len(prefix)+1:]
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

var seqNumberPattern = regexp.MustCompile(`^[A-Za-z]{1,3}-[1-9][0-9]*$`)

func isTaskArgFormat(text string) bool {
	_, ok := displayNumber(text, "T")
	return ok
}

func isGoalArgFormat(text string) bool {
	if !seqNumberPattern.MatchString(text) {
		return false
	}
	prefix, _, _ := strings.Cut(strings.ToUpper(text), "-")
	return prefix != "T"
}

func resolveGoalArg(ctx context.Context, s *store.Store, numbers goalNumberSet, text string) (string, error) {
	language := lang.Current()
	if !seqNumberPattern.MatchString(text) {
		return "", &unknownSeq{message: "unknown goal " + text}
	}
	prefix, _, _ := strings.Cut(strings.ToUpper(text), "-")
	if prefix == "T" {
		return "", &unknownSeq{message: fmt.Sprintf(lang.Text(language, "unknown goal %s (이 프로젝트의 Goal 번호는 %s-<n>)"), text, numbers.prefix)}
	}
	if prefix == goalDefaultPrefix {
		seq, valid := displayNumber(text, goalDefaultPrefix)
		if !valid {
			return "", &unknownSeq{message: "unknown goal " + strings.ToUpper(text)}
		}
		goal, err := s.GoalBySeq(ctx, seq)
		if errors.Is(err, store.ErrGoalNotFound) {
			return "", &unknownSeq{message: "unknown goal " + strings.ToUpper(text)}
		}
		return goal.ID, err
	}
	if numbers.err != nil {
		return "", fmt.Errorf(lang.Text(language, "Goal 번호 접두를 확인하지 못했다: %w (G-<n>으로 지정하거나 ~/.theora/projects.json을 고친다)"), numbers.err)
	}
	if prefix != numbers.prefix {
		if name := numbers.others[prefix]; name != "" {
			return "", &unknownSeq{message: fmt.Sprintf(lang.Text(language, "%s은 프로젝트 %s의 Goal 번호다 (--project로 그 프로젝트를 지정)"), text, name)}
		}
		return "", &unknownSeq{message: fmt.Sprintf(lang.Text(language, "unknown goal %s (이 프로젝트의 Goal 번호는 %s-<n>)"), text, numbers.prefix)}
	}
	seq, valid := displayNumber(text, numbers.prefix)
	var (
		goal graph.Goal
		err  error
	)
	if valid {
		goal, err = s.GoalBySeq(ctx, seq)
	}
	if !valid || errors.Is(err, store.ErrGoalNotFound) {
		return "", &unknownSeq{message: "unknown goal " + strings.ToUpper(text)}
	}
	return goal.ID, err
}

func resolveTaskArg(ctx context.Context, s *store.Store, numbers goalNumberSet, text string) (graph.TaskRef, error) {
	if seq, numbered := displayNumber(text, "T"); numbered {
		task, err := s.TaskBySeq(ctx, seq)
		if errors.Is(err, store.ErrTaskNotFound) {
			return graph.TaskRef{}, &unknownSeq{message: fmt.Sprintf("unknown task T-%d", seq)}
		}
		return graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, err
	}
	goalText, taskText, ok := strings.Cut(text, "/")
	if !ok || strings.Contains(taskText, "/") {
		return graph.TaskRef{}, &unknownSeq{message: "expected T-<m> or <goal>/T-<m>"}
	}
	goalID, err := resolveGoalArg(ctx, s, numbers, goalText)
	if err != nil {
		return graph.TaskRef{}, err
	}
	taskSeq, ok := displayNumber(taskText, "T")
	if !ok {
		return graph.TaskRef{}, &unknownSeq{message: "unknown task " + text}
	}
	return graph.TaskRef{GoalID: goalID, ID: graph.TaskID(taskSeq)}, nil
}
