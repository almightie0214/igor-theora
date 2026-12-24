package main_test

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// taskAdd asks to register one Task of the fields.
func taskAdd(fields ...any) codex.Item {
	return testdir.Call("task_add", "tasks", []any{taskSpec(fields...)})
}

func taskSpec(fields ...any) map[string]any {
	spec := map[string]any{}
	for i := 0; i < len(fields); i += 2 {
		spec[fields[i].(string)] = fields[i+1]
	}
	return spec
}

func taskProposal(more ...string) codex.Response {
	var tasks []any
	for _, title := range append([]string{"Index publication"}, more...) {
		tasks = append(tasks, taskSpec("title", title, "base", "main", "outcome", "Publish the index", "criteria", []map[string]string{{"text": "The index is complete", "verify": "review"}}, "out_of_scope", []string{"Editing chapters"}))
	}
	return testdir.CallReply("task_add", "tasks", tasks)
}

// Behavior 19: asking for work with an incomplete specification brings a question about the missing criterion before approval.
func TestSRTTaskMissingCriterionQuestion(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	p := taskSetup(t)
	const question = "Which chapters must the index include?"
	model := testdir.ModelServer(t, testdir.ByModel(map[string]testdir.Answer{
		"chat":   testdir.Steps(testdir.Fixed(taskProposal()), chatToolReply(t, "", testdir.Text(question), question)),
		"review": testdir.Turns(testdir.CallReply("verdict", "missing", []string{"1. " + question})),
	}))
	c := startConsole(t, p.home, p.profile, model)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := c.events(ctx, "")
	path := c.createConversation(p.repo, "Prepare a complete index.")
	waitConsole(t, events, "the missing chapter criterion", func() bool {
		v := c.view(path)
		if v.Pending != nil {
			t.Fatal("asked for approval before the chapter list was clarified")
		}
		for _, i := range v.Items {
			if i.Kind == "assistant" && strings.Contains(i.Text, "Which chapters") {
				return true
			}
		}
		return false
	})
}
