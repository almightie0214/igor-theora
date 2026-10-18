package engine

import (
	"context"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
	"strings"
	"testing"
)

func approvedFixture(t *testing.T) *fixture {
	f := newFixture(t, oneTask(), nil)

	t.Cleanup(func() {
		if err := f.e.stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("ask_user", map[string]any{"question": "Run a host command?"})), nil
	})
	return f
}

func requestApproved(t *testing.T, f *fixture, argv []string) store.RunRequest {
	f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("request_run", map[string]any{"argv": argv, "reason": "Unblock the implementer"}),
			toolCall("escalate", map[string]any{"reason": "Approve this command", "to": "human"})), nil
	})
	f.until(func() bool {
		runs := runsAt(f.runs("t1"), "maestro")
		return len(runs) == 1 && runs[0].Status == "succeeded"
	})
	f.waitJobs()
	requests, err := f.db.RunRequests(f.ctx, ref(f.task("t1")))
	if err != nil || len(requests) != 1 || requests[0].Result != nil || requests[0].Approval != nil {
		t.Fatalf("requests: %+v %v", requests, err)
	}
	checkConsultHandover(t, f, true)
	for range 2 {
		f.tick()
	}
	if f.e.approved != nil || len(runsAt(f.runs("t1"), "maestro")) != 1 {
		t.Fatal("unapproved request started work")
	}
	return requests[0]
}

func decideApproved(t *testing.T, f *fixture, r store.RunRequest, approve bool) {
	if err := f.db.ApproveRun(f.ctx, r.Task, r.Seq, approve, "human"); err != nil {
		t.Fatal(err)
	}
}

func awaitApproved(t *testing.T, f *fixture) {
	if f.e.approved == nil {
		t.Fatal("approved job not started")
	}
	select {
	case err := <-f.e.approved.done:
		f.e.approved.done <- err
		if err != nil {
			t.Fatal(err)
		}
	case <-f.waitCtx.Done():
		t.Fatal("approved job did not finish")
	}
}

func approvedResult(t *testing.T, f *fixture, r store.RunRequest) store.RunResult {
	requests, err := f.db.RunRequests(f.ctx, r.Task)
	if err != nil || len(requests) != 1 || requests[0].Result == nil || requests[0].RunID != r.RunID {
		t.Fatalf("completed requests: %+v %v", requests, err)
	}
	messages, err := f.db.OperatorMessages(f.ctx, r.Task)
	runs := f.runs("t1")
	if err != nil || len(messages) == 0 {
		t.Fatalf("messages: %+v %v", messages, err)
	}
	message := messages[len(messages)-1]
	if message.RunID != runs[len(runs)-1].ID {
		t.Fatalf("message on run %d, latest=%d", message.RunID, runs[len(runs)-1].ID)
	}
	requireText(t, message.Payload, `"by":"engine"`, "# Approved run")
	events, err := f.db.Events(f.ctx, r.RunID)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, event := range events {
		for _, key := range []string{"run_request", "run_approval", "run_result"} {
			if strings.Contains(event.Payload, `"`+key+`":`) {
				order = append(order, key)
			}
		}
	}
	if strings.Join(order, ",") != "run_request,run_approval,run_result" {
		t.Fatalf("note order on blocking run: %v", order)
	}
	return *requests[0].Result
}
