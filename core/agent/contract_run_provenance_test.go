package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
)

func observedRunSpec(t *testing.T) Spec {
	s, _ := testSpec(t)
	s.RunID, s.RunOutputDir, s.ContextTokens = "57", t.TempDir(), 10000000
	s.ObserveRun = func(context.Context) func(context.Context) RunCheck {
		return func(context.Context) RunCheck { return RunCheck{} }
	}
	s.ReadOutput = func(ref string) (string, error) {
		run, id, err := ParseRunReference(ref)
		if err != nil || run != 57 {
			return "", errors.New("wrong execution scope")
		}
		return ReadRunOutput(s.RunOutputDir, id)
	}
	return s
}

func checkedIssuedReference(output string) (string, error) {
	ref := issuedRunReference(output)
	run, id, err := ParseRunReference(ref)
	if err != nil || run != 57 || id == "" || len(id) > 64 || len(output) > toolOutputLimit || strings.Count(output, ref) != 1 {
		return "", errors.New("execution reference was cut, repeated or missing")
	}
	return ref, nil
}

func checkReusedProviderRunID(t *testing.T) {
	s := observedRunSpec(t)
	source := strings.Repeat("provider", 11000)
	first, second := "", ""
	commands, joins, step := 0, 0, 0
	s.executor = &scriptedExecutor{run: func(_ context.Context, _ string, argv []string, _ gate.Options) (gate.CommandResult, error) {
		commands++
		return gate.CommandResult{Stdout: []byte(strings.Repeat(argv[1]+"\n", 15000) + argv[1] + " LAST")}, nil
	}}
	s.Join = func(context.Context) (string, error) {
		joins++
		if joins == 1 {
			return "joined", nil
		}
		return "", nil
	}
	s.CheckTestsRun = func(_ context.Context, refs []string) error {
		for _, ref := range refs {
			if ref != first {
				return errors.New("unexpected citation")
			}
		}
		return nil
	}
	events := cliEvents(&s)
	s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		turn := step
		step++
		switch turn {
		case 0, 2:
			if turn == 2 && req.Items[len(req.Items)-1].Output != "joined" {
				return codex.Response{}, errors.New("missing intermediate submit join")
			}
			arg := []string{"first", "second"}[turn/2]
			item := ruleCall("run", map[string]any{"argv": []string{"node", arg}})
			item.CallID = source
			return response(item), nil
		case 1:
			var err error
			first, err = checkedIssuedReference(req.Items[len(req.Items)-1].Output)
			if err != nil {
				return codex.Response{}, err
			}
			return response(ruleCall("submit", map[string]any{"summary": "join", "tests_run": []string{first}})), nil
		case 3:
			var err error
			second, err = checkedIssuedReference(req.Items[len(req.Items)-1].Output)
			if err != nil {
				return codex.Response{}, err
			}
			if first == second {
				return codex.Response{}, errors.New("provider ID rebound the execution reference")
			}
			return response(ruleCall("read_output", map[string]any{"call_id": first, "offset": 15000, "limit": 2})), nil
		case 4:
			if !strings.Contains(req.Items[len(req.Items)-1].Output, "first LAST") {
				return codex.Response{}, errors.New("first execution output replaced")
			}
			return response(ruleCall("read_output", map[string]any{"call_id": second, "offset": 15000, "limit": 2})), nil
		case 5:
			if !strings.Contains(req.Items[len(req.Items)-1].Output, "second LAST") {
				return codex.Response{}, errors.New("second execution output missing")
			}
			return response(roleEnd("implementer")), nil
		}
		return codex.Response{}, errors.New("unexpected turn")
	})
	result, err := Run(t.Context(), s)
	if err != nil || result.Submit == nil || step != 6 || commands != 2 || joins != 2 {
		t.Fatalf("err=%v steps=%d commands=%d joins=%d", err, step, commands, joins)
	}
	var ids []string
	for _, event := range *events {
		if event.Kind != ToolResult {
			continue
		}
		var value struct {
			ID    string    `json:"call_id"`
			Check *RunCheck `json:"run_check"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &value); err != nil {
			t.Fatal(err)
		}
		if value.Check != nil {
			if value.ID != source {
				t.Fatal("provider ID was rewritten")
			}
			ids = append(ids, value.Check.CallID)
		}
	}
	if len(ids) != 2 || RunReference("57", ids[0]) != first || RunReference("57", ids[1]) != second {
		t.Fatal("execution metadata diverged", ids)
	}
}

func checkBoundedOutputRenderers(t *testing.T) {
	body, notice := strings.Repeat("body", 20000), strings.Repeat("reference", 10000)
	for _, limit := range []int{-1, 0, 1, 10, 30, 100, toolOutputLimit} {
		for _, render := range []func() string{
			func() string { return clipOutput(body, limit) },
			func() string { return clipHeadTailNotice(body, limit, true, notice) },
		} {
			if out := render(); len(out) > max(0, limit) {
				t.Fatalf("limit=%d bytes=%d", limit, len(out))
			}
		}
	}
}

func checkCheckpointExecutionReferences(t *testing.T) {
	s := observedRunSpec(t)
	s.ContextTokens = 150000
	executor := snapshotExecutor()
	executions := 0
	executor.run = func(_ context.Context, _ string, argv []string, _ gate.Options) (gate.CommandResult, error) {
		executions++
		return gate.CommandResult{ExitCode: executions, Stdout: []byte(strings.Repeat("body\n", 15000) + argv[1] + " LAST")}, nil
	}
	s.executor = executor
	main, compactions := 0, 0
	var refs []string
	s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		if CheckpointRequest(req) {
			compactions++
			return deltaResponse(`{"notes":["kept"]}`), nil
		}
		if main == 3 && compactions == 0 {
			if resp, err := refuseWindow(req, 150000); err != nil {
				return resp, err
			}
			return codex.Response{}, errors.New("fixture did not reach the compaction boundary")
		}
		turn := main
		main++
		var resp codex.Response
		if turn < 3 {
			if turn > 0 {
				ref, err := checkedIssuedReference(req.Items[len(req.Items)-1].Output)
				if err != nil {
					return resp, err
				}
				refs = append(refs, ref)
			}
			item := ruleCall("run", map[string]any{"argv": []string{"node", fmt.Sprintf("verify-%d", turn+1)}})
			item.CallID = "42/check"
			resp = response(item)
		} else if turn == 3 {
			if err := checkCheckpointReferences(req, refs); err != nil {
				return resp, err
			}
			resp = response(ruleCall("read_output", map[string]any{"call_id": refs[0], "offset": 15000, "limit": 2}))
		} else if turn == 4 {
			if !strings.Contains(req.Items[len(req.Items)-1].Output, "verify-1 LAST") {
				return resp, errors.New("checkpoint reference cannot read its original output")
			}
			resp = response(ruleCall("submit", map[string]any{"summary": "done", "tests_run": refs}))
		} else {
			return resp, errors.New("unexpected main turn")
		}
		resp.Usage.Input = max(1, int(float64(requestChars(req))/2.4))
		return resp, nil
	})
	result, err := Run(t.Context(), s)
	if err != nil || result.Submit == nil || compactions != 1 || executions != 3 || !reflect.DeepEqual(result.Submit.TestsRun, refs) {
		t.Fatalf("err=%v compactions=%d executions=%d refs=%v", err, compactions, executions, refs)
	}
}

func checkCheckpointReferences(req codex.Request, refs []string) error {
	for _, item := range req.Items {
		if !checkpointMessage(item) {
			continue
		}
		cp, err := parseCheckpoint(item.Text)
		if err != nil {
			return err
		}
		if len(cp.Commands) != 2 || len(cp.RetiredOutputs) != 2 || len(refs) != 2 {
			return fmt.Errorf("checkpoint lost execution history: %+v", cp)
		}
		for i, ref := range refs {
			if cp.Commands[i].CallID != ref || cp.RetiredOutputs[i].CallID != ref || cp.Commands[i].Exit != i+1 {
				return errors.New("checkpoint replaced issued execution identity")
			}
		}
		return nil
	}
	return errors.New("main request has no checkpoint")
}
