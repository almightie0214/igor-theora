package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAdvisorFlow(t *testing.T) {
	for _, test := range []struct{ key, source string }{
		{"source_decision", ""},
		{"source_decision", "9223372036854775807"},
		{`\u017fource_deci\u017fion`, "9223372036854775807"},
	} {
		t.Run("question continues other work "+test.key+"="+test.source, func(t *testing.T) {
			checkAdvisorQuestionContinues(t, test.key, test.source)
		})
	}
	t.Run("question availability", checkAdvisorQuestionAvailability)
	t.Run("invalid question", checkAdvisorQuestionInvalid)
	t.Run("request failure", checkAdvisorQuestionFailure)
	t.Run("reference rejection", checkAdvisorQuestionRejection)
	t.Run("question paths", checkAdvisorQuestionPaths)
}

func checkAdvisorQuestionContinues(t *testing.T, key, source string) {
	raw := `{"question":"어느 경계인가?","context":"기존 소유자가 둘이다."`
	if source != "" {
		raw += `,"` + key + `":"` + source + `"`
	}
	ask := call("ask_reviewer", raw+`}`)
	ask.CallID = "question-17"
	s, p := testSpec(t, response(ask, call("write_file", `{"path":"independent","content":"계속 작업했다"}`)), response(roleEnd("implementer")))
	invoked := 0
	s.AskReviewer = func(ctx context.Context, id string, question ReviewQuestion) (int64, error) {
		invoked++
		if ctx.Err() != nil || id != ask.CallID || question.Question != "어느 경계인가?" || question.Context != "기존 소유자가 둘이다." || question.SourceDecision != source {
			return 0, errors.New("question identity or body changed")
		}
		return 73, nil
	}
	r, err := Run(t.Context(), s)
	if err != nil || r.Kind != "submit" || invoked != 1 || len(p.requests) != 2 {
		t.Fatalf("kind=%s invoked=%d requests=%d err=%v", r.Kind, invoked, len(p.requests), err)
	}
	found := false
	for _, tool := range p.requests[0].Tools {
		if tool.Name == "ask_reviewer" {
			found = true
			checkDecisionReferenceSchema(t, tool.Parameters, "source_decision")
		}
	}
	if !found || !strings.Contains(skillOutput(t, p.requests[1].Items, ask.CallID), "73") {
		t.Fatal("question tool or accepted request ID missing")
	}
	data, err := os.ReadFile(filepath.Join(s.Worktree, "independent"))
	if err != nil || string(data) != "계속 작업했다" {
		t.Fatalf("question stopped other work: %q %v", data, err)
	}
	assertAnsweredCalls(t, r.Conversation.Items)
}

func checkAdvisorQuestionAvailability(t *testing.T) {
	for _, mode := range []string{"absent callback", "lane", "without"} {
		t.Run(mode, func(t *testing.T) {
			s, p := testSpec(t, response(call("ask_reviewer", `{"question":"질문"}`)), response(roleEnd("implementer")))
			s.AskReviewer = func(context.Context, string, ReviewQuestion) (int64, error) {
				return 0, errors.New("hidden question tool invoked")
			}
			switch mode {
			case "absent callback":
				s.AskReviewer = nil
			case "lane":
				s.Lane = true
			case "without":
				s.Without = []string{"ask_reviewer"}
			}
			r, err := Run(t.Context(), s)
			if err != nil || r.Kind != "submit" || len(p.requests) != 2 {
				t.Fatalf("hidden question run: kind=%s requests=%d err=%v", r.Kind, len(p.requests), err)
			}
			for _, tool := range p.requests[0].Tools {
				if tool.Name == "ask_reviewer" {
					t.Fatal("unavailable question tool exposed")
				}
			}
			if out := skillOutput(t, p.requests[1].Items, "ask_reviewer"); out != "unknown tool: ask_reviewer" {
				t.Fatalf("hidden question executed: %s", out)
			}
		})
	}
}

