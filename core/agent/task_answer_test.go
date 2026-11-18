package agent

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestTaskAnswerTool(t *testing.T) {
	t.Run("reply completes with original answers", taskAnswerAccepted)
	t.Run("invalid input", taskAnswerInvalid)
	t.Run("followup conflicts", taskAnswerFollowup)
	t.Run("read check rejected", taskAnswerRejected)
	t.Run("unavailable", taskAnswerUnavailable)
	t.Run("cancelled check", taskAnswerCancelled)
}

func taskAnswerAccepted(t *testing.T) {
	s, p := testSpec(t, response(call("reply", `{"text":"Task가 이 답으로 다시 진행합니다","task_answers":[{"question":73,"text":"  로그인 완료\n확인해 주세요  "},{"question":74,"text":"다음 답"}]}`)))
	s.Role = "designer"
	want := []TaskAnswer{{Question: 73, Text: "  로그인 완료\n확인해 주세요  "}, {Question: 74, Text: "다음 답"}}
	var checked []TaskAnswer
	s.CheckTaskAnswers = func(ctx context.Context, answers []TaskAnswer) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		checked = append(checked, answers...)
		return nil
	}
	r, err := Run(t.Context(), s)
	if err != nil || r.Kind != "reply" || r.Reply == nil || !reflect.DeepEqual(r.Reply.TaskAnswers, want) || !reflect.DeepEqual(checked, want) || len(p.requests) != 1 {
		t.Fatalf("result=%+v err=%v checked=%+v requests=%d", r, err, checked, len(p.requests))
	}
	assertTaskAnswerSchema(t, s, true)
}

func taskAnswerInvalid(t *testing.T) {
	for _, raw := range []string{
		`null`, `[]`, `{}`, `[null]`, `[{}]`,
		`[{"question":null,"text":"ok"}]`, `[{"question":0,"text":"ok"}]`,
		`[{"question":-1,"text":"ok"}]`, `[{"question":1.5,"text":"ok"}]`, `[{"question":"1","text":"ok"}]`,
		`[{"question":1,"text":null}]`, `[{"question":1,"text":" \n\t "}]`, `[{"question":1,"text":4}]`,
		`[{"question":1,"text":"ok","extra":1}]`, `[{"question":1,"text":"ok"},{"question":1,"text":"again"}]`,
		"[{\"question\":1,\"text\":\"\xff\"}]",
	} {
		t.Run(raw, func(t *testing.T) { taskAnswerRetry(t, `{"text":"answer","task_answers":`+raw+`}`, nil) })
	}
}

func taskAnswerFollowup(t *testing.T) {
	for _, followup := range []string{
		`"decision":` + string(choiceJSON(t, validChoice())),
		`"draft_action":{"action":"review","revision":1,"goal":"draft"}`,
		`"draft_action":{"action":"register","revision":1,"goal":"draft"}`,
	} {
		t.Run(followup, func(t *testing.T) {
			taskAnswerRetry(t, `{"text":"ask","task_answers":[{"question":73,"text":"answer"}],`+followup+`}`, nil)
		})
	}
}

func taskAnswerRetry(t *testing.T, raw string, failure error) {
	t.Helper()
	s, p := testSpec(t, response(call("reply", raw)), response(call("reply", `{"text":"clarify"}`)))
	s.Role, s.AcceptsChoices = "designer", true
	checks := 0
	s.CheckTaskAnswers = func(context.Context, []TaskAnswer) error { checks++; return failure }
	r, err := Run(t.Context(), s)
	wantChecks := 0
	if failure != nil {
		wantChecks = 1
	}
	if err != nil || r.Kind != "reply" || r.Reply == nil || r.Reply.Text != "clarify" || len(r.Reply.TaskAnswers) != 0 || checks != wantChecks || len(p.requests) != 2 {
		t.Fatalf("result=%+v err=%v checks=%d requests=%d", r, err, checks, len(p.requests))
	}
	out := skillOutput(t, p.requests[1].Items, "reply")
	if !strings.HasPrefix(out, "tool_error: ") || (failure != nil && out != "tool_error: "+failure.Error()) {
		t.Fatalf("rejection = %q", out)
	}
}

func taskAnswerRejected(t *testing.T) {
	taskAnswerRetry(t, `{"text":"answer","task_answers":[{"question":73,"text":"answer"}]}`, errors.New("question already answered"))
}

func taskAnswerUnavailable(t *testing.T) {
	s, p := testSpec(t, response(call("reply", `{"text":"answer","task_answers":[{"question":73,"text":"answer"}]}`)), response(call("reply", `{"text":"not available"}`)))
	s.Role = "designer"
	assertTaskAnswerSchema(t, s, false)
	r, err := Run(t.Context(), s)
	if err != nil || r.Kind != "reply" || r.Reply == nil || len(r.Reply.TaskAnswers) != 0 || r.Reply.Text != "not available" || len(p.requests) != 2 {
		t.Fatalf("result=%+v err=%v requests=%d", r, err, len(p.requests))
	}
	if out := skillOutput(t, p.requests[1].Items, "reply"); !strings.HasPrefix(out, "tool_error: ") {
		t.Fatalf("unavailable answer = %q", out)
	}
}

func assertTaskAnswerSchema(t *testing.T, s Spec, enabled bool) {
	t.Helper()
	frame, err := RequestFrame(&s)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tool := range frame.Tools {
		if tool.Name == "answer_task" {
			t.Fatal("removed tool advertised")
		}
		if tool.Name != "reply" {
			continue
		}
		found = true
		var schema draftToolSchema
		if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
			t.Fatal(err)
		}
		answers, exists := schema.Properties["task_answers"]
		if exists != enabled {
			t.Fatalf("task_answers advertised=%v want=%v", exists, enabled)
		}
		if exists {
			if answers.Type != "array" || answers.Items == nil {
				t.Fatalf("answer schema = %+v", answers)
			}
			checkDraftSchemaObject(t, *answers.Items, "question text", map[string]string{"question": "integer", "text": "string"})
		}
	}
	if !found {
		t.Fatal("reply not advertised")
	}
}

func taskAnswerCancelled(t *testing.T) {
	s, p := testSpec(t, response(call("reply", `{"text":"answer","task_answers":[{"question":73,"text":"answer"}]}`)))
	s.Role = "designer"
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.CheckTaskAnswers = func(context.Context, []TaskAnswer) error { cancel(); return context.Canceled }
	r, err := Run(ctx, s)
	if !errors.Is(err, context.Canceled) || r.Reply != nil || len(p.requests) != 1 {
		t.Fatalf("result=%+v err=%v requests=%d", r, err, len(p.requests))
	}
}
