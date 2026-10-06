package codex

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestLiveCodexAdmission(t *testing.T) {
	if os.Getenv("THEORA_LIVE") != "1" {
		t.Skip("THEORA_LIVE is not set")
	}
	auth, err := LoadAuth("../../.theora/config/codex-auth.json")
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(auth, Options{})
	for _, sample := range []struct {
		name string
		rows int
	}{
		{"300K", 46100},
		{"600K", 92300},
		{"900K", 138500},
	} {
		t.Run(sample.name, func(t *testing.T) {
			var text strings.Builder
			for i := 0; i < sample.rows; i++ {
				fmt.Fprintf(&text, "row %d amber cobalt\n", i)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			response, err := client.Complete(ctx, Request{
				Model: "gpt-6.1-sol", Effort: "low", RunID: "live-admission-" + sample.name,
				Instructions: "Respond with the single word pong. Do not repeat the input rows.",
				Items:        []Item{{Kind: "message", Role: "user", Text: text.String()}},
			})
			t.Logf("%s: status=%q error=%q request_error=%v Usage.Input=%d", sample.name, response.Status, response.Error, err, response.Usage.Input)
			if sample.name == "900K" {
				return // Observation only: context-length rejection is an expected result.
			}
			if err != nil {
				t.Fatal(err)
			}
			if response.Status != "completed" {
				t.Fatalf("expected completed for %s, got %q: %s", sample.name, response.Status, response.Error)
			}
		})
	}
}
