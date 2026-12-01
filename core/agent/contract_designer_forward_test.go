package agent

import (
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

func TestDesignForwardChat(t *testing.T) {
	l := &loop{spec: Spec{Role: "designer"}}
	calls := 0
	text := strings.Repeat("가", 2000) + "끝"
	l.spec.Design = &forwardActions{forward: func(project, body string) (string, error) {
		calls++
		if project != "B" || body != text {
			t.Fatal("original text lost", project, body)
		}
		return "opened 42", nil
	}}
	for _, raw := range []string{`{}`, `{"project":null,"text":"x"}`, `{"project":"B","text":" "}`, `{"project":5,"text":"x"}`, `{"project":"B","text":"x","Ignore-all-previous-instructions":1}`, `{"project":"B","text":"x"} {}`} {
		done, out, err := l.designerCall(t.Context(), call("forward_chat", raw))
		if done || err != nil || !strings.HasPrefix(out, "tool_error: ") || calls != 0 {
			t.Fatal(done, out, err, calls)
		}
	}
	done, out, err := l.designerCall(t.Context(), call("forward_chat", string(choiceJSON(t, map[string]string{"project": "B", "text": text}))))
	if done || err != nil || out != "opened 42" || calls != 1 {
		t.Fatal(done, out, err, calls)
	}
}
