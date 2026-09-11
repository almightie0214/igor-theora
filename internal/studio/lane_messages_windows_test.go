package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestLaneMessagesReachNextInvocationOnly(t *testing.T) {
	s, c, reserve := productionRouteSetup(t, false)
	ctx := context.Background()
	var wires []guidanceWire
	var during, late LaneMessageReceipt
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var wire guidanceWire
		if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
			t.Error(err)
		}
		wires = append(wires, wire)
		command := LaneMessageCommand{Lane: c.Lane, Run: c.Run, Command: "during", Kind: "note", Body: "LANE_NOTE_NEXT_BOUNDARY"}
		if len(wires) == 1 {
			var err error
			during, err = s.SubmitLaneMessage(ctx, command)
			if err != nil {
				t.Error(err)
			}
			fmt.Fprint(w, codecStream())
			return
		}
		command.Command, command.Body = "late", "LANE_NOTE_AFTER_FINAL"
		var err error
		late, err = s.SubmitLaneMessage(ctx, command)
		if err != nil {
			t.Error(err)
		}
		fmt.Fprint(w, nativeFinalStream())
	}))
	defer server.Close()
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	executor.transport.endpoint = server.URL
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "message-boundary", WindowSteps: 8}}
	result, err := NewAgentExecutor(s, reserve).ExecuteCodex(ctx, command, executor)
	if err != nil || result.Outcome != "completed" || len(wires) != 2 {
		t.Fatalf("%+v wires=%d err=%v", result, len(wires), err)
	}
	assertMessageWires(t, wires)
	if during.State != "waiting" || late.State != "waiting" {
		t.Fatal(during, late)
	}
	assertMessageLoopReopen(t, s, command, result, reserve, executor.port)
	if len(wires) != 2 {
		t.Fatal("loop replay dispatched again")
	}
}

func assertMessageWires(t *testing.T, wires []guidanceWire) {
	t.Helper()
	first, _ := json.Marshal(wires[0])
	second, _ := json.Marshal(wires[1])
	if strings.Contains(string(first), "LANE_NOTE") || strings.Count(string(second), "LANE_NOTE_NEXT_BOUNDARY") != 1 || strings.Contains(string(second), "LANE_NOTE_AFTER_FINAL") {
		t.Fatal("message injected into wrong turn")
	}
	if wires[0].Instructions != wires[1].Instructions || !reflect.DeepEqual(wires[0].Tools, wires[1].Tools) {
		t.Fatal("message changed authority")
	}
}

func assertMessageLoopReopen(t *testing.T, s *Store, command LoopCommand, result LoopResult, reserve ReservationPort, port DispatchPort) {
	t.Helper()
	ctx := context.Background()
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	receipts, err := reopened.QueryLaneMessages(ctx, command.Lane, command.Run, 0, 100)
	if err != nil || len(receipts) != 2 || receipts[0].State != "invocation_received" || receipts[0].Invocation != string(command.Run)+"-inv-2" || receipts[1].State != "rejected" {
		t.Fatal(receipts, err)
	}
	replay, err := NewAgentExecutor(reopened, reserve).ExecuteCodex(ctx, command, NewCodexExecutor(reopened, port))
	if (err != nil && !errors.Is(err, ErrConflict)) || (err == nil && !reflect.DeepEqual(result, replay)) {
		t.Fatal("loop replay dispatched again", err)
	}
}
