package implement_test

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/implement"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

type sizedProvider struct {
	provider
	windows [][2]string
}

func (p *sizedProvider) Window(_ context.Context, provider, model string) (int, error) {
	p.windows = append(p.windows, [2]string{provider, model})
	return 100, nil
}

func TestCompaction(t *testing.T) {
	for _, input := range []int{59, 60, 61} {
		first := reply(call("a", "write", `{"path":"file.go","content":"large old contents"}`),
			call("b", "edit", `{"path":"other.go","old":"a","new":"b"}`),
			call("c", "shell", `{"command":"go test"}`),
			call("d", "shell", `{"command":"server","background":true}`))
		first.Provider, first.Model, first.Usage.Input = "fallback", "actual", input
		p := new(sizedProvider)
		p.replies = []codex.Response{first}
		if input > 60 {
			p.replies = append(p.replies, reply(codex.Item{Kind: "message", Role: "assistant", Text: "계속할 일"}))
		}
		last := reply(report("done"))
		last.Provider, last.Model = "next", "final"
		p.replies = append(p.replies, last)
		w := &worker{shellResult: sandbox.Result{Exit: 9, Stopped: "stalled"}}
		var events []implement.Compaction
		res, err := implement.Run(t.Context(), implement.Session{Contract: "contract", Goal: "goal", AgentsMD: "agents", ClaudeMD: "claude", Handoff: "handoff", Compact: 60, Provider: p, Executor: w, Record: func(e implement.Event) {
			if e.Compaction != nil {
				events = append(events, *e.Compaction)
			}
		}})
		if err != nil || res.Reason != implement.Reported || !slices.Equal(p.windows, [][2]string{{"fallback", "actual"}, {"next", "final"}}) {
			t.Fatalf("input %d: %+v %v windows %v", input, res, err, p.windows)
		}
		if input <= 60 {
			if len(p.requests) != 2 || len(events) != 0 || outputs(p.requests[1])["a"] != "ok" {
				t.Fatalf("compacted at %d", input)
			}
			continue
		}
		if len(p.requests) != 3 || !slices.Equal(events, []implement.Compaction{{InputTokens: 61, SummaryBytes: len("계속할 일")}}) {
			t.Fatalf("requests %d events %v", len(p.requests), events)
		}
		checkCompactedConversation(t, p.requests)
	}
}

func checkCompactedConversation(t *testing.T, requests []codex.Request) {
	t.Helper()
	summary := requests[1]
	if outputs(summary)["a"] != "ok" || !strings.Contains(summary.Items[len(summary.Items)-1].Text, "요약") {
		t.Fatal("missing summary request or tool exchange")
	}
	next := requests[2]
	if next.RunID != requests[0].RunID || next.Instructions != "contract" || len(next.Items) != 6 || !reflect.DeepEqual(next.Items[:4], requests[0].Items) || !strings.Contains(next.Items[5].Text, "계속할 일") {
		t.Fatalf("compacted request: %+v", next)
	}
	for _, want := range []string{"file.go", "other.go", "go test", `"exit_code":9`, `"stopped":"stalled"`, "server", `"background_id":42`} {
		if !strings.Contains(next.Items[4].Text, want) {
			t.Errorf("facts missing %q: %s", want, next.Items[4].Text)
		}
	}
}

func TestCompactionContextFull(t *testing.T) {
	for _, duringSummary := range []bool{true, false} {
		first := reply(call("read", "read", `{"path":"log"}`))
		first.Usage.Input = 81
		p := new(sizedProvider)
		p.replies = []codex.Response{first}
		if !duringSummary {
			p.replies = append(p.replies, reply(codex.Item{Kind: "message", Role: "assistant", Text: "continue"}))
		}
		p.replies = append(p.replies, codex.Response{})
		wantCalls := len(p.replies)
		p.lastErr = codex.ErrContextOverflow
		res, err := implement.Run(t.Context(), implement.Session{Provider: p, Executor: new(worker)})
		if err != nil || res.Reason != implement.ContextFull || len(p.requests) != wantCalls {
			t.Fatalf("during summary %t: %+v %v (%d calls)", duringSummary, res, err, len(p.requests))
		}
	}
}
