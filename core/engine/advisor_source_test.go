package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
)

func checkAdvisorSourceIdentity(t *testing.T) {
	for _, test := range []struct{ name, source, kind, body string }{
		{"decision as question", "decision", "question", ""},
		{"question as decision", "question", "decision", ""},
		{"replaced decision body", "decision", "decision", "a different choice"},
		{"replaced question body", "question", "question", "a different question"},
		{"response", "model_response", "decision", ""},
		{"other note", `{"note":"not a request"}`, "question", ""},
		{"empty decision", `{"decision":{}}`, "decision", ""},
		{"wrong decision owner", "other owner", "decision", ""},
		{"empty question", `{"advisor_question":" "}`, "question", ""},
		{"wrong question type", `{"advisor_question":{}}`, "question", ""},
		{"both kinds", `{"decision":{},"advisor_question":"question"}`, "question", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			f, a, _, _ := advisorFixture(t)
			request := advisorSource(t, f, a, "decision", "recorded decision")
			switch test.source {
			case "decision":
			case "question":
				request = advisorSource(t, f, a, "question", "recorded question")
			case "other owner":
				request = advisorEventSource(t, f, a, strings.Replace(request.Body, `"task":"t1"`, `"task":"other-task"`, 1))
			default:
				request = advisorEventSource(t, f, a, test.source)
			}
			request.Kind = test.kind
			if test.body != "" {
				request.Body = test.body
			}
			before, err := f.db.ScreenLastSeq(f.ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.db.StartAdvisor(f.ctx, a.runID, request.ID, request.Kind, request.Body, f.clock.Now()); err == nil {
				t.Fatal("invalid first source was accepted", request)
			}
			after, err := f.db.ScreenLastSeq(f.ctx)
			if err != nil || after != before || len(laneRows(t, f, a.runID)) != 0 {
				t.Fatal("rejected source left a child or note", before, after, err)
			}
		})
	}
}

func advisorEventSource(t *testing.T, f *fixture, a *attemptState, payload string) agent.AdviceRequest {
	kind := "note"
	if payload == "model_response" {
		kind = payload
		data, _ := json.Marshal(response())
		payload = string(data)
	}
	if err := f.db.AppendEvent(f.ctx, a.runID, kind, payload, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	events, err := f.db.Events(f.ctx, a.runID)
	if err != nil {
		t.Fatal(err)
	}
	return agent.AdviceRequest{ID: events[len(events)-1].Seq, Body: payload}
}
