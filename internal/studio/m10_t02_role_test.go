package studio

import (
	"strings"
	"testing"
)

func roleStream(t *testing.T, roles [3]string) string {
	t.Helper()
	parts := strings.Split(codecStream(), `"type":"message"`)
	if len(parts) != 4 {
		t.Fatal("message boundary fixture changed")
	}
	for i, role := range roles {
		if role != "" {
			parts[i+1] = `,"role":` + role + parts[i+1]
		}
	}
	return strings.Join(parts, `"type":"message"`)
}

func TestM10T02RejectsContradictoryMessageRoles(t *testing.T) {
	for boundary, name := range []string{"add", "done", "aggregate"} {
		for _, role := range []string{`"user"`, `"tool"`, `"system"`, `"developer"`, `""`, `"Assistant"`, `123`, `{}`} {
			t.Run(name+"/"+role, func(t *testing.T) {
				var roles [3]string
				roles[boundary] = role
				out, err := DecodeCodexInvocation(codecRequest(), []byte(roleStream(t, roles)))
				if err == nil || len(out.Events) != 0 || out.Result.Terminal.Effect != "" {
					t.Fatal("contradictory role became successful output", err)
				}
			})
		}
	}
}

func TestM10T02AcceptsAssistantMessageRoles(t *testing.T) {
	for _, add := range []string{"", `null`, `"assistant"`} {
		for _, done := range []string{"", `null`, `"assistant"`} {
			for _, aggregate := range []string{"", `null`, `"assistant"`} {
				roles := [3]string{add, done, aggregate}
				out, err := DecodeCodexInvocation(codecRequest(), []byte(roleStream(t, roles)))
				if err != nil {
					t.Fatalf("roles %v: %v", roles, err)
				}
				if out.Result.Terminal.Reason != "tool_calls" || len(out.Result.Content) != 2 || out.Result.Content[0].Role != "assistant" || out.Result.Content[0].Text != "the answer" {
					t.Fatalf("roles %v: common meaning changed", roles)
				}
			}
		}
	}
}
