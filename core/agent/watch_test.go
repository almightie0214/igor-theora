package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func watchSpec(t *testing.T, replies ...codex.Response) (Spec, *queuedProvider) {
	s, p := compactionSpec(t, 500000, 100, replies...)
	s.Prior, s.ContextTokens = nil, 0
	return s, p
}

func watchReply(tokens int, items ...codex.Item) codex.Response {
	r := response(items...)
	r.Usage = codex.Usage{Input: 100 + tokens, CachedInput: 100}
	return r
}

func watchSubmit() codex.Item { return call("submit", `{"summary":"done","tests_run":[]}`) }

func watchWrite(path string, lines int) codex.Item {
	args, err := json.Marshal(map[string]string{"path": path, "content": strings.Repeat("x\n", lines-1) + "x"})
	if err != nil {
		panic(err)
	}
	return call("write_file", string(args))
}

func TestWatchTriggersOnWrittenLinesAndSubmit(t *testing.T) {
	t.Run("separate checks and unsuccessful writes", func(t *testing.T) {
		bad := watchWrite(".git/bad", 200)
		failed := call("edit_file", fmt.Sprintf(`{"path":"file.txt","old":"absent","new":%q}`, strings.Repeat("x\n", 199)+"x"))
		s, p := watchSpec(t, response(bad), response(failed),
			response(call("edit_file", `{"path":"file.txt","old":"base","new":"new"}`)),
			response(watchWrite("file.txt", 199)), response(watchWrite("file.txt", 20)),
			watchReply(60, call("list_dir", `{"path":"."}`)), response(watchSubmit()))
		s.Limits.MaxTotalTokens = 90
		var triggers []string
		s.Watch = func(_ context.Context, trigger, trace string) (string, error) {
			triggers = append(triggers, trigger)
			wantRequests := []int{4, 7}
			if len(triggers) > 2 || len(p.requests) != wantRequests[len(triggers)-1] {
				t.Fatalf("watch after request %d: %s", len(p.requests), trigger)
			}
			return "", nil
		}
		r, err := Run(context.Background(), s)
		if err != nil || r.Kind != "submit" || !reflect.DeepEqual(triggers, []string{"written_200", "submit"}) {
			t.Fatalf("triggers=%v kind=%s err=%v", triggers, r.Kind, err)
		}
	})
	t.Run("submit and combined checks", testWatchSubmitTerminal)
	t.Run("no write", func(t *testing.T) {
		s, _ := watchSpec(t, watchReply(60, watchSubmit()))
		s.Limits.MaxTotalTokens = 90
		s.Watch = func(context.Context, string, string) (string, error) { t.Fatal("unexpected watch"); return "", nil }
		if _, err := Run(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("ask user", func(t *testing.T) {
		s, _ := watchSpec(t, response(watchWrite("file.txt", 250), call("ask_user", `{"question":"which?"}`)))
		s.Watch = func(context.Context, string, string) (string, error) { t.Fatal("ask_user checked"); return "", nil }
		_, err := Run(context.Background(), s)
		var e *RunError
		if !errors.As(err, &e) || e.Failure != "needs_input" {
			t.Fatal(err)
		}
	})
	t.Run("delete counts one line", func(t *testing.T) {
		s, _ := watchSpec(t, response(watchWrite("new.txt", 199)), response(call("delete_file", `{"path":"file.txt"}`)), response(watchSubmit()))
		var triggers []string
		s.Watch = func(_ context.Context, trigger, _ string) (string, error) {
			triggers = append(triggers, trigger)
			return "", nil
		}
		_, err := Run(context.Background(), s)
		if err != nil || !reflect.DeepEqual(triggers, []string{"written_200", "submit"}) {
			t.Fatalf("triggers=%v err=%v", triggers, err)
		}
	})
}

func testWatchSubmitTerminal(t *testing.T) {
	for _, lines := range []int{1, 250} {
		for _, text := range []string{"", "Check the scope."} {
			t.Run(fmt.Sprint(lines)+text, func(t *testing.T) {
				s, p := watchSpec(t, response(watchWrite("file.txt", lines), watchSubmit(), call("delete_file", `{"path":"file.txt"}`)), response(watchSubmit()))
				checks := 0
				s.Watch = func(_ context.Context, trigger, trace string) (string, error) {
					checks++
					want := "submit"
					if lines >= 200 {
						want = "written_200,submit"
					}
					if trigger != want || len(p.requests) != 1 {
						t.Fatalf("trigger=%s requests=%d", trigger, len(p.requests))
					}
					return text, nil
				}
				r, err := Run(context.Background(), s)
				if err != nil || r.Kind != "submit" || checks != 1 {
					t.Fatalf("kind=%s checks=%d err=%v", r.Kind, checks, err)
				}
				want := 1
				if text != "" {
					want = 2
					items := p.requests[1].Items
					if items[len(items)-1].Text != "# Direction check\n\n"+text || items[len(items)-2].Output != directionPending {
						t.Fatalf("items=%+v", items)
					}
				}
				if len(p.requests) != want || strings.Contains(watchConversation(r.Conversation.Items), "delete_file") {
					t.Fatalf("requests=%d conversation=%+v", len(p.requests), r.Conversation)
				}
			})
		}
	}
}

func stopWatchRun(t *testing.T, s Spec, p *queuedProvider) Result {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.before = func() {
		if len(p.responses) == 0 {
			cancel()
		}
	}
	r, err := Run(ctx, s)
	var e *RunError
	if !errors.As(err, &e) || e.Failure != "interrupted" || r.Submit != nil {
		t.Fatalf("kind=%s err=%v", r.Kind, err)
	}
	return r
}

func nextWatchRun(s Spec, r Result, replies ...codex.Response) (Spec, *queuedProvider) {
	p := &queuedProvider{responses: replies}
	s.Provider, s.Prior, s.Continued = p, &r.Conversation, true
	s.Limits.MaxTotalTokens, s.Limits.MaxRunDuration = 1000000, time.Hour
	return s, p
}

func TestWatchSubmitAcrossRoundsAndContinuation(t *testing.T) {
	t.Run("new round ignores prior writes", func(t *testing.T) {
		for _, lines := range []int{0, 200} {
			s, p := watchSpec(t, response(watchWrite("file.txt", 250)))
			prior := stopWatchRun(t, s, p)
			s.Prior, s.RoundMessage = &prior.Conversation, "# Round 2"
			p = &queuedProvider{responses: []codex.Response{response(watchSubmit())}}
			if lines > 0 {
				p.responses = append([]codex.Response{response(watchWrite("file.txt", lines))}, p.responses...)
			}
			s.Provider = p
			var triggers []string
			s.Watch = func(_ context.Context, trigger, _ string) (string, error) {
				triggers = append(triggers, trigger)
				return "", nil
			}
			r, err := Run(context.Background(), s)
			var want []string
			if lines > 0 {
				want = []string{"written_200", "submit"}
			}
			if err != nil || r.Kind != "submit" || !reflect.DeepEqual(triggers, want) {
				t.Fatalf("lines=%d triggers=%v err=%v", lines, triggers, err)
			}
		}
	})
	t.Run("continued worktree", func(t *testing.T) {
		for _, changed := range []bool{false, true} {
			s, p := watchSpec(t, response(call("list_dir", `{"path":"."}`)))
			if changed {
				p.responses = []codex.Response{response(watchWrite("file.txt", 1))}
			}
			prior := stopWatchRun(t, s, p)
			s, _ = nextWatchRun(s, prior, response(watchSubmit()))
			var triggers []string
			s.Watch = func(_ context.Context, trigger, _ string) (string, error) {
				triggers = append(triggers, trigger)
				return "", nil
			}
			r, err := Run(context.Background(), s)
			var want []string
			if changed {
				want = []string{"submit"}
			}
			if err != nil || r.Kind != "submit" || !reflect.DeepEqual(triggers, want) {
				t.Fatalf("changed=%t triggers=%v err=%v", changed, triggers, err)
			}
		}
	})
	t.Run("git read failure is fail open", func(t *testing.T) {
		s, _ := watchSpec(t, response(watchSubmit()))
		s.Continued, s.BaseCommit = true, "missing-base"
		s.Limits.MaxTotalTokens, s.Limits.MaxRunDuration = 1000000, time.Hour
		var note string
		s.Sink = func(kind string, payload json.RawMessage) error {
			if kind == Note {
				note = string(payload)
			}
			return nil
		}
		s.Watch = func(context.Context, string, string) (string, error) {
			t.Fatal("failed trace was sent")
			return "", nil
		}
		r, err := Run(context.Background(), s)
		if err != nil || r.Kind != "submit" || !strings.Contains(note, `"trigger":"submit"`) || !strings.Contains(note, `"error":`) {
			t.Fatalf("note=%s err=%v", note, err)
		}
	})
	t.Run("compacted write", testWatchCompactedSubmit)
	t.Run("run counters reset", testWatchRunCountersReset)
}

func testWatchCompactedSubmit(t *testing.T) {
	read := response(call("read_file", `{"path":"file.txt"}`))
	read.Usage = codex.Usage{Input: 250000, CachedInput: 250000}
	write := call("write_file", fmt.Sprintf(`{"path":"file.txt","content":%q}`, strings.Repeat("x", 10000)))
	s, p := watchSpec(t, response(write), read, deltaResponse(`{}`))
	s.ContextTokens = 500000
	prior := stopWatchRun(t, s, p)
	checkpointFound := false
	for _, item := range prior.Conversation.Items {
		if item.Name == "write_file" {
			t.Fatal("checkpoint did not fold the write")
		}
		checkpointFound = checkpointFound || checkpointMessage(item)
	}
	if !checkpointFound || len(p.requests) != 4 || len(p.requests[2].OutputSchema) == 0 {
		t.Fatal("actual compaction did not run")
	}
	s, _ = nextWatchRun(s, prior, response(watchSubmit()))
	var triggers []string
	s.Watch = func(_ context.Context, trigger, _ string) (string, error) {
		triggers = append(triggers, trigger)
		return "", nil
	}
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "submit" || !reflect.DeepEqual(triggers, []string{"submit"}) {
		t.Fatalf("triggers=%v err=%v", triggers, err)
	}
}

func testWatchRunCountersReset(t *testing.T) {
	for _, terminal := range []bool{false, true} {
		s, p := watchSpec(t, response(watchWrite("file.txt", 200)))
		firstWant := "written_200"
		if terminal {
			p.responses = []codex.Response{response(watchWrite("file.txt", 1), watchSubmit())}
			firstWant = "submit"
		}
		var triggers []string
		s.Watch = func(_ context.Context, trigger, _ string) (string, error) {
			triggers = append(triggers, trigger)
			if terminal {
				return "Check scope.", nil
			}
			return "", nil
		}
		prior := stopWatchRun(t, s, p)
		if !reflect.DeepEqual(triggers, []string{firstWant}) {
			t.Fatal(triggers)
		}
		triggers = nil
		replies := []codex.Response{response(watchSubmit()), response(watchSubmit())}
		if !terminal {
			replies = append([]codex.Response{response(watchWrite("file.txt", 20))}, replies...)
		}
		s, p = nextWatchRun(s, prior, replies...)
		r, err := Run(context.Background(), s)
		if err != nil || r.Kind != "submit" || !reflect.DeepEqual(triggers, []string{"submit"}) {
			t.Fatalf("terminal=%t triggers=%v err=%v", terminal, triggers, err)
		}
		if terminal {
			items := p.requests[0].Items
			if items[len(items)-1].Text != "# Direction check\n\nCheck scope." {
				t.Fatal("restart did not follow the submit nudge")
			}
		}
	}
}

func TestWatchDisabledForOtherRolesAndNil(t *testing.T) {
	for _, role := range []string{"implementer", "reviewer", "maestro", "briefer", "babysitter"} {
		t.Run(role, func(t *testing.T) {
			end := watchSubmit()
			switch role {
			case "reviewer":
				end = call("submit_review", `{"verdict":"pass","findings":[],"summary":"ok","prior":[]}`)
			case "maestro", "briefer":
				end = call("reply", `{"text":"ok"}`)
			case "babysitter":
				end = call("ok", `{}`)
			}
			s, _ := watchSpec(t, watchReply(80, end))
			if role == "implementer" {
				s, _ = watchSpec(t, response(watchWrite("file.txt", 200)), response(end))
			}
			s.Role, s.Limits.MaxTotalTokens = role, 90
			if role != "implementer" {
				s.Watch = func(context.Context, string, string) (string, error) { t.Fatal("non implement watch"); return "", nil }
			}
			if _, err := Run(context.Background(), s); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestWatchNudgeAppendsDirectionCheck(t *testing.T) {
	for _, text := range []string{"", "Read the constraint before adding this API."} {
		t.Run(text, func(t *testing.T) {
			s, p := watchSpec(t, response(watchWrite("file.txt", 1), watchSubmit()), response(watchSubmit()))
			var notes []map[string]any
			s.Sink = func(kind string, payload json.RawMessage) error {
				if kind == Note {
					var value map[string]any
					if err := json.Unmarshal(payload, &value); err != nil {
						return err
					}
					notes = append(notes, value)
				}
				return nil
			}
			s.Watch = func(context.Context, string, string) (string, error) { return text, nil }
			r, err := Run(context.Background(), s)
			if err != nil {
				t.Fatal(err)
			}
			last := r.Conversation.Items[len(r.Conversation.Items)-1]
			if text != "" {
				last = p.requests[1].Items[len(p.requests[1].Items)-1]
			}
			if text != "" && (last.Kind != "message" || last.Role != "user" || last.Text != "# Direction check\n\n"+text) {
				t.Fatalf("last=%+v", last)
			}
			if text == "" && last.Kind != "function_call_output" {
				t.Fatalf("unexpected message=%+v", last)
			}
			want := map[string]any{"watch": map[string]any{"trigger": "submit", "nudged": text != ""}}
			if len(notes) != 1 || !reflect.DeepEqual(notes[0], want) {
				t.Fatalf("notes=%v", notes)
			}
		})
	}
}

func TestWatchFailureDoesNotFailRun(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		t.Run(fmt.Sprint(canceled), func(t *testing.T) {
			s, _ := watchSpec(t, response(call("edit_file", `{"path":"file.txt","old":"base","new":"changed"}`)), response(watchSubmit()))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var log bytes.Buffer
			s.Logger = slog.New(slog.NewJSONHandler(&log, nil))
			var note string
			s.Sink = func(kind string, payload json.RawMessage) error {
				if kind == Note {
					note = string(payload)
				}
				return nil
			}
			s.Watch = func(context.Context, string, string) (string, error) {
				if canceled {
					cancel()
				}
				return "ignore error text", errors.New("check unavailable")
			}
			r, err := Run(ctx, s)
			if canceled {
				var e *RunError
				if !errors.As(err, &e) || e.Failure != "interrupted" {
					t.Fatalf("err=%v", err)
				}
			} else if err != nil || r.Kind != "submit" {
				t.Fatalf("kind=%s err=%v", r.Kind, err)
			}
			if !strings.Contains(log.String(), `"level":"WARN"`) || !strings.Contains(note, `"error":"check unavailable"`) || strings.Contains(watchConversation(r.Conversation.Items), "ignore error text") {
				t.Fatalf("log=%s note=%s", log.String(), note)
			}
		})
	}
}

func TestWatchDoesNotResetProgress(t *testing.T) {
	repeated := watchWrite("file.txt", 200)
	s, _ := watchSpec(t, response(repeated), response(repeated), response(repeated), response(repeated))
	s.Limits.NoProgressWindow = 2
	s.Watch = func(context.Context, string, string) (string, error) { return "Check scope.", nil }
	_, err := Run(context.Background(), s)
	var e *RunError
	if !errors.As(err, &e) || e.Failure != "no_progress" {
		t.Fatalf("err=%v", err)
	}
}
