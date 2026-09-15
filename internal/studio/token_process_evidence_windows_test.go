package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
)

func TestTokenObservationReadsProcessOwnerReceipt(t *testing.T) {
	_, s, c := oauthDispatchFixture(t)
	p := processReceipt{Run: c.Run, Invocation: "process-inv", Call: "process-call", Status: ToolSucceeded, Exited: true, DrainComplete: true, DescendantsCleared: true, Stdout: []byte("completed process output")}
	raw, _ := json.Marshal(p)
	if _, err := s.db.Exec(`INSERT INTO studio_process_calls VALUES(?,?,?)`, c.Run, p.Call, raw); err != nil {
		t.Fatal(err)
	}
	call := InvocationToolCall{ID: p.Call, Invocation: p.Invocation, Name: "process.run"}
	err := s.transaction(context.Background(), func(tx *sql.Tx) error {
		result, err := tokenToolReceipt(context.Background(), tx, c.Run, call)
		if err != nil {
			return err
		}
		if result.Status != ToolSucceeded || result.Invocation != p.Invocation || len(result.Output) == 0 {
			t.Fatal(result)
		}
		wrong := call
		wrong.Invocation = "foreign"
		if _, err := tokenToolReceipt(context.Background(), tx, c.Run, wrong); err == nil {
			t.Fatal("foreign invocation receipt accepted")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