func checkAdvisorQuestionInvalid(t *testing.T) {
	invalid := []string{`{}`, `null`, `[]`, `{"question":" "}`, `{"question":null}`, `{"question":7}`, `{"question":"ok","extra":true}`, `{"question":"ok"} {}`, `{"question":"` + strings.Repeat("가", 2001) + `"}`, `{"question":"ok","SOURCE_DECISION":""}`}
	for _, raw := range []string{`""`, `null`, `1`, `"-1"`, `"0"`, `"01"`, `"+1"`, `" 1"`, `"1.0"`, `"9223372036854775808"`} {
		invalid = append(invalid, `{"question":"ok","source_decision":`+raw+`}`)
	}
	for _, raw := range []string{`""`, `null`, `"-1"`} {
		invalid = append(invalid, `{"question":"ok","\u017fource_deci\u017fion":`+raw+`}`)
	}
	for _, paths := range [][]string{
		{""}, {" "}, {"{tmp}"}, {"{tmp}/file"}, {"/absolute"}, {`C:\absolute`}, {"../escape"}, {".git/config"},
		{strings.Repeat("a", 201)}, {strings.Repeat("가", 67)}, {"nul\x00path"}, make([]string, 17),
	} {
		if len(paths) == 17 {
			for i := range paths {
				paths[i] = "valid/path"
			}
		}
		raw, err := json.Marshal(paths)
		if err != nil {
			t.Fatal(err)
		}
		invalid = append(invalid, `{"question":"ok","paths":`+string(raw)+`}`)
	}
	for _, raw := range invalid {
		t.Run(raw, func(t *testing.T) {
			s, p := testSpec(t, response(call("ask_reviewer", raw)), response(roleEnd("implementer")))
			invoked := false
			s.AskReviewer = func(context.Context, string, ReviewQuestion) (int64, error) {
				invoked = true
				return 0, errors.New("invalid question reached writer")
			}
			r, err := Run(t.Context(), s)
			if err != nil || r.Kind != "submit" || len(p.requests) != 2 || invoked {
				t.Fatalf("invalid question did not continue: kind=%s requests=%d invoked=%v err=%v", r.Kind, len(p.requests), invoked, err)
			}
			if out := skillOutput(t, p.requests[1].Items, "ask_reviewer"); !strings.HasPrefix(out, "tool_error:") {
				t.Fatalf("invalid question accepted: %s", out)
			}
		})
	}
}

func checkAdvisorQuestionPaths(t *testing.T) {
	for _, tc := range []struct {
		name, extra string
		paths       []string
		held        bool
	}{
		{name: "omitted"},
		{name: "empty", extra: `,"paths":[]`},
		{name: "paths", extra: `,"paths":["outside/file","outside/vendor"]`, paths: []string{"outside/file", "outside/vendor"}},
		{name: "byte boundary", extra: `,"paths":["` + strings.Repeat("a", 200) + `"]`, paths: []string{strings.Repeat("a", 200)}},
		{name: "held", extra: `,"paths":["outside/file"]`, paths: []string{"outside/file"}, held: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ask := call("ask_reviewer", `{"question":"경로를 확장해도 되는가?"`+tc.extra+`}`)
			s, p := testSpec(t, response(ask), response(roleEnd("implementer")))
			invoked := 0
			s.AskReviewer = func(_ context.Context, _ string, question ReviewQuestion) (int64, error) {
				invoked++
				if !slices.Equal(question.Paths, tc.paths) {
					return 0, errors.New("question paths changed")
				}
				if tc.held {
					return 0, &ClaimHeld{Holders: []string{"goal-a/task-a", "goal-b/task-b"}}
				}
				return 73, nil
			}
			r, err := Run(t.Context(), s)
			if err != nil || r.Kind != "submit" || invoked != 1 || len(p.requests) != 2 {
				t.Fatalf("question paths: kind=%s invoked=%d requests=%d err=%v", r.Kind, invoked, len(p.requests), err)
			}
			out := skillOutput(t, p.requests[1].Items, ask.CallID)
			if strings.Contains(out, "tool_error:") {
				t.Fatalf("valid paths returned tool_error: %s", out)
			}
			if !tc.held {
				if !strings.Contains(out, "73") || !strings.Contains(out, "접수") {
					t.Fatalf("request receipt missing: %s", out)
				}
				return
			}
			for _, want := range []string{"goal-a/task-a", "goal-b/task-b", "검토자 요청을 만들지 않았다", "엔진이 이 attempt를 끝내고", "새 base", "더 바꾸거나 submit하지 말라"} {
				if !strings.Contains(out, want) {
					t.Errorf("claim notice lacks %q: %s", want, out)
				}
			}
			if strings.Contains(out, "접수") {
				t.Fatalf("held claim reported a receipt: %s", out)
			}
		})
	}
}

