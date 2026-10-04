package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/internal/nativeprocess"
)

func TestProcessCleanupErrorSeparatesLifetimeFromOutcome(t *testing.T) {
	joined := processReceipt{PID: 123, Activated: true, Exited: true, DescendantsCleared: true, DrainComplete: true, Status: ToolEffectUnknown, StopReason: "cancelled"}
	cases := []struct {
		name       string
		receipt    processReceipt
		incomplete bool
	}{
		{"not-started", processReceipt{Status: ToolFailed}, false},
		{"joined-unknown", joined, false},
		{"live", processReceipt{PID: 123, Activated: true, Status: ToolEffectUnknown}, true},
	}
	for _, field := range []string{"exit", "descendants", "drain", "wait-error", "descendant-error", "signal-error", "suspended"} {
		r := joined
		want := true
		switch field {
		case "exit":
			r.Exited = false
		case "descendants":
			r.DescendantsCleared = false
		case "drain":
			r.DrainComplete = false
		case "wait-error":
			r.WaitError = "unproved"
		case "descendant-error":
			r.DescendantError = "unproved"
		case "signal-error":
			r.SignalError = "signal failed before join"
			want = false
		case "suspended":
			r.Activated = false
			want = false
		}
		cases = append(cases, struct {
			name       string
			receipt    processReceipt
			incomplete bool
		}{field, r, want})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := errors.Is(processCleanupError(tc.receipt), nativeprocess.ErrCleanupIncomplete); got != tc.incomplete {
				t.Fatal("cleanup classification", got)
			}
			if errors.Is(structuralProcessComplete(tc.receipt), nativeprocess.ErrCleanupIncomplete) {
				t.Fatal("historical gate validation created live cleanup authority")
			}
		})
	}
}

func TestHistoricalIncompleteProcessDoesNotCreateLiveCleanupError(t *testing.T) {
	s, c := processFixture(t)
	current := func(context.Context, ProcessApproval) error { return nil }
	p, err := s.spawnProcess(t.Context(), c, current)
	if err != nil {
		t.Fatal(err)
	}
	p.Status, p.Exited, p.DescendantsCleared, p.DrainComplete = ToolEffectUnknown, false, false, false
	raw, _ := json.Marshal(p)
	if _, err := s.db.Exec(`UPDATE studio_process_calls SET receipt=? WHERE run_id=? AND call_id=?`, raw, c.Run, c.Call); err != nil {
		t.Fatal(err)
	}
	s, err = OpenStore(t.Context(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.spawnProcess(t.Context(), c, current)
	if err != nil {
		t.Fatal("historical receipt acquired live cleanup authority", err)
	}
	retained, _ := json.Marshal(again)
	if !bytes.Equal(raw, retained) {
		t.Fatal("historical process receipt changed")
	}
	if _, err := gitOwnerProcessResult(gitOwnerStep{Name: "history"}, p); !errors.Is(err, ErrGitOwnerUnknown) || errors.Is(err, nativeprocess.ErrCleanupIncomplete) {
		t.Fatal("historical Git uncertainty became live occupancy", err)
	}
}
