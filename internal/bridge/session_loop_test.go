package bridge

import (
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestSessionErrorClearsOnlyAfterSameNodeResult(t *testing.T) {
	s := &developmentSession{}
	failed := sessionResult{Request: flow.ExecutionRequest{Node: "failed-node", RunID: "failed-run"}, Result: flow.DispatchResult{Err: errors.New("failed result")}}
	s.record("result", &failed, nil, 1)
	sibling := sessionResult{Request: flow.ExecutionRequest{Node: "sibling", RunID: "sibling-run"}}
	s.record("result", &sibling, nil, 1)
	if observation := s.observe(); observation.LastError != "failed result" || observation.lastErrorNode != "failed-node" {
		t.Fatal("retry claim or sibling success hid the failed node", observation)
	}
	retried := sessionResult{Request: flow.ExecutionRequest{Node: "failed-node", RunID: "retry-run"}}
	s.record("result", &retried, nil, 0)
	if observation := s.observe(); observation.LastError != "" || observation.lastErrorNode != "" {
		t.Fatal("successful retry did not clear its prior error", observation)
	}
}
