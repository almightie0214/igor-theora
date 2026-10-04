package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func recoveryClaimFixture(t *testing.T, s *Store, c *LoopCommand, authority *ExecutionAuthority) *CallExecutionClaim {
	t.Helper()
	m, err := s.Manifest(context.Background(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	current := originExecutionClaim(m.Admission.Origin.WorkExecution)
	c.Claim = &current
	authority.Guard = func(_ context.Context, claim CallExecutionClaim, apply func() error) error {
		if claim != current {
			return ErrConflict
		}
		return apply()
	}
	return &current
}

// A fresh public executor cannot acquire an unfinished historical loop, including
// after reopening storage. Its attempt must not change any execution evidence.
func assertPublicLoopReplayRejected(t *testing.T, s *Store, c LoopCommand, port ExecutionAuthority, executor *CodexExecutor) {
	t.Helper()
	before := executionEvidenceSnapshot(t, s)
	reopened, err := OpenStore(t.Context(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Shutdown()
	original := executor.store
	executor.store = reopened
	defer func() { executor.store = original }()
	c.OnWaiting = nil
	if _, err := NewAgentExecutor(reopened, port).ExecuteCodex(t.Context(), c, executor); !errors.Is(err, ErrConflict) {
		t.Fatal("new public executor restarted an unfinished execution", err)
	}
	if after := executionEvidenceSnapshot(t, s); !bytes.Equal(before, after) {
		t.Fatal("rejected public replay changed execution evidence")
	}
}

func executionEvidenceSnapshot(t *testing.T, s *Store) []byte {
	t.Helper()
	var snapshot []any
	for _, table := range []string{"studio_loops", "studio_tool_calls", "studio_tool_consumptions", "studio_progress", "studio_budget_accounts", "studio_http_responses", "studio_http_intents"} {
		rows, err := s.db.Query("SELECT * FROM " + table + " ORDER BY rowid")
		if err != nil {
			t.Fatal(err)
		}
		columns, err := rows.Columns()
		if err != nil {
			rows.Close()
			t.Fatal(err)
		}
		for rows.Next() {
			values, dest := make([]any, len(columns)), make([]any, len(columns))
			for i := range values {
				dest[i] = &values[i]
			}
			if err := rows.Scan(dest...); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			snapshot = append(snapshot, values)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		rows.Close()
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
