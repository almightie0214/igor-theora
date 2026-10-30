package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestDecisionProducers(t *testing.T) {
	for _, mode := range []string{"parent", "lane", "human", "answer"} {
		t.Run(mode, func(t *testing.T) { checkDecisionProducer(t, mode) })
	}
	t.Run("interrupted linked publication", checkLinkedPublication)
	for _, tool := range []string{"record_decision", "ask_reviewer"} {
		t.Run("correct rejected "+tool, func(t *testing.T) { checkRejectedReference(t, tool) })
	}
}

func producerDecision(choice, source, input string) codex.Item {
	args := map[string]any{"situation": "명시 원천의 후속 판단", "choice": choice, "reason": "원래 요청의 소유 경계를 유지한다"}
	if source != "" {
		args["source_decision"] = source
	}
	if input != "" {
		args["source_input"] = input
	}
	call := toolCall("record_decision", args)
	call.CallID = choice
	return call
}

func producerOutput(req codex.Request, call string) string {
	for _, item := range req.Items {
		if item.Kind == "function_call_output" && item.CallID == call {
			return item.Output
		}
	}
	return ""
}

func producerInput(req codex.Request, kind string) (string, string) {
	for _, item := range req.Items {
		if item.Role != "user" || !strings.HasPrefix(item.Text, "# Task input ") || !strings.Contains(item.Text, "("+kind+")") {
			continue
		}
		_, body, _ := strings.Cut(item.Text, "\n\n")
		var decision, input int64
		if _, err := fmt.Sscanf(body, "decision D%d / input %d", &decision, &input); err == nil {
			return strconv.FormatInt(decision, 10), strconv.FormatInt(input, 10)
		}
	}
	return "", ""
}

func checkDecisionProducer(t *testing.T, mode string) {
	f := flowFixture(t)
	scopeSQL(t, f, "UPDATE run_control SET task_inputs_active=1 WHERE id=1")
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if flowRequestID(req) == 0 {
			requireText(t, requestText(req), "Source decision: D", "Source input:", "parent-response")
			return passReview(), nil
		}
		verdict := "ok"
		if strings.Contains(req.Items[0].Text, `"choice":"root"`) && mode != "human" && mode != "answer" {
			verdict = "redirect"
		}
		if strings.Contains(req.Items[0].Text, "Kind: question") {
			verdict = "human"
			if mode == "answer" {
				verdict = "answer"
			}
		}
		return advisorReply(flowRequestID(req), verdict), nil
	})
	answered := false
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if laneRequestIndex(req) != 0 {
			return producerLane(req), nil
		}
		if n > 15 {
			return codex.Response{}, fmt.Errorf("unexpected producer request %d: %+v", n, req.Items)
		}
		if n == 0 {
			if mode == "lane" {
				return response(toolCall("delegate", map[string]any{"lanes": []agent.Lane{{Paths: []string{"left.txt"}, Brief: "결정을 기록하고 그 D에 후속 판단을 남긴다"}}})), nil
			}
			return response(producerDecision("root", "", "")), nil
		}
		kind := "redirect"
		if mode == "human" || mode == "answer" {
			kind = "human_answer"
			if mode == "answer" {
				kind = "advisor_answer"
			}
			root := strings.TrimPrefix(producerOutput(req, "root"), "D")
			if producerOutput(req, "ask_reviewer") == "" {
				return response(toolCall("ask_reviewer", map[string]any{"question": "이 D의 사용자 결과 선택", "context": "원래 결과 범위", "source_decision": root})), nil
			}
			if !answered && strings.Contains(producerOutput(req, "wait_answer"), "사람 질문 seq") {
				if err := f.db.Tell(ctx, graph.TaskRef{GoalID: "g1", ID: "t1"}, "사람이 확정한 원래 결과 유지", "human"); err != nil {
					return codex.Response{}, err
				}
				answered = true
				return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "답 접수 뒤 다음 요청"})), nil
			}
		}
		if source, input := producerInput(req, kind); source != "" && producerOutput(req, "parent-response") == "" {
			return response(producerDecision("parent-response", source, input)), nil
		}
		if producerOutput(req, "parent-response") == "" {
			return response(toolCall("wait_answer", map[string]any{})), nil
		}
		return writeSubmit("t1.txt", "명시 입력에 응답했다"), nil
	})
	a := laneAttempt(t, f)
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	rows, err := f.db.Decisions(f.ctx, ref(a.task))
	if err != nil {
		t.Fatal(err)
	}
	checkProducerRecords(t, f, a, mode, rows)
}

