package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func runLargeGate(path string) error {
	fmt.Print(strings.Repeat("x", 500000) + strings.Repeat("한", 10000))
	fmt.Fprint(os.Stderr, "large gate stderr")
	if path == "pass" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "fixed\n" {
		return fmt.Errorf("large gate requires corrected content")
	}
	return nil
}

func TestGateTextBound(t *testing.T) {
	t.Run("exact limit", func(t *testing.T) {
		var output gateText
		want := strings.Repeat("a", gateOutputLimit)
		output.write(want)
		if got := output.string(); got != want {
			t.Fatalf("exact-limit output changed: got %d bytes", len(got))
		}
	})
	for _, test := range []struct {
		name, input string
		rawKept     func(string) int
	}{
		{"multibyte", strings.Repeat("界", 140000), func(s string) int { return len(s) }},
		{"rune boundary", strings.Repeat("a", gateOutputLimit-25) + "界" + strings.Repeat("b", 100), func(s string) int { return len(s) }},
		{"invalid bytes", strings.Repeat("\xff", 30000), utf8.RuneCountInString},
	} {
		t.Run(test.name, func(t *testing.T) {
			var output gateText
			output.write(test.input)
			got := output.string()
			if len(got) > gateOutputLimit || !utf8.ValidString(got) {
				t.Fatalf("invalid bounded output: %d bytes", len(got))
			}
			cut := strings.Index(got, "\n[truncated ")
			if cut < 0 {
				t.Fatal("missing truncation marker")
			}
			marker := fmt.Sprintf("\n[truncated %d bytes]", output.total-test.rawKept(got[:cut]))
			if got[cut:] != marker {
				t.Fatalf("incorrect omitted byte count: %q", got[cut:])
			}
		})
	}
}

func TestE2ELargeGateOutputBoundedFeedback(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.GateCommands = [][]string{childArgs("large", "t1.txt")}
	f.e = New(f.deps)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "broken\n"), nil
		}
		feedback := req.Items[len(req.Items)-1].Text
		if len(feedback) > gateOutputLimit+200 || !utf8.ValidString(feedback) {
			t.Errorf("unbounded or invalid round message: %d bytes", len(feedback))
		}
		requireText(t, feedback, "# Gate output", "[truncated ")
		return writeSubmit("t1.txt", "fixed\n"), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		packet := req.Items[0].Text
		if len(packet) > gateOutputLimit+5000 || !utf8.ValidString(packet) {
			t.Errorf("unbounded or invalid reviewer packet: %d bytes", len(packet))
		}
		requireText(t, packet, "Gate results:", "[truncated ")
		return passReview(), nil
	})
	f.done()
	if f.provider.count("t1/reviewer") != 1 {
		t.Fatal("passing gate did not reach review")
	}
	gates := runsAt(f.runs("t1"), "gate")
	if len(gates) != 2 || gates[0].Failure != graph.GateFailed || gates[1].Status != "succeeded" {
		t.Fatalf("unexpected gate rounds: %+v", gates)
	}
	for _, run := range gates {
		assertGateOutputStored(t, f, run)
	}
}

func assertGateOutputStored(t *testing.T, f *fixture, run store.Run) {
	var result struct {
		Output   string            `json:"output"`
		Commands []json.RawMessage `json:"commands"`
	}
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Output) > gateOutputLimit || !utf8.ValidString(result.Output) || len(result.Commands) != 1 {
		t.Fatalf("unbounded run result: %d bytes", len(result.Output))
	}
	var metadata map[string]any
	if err := json.Unmarshal(result.Commands[0], &metadata); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"Stdout", "Stderr", "stdout", "stderr"} {
		if _, ok := metadata[key]; ok {
			t.Fatalf("run result duplicated %s", key)
		}
	}
	if metadata["output_event"] != float64(1) {
		t.Fatal("run result duplicated raw command output or omitted event reference")
	}
	events, err := f.db.Events(f.ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	var recorded gate.CommandResult
	if len(events) != 1 || events[0].Kind != "tool_result" || json.Unmarshal([]byte(events[0].Payload), &recorded) != nil || utf8.RuneCount(recorded.Stdout) != 510000 {
		t.Fatal("full gate output missing from tool_result event")
	}
}

func TestE2EGateFailureAfterReviewUsesGateFeedback(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.deps.Limits.MaxFixRounds = 3
	f.deps.GateCommands = [][]string{childArgs("content", "t1.txt", "fixed\n")}
	f.e = New(f.deps)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return writeSubmit("t1.txt", "fixed\n"), nil
		case 1:
			requireText(t, req.Items[len(req.Items)-1].Text, "# Findings", "Check behavior")
			return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "broken\n"}),
				toolCall("submit", map[string]any{"summary": "Address review", "tests_run": []string{},
					"dispositions": []any{map[string]any{"finding": 1, "action": "fixed", "reason": "Changed implementation"}}})), nil
		default:
			feedback := req.Items[len(req.Items)-1].Text
			requireText(t, feedback, "# Gate output", "gate expected corrected content")
			if strings.Contains(feedback, "# Findings") || strings.Contains(req.Items[0].Text, "# Prior findings") {
				t.Error("stale findings leaked into gate repair context")
			}
			return writeSubmit("t1.txt", "fixed\n"), nil
		}
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		requireText(t, req.Items[0].Text, "# Prior findings", "Check behavior", "Changed implementation")
		return passReview(), nil
	})
	f.done()
	if f.provider.count("t1/implementer") != 3 || f.provider.count("t1/reviewer") != 2 {
		t.Fatal("review, gate repair, and subsequent review did not complete")
	}
}
