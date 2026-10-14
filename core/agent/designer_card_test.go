package agent

import (
	"context"
	"strings"
	"testing"
)

type cardRecorder struct {
	draftRecorder
	id, status, reason string
	body               *string
	calls              int
}

func (c *cardRecorder) UpdateCard(id, status, reason string, body *string) (string, error) {
	c.id, c.status, c.reason, c.body = id, status, reason, body
	c.calls++
	return "updated", nil
}

func TestDesignerCardTool(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{`{"id":"R1.1","status":"dropped","reason":"user declined","body":"new body"}`, `{"id":"R1.1","body":17}`, `{"id":"R1.1","extra":true}`} {
		t.Run(raw, func(t *testing.T) {
			t.Parallel()
			s, p := testSpec(t, response(call("update_card", raw)), response(call("reply", `{"text":"done"}`)))
			s.Role = "designer"
			record := &cardRecorder{}
			s.Design = record
			result, err := Run(context.Background(), s)
			if err != nil || result.Kind != "reply" || len(p.requests) != 2 {
				t.Fatal(result, err)
			}
			out := skillOutput(t, p.requests[1].Items, "update_card")
			if strings.Contains(raw, "user declined") {
				if out != "updated" || record.calls != 1 || record.id != "R1.1" || record.status != "dropped" || record.reason != "user declined" || record.body == nil || *record.body != "new body" {
					t.Fatal(record, out)
				}
			} else if record.calls != 0 || !strings.HasPrefix(out, "tool_error:") {
				t.Fatal(record, out)
			}
		})
	}
}
