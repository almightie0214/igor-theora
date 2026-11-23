package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestCLILoop(t *testing.T) {
	t.Run("working directories", checkCLIDirectories)
	t.Run("progress and submit validation", checkCLIProgress)
	t.Run("tool execution matches selected provider", checkCLIToolExecution)
	t.Run("tool call format notice", checkCLIToolCallNotice)
	t.Run("measurement and cache", checkCLIMeasurement)
	t.Run("unmeasured transition compacts", checkCLIWindow)
	t.Run("assistant exposure", checkCLIExposure)
	t.Run("recording failure", checkCLIRecordingFailure)
	t.Run("refresh context", checkCLIRefreshContext)
}

func cliEvents(spec *Spec) *[]EventRecord {
	events := new([]EventRecord)
	spec.Sink = func(kind string, data json.RawMessage) error {
		*events = append(*events, EventRecord{Kind: kind, Payload: string(data)})
		return nil
	}
	return events
}

func cliResponse(items ...codex.Item) codex.Response {
	r := response(items...)
	r.Agent = true
	r.Usage = codex.Usage{Input: 900000, CachedInput: 500000, Output: 11, Known: codex.UsageKnown{Input: true}}
	return r
}

func checkCLIDirectories(t *testing.T) {
	for _, tc := range []struct {
		role                   string
		explicit, withoutWrite bool
	}{
		{role: "implementer"}, {role: "designer"}, {role: "reviewer"}, {role: "retro"},
		{role: "reviewer", explicit: true}, {role: "implementer", explicit: true},
		{role: "implementer", withoutWrite: true},
	} {
		t.Run(fmt.Sprintf("%s/explicit=%t/no-write=%t", tc.role, tc.explicit, tc.withoutWrite), func(t *testing.T) {
			s, _ := testSpec(t)
			s.Role, s.TempDir = tc.role, filepath.Join(t.TempDir(), "run")
			s.CheckCards = func(cards []Card) error { return ValidateCards(cards, nil) }
			s.AssetRoot, s.AssetHome = t.TempDir(), t.TempDir()
			s.RunIdleTimeout = 17 * time.Minute
			want := s.Worktree
			if tc.role == "designer" {
				s.Assistant = &Assistant{ProjectDir: t.TempDir()}
				want = s.Assistant.ProjectDir
			}
			if tc.role == "reviewer" || tc.role == "retro" || tc.withoutWrite {
				want = s.TempDir
			}
			if tc.withoutWrite {
				s.Without = []string{"write_file"}
			}
			if tc.explicit {
				s.CLIDir = t.TempDir()
				want = s.CLIDir
			}
			calls := 0
			s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
				calls++
				if req.CLI == nil {
					return codex.Response{}, errors.New("missing CLI context")
				}
				if err := cliContextError(req, s, want); err != nil {
					return codex.Response{}, err
				}
				if (req.Observer != nil) != (tc.role == "designer") {
					t.Error("HTTP observer changed")
				}
				return cliResponse(roleEnd(tc.role)), nil
			})
			r, err := Run(t.Context(), s)
			if err != nil || r.Kind != roleEnd(tc.role).Name || calls != 1 {
				t.Fatalf("kind=%s calls=%d err=%v", r.Kind, calls, err)
			}
		})
	}
}

func checkCLIProgress(t *testing.T) {
	s, _ := testSpec(t)
	s.TempDir = filepath.Join(t.TempDir(), "run")
	events := cliEvents(&s)
	calls := 0
	s.CheckSubmit = func() error {
		if calls == 1 {
			return errors.New("candidate not ready")
		}
		return nil
	}
	long := strings.Repeat("界", 30000)
	s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		calls++
		if req.Observer != nil || req.CLI == nil {
			return codex.Response{}, errors.New("incorrect request observers")
		}
		if calls == 1 {
			for _, event := range []codex.StreamEvent{
				{Op: "tool_call", CallID: "native-1", Name: "Read", Text: `{"file_path":"file.go"}`},
				{Op: "tool_result", CallID: "native-1", Name: "Read", Text: long},
			} {
				if err := req.CLI.Tool(event); err != nil {
					return codex.Response{}, err
				}
			}
		} else if !strings.Contains(skillOutputForCLI(req.Items, "submit"), "candidate not ready") {
			return codex.Response{}, errors.New("submit rejection missing from next request")
		}
		return cliResponse(roleEnd("implementer")), nil
	})
	r, err := Run(t.Context(), s)
	if err != nil || r.Kind != "submit" || calls != 2 {
		t.Fatalf("kind=%s calls=%d err=%v", r.Kind, calls, err)
	}
	assertCLIProgressEvents(t, *events, long)
	requests, err := AssembleRequests(*events)
	if err != nil || len(requests) != 2 {
		t.Fatalf("requests=%d err=%v", len(requests), err)
	}
	for _, req := range requests {
		for _, item := range req.Items {
			if item.CallID == "native-1" || strings.Contains(item.Output, long[:100]) {
				t.Fatal("native progress leaked into conversation")
			}
		}
	}
	if !strings.Contains(skillOutputForCLI(requests[1].Items, "submit"), "candidate not ready") {
		t.Fatal("reconstructed request lost submit rejection")
	}
}

