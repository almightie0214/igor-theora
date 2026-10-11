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

func TestWatchTriggersOnFirstWriteAndBudgetThirds(t *testing.T) {
	t.Run("separate milestones and denied write", func(t *testing.T) {
		s, p := watchSpec(t,
			response(call("write_file", `{"path":".git/bad","content":"x"}`)),
			response(call("edit_file", `{"path":"file.txt","old":"base","new":"new"}`)),
			watchReply(30, call("list_dir", `{"path":"."}`)),
			watchReply(30, call("read_file", `{"path":"file.txt"}`)),
			response(call("list_dir", `{"path":"."}`)), response(watchSubmit()))
		s.Limits.MaxTotalTokens = 90
		var triggers []string
		s.Watch = func(_ context.Context, trigger, trace string) (string, error) {
			triggers = append(triggers, trigger)
			wantRequests := []int{2, 3, 4}
			if len(p.requests) != wantRequests[len(triggers)-1] {
				t.Fatalf("watch after request %d: %s", len(p.requests), trigger)
			}
			return "", nil
		}
		r, err := Run(context.Background(), s)
		if err != nil || r.Kind != "submit" || !reflect.DeepEqual(triggers, []string{"first_write", "budget_33", "budget_66"}) {
			t.Fatalf("triggers=%v kind=%s err=%v", triggers, r.Kind, err)
		}
	})
	t.Run("combined and pending terminal", testWatchCombinedTerminal)
	t.Run("restored writes are not counted", func(t *testing.T) {
		s, _ := watchSpec(t, response(watchSubmit()))
		s.Prior = &Conversation{Items: []codex.Item{{Kind: "message", Role: "user", Text: "packet"}, call("write_file", `{"path":"file.txt","content":"old"}`), {Kind: "function_call_output", CallID: "write_file", Output: "ok"}}}
		s.Continued, s.Limits.MaxTotalTokens = true, 90
		s.Limits.MaxRunDuration = 1000000000
		s.Watch = func(context.Context, string, string) (string, error) {
			t.Fatal("restored write triggered watch")
			return "", nil
		}
		if _, err := Run(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	})
}

func testWatchCombinedTerminal(t *testing.T) {
	for _, terminal := range []string{"submit", "ask_user"} {
		for _, text := range []string{"", "Check the scope."} {
			t.Run(terminal+text, func(t *testing.T) {
				end := watchSubmit()
				if terminal == "ask_user" {
					end = call("ask_user", `{"question":"which?"}`)
				}
				s, p := watchSpec(t, watchReply(30, call("write_file", `{"path":"file.txt","content":"new"}`), end, call("delete_file", `{"path":"file.txt"}`)), response(watchSubmit()))
				s.Limits.MaxTotalTokens = 90
				checks := 0
				s.Watch = func(_ context.Context, trigger, trace string) (string, error) {
					checks++
					if trigger != "first_write,budget_33" || len(p.requests) != 1 {
						t.Fatalf("trigger=%s requests=%d", trigger, len(p.requests))
					}
					return text, nil
				}
				r, err := Run(context.Background(), s)
				if terminal == "ask_user" && text == "" {
					var e *RunError
					if !errors.As(err, &e) || e.Failure != "needs_input" {
						t.Fatal(err)
					}
				} else if err != nil {
					t.Fatal(err)
				}
				if checks != 1 {
					t.Fatalf("checks=%d", checks)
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
			s, _ := testSpec(t, watchReply(80, end))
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
			s, p := watchSpec(t, response(call("edit_file", `{"path":"file.txt","old":"base","new":"changed"}`)), response(watchSubmit()))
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
			if _, err := Run(context.Background(), s); err != nil {
				t.Fatal(err)
			}
			last := p.requests[1].Items[len(p.requests[1].Items)-1]
			if text != "" && (last.Kind != "message" || last.Role != "user" || last.Text != "# Direction check\n\n"+text) {
				t.Fatalf("last=%+v", last)
			}
			if text == "" && last.Kind != "function_call_output" {
				t.Fatalf("unexpected message=%+v", last)
			}
			want := map[string]any{"watch": map[string]any{"trigger": "first_write", "nudged": text != ""}}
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
	repeated := call("write_file", `{"path":"file.txt","content":"same"}`)
	s, _ := watchSpec(t, response(repeated), response(repeated), response(repeated), response(repeated))
	s.Limits.NoProgressWindow = 2
	s.Watch = func(context.Context, string, string) (string, error) { return "Check scope.", nil }
	_, err := Run(context.Background(), s)
	var e *RunError
	if !errors.As(err, &e) || e.Failure != "no_progress" {
		t.Fatalf("err=%v", err)
	}
}