func checkAdvisorQuestionFailure(t *testing.T) {
	storage := errors.New("question request persistence failed")
	input := &InputError{Reason: "source decision belongs to another task"}
	for _, tc := range []struct {
		name   string
		err    error
		cancel bool
	}{
		{"storage", storage, false},
		{"joined storage", errors.Join(input, storage), false},
		{"joined input", errors.Join(input), false},
		{"cancellation", context.Canceled, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			s, p := testSpec(t, response(call("ask_reviewer", `{"question":"질문"}`), call("write_file", `{"path":"later","content":"bad"}`)))
			s.AskReviewer = func(context.Context, string, ReviewQuestion) (int64, error) {
				if tc.cancel {
					cancel()
				}
				return 0, tc.err
			}
			r, err := Run(ctx, s)
			want := "internal_error"
			if tc.cancel {
				want = "interrupted"
			}
			assertFailure(t, err, want)
			if !errors.Is(err, tc.err) || r.Kind != "" || len(p.requests) != 1 {
				t.Fatalf("request failure hidden: kind=%s requests=%d err=%v", r.Kind, len(p.requests), err)
			}
			if _, err := os.Stat(filepath.Join(s.Worktree, "later")); !os.IsNotExist(err) {
				t.Fatalf("work after failed request: %v", err)
			}
		})
	}
}

func checkAdvisorQuestionRejection(t *testing.T) {
	bad := call("ask_reviewer", `{"question":"질문","source_decision":"1"}`)
	bad.CallID = "bad-question-reference"
	good := call("ask_reviewer", `{"question":"질문","source_decision":"3"}`)
	good.CallID = "correct-question-reference"
	s, p := testSpec(t, response(bad), response(good), response(roleEnd("implementer")))
	s.RunID = "same-run"
	invoked := 0
	s.AskReviewer = func(_ context.Context, id string, question ReviewQuestion) (int64, error) {
		invoked++
		if invoked == 1 && id == bad.CallID && question.SourceDecision == "1" {
			return 0, &InputError{Reason: "source decision belongs to another task"}
		}
		if invoked != 2 || id != good.CallID || question.SourceDecision != "3" {
			return 0, errors.New("corrected question reference changed")
		}
		return 73, nil
	}
	r, err := Run(t.Context(), s)
	if err != nil || r.Kind != "submit" || invoked != 2 || len(p.requests) != 3 {
		t.Fatalf("question correction failed: kind=%s calls=%d requests=%d err=%v", r.Kind, invoked, len(p.requests), err)
	}
	if out := skillOutput(t, p.requests[1].Items, bad.CallID); out != "tool_error: source decision belongs to another task" {
		t.Fatalf("reference rejection missing: %q", out)
	}
	if out := skillOutput(t, p.requests[2].Items, good.CallID); !strings.Contains(out, "73") {
		t.Fatalf("corrected question result missing: %q", out)
	}
	for _, req := range p.requests {
		if req.RunID != s.RunID {
			t.Errorf("run changed: %q", req.RunID)
		}
	}
	assertAnsweredCalls(t, r.Conversation.Items)
}
