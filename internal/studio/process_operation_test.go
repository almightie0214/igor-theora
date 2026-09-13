package studio

import (
	"context"
	"errors"
	"testing"
)

func TestProcessOperationAdmissionFailureHasNoEffect(t *testing.T) {
	s, c := processFixture(t)
	ctx := withWorkspaceObservation(context.Background())
	call := ToolCall{Lane: c.Lane, Run: c.Run, Invocation: c.Invocation, ID: c.Call, Tool: "process.run", Executable: c.Executable, Args: c.Args}
	denied := false
	settled := false
	authority := &ProcessToolAuthority{Current: func(context.Context, ProcessApproval) error {
		if denied {
			return ErrProcessAuthority
		}
		return nil
	}, WithEffect: func(_ context.Context, _ string, execute func() (bool, error)) error {
		// Approval can expire while waiting for the shared resource.
		denied = true
		var err error
		settled, err = execute()
		return err
	}}
	_, err := s.dispatchTool(ctx, call, authority)
	if !settled || !errors.Is(err, ErrProcessAuthority) {
		t.Fatal("known pre-start refusal became an unknown shared effect", settled, err)
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_process_calls`).Scan(&count); err != nil || count != 0 {
		t.Fatal("pre-start refusal created a process intent", count, err)
	}
}
