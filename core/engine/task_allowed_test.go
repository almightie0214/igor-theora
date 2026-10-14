package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestE2EReviewPacketListsOutsideAllowed(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"src/main.go"}, Allowed: []string{`SRC\main.go`}}}, nil)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "Allowed paths:", `SRC\\main.go`)
		return allowedWrites([]string{"src/main.go", "src/next.go", "elsewhere/setup_test.go", "elsewhere/x.go"}, nil), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		packet := req.Items[0].Text
		requireText(t, packet, "# Changes outside declared touches", "# Changes outside allowed paths", "- src/next.go [same-dir] — 근거 없음", "- elsewhere/setup_test.go [test] — 근거 없음", "- elsewhere/x.go [other] — 근거 없음", "submit `adjacent`", "§3")
		if strings.Contains(packet, "- src/main.go") {
			t.Errorf("allowed file listed outside: %s", packet)
		}
		return passReview(), nil
	})
	f.done()
	if f.provider.count("t1/reviewer") != 1 {
		t.Fatal("review path not exercised")
	}
}

func TestE2EReviewPacketMatchesAdjacent(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		allowed []string
		entries []agent.Adjacent
		want    []string
		absent  string
	}{
		{"matched and absent", []string{"src/main.go"}, []agent.Adjacent{{File: "src/cause.go", Rule: "2a", Reason: "confirmed cause"}, {File: "src/cause_test.go", Rule: "2a", Reason: "regression"}, {File: "elsewhere/setup_test.go", Rule: "1", Reason: "fixture"}, {File: "src/field.go", Rule: "2b", Reason: "declaration"}}, []string{"src/cause.go [same-dir] — rule 2a: confirmed cause", "src/cause_test.go [test] — rule 2a: regression", "elsewhere/setup_test.go [test] — rule 1: fixture", "src/field.go [same-dir] — rule 2b: declaration", "src/missing.go [same-dir] — 근거 없음"}, ""},
		{"outside rule", []string{"src/main.go"}, []agent.Adjacent{{File: "outside/x.go", Rule: "2a", Reason: "wrong directory"}, {File: "src/cause.go", Rule: "1", Reason: "production"}, {File: "src/cause_test.go", Rule: "2b", Reason: "test declaration"}, {File: "elsewhere/setup_test.go", Rule: "2a", Reason: "no production here"}}, []string{"outside/x.go [other] — §3.5 밖", "src/cause.go [same-dir] — §3.5 밖", "src/cause_test.go [test] — §3.5 밖", "elsewhere/setup_test.go [test] — §3.5 밖"}, ""},
		{"test requires 2a production", []string{"src/main.go"}, []agent.Adjacent{{File: "src/cause.go", Rule: "2b", Reason: "field"}, {File: "src/cause_test.go", Rule: "2a", Reason: "not paired"}}, []string{"src/cause_test.go [test] — §3.5 밖"}, ""},
		{"prose only", nil, []agent.Adjacent{{File: "elsewhere/x.go", Rule: "2a", Reason: "prose grounds"}, {File: "src/cause_test.go", Rule: "2a", Reason: "no comparison"}}, []string{"# Adjacent changes", "elsewhere/x.go — rule 2a: prose grounds", "src/cause_test.go — rule 2a: no comparison", "# Changes outside declared touches"}, "# Changes outside allowed paths"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"src/main.go"}, Allowed: c.allowed}}, nil)
			f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
				return allowedWrites([]string{"src/main.go", "src/cause.go", "src/cause_test.go", "src/field.go", "src/missing.go", "elsewhere/setup_test.go", "outside/x.go"}, c.entries), nil
			})
			f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				packet := req.Items[0].Text
				requireText(t, packet, c.want...)
				if c.absent != "" && strings.Contains(packet, c.absent) {
					t.Errorf("unexpected comparison: %s", packet)
				}
				if len(c.allowed) == 0 && (strings.Contains(packet, "§3.5 밖") || strings.Contains(packet, "근거 없음")) {
					t.Errorf("compared prose paths: %s", packet)
				}
				return passReview(), nil
			})
			f.done()
			if f.provider.count("t1/reviewer") != 1 {
				t.Fatal("review path not exercised")
			}
			var submit agent.Submit
			for _, run := range f.runs("t1") {
				if run.Stage == "implement" {
					if err := json.Unmarshal([]byte(run.Result), &submit); err != nil {
						t.Fatal(err)
					}
				}
			}
			if len(submit.Adjacent) != len(c.entries) {
				t.Fatalf("adjacent not stored: %+v", submit)
			}
		})
	}
}

