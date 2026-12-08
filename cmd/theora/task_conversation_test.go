package main_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func taskProposal() codex.Response {
	return testdir.TaskReply(testdir.TaskCall("task_add", "base", "main", "outcome", "Publish the index", "criteria", []map[string]string{{"text": "The index is complete", "verify": "review"}}, "out_of_scope", []string{"Editing chapters"}))
}

// Behavior 19: asking for work with an incomplete specification brings a question about the missing criterion before approval.
func TestTaskMissingCriterionQuestion(t *testing.T) {
	t.Parallel()
	p := taskSetup(t)
	const question = "Which chapters must the index include?"
	model := testdir.ModelServer(t, func(_ *http.Request, q codex.Request) (codex.Response, error) {
		if taskTool(q, "verdict") {
			return testdir.TaskReply(testdir.TaskCall("verdict", "missing", []string{"1. " + question})), nil
		}
		for _, i := range q.Items {
			if i.Kind == "function_call_output" && strings.Contains(i.Output, question) {
				return taskText(question), nil
			}
		}
		return taskProposal(), nil
	})
	c := startConsole(t, p.home, p.profile, model)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := c.events(ctx, "")
	path := c.createConversation(p.repo, "Prepare a complete index.")
	waitConsole(t, events, "the missing chapter criterion", func() bool {
		var v conversation.View
		c.get(path, &v)
		if v.Pending != nil {
			t.Fatal("asked for approval before the chapter list was clarified")
		}
		if v.Status == "error" {
			t.Fatal(v.Error)
		}
		for _, i := range v.Items {
			if i.Kind == "assistant" && strings.Contains(i.Text, "Which chapters") {
				return true
			}
		}
		return false
	})
}