func producerLane(req codex.Request) codex.Response {
	if producerOutput(req, "root") == "" {
		return response(producerDecision("root", "", ""))
	}
	if producerOutput(req, "lane-response") == "" {
		return response(producerDecision("lane-response", strings.TrimPrefix(producerOutput(req, "root"), "D"), ""))
	}
	return response(laneTerminal("submit"))
}

func checkProducerRecords(t *testing.T, f *fixture, a *attemptState, mode string, rows []store.Decision) {
	want := 2
	if mode == "lane" {
		want = 3
	}
	if len(rows) != want {
		t.Fatalf("missing explicit responses: %+v", rows)
	}
	checkProducerAuthors(t, a, mode, rows)
	root, last := rows[0], rows[len(rows)-1]
	inputs, err := f.db.TaskInputHistory(f.ctx, ref(a.task))
	if err != nil || len(inputs) != 1 || inputs[0].ID != last.SourceInput {
		t.Fatalf("input identity: %+v %v", inputs, err)
	}
	requireText(t, inputs[0].Body, fmt.Sprintf("decision D%d / input %d", root.Seq, last.SourceInput))
	if mode == "human" {
		checkProducerQuestion(t, f, a, root.Seq)
		requireText(t, inputs[0].Body, "Human question", "Answer source event", "사람이 확정한 원래 결과 유지")
	}
	checkProducerMaterials(t, f, a, root.Seq, last.SourceInput, inputs[0].Body, mode)
}

func checkProducerAuthors(t *testing.T, a *attemptState, mode string, rows []store.Decision) {
	root, last := rows[0], rows[len(rows)-1]
	if root.CallID != "root" || root.Lane != (mode == "lane") || last.RunID != a.runID || last.SourceDecision != root.Seq || last.SourceInput < 1 {
		t.Fatalf("source/author/input lost: %+v", rows)
	}
	if mode == "lane" && (rows[1].SourceDecision != root.Seq || !rows[1].Lane || rows[1].RunID != root.RunID || rows[1].SourceInput != 0) {
		t.Fatalf("lane response lost: %+v", rows[1])
	}
}

func checkProducerMaterials(t *testing.T, f *fixture, a *attemptState, source, input int64, body, mode string) {
	data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "decisions", "g1", "t1.md"))
	if err != nil {
		t.Fatal(err)
	}
	requireText(t, string(data), fmt.Sprintf("Source decision: D%d", source), fmt.Sprintf("Source input: %d", input))
	a.base, a.candidate = f.base, f.base
	if err := f.e.reviewPacket(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	a.packet.Role = "reviewer"
	packet := agent.BuildPacket(a.packet)
	requireText(t, packet, string(data), body)
	if mode == "human" {
		requireText(t, packet, fmt.Sprintf(`"source_decision":%d`, source), "이 D의 사용자 결과 선택", `"verdict":"human"`)
	}
	if err := f.e.stage(f.ctx, a, "review", func() error { return f.e.review(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
}

func checkProducerQuestion(t *testing.T, f *fixture, a *attemptState, source int64) {
	events, err := f.db.Events(f.ctx, a.runID)
	if err != nil {
		t.Fatal(err)
	}
	var question store.Event
	for _, event := range events {
		var note struct {
			Question string `json:"advisor_question"`
			Source   int64  `json:"source_decision"`
		}
		if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Question != "" {
			if note.Source != source || question.Seq != 0 {
				t.Fatalf("question source lost/duplicated: %s", event.Payload)
			}
			question = event
		}
	}
	if question.Seq == 0 {
		t.Fatal("missing explicit question")
	}
	found := false
	for _, child := range laneRows(t, f, a.runID) {
		if strings.Contains(child.Result, `"verdict":"human"`) {
			found = true
			requireText(t, child.Result, fmt.Sprintf(`"request_id":%d`, question.Seq))
		}
	}
	if !found {
		t.Fatal("question did not produce human judgment")
	}
}

func checkRejectedReference(t *testing.T, tool string) {
	f := flowFixture(t)
	scopeSQL(t, f, "UPDATE run_control SET task_inputs_active=1 WHERE id=1")
	a := laneAttempt(t, f)
	run, attempt, round, worktree := a.runID, a.task.Attempt, a.round, a.worktree
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		verdict := "ok"
		if strings.Contains(req.Items[0].Text, "Kind: question") {
			verdict = "answer"
		}
		return advisorReply(flowRequestID(req), verdict), nil
	})
	var baseline []byte
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return response(producerDecision("root", "", "")), nil
		case 1:
			var err error
			baseline, err = os.ReadFile(filepath.Join(f.dir, ".theora", "decisions", "g1", "t1.md"))
			if err != nil {
				return codex.Response{}, err
			}
			return response(referencedCall(tool, "invalid", "9223372036854775807")), nil
		case 2:
			if !strings.HasPrefix(producerOutput(req, "invalid"), "tool_error:") {
				return codex.Response{}, fmt.Errorf("missing correctable rejection: %+v", req.Items)
			}
			rows, err := f.db.Decisions(ctx, ref(a.task))
			if err != nil || len(rows) != 1 {
				return codex.Response{}, fmt.Errorf("rejection changed decisions: %+v %v", rows, err)
			}
			if err := rejectedQuestionState(ctx, f, a, baseline); err != nil {
				return codex.Response{}, err
			}
			return response(referencedCall(tool, "valid", strings.TrimPrefix(producerOutput(req, "root"), "D"))), nil
		default:
			return writeSubmit("t1.txt", "same run corrected reference"), nil
		}
	})
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if a.runID != run || a.task.Attempt != attempt || a.round != round || a.worktree != worktree {
		t.Fatalf("rejection replaced execution: %+v", a)
	}
	events, err := f.db.Events(f.ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	var valid, rejected bool
	for _, event := range events {
		if event.Kind == "tool_result" {
			valid = valid || strings.Contains(event.Payload, `"call_id":"valid"`)
			rejected = rejected || strings.Contains(event.Payload, "tool_error:")
		}
	}
	if !valid || !rejected {
		t.Fatalf("missing same-run results: %+v", events)
	}
}