func checkCLIToolCallNotice(t *testing.T) {
	resp := cliResponse(codex.Item{Kind: "message", Role: "assistant", Text: "Waiting for results."})
	s, p := testSpec(t, resp, resp)
	r, err := Run(t.Context(), s)
	assertFailure(t, err, "no_progress")
	if len(p.requests) != 2 || len(engineNotices(r.Conversation.Items)) != 1 {
		t.Fatalf("requests=%d notices=%+v", len(p.requests), engineNotices(r.Conversation.Items))
	}
	notices := engineNotices(p.requests[1].Items)
	if len(notices) != 1 || notices[0].Role != "user" {
		t.Fatalf("retry notices=%+v", notices)
	}
	for _, want := range []string{"tool 호출이 없다", "`submit`", `{"calls":[{"name":`, `"arguments":{}`, "최종 답 전체", "JSON 값 하나"} {
		if !strings.Contains(notices[0].Text, want) {
			t.Fatalf("notice missing %q: %q", want, notices[0].Text)
		}
	}
}

func checkCLIToolExecution(t *testing.T) {
	for _, cli := range []bool{true, false} {
		t.Run(fmt.Sprintf("write/cli=%t", cli), func(t *testing.T) {
			s, _ := testSpec(t)
			turns := 0
			s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
				turns++
				if turns == 1 {
					r := response(call("write_file", `{"path":"cli.txt","content":"written"}`))
					r.Agent = cli
					return r, nil
				}
				denied := skillOutputForCLI(req.Items, "write_file") == "unknown tool: write_file"
				if denied != cli {
					return codex.Response{}, fmt.Errorf("write_file denied=%t, CLI=%t", denied, cli)
				}
				r := response(roleEnd("implementer"))
				r.Agent = cli
				return r, nil
			})
			r, err := Run(t.Context(), s)
			if err != nil || r.Kind != "submit" || turns != 2 {
				t.Fatalf("kind=%s turns=%d err=%v", r.Kind, turns, err)
			}
			body, err := os.ReadFile(filepath.Join(s.Worktree, "cli.txt"))
			if cli && !errors.Is(err, os.ErrNotExist) || !cli && (err != nil || string(body) != "written") {
				t.Fatalf("unexpected worktree state: %q, %v", body, err)
			}
		})
	}
	t.Run("review", func(t *testing.T) {
		s, p := testSpec(t, cliResponse(call("diff", `{}`), call("read_file", `{"path":"subject.txt"}`)), cliResponse(roleEnd("reviewer")))
		s.Role, s.BaseCommit, s.CandidateCommit = "reviewer", "base", "candidate"
		s.executor = &scriptedExecutor{git: func(_ []string) (string, error) { return "candidate patch", nil }}
		putSkillText(t, filepath.Join(s.Worktree, "subject.txt"), "Theora worktree copy")
		r, err := Run(t.Context(), s)
		if err != nil || r.Kind != "submit_review" || len(p.requests) != 2 {
			t.Fatalf("kind=%s turns=%d err=%v", r.Kind, len(p.requests), err)
		}
		items := p.requests[1].Items
		loopEqual(t, skillOutputForCLI(items, "read_file"), "unknown tool: read_file")
		loopEqual(t, skillOutputForCLI(items, "diff"), "candidate patch")
	})
}

