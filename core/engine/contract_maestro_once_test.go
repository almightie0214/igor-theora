package engine

import (
	"errors"
	"testing"
)

func checkOnceDecision(t *testing.T, err error, action string) {
	var decision *ErrMaestroResult
	if !errors.As(err, &decision) || decision.Action != action {
		t.Fatalf("decision: %v", err)
	}
	if (action == "reply" || action == "answer") && decision.Text != "Use text" {
		t.Fatal(decision)
	}
	if (action == "escalate" || action == "close_goal") && decision.Reason != "Operator decision" {
		t.Fatal(decision)
	}
}
