package agent

import (
	"context"
	"strings"
	"testing"
)

func TestLessonsAppendedToImplementerInstructions(t *testing.T) {
	t.Parallel()
	const lessons = "# Lessons\n\nChecklist.\n\n## sample_type (1)\n- When: a\n- Don't: b\n- Fix: c"
	guides := map[string]string{"implementer": toolInstructions, "reviewer": toolInstructions,
		"maestro": maestroToolInstructions, "briefer": briefToolInstructions, "babysitter": watchToolInstructions}
	for role, guide := range guides {
		s, _ := testSpec(t)
		s.Role = role
		plain, err := prepareSpec(s)
		if err != nil {
			t.Fatalf("%s without lessons: %v", role, err)
		}
		if plain.Instructions != s.Instructions+"\n\n"+guide {
			t.Fatalf("%s instructions changed without lessons: %q", role, plain.Instructions[len(s.Instructions):])
		}
		s.Lessons = lessons
		got, err := prepareSpec(s)
		if err != nil {
			t.Fatalf("%s with lessons: %v", role, err)
		}
		want := plain.Instructions
		if role == "implementer" {
			want += "\n\n" + lessons
		}
		if got.Instructions != want {
			t.Fatalf("%s instructions tail = %q", role, got.Instructions[len(s.Instructions):])
		}
	}

	s, p := testSpec(t, response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s.Lessons = lessons
	if _, err := Run(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if len(p.requests) != 1 || !strings.HasSuffix(p.requests[0].Instructions, toolInstructions+"\n\n"+lessons) {
		t.Fatalf("request instructions do not end with lessons: %+v", p.requests)
	}
}