func assertCLIProgressEvents(t *testing.T, events []EventRecord, long string) {
	var nativeCall, nativeResult, firstResponse, rejected bool
	for _, e := range events {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(e.Payload), &fields); err != nil {
			t.Fatal(err)
		}
		if e.Kind == ModelResponse {
			firstResponse = true
		}
		if e.Kind == ToolCall && string(fields["call_id"]) == `"native-1"` {
			nativeCall = true
			loopEqual(t, firstResponse, false)
			loopEqual(t, string(fields["name"]), `"Read"`)
			loopEqual(t, string(fields["arguments"]), `"{\"file_path\":\"file.go\"}"`)
		}
		if e.Kind != ToolResult {
			continue
		}
		var out struct {
			Type, Output string
			CallID       string `json:"call_id"`
		}
		if err := json.Unmarshal([]byte(e.Payload), &out); err != nil {
			t.Fatal(err)
		}
		if out.Type == "cli_tool_output" {
			nativeResult = true
			loopEqual(t, firstResponse, false)
			loopEqual(t, nativeCall, true)
			loopEqual(t, out.CallID, "native-1")
			loopEqual(t, out.Output, clipOutput(long, 64<<10))
			loopEqual(t, len(out.Output) <= 64<<10, true)
		}
		if strings.Contains(out.Output, "candidate not ready") {
			rejected = true
		}
	}
	loopEqual(t, []bool{nativeCall, nativeResult, rejected}, []bool{true, true, true})
}

func skillOutputForCLI(items []codex.Item, id string) string {
	for _, item := range items {
		if item.Kind == "function_call_output" && item.CallID == id {
			return item.Output
		}
	}
	return ""
}

func checkCLIMeasurement(t *testing.T) {
	for _, tc := range []struct {
		name   string
		prior  float64
		agents []bool
	}{
		{name: "prior-mixed", prior: 4, agents: []bool{false, true, false, false}},
		{name: "prior-agent-only", prior: 4, agents: []bool{true, true}},
		{name: "fresh-agent-only", agents: []bool{true, true}},
		{name: "fresh-agent-then-measured-then-agent", agents: []bool{true, false, true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := testSpec(t)
			if tc.prior > 0 {
				s.Prior = &Conversation{Items: compactionPacket(), CharsPerToken: tc.prior}
			}
			events := cliEvents(&s)
			var requests []codex.Request
			s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
				i := len(requests)
				requests = append(requests, req)
				if i >= len(tc.agents) {
					return codex.Response{}, errors.New("unexpected turn")
				}
				// Invalid submit leaves no growing output; requests before/after Agent are identical.
				item := call("submit", `{}`)
				if i == len(tc.agents)-1 {
					item = roleEnd("implementer")
				}
				r := response(item)
				r.Provider, r.Model, r.Account, r.CacheTTL = "claude", "model", "account", "1h"
				r.Agent = tc.agents[i]
				r.Usage = codex.Usage{Input: 5000, CachedInput: 4500, Output: 7, Known: codex.UsageKnown{Input: true}}
				if r.Agent {
					r.Usage.Input = 900000
				}
				return r, nil
			})
			r, err := Run(t.Context(), s)
			if err != nil || len(requests) != len(tc.agents) {
				t.Fatalf("requests=%d err=%v", len(requests), err)
			}
			assertCLIMeasurements(t, *events, requests, tc.prior, tc.agents, r)
		})
	}
}

func assertCLIMeasurements(t *testing.T, events []EventRecord, requests []codex.Request, prior float64, agents []bool, r Result) {
	t.Helper()
	responses := cliModelResponses(t, events)
	if len(responses) != len(agents) {
		t.Fatal("responses not recorded")
	}
	if prior <= 0 && requests[0].NeedsWindow != 0 {
		t.Errorf("initial unmeasured turn requested window %d", requests[0].NeedsWindow)
	}
	wantInput, ratio := 0, prior
	for i, agent := range agents {
		input := 5000
		if agent {
			input = 900000
		}
		ratio = nextCLIRatio(t, ratio, requests[i], agent, input)
		wantInput += input
		assertCLICacheRecord(t, responses[i], agents, i)
		if i+1 < len(requests) {
			l := loop{spec: Spec{Limits: limitsWithDefaults(Limits{})}}
			l.result.Conversation.CharsPerToken = ratio
			if requests[i+1].NeedsWindow != l.requestWindow(requests[i+1]) {
				t.Errorf("turn %d changed measurement: needs=%d ratio=%v", i, requests[i+1].NeedsWindow, ratio)
			}
		}
	}
	if r.Conversation.CharsPerToken != ratio || r.Usage.Input != wantInput || r.Usage.Output != 7*len(agents) {
		t.Fatalf("ratio=%v want=%v usage=%+v", r.Conversation.CharsPerToken, ratio, r.Usage)
	}
	wantLast := 5000
	if agents[len(agents)-1] {
		wantLast = 0
	}
	loopEqual(t, r.Last.Input, wantLast)
}