func TestE2EReviewPacketKeepsAdjacentAfterRestart(t *testing.T) {
	t.Parallel()
	for _, allowed := range [][]string{{"src/main.go"}, nil} {
		for _, stage := range []string{"capture", "gate", "review"} {
			t.Run(map[bool]string{true: "allowed", false: "prose"}[len(allowed) > 0]+"/"+stage, func(t *testing.T) {
				f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"src/main.go"}, Allowed: allowed}}, nil)
				entries := []agent.Adjacent{{File: "src/cause.go", Rule: "2a", Reason: "confirmed cause"}, {File: "src/cause_test.go", Rule: "2a", Reason: "regression"}}
				f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
					if n == 0 {
						initial := entries
						if len(allowed) > 0 {
							initial = nil
						}
						return allowedWrites([]string{"src/main.go", "src/cause.go", "src/cause_test.go"}, initial), nil
					}
					if len(allowed) > 0 {
						requireText(t, itemsText(req.Items), "Not submitted yet", "submit scope notice: ", "src/cause.go", "src/cause_test.go")
					}
					return response(toolCall("submit", agent.Submit{Summary: "Change files", TestsRun: []string{}, Adjacent: entries})), nil
				})
				f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
					packet := req.Items[0].Text
					if len(allowed) > 0 {
						requireText(t, packet, "# Changes outside allowed paths", "src/cause.go [same-dir] — rule 2a: confirmed cause", "src/cause_test.go [test] — rule 2a: regression")
					} else {
						requireText(t, packet, "# Adjacent changes", "src/cause.go — rule 2a: confirmed cause", "src/cause_test.go — rule 2a: regression")
					}
					if strings.Contains(packet, "근거 없음") || strings.Contains(packet, "§3.5 밖") {
						t.Errorf("restart lost adjacent grounds: %s", packet)
					}
					return passReview(), nil
				})
				_, a := seedTaskImplementRun(t, f, "t1")
				a.stage = "implement"
				if err := f.e.implement(f.ctx, a); err != nil {
					t.Fatal(err)
				}
				if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
					t.Fatal(err)
				}
				if stage != "capture" {
					if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) }); err != nil {
						t.Fatal(err)
					}
				}
				if stage == "review" {
					if err := f.e.stage(f.ctx, a, "gate", func() error { return f.e.gate(f.ctx, a, a.worktree, a.candidate, false) }); err != nil {
						t.Fatal(err)
					}
				}
				// Leave a running row at the process-death boundary after submit.
				startStageRow(t, f, a, stage)
				f.e = New(f.deps)
				if err := f.e.Reset(f.ctx); err != nil {
					t.Fatal(err)
				}
				next := f.e.continued[taskKey{"g1", "t1"}]
				if next == nil || next.entry != stage {
					t.Fatalf("restart did not retain stage %s: %+v %s", stage, next, f.log.String())
				}
				f.done()
				// Allowed cases have a notice and grounded resubmission before restart.
				wantImplement := map[bool]int{true: 2, false: 1}[len(allowed) > 0]
				if f.provider.count("t1/implementer") != wantImplement || f.provider.count("t1/reviewer") != 1 || f.task("t1").Attempt != 1 {
					t.Fatal("restart repeated implementation or skipped review")
				}
				if a.candidate != "" && f.task("t1").MergedCommit != a.candidate {
					t.Fatal("restart reviewed a different candidate")
				}
			})
		}
	}
}

func allowedWrites(files []string, entries []agent.Adjacent) codex.Response {
	var calls []codex.Item
	for _, file := range files {
		calls = append(calls, toolCall("write_file", map[string]any{"path": file, "content": "changed\n"}))
	}
	calls = append(calls, toolCall("submit", agent.Submit{Summary: "Change files", TestsRun: []string{}, Adjacent: entries}))
	return response(calls...)
}

func TestMaestroPacketIncludesAllowed(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"src/main.go"}, Allowed: []string{"src/", "docs/"}}}, nil)
	in, err := f.e.maestroInput(f.ctx, f.task("t1"), nil)
	if err != nil {
		t.Fatal(err)
	}
	_, tasks, _, err := graph.ParseGoalSpec([]byte(in.GoalJSON))
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || !tasks[0].AllowedSet || strings.Join(tasks[0].Allowed, ",") != "src/,docs/" {
		t.Fatalf("tasks=%+v", tasks)
	}
	packet, err := f.e.maestroPacket(f.ctx, f.task("t1"), nil)
	if err != nil {
		t.Fatal(err)
	}
	requireText(t, packet, `"allowed": [`, `"src/"`, `"docs/"`)
}
