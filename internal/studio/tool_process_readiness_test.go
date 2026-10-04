package studio

import (
	"context"
	"errors"
	"runtime"
	"testing"
)

func TestProcessReadinessUsesExactCallBeforeAndAfterReservation(t *testing.T) {
	for _, revoke := range []bool{false, true} {
		t.Run(map[bool]string{false: "execute", true: "revoke"}[revoke], func(t *testing.T) {
			s, c := processFixture(t)
			call := ToolCall{Lane: c.Lane, Run: c.Run, Invocation: c.Invocation, ID: c.Call, Tool: "process.run", Executable: c.Executable, Args: c.Args}
			var ready, approved int
			reserved := false
			blocked := errors.New("operation no longer authorized")
			authority := ToolEffectAuthority{
				Current: func(context.Context, ProcessApproval) error { approved++; return nil },
				ProcessReady: func(_ context.Context, id string) error {
					ready++
					if id != string(c.Run)+"-"+c.Call {
						t.Fatal("wrong exact process identity", id)
					}
					if revoke && reserved {
						return blocked
					}
					return nil
				},
				WithEffect: func(_ context.Context, id string, execute func() (bool, error)) error {
					if id != string(c.Run)+"-"+c.Call {
						t.Fatal(id)
					}
					reserved = true
					_, err := execute()
					return err
				},
			}
			if err := s.preflightProcessTool(t.Context(), call, &authority); err != nil {
				t.Fatal(err)
			}
			result, err := s.dispatchTool(t.Context(), call, &authority)
			if revoke {
				if !errors.Is(err, blocked) || ready != 2 || approved != 1 {
					t.Fatal(ready, approved, result.Status, err)
				}
				var count int
				if err := s.db.QueryRow(`SELECT count(*) FROM studio_process_calls WHERE run_id=?`, c.Run).Scan(&count); err != nil || count != 0 {
					t.Fatal("revoked process created intent", count, err)
				}
			} else if err != nil || ready != 3 || approved != 3 || (runtime.GOOS == "windows" && result.Status != ToolSucceeded) || (runtime.GOOS != "windows" && result.Status != ToolEffectUnknown) {
				t.Fatal(ready, approved, result.Status, err)
			}
		})
	}
}