func referencedCall(tool, call, source string) codex.Item {
	item := producerDecision(call, source, "")
	if tool == "ask_reviewer" {
		item = toolCall(tool, map[string]any{"question": "명시 D의 기술 선택", "source_decision": source})
		item.CallID = call
	}
	return item
}

func rejectedQuestionState(ctx context.Context, f *fixture, a *attemptState, baseline []byte) error {
	children, err := f.db.LaneRuns(ctx, a.runID)
	if err != nil || len(children) != 1 {
		return fmt.Errorf("rejection created advisor: %+v %v", children, err)
	}
	inputs, err := f.db.TaskInputHistory(ctx, ref(a.task))
	if err != nil || len(inputs) != 0 {
		return fmt.Errorf("rejection created input: %+v %v", inputs, err)
	}
	events, err := f.db.Events(ctx, a.runID)
	if err != nil {
		return err
	}
	for _, event := range events {
		if event.Kind == "note" && strings.Contains(event.Payload, `"advisor_question"`) {
			return fmt.Errorf("rejection stored question: %s", event.Payload)
		}
	}
	data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "decisions", "g1", "t1.md"))
	if err != nil || string(data) != string(baseline) {
		return fmt.Errorf("rejection changed publication: %s %v", data, err)
	}
	return nil
}

func checkLinkedPublication(t *testing.T) {
	f := flowFixture(t)
	a := laneAttempt(t, f)
	path := filepath.Join(f.dir, ".theora", "decisions", "g1", "t1.md")
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if producerOutput(req, "root") == "" {
			return response(producerDecision("root", "", "")), nil
		}
		if err := os.Remove(path); err != nil {
			return codex.Response{}, err
		}
		if err := os.Mkdir(path, 0700); err != nil {
			return codex.Response{}, err
		}
		return response(producerDecision("linked", strings.TrimPrefix(producerOutput(req, "root"), "D"), "")), nil
	})
	err := f.e.implement(f.ctx, a)
	assertDecisionFailure(t, err)
	if f.provider.count("t1/implementer") != 2 {
		t.Fatalf("publication failure did not stop the callback: %v", err)
	}
	before, err := f.db.Decisions(f.ctx, ref(a.task))
	if err != nil || len(before) != 2 || before[1].SourceDecision != before[0].Seq {
		t.Fatalf("linked source was not committed: %+v %v", before, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	requireText(t, string(data), fmt.Sprintf("Source decision: D%d", before[0].Seq))
	call := producerDecision("linked", strconv.FormatInt(before[0].Seq, 10), "")
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 2 {
			return response(call), nil
		}
		requireText(t, producerOutput(req, "linked"), fmt.Sprintf("D%d", before[1].Seq))
		return response(laneTerminal("submit")), nil
	})
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	spec.Prior, spec.CheckSubmit, spec.SubmitNotice = nil, nil, nil
	// Retry the stored invocation with its original author, not a new Task request.
	spec.TaskInputs, spec.TaskRequest = nil, nil
	if _, err := agent.Run(f.ctx, spec); err != nil {
		t.Fatal(err)
	}
	after, err := f.db.Decisions(f.ctx, ref(a.task))
	if err != nil || len(after) != 2 || after[1].Seq != before[1].Seq || after[1].SourceDecision != before[0].Seq {
		t.Fatalf("same call changed seq/reference: %+v %v", after, err)
	}
}