func cliModelResponses(t *testing.T, events []EventRecord) []map[string]json.RawMessage {
	t.Helper()
	var responses []map[string]json.RawMessage
	for _, e := range events {
		if e.Kind != ModelResponse {
			continue
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(e.Payload), &fields); err != nil {
			t.Fatal(err)
		}
		responses = append(responses, fields)
	}
	return responses
}

func nextCLIRatio(t *testing.T, ratio float64, req codex.Request, agent bool, input int) float64 {
	t.Helper()
	if agent {
		if ratio <= 0 {
			return AgentDefaultCharsPerToken
		}
		return ratio
	}
	measured := float64(requestChars(req)) / float64(input)
	if measured == AgentDefaultCharsPerToken {
		t.Fatalf("measured ratio equals default %v", measured)
	}
	return measured
}

func assertCLICacheRecord(t *testing.T, fields map[string]json.RawMessage, agents []bool, i int) {
	var cache map[string]json.RawMessage
	if err := json.Unmarshal(fields["Cache"], &cache); err != nil {
		t.Fatal(err)
	}
	wantJudge := i > 0 && !agents[i] && !agents[i-1]
	loopEqual(t, cache["Result"] != nil, wantJudge)
	if agents[i] {
		loopEqual(t, string(fields["Agent"]), "true")
	}
}

func checkCLIWindow(t *testing.T) {
	for _, agent := range []bool{true, false} {
		t.Run(fmt.Sprintf("agent=%t", agent), func(t *testing.T) {
			s, _ := testSpec(t)
			s.TempDir, s.CLIDir = filepath.Join(t.TempDir(), "run"), t.TempDir()
			large := strings.Repeat("x", 40000)
			s.executor = cliWindowExecutor(large)
			if agent {
				s.Role, s.BaseCommit, s.CandidateCommit = "reviewer", "base", "candidate"
			}
			if err := os.WriteFile(filepath.Join(s.Worktree, "large"), []byte(large), 0600); err != nil {
				t.Fatal(err)
			}
			events := cliEvents(&s)
			normal, deltas, refused := 0, 0, false
			s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
				if req.CLI == nil || req.CLI.Dir != s.CLIDir || req.CLI.Paths["{tmp}"] != s.TempDir || req.CLI.Tool == nil {
					return codex.Response{}, errors.New("main/checkpoint CLI context lost")
				}
				if req.Observer != nil {
					return codex.Response{}, errors.New("checkpoint got HTTP observer")
				}
				if CheckpointRequest(req) {
					deltas++
					return deltaResponse(`{"notes":["fitted"]}`), nil
				}
				normal++
				if normal > 4 {
					if req.NeedsWindow == 0 {
						return codex.Response{}, errors.New("unmeasured CLI conversation")
					}
					if resp, err := refuseWindow(req, 200000); err != nil {
						refused = true
						return resp, err
					}
					if agent && (!refused || !checkpointMessage(req.Items[1])) {
						return codex.Response{}, errors.New("window transition did not compact")
					}
					return response(roleEnd(s.Role)), nil
				}
				return cliWindowResponse(req, normal, agent), nil
			})
			r, err := Run(t.Context(), s)
			if err != nil || r.Kind != roleEnd(s.Role).Name {
				t.Fatalf("normal=%d deltas=%d err=%v", normal, deltas, err)
			}
			loopEqual(t, refused, agent)
			loopEqual(t, deltas > 0, agent)
			if !agent {
				loopEqual(t, r.Conversation.CharsPerToken >= 4, true)
			}
			if agent {
				checkCLIWindowCheckpoint(t, *events)
			}
		})
	}
}

