package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/lang"
)

func TestTaskAnswerTool(t *testing.T) {
	t.Run("acceptance continues with original answer", taskAnswerAccepted)
	t.Run("invalid input", taskAnswerInvalid)
	t.Run("rejected write continues", taskAnswerRejected)
	for _, mode := range []string{"unavailable", "excluded", "fixed unavailable"} {
		t.Run(mode, func(t *testing.T) { taskAnswerUnavailable(t, mode) })
	}
}

func taskAnswerAccepted(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := lang.Save(home, "en"); err != nil {
		t.Fatal(err)
	}
	s, p := testSpec(t, response(call("answer_task", `{"question":73,"text":"  로그인 완료\n확인해 주세요  "}`)), response(call("reply", `{"text":"accepted, not applied"}`)))
	s.Role = "designer"
	called := 0
	s.AnswerTask = func(ctx context.Context, seq int64, text string) (int64, error) {
		called++
		if ctx.Err() != nil || seq != 73 || text != "  로그인 완료\n확인해 주세요  " {
			return 0, fmt.Errorf("changed answer: seq=%d text=%q ctx=%v", seq, text, ctx.Err())
		}
		return 91, nil
	}
	result, err := Run(t.Context(), s)
	if err != nil || result.Kind != "reply" || called != 1 || len(p.requests) != 2 {
		t.Fatalf("result=%s err=%v called=%d requests=%d", result.Kind, err, called, len(p.requests))
	}
	want := "Accepted the Task answer as input 91. This does not mean it has been applied to the implementation or that the Task has succeeded."
	if got := skillOutput(t, p.requests[1].Items, "answer_task"); got != want {
		t.Fatalf("answer acknowledgement = %q", got)
	}
	for _, tool := range p.requests[0].Tools {
		if tool.Name != "answer_task" {
			continue
		}
		var schema struct {
			Required   []string `json:"required"`
			Properties map[string]struct {
				Type    string `json:"type"`
				Minimum int    `json:"minimum"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
			t.Fatal(err)
		}
		if strings.Join(schema.Required, ",") != "question,text" || schema.Properties["question"].Type != "integer" || schema.Properties["question"].Minimum != 1 || schema.Properties["text"].Type != "string" {
			t.Fatalf("answer schema = %s", tool.Parameters)
		}
		return
	}
	t.Fatal("Task answer tool not advertised")
}

func taskAnswerInvalid(t *testing.T) {
	for _, raw := range []string{
		`{}`, `null`, `[]`, `{"question":null,"text":"ok"}`, `{"question":0,"text":"ok"}`,
		`{"question":-1,"text":"ok"}`, `{"question":1.5,"text":"ok"}`, `{"question":"1","text":"ok"}`,
		`{"question":1,"text":null}`, `{"question":1,"text":" \n\t "}`, `{"question":1,"text":4}`,
		`{"question":1,"text":"ok","extra":1}`, `{"question":1,"text":"ok"} {}`,
		"{\"question\":1,\"text\":\"\xff\"}",
	} {
		t.Run(raw, func(t *testing.T) {
			s, p := testSpec(t, response(call("answer_task", raw)), response(call("reply", `{"text":"clarify"}`)))
			s.Role = "designer"
			called := false
			s.AnswerTask = func(context.Context, int64, string) (int64, error) { called = true; return 91, nil }
			result, err := Run(t.Context(), s)
			if err != nil || result.Kind != "reply" || called || len(p.requests) != 2 {
				t.Fatalf("invalid answer: result=%s err=%v called=%v requests=%d", result.Kind, err, called, len(p.requests))
			}
			if out := skillOutput(t, p.requests[1].Items, "answer_task"); !strings.HasPrefix(out, "tool_error: ") {
				t.Fatalf("invalid answer result = %q", out)
			}
		})
	}
}

func taskAnswerRejected(t *testing.T) {
	s, p := testSpec(t, response(call("answer_task", `{"question":73,"text":"answer"}`)), response(call("reply", `{"text":"already answered"}`)))
	s.Role = "designer"
	called := false
	s.AnswerTask = func(context.Context, int64, string) (int64, error) {
		called = true
		return 0, fmt.Errorf("question already answered")
	}
	result, err := Run(t.Context(), s)
	if err != nil || result.Kind != "reply" || !called || len(p.requests) != 2 {
		t.Fatalf("rejected answer: result=%s err=%v called=%v requests=%d", result.Kind, err, called, len(p.requests))
	}
	if got := skillOutput(t, p.requests[1].Items, "answer_task"); got != "tool_error: question already answered" {
		t.Fatalf("rejection = %q", got)
	}
}

func taskAnswerUnavailable(t *testing.T, mode string) {
	s, p := testSpec(t, response(call("answer_task", `{"question":73,"text":"answer"}`)), response(call("reply", `{"text":"not available"}`)))
	s.Role = "designer"
	called := false
	accept := func(context.Context, int64, string) (int64, error) { called = true; return 91, nil }
	if mode == "excluded" {
		s.AnswerTask, s.Without = accept, []string{"answer_task"}
	}
	frame, err := RequestFrame(&s)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range frame.Tools {
		if tool.Name == "answer_task" {
			t.Fatal("unavailable tool advertised")
		}
	}
	if mode == "fixed unavailable" {
		s.AnswerTask = accept
	}
	result, err := Run(t.Context(), s)
	if err != nil || result.Kind != "reply" || called || len(p.requests) != 2 {
		t.Fatalf("unavailable answer: result=%s err=%v called=%v requests=%d", result.Kind, err, called, len(p.requests))
	}
	if got := skillOutput(t, p.requests[1].Items, "answer_task"); got != "unknown tool: answer_task" {
		t.Fatalf("unavailable answer = %q", got)
	}
}
