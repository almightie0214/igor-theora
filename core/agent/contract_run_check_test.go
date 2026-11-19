package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
)

func checkSubmitExecutionReferences(t *testing.T) {
	for _, lane := range []bool{false, true} {
		t.Run(fmt.Sprint(lane), func(t *testing.T) {
			s, p := testSpec(t, response(call("submit", `{"summary":"first","tests_run":["not recorded"]}`)), response(call("submit", `{"summary":"fixed","tests_run":["42/check"]}`)))
			s.Lane = lane
			var received [][]string
			s.CheckTestsRun = func(_ context.Context, refs []string) error {
				received = append(received, refs)
				if !reflect.DeepEqual(refs, []string{"42/check"}) {
					return errors.New("tests_run requires recorded execution")
				}
				return nil
			}
			r, err := Run(t.Context(), s)
			if err != nil || r.Submit == nil || r.Submit.Summary != "fixed" || len(p.requests) != 2 || len(received) != 2 {
				t.Fatalf("result=%+v err=%v refs=%v", r, err, received)
			}
			if out := skillOutput(t, p.requests[1].Items, "submit"); !strings.Contains(out, "tool_error: submit tests_run rejected: tests_run requires recorded execution") {
				t.Fatal(out)
			}
		})
	}
}

func checkReviewExecutionTools(t *testing.T) {
	first := call("diff", `{"from":"start"}`)
	first.CallID = "from-start"
	last := call("diff", `{"from":"end"}`)
	last.CallID = "from-end"
	s, p := testSpec(t, response(first, last, call("read_output", `{"call_id":"42/check"}`)), response(roleEnd("reviewer")))
	s.Role, s.BaseCommit, s.CandidateCommit = "reviewer", "base", "candidate"
	s.DiffBases, s.OutputDir = []string{"start", "end"}, t.TempDir()
	var ranges []string
	s.executor = &scriptedExecutor{git: func(argv []string) (string, error) {
		for _, arg := range argv {
			if strings.HasSuffix(arg, "..candidate") {
				ranges = append(ranges, arg)
				return "patch " + arg, nil
			}
		}
		return "", errors.New("unexpected diff argv")
	}}
	s.ReadOutput = func(ref string) (string, error) {
		if ref != "42/check" {
			return "", errors.New("wrong reference")
		}
		return "recorded output", nil
	}
	r, err := Run(t.Context(), s)
	if err != nil || r.Review == nil || !reflect.DeepEqual(ranges, []string{"start..candidate", "end..candidate"}) {
		t.Fatalf("result=%+v ranges=%v err=%v", r, ranges, err)
	}
	for id, want := range map[string]string{"from-start": "patch start..candidate", "from-end": "patch end..candidate", "read_output": "1: recorded output"} {
		if out := skillOutput(t, p.requests[1].Items, id); !strings.Contains(out, want) {
			t.Fatal(id, out)
		}
	}
}

func assertRecordedRunCheck(t *testing.T, events []EventRecord, want RunCheck, ref string) {
	t.Helper()
	for _, event := range events {
		if event.Kind != ToolResult {
			continue
		}
		var value struct {
			CallID string    `json:"call_id"`
			Check  *RunCheck `json:"run_check"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &value); err != nil {
			t.Fatal(err)
		}
		if value.CallID != "run" {
			continue
		}
		if value.Check == nil || value.Check.CallID == "" {
			t.Fatal("missing execution observation")
		}
		want.CallID = value.Check.CallID
		if ref != RunReference("42", value.Check.CallID) || !reflect.DeepEqual(*value.Check, want) {
			t.Fatalf("check=%+v want=%+v", value.Check, want)
		}
		return
	}
	t.Fatal("run observation not recorded")
}

func checkRunObservations(t *testing.T) {
	for _, lane := range []bool{false, true} {
		for _, cli := range []bool{false, true} {
			for _, missing := range []bool{false, true} {
				t.Run(fmt.Sprintf("lane=%t/cli=%t/missing=%t", lane, cli, missing), func(t *testing.T) {
					first := response(call("run", `{"argv":["node","check.mjs"]}`))
					first.Agent = cli
					s, p := testSpec(t, first, response(roleEnd("implementer")))
					s.RunID, s.Lane = "42", lane
					var order []string
					want := RunCheck{Argv: []string{"node", "check.mjs"}, ExitCode: 7, StartTree: "start", EndTree: "end", OtherWriters: []string{"43"}}
					if missing {
						want.StartTree, want.EndTree = "", ""
					}
					s.ObserveRun = func(context.Context) func(context.Context) RunCheck {
						order = append(order, "start")
						return func(context.Context) RunCheck {
							order = append(order, "end")
							return RunCheck{StartTree: want.StartTree, EndTree: want.EndTree, OtherWriters: want.OtherWriters}
						}
					}
					s.executor = &scriptedExecutor{run: func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
						order = append(order, "command")
						return gate.CommandResult{ExitCode: 7, Stdout: []byte(strings.Repeat("output", 20000))}, nil
					}}
					events := cliEvents(&s)
					r, err := Run(t.Context(), s)
					if err != nil || r.Submit == nil || strings.Join(order, ",") != "start,command,end" {
						t.Fatalf("result=%+v err=%v order=%v", r, err, order)
					}
					out := skillOutput(t, p.requests[1].Items, "run")
					if len(out) > toolOutputLimit || issuedRunReference(out) == "" {
						t.Fatalf("output tail=%q", out[max(0, len(out)-100):])
					}
					assertRecordedRunCheck(t, *events, want, issuedRunReference(out))
				})
			}
		}
	}
}