func cliWindowResponse(req codex.Request, turn int, agent bool) codex.Response {
	if !agent {
		item := call("read_file", `{"path":"large"}`)
		item.CallID = fmt.Sprint(turn)
		r := response(item)
		r.Usage.Input = requestChars(req) / 4
		return r
	}
	item := call("diff", `{}`)
	item.CallID = fmt.Sprint(turn)
	r := cliResponse(item)
	if turn == 1 {
		// A rejected call must not turn the next checkpoint into a failed run.
		r.Items = append(r.Items, call("run", `{"argv":["fixture"]}`))
	}
	return r
}

func checkCLIWindowCheckpoint(t *testing.T, events []EventRecord) {
	t.Helper()
	for _, e := range events {
		note := compactionNote([]byte(e.Payload))
		if note == nil {
			continue
		}
		if note["chars_per_token"] != AgentDefaultCharsPerToken || note["input_before"] != float64(0) {
			t.Fatalf("Agent measurement leaked: %v", note)
		}
		raw, err := json.Marshal(note["checkpoint"])
		loopEqual(t, err, nil)
		var cp checkpoint
		loopEqual(t, json.Unmarshal(raw, &cp), nil)
		loopEqual(t, len(cp.Commands), 0)
		for _, out := range cp.RetiredOutputs {
			if out.CallID == "run" {
				return
			}
		}
	}
	t.Fatal("checkpoint did not remove the rejected invocation")
}

func cliWindowExecutor(patch string) *scriptedExecutor {
	e := snapshotExecutor()
	snapshot := e.git
	e.git = func(argv []string) (string, error) {
		if argv[0] == "--literal-pathspecs" {
			return patch, nil
		}
		return snapshot(argv)
	}
	return e
}

func checkCLIExposure(t *testing.T) {
	for _, native := range []bool{true, false} {
		t.Run(fmt.Sprintf("native=%t", native), func(t *testing.T) {
			s, _ := testSpec(t)
			s.Role = "designer"
			s.DetectThreshold = .8
			s.Assistant = &Assistant{ProjectDir: t.TempDir(), Policy: AssistantPolicy{Mode: "unrestricted", Rules: []AssistantRule{{Kind: "send", Target: []string{"forward_chat"}, Action: "allow"}}}}
			judgments := 0
			s.Assistant.Review = func(_ context.Context, ask AssistantAsk) (map[string]float64, error) {
				judgments++
				if ask.Tool != "forward_chat" {
					return nil, errors.New("wrong reviewed action")
				}
				return map[string]float64{"destructive": 0}, nil
			}
			design := &cliDesignActions{}
			s.Design = design
			events := cliEvents(&s)
			turns := 0
			s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
				turns++
				if turns == 1 {
					if native {
						for i := 0; i < 2; i++ {
							if err := req.CLI.Tool(codex.StreamEvent{Op: "tool_call", CallID: fmt.Sprint(i), Name: "Read", Text: `{}`}); err != nil {
								return codex.Response{}, err
							}
						}
					}
					return cliResponse(call("forward_chat", `{"project":"other","text":"topic"}`), call("new_chat", `{"text":"new topic"}`)), nil
				}
				return cliResponse(roleEnd("designer")), nil
			})
			r, err := Run(t.Context(), s)
			if err != nil || r.Kind != "reply" || turns != 2 || design.forwarded != 1 || !reflect.DeepEqual(design.taints, []bool{native}) {
				t.Fatalf("result=%s turns=%d design=%+v err=%v", r.Kind, turns, design, err)
			}
			want := 0
			if native {
				want = 1
			}
			if judgments != want {
				t.Fatalf("judgments=%d want=%d", judgments, want)
			}
			assertCLIExposureNotes(t, *events, want)
		})
	}
}

func assertCLIExposureNotes(t *testing.T, events []EventRecord, want int) {
	exposed := 0
	for _, e := range events {
		if e.Kind != Note {
			continue
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(e.Payload), &fields); err != nil {
			t.Fatal(err)
		}
		if fields["assistant_exposed"] != nil {
			exposed++
			var note map[string]string
			if err := json.Unmarshal(fields["assistant_exposed"], &note); err != nil {
				t.Fatal(err)
			}
			if note["source"] != "Read" || note["call_id"] != "0" {
				t.Fatal(note)
			}
		}
	}
	loopEqual(t, exposed, want)
}

type cliDesignActions struct {
	forwarded int
	taints    []bool
}

