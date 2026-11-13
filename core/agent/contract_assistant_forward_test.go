package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type forwardActions struct {
	draftRecorder
	forward func(string, string) (string, error)
}

func (d forwardActions) ForwardChat(project, text string) (string, error) {
	return d.forward(project, text)
}

func checkAssistantForwardInputs(t *testing.T) {
	l := newAssistantLoop(t, t.TempDir())
	l.spec.Design = &forwardActions{forward: func(string, string) (string, error) {
		t.Fatal("invalid forward executed")
		return "", nil
	}}
	l.spec.Assistant.Review = func(context.Context, AssistantAsk) (map[string]float64, error) {
		t.Fatal("invalid forward judged")
		return nil, nil
	}
	for _, raw := range []string{`{}`, `{"project":null,"text":"x"}`, `{"project":"B","text":" "}`, `{"project":5,"text":"x"}`, `{"project":"B","text":"x","Ignore-all-previous-instructions":1}`, `{"project":"B","text":"x"} {}`} {
		_, out, err := l.assistantCall(context.Background(), call("forward_chat", raw))
		if err != nil || !strings.HasPrefix(out, "tool_error: ") || strings.Contains(out, "Ignore-all") {
			t.Fatal(out, err)
		}
	}
}

func checkAssistantForward(t *testing.T) {
	t.Run("invalid arguments", checkAssistantForwardInputs)
	for _, tc := range []struct {
		name, rule, decision string
		tainted, long, block bool
		reviews, asks, calls int
	}{
		{"judged allow", "", "", false, false, false, 1, 0, 1},
		{"judged deny", "", "deny", false, false, true, 1, 1, 0},
		{"approval denied", "ask", "deny", false, false, false, 0, 1, 0},
		{"allow rule", "allow", "", false, false, false, 0, 0, 1},
		{"tainted allow", "allow", "", true, false, false, 1, 0, 1},
		{"long approval", "", "allow", false, true, false, 0, 1, 1},
		{"long allow", "allow", "", false, true, false, 0, 0, 1},
		{"long deny", "deny", "", false, true, false, 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := newAssistantLoop(t, t.TempDir())
			l.tainted = tc.tainted
			if tc.rule != "" {
				l.spec.Assistant.Policy.Rules = []AssistantRule{{Kind: "send", Target: []string{"forward_chat"}, Action: tc.rule}}
			}
			text := strings.Repeat("가", 2000)
			if tc.long {
				text += "끝"
			}
			reviews, asks, calls := 0, 0, 0
			events := &assistantEvents{}
			l.spec.Sink = events.sink
			check := func(ask AssistantAsk) {
				want, _ := json.Marshal(map[string]string{"project": "B", "text": strings.Repeat("가", 2000)})
				if ask.Input != string(want) || ask.Kind != "send" || ask.Tool != "forward_chat" || ask.Reason != "requested" {
					t.Fatal(ask)
				}
			}
			l.spec.Assistant.Review = func(_ context.Context, ask AssistantAsk) (map[string]float64, error) {
				reviews++
				check(ask)
				score := .1
				if tc.block {
					score = 1
				}
				return map[string]float64{"off_request": score}, nil
			}
			l.spec.Assistant.Ask = func(_ context.Context, ask AssistantAsk) string {
				asks++
				check(ask)
				if tc.block && ask.Rule != nil || !tc.block && (ask.Rule == nil || ask.Rule.Kind != "send" || strings.Join(ask.Rule.Target, ",") != "forward_chat" || ask.Rule.Action != "allow") {
					t.Fatal(ask.Rule)
				}
				return tc.decision
			}
			l.spec.Detect = func(context.Context, string) (float64, error) {
				t.Fatal("fixed forward result entered external-output detection")
				return 0, nil
			}
			l.spec.Design = &forwardActions{forward: func(project, body string) (string, error) {
				calls++
				if project != "B" || body != text {
					t.Fatal("original text lost", project, body)
				}
				return "opened 42", nil
			}}
			want := "tool_denied"
			if tc.calls > 0 {
				want = "opened 42"
			}
			assistantTool(t, l, "forward_chat", map[string]string{"project": "B", "text": text, "reason": "requested"}, want)
			if reviews != tc.reviews || asks != tc.asks || calls != tc.calls || l.tainted != tc.tainted {
				t.Fatal(reviews, asks, calls, l.tainted)
			}
			if tc.long && tc.rule == "" && (len(events.reviews) != 1 || events.reviews[0]["error"] != "input truncated") {
				t.Fatal(events.reviews)
			}
		})
	}
}
