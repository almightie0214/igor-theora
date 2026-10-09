package agent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestWatchTerminalFailureAndCancellation(t *testing.T) {
	for _, mode := range []string{"error", "parent", "duration"} {
		t.Run(mode, func(t *testing.T) {
			s, p := watchSpec(t, response(call("write_file", `{"path":"file.txt","content":"new"}`), watchSubmit()))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s.Watch = func(context.Context, string, string) (string, error) {
				switch mode {
				case "parent":
					cancel()
				case "duration":
					s.Clock.(*fixedClock).advance(3 * time.Hour)
				}
				return "", errors.New("check failed")
			}
			r, err := Run(ctx, s)
			if mode == "error" {
				if err != nil || r.Kind != "submit" {
					t.Fatalf("kind=%s err=%v", r.Kind, err)
				}
			} else {
				want := "interrupted"
				if mode == "duration" {
					want = "budget_exhausted"
				}
				var e *RunError
				if !errors.As(err, &e) || e.Failure != want || r.Submit != nil {
					t.Fatalf("kind=%s err=%v", r.Kind, err)
				}
			}
			if len(p.requests) != 1 {
				t.Fatal("cancellation made another request")
			}
		})
	}
}

func TestWatchRejectsFailedWritesAndUsesRemainingBudget(t *testing.T) {
	s, _ := watchSpec(t,
		response(call("edit_file", `{"path":"file.txt","old":"absent","new":"x"}`)),
		response(call("delete_file", `{"path":"missing"}`)),
		watchReply(31, call("list_dir", `{"path":"."}`)),
		response(watchSubmit()))
	s.Watch = func(context.Context, string, string) (string, error) {
		t.Fatal("failed write triggered watch")
		return "", nil
	}
	if _, err := Run(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	s, _ = watchSpec(t, watchReply(500, call("list_dir", `{"path":"."}`)), watchReply(3, call("read_file", `{"path":"file.txt"}`)), watchReply(4, call("search", `{"pattern":"base"}`)), response(watchSubmit()))
	s.Continued, s.Limits.MaxTotalTokens, s.Limits.MaxRunDuration = true, 10, time.Hour
	var triggers []string
	s.Watch = func(_ context.Context, trigger, _ string) (string, error) {
		triggers = append(triggers, trigger)
		return "", nil
	}
	r, err := Run(context.Background(), s)
	// Continued first input is excluded: 3/10 is below one third, 7/10 crosses both.
	if err != nil || r.Kind != "submit" || len(triggers) != 1 || triggers[0] != "budget_33,budget_66" {
		t.Fatalf("triggers=%v err=%v", triggers, err)
	}
}

func TestWatchBudgetOnlyBeforeTerminal(t *testing.T) {
	s, _ := watchSpec(t, watchReply(6, watchSubmit()))
	s.Limits.MaxTotalTokens = 9
	checks := 0
	s.Watch = func(_ context.Context, trigger, _ string) (string, error) {
		checks++
		if trigger != "budget_33,budget_66" {
			t.Fatalf("trigger=%s", trigger)
		}
		return "", nil
	}
	if _, err := Run(context.Background(), s); err != nil || checks != 1 {
		t.Fatalf("checks=%d err=%v", checks, err)
	}
}

func TestWatchRunsBeforeCompaction(t *testing.T) {
	first := response(call("edit_file", `{"path":"file.txt","old":"base","new":"new"}`))
	first.Usage = codex.Usage{Input: 250000, CachedInput: 250000}
	s, p := compactionSpec(t, 500000, 10000, first, deltaResponse(`{}`), response(watchSubmit()))
	checked := false
	s.Watch = func(_ context.Context, trigger, trace string) (string, error) {
		checked = true
		if trigger != "first_write" || len(p.requests) != 1 {
			t.Fatalf("trigger=%s requests=%d", trigger, len(p.requests))
		}
		return "Check the premise.", nil
	}
	r, err := Run(context.Background(), s)
	if err != nil || !checked || r.Kind != "submit" || len(p.requests) != 3 {
		t.Fatalf("checked=%t kind=%s requests=%d err=%v", checked, r.Kind, len(p.requests), err)
	}
	if p.requests[2].Items[len(p.requests[2].Items)-1].Text != "# Direction check\n\nCheck the premise." {
		t.Fatal("compaction lost the direction check")
	}
}

func TestWatchHeldTerminalClearsEmptyResponseCount(t *testing.T) {
	for _, terminal := range []string{"submit", "ask_user"} {
		t.Run(terminal, func(t *testing.T) {
			end := watchSubmit()
			if terminal == "ask_user" {
				end = call("ask_user", `{"question":"Which behavior?"}`)
			}
			s, p := watchSpec(t,
				response(codex.Item{Kind: "message", Role: "assistant", Text: "I will inspect the scope."}),
				response(call("write_file", `{"path":"file.txt","content":"changed"}`), end),
				response(codex.Item{Kind: "message", Role: "assistant", Text: "The advice is correct; I adjusted direction."}),
				response(watchSubmit()))
			checks := 0
			s.Watch = func(_ context.Context, trigger, _ string) (string, error) {
				checks++
				if trigger != "first_write" || len(p.requests) != 2 {
					t.Fatalf("trigger=%s requests=%d", trigger, len(p.requests))
				}
				return "Check the declared scope.", nil
			}
			r, err := Run(context.Background(), s)
			if err != nil || r.Kind != "submit" || checks != 1 || len(p.requests) != 4 {
				t.Fatalf("kind=%s checks=%d requests=%d err=%v", r.Kind, checks, len(p.requests), err)
			}
			items := p.requests[2].Items
			if items[len(items)-2].Output != directionPending || items[len(items)-1].Text != "# Direction check\n\nCheck the declared scope." {
				t.Fatalf("held terminal conversation=%+v", items)
			}
		})
	}
}