func (d *cliDesignActions) NewChat(_ string, _ []string, tainted bool) (string, error) {
	d.taints = append(d.taints, tainted)
	return "opened", nil
}
func (d *cliDesignActions) ForwardChat(_, _ string) (string, error) {
	d.forwarded++
	return "forwarded", nil
}
func (*cliDesignActions) SaveDraft(DraftArguments) (string, error) {
	return "", errors.New("unexpected draft")
}
func (*cliDesignActions) UpdateCard(_, _, _ string, _ *string) (string, error) {
	return "", errors.New("unexpected card")
}

func cliContextError(req codex.Request, spec Spec, dir string) error {
	if req.CLI == nil {
		return errors.New("missing CLI context")
	}
	if req.CLI.Dir != dir || req.CLI.Paths["{tmp}"] != spec.TempDir || req.CLI.Paths["{assets}"] != spec.AssetRoot || req.CLI.Paths["{tools}"] != filepath.Join(spec.AssetHome, "tools") || req.CLI.IdleTimeout != spec.RunIdleTimeout || req.CLI.Tool == nil {
		return fmt.Errorf("CLI = %+v, want dir %s", req.CLI, dir)
	}
	return nil
}

func checkCLIRefreshContext(t *testing.T) {
	s, _ := testSpec(t)
	s.TempDir, s.CLIDir, s.AssetRoot, s.AssetHome = filepath.Join(t.TempDir(), "run"), t.TempDir(), t.TempDir(), t.TempDir()
	s.RunIdleTimeout = 13 * time.Minute
	clock := &toolClock{armed: make(chan toolAlarm, 8)}
	s.Clock = clock
	cliEvents(&s)
	refreshed := make(chan error, 1)
	main := 0
	s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		if req.Refresh {
			err := cliContextError(req, s, s.CLIDir)
			if req.Observer != nil {
				err = errors.New("refresh acquired HTTP observer")
			}
			refreshed <- err
			return codex.Response{}, codex.ErrRefreshSkipped
		}
		main++
		if main == 1 {
			r := response(call("submit", `{}`))
			r.Provider, r.Model, r.Account, r.CacheTTL = "claude", "fable-5.2", "claude", "5m"
			r.Usage.Input = 5000
			return r, nil
		}
		// Tool keep-alive was joined before this request. Wait for the live busy timer.
		for {
			alarm, err := clock.next(t.Context())
			if err != nil {
				return codex.Response{}, err
			}
			if alarm.ctx.Err() == nil {
				break
			}
		}
		clock.advance(cacheRefreshInterval)
		select {
		case err := <-refreshed:
			if err != nil {
				return codex.Response{}, err
			}
		case <-t.Context().Done():
			return codex.Response{}, t.Context().Err()
		}
		return cliResponse(roleEnd("implementer")), nil
	})
	r, err := Run(t.Context(), s)
	if err != nil || r.Kind != "submit" || main != 2 {
		t.Fatalf("kind=%s main=%d err=%v", r.Kind, main, err)
	}
}

func checkCLIRecordingFailure(t *testing.T) {
	for _, fail := range []string{ToolCall, ToolResult, "assistant_exposed"} {
		t.Run(fail, func(t *testing.T) {
			s, _ := testSpec(t)
			if fail == "assistant_exposed" {
				s.Role = "designer"
				s.Assistant = &Assistant{ProjectDir: t.TempDir()}
			}
			cause := errors.New("CLI event storage failed")
			s.Sink = func(kind string, data json.RawMessage) error {
				if kind == fail || fail == "assistant_exposed" && strings.Contains(string(data), `"assistant_exposed"`) {
					return cause
				}
				return nil
			}
			requests := 0
			s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
				requests++
				for _, op := range []string{"tool_call", "tool_result"} {
					if err := req.CLI.Tool(codex.StreamEvent{Op: op, CallID: "native", Name: "Read", Text: `{}`}); err != nil {
						return codex.Response{}, &codex.ErrStreamObserver{Cause: err}
					}
				}
				return cliResponse(roleEnd(s.Role)), nil
			})
			r, err := Run(t.Context(), s)
			assertFailure(t, err, "internal_error")
			if !errors.Is(err, cause) || requests != 1 || r.Kind != "" {
				t.Fatalf("kind=%s requests=%d err=%v", r.Kind, requests, err)
			}
		})
	}
}
