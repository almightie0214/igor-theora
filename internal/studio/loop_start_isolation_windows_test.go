package studio

import (
	"errors"
	"testing"
)

func TestNewExecutionClaimCannotDispatchOldAgentRun(t *testing.T) {
	f := checkpointBeforeFourthTool(t)
	f.reopen(t)
	f.claim.RunID = "new-start-execution"
	_, err := NewAgentExecutor(f.store, f.port).ExecuteCodex(t.Context(), f.command, f.executor)
	if !errors.Is(err, ErrConflict) || f.sends != 4 {
		t.Fatal("new Start claim dispatched old AgentRun", f.sends, err)
	}
	assertCheckpointJournalCounts(t, f, 4, 3)
}
