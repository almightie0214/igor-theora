package engine

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestSubmitNoticeCarriesHandling(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Allowed: []string{"src/"}}}, nil)
	_, a := seedTaskImplementRun(t, f, "t1")
	writeScopeFile(t, a, "outside.txt", "change\n")
	submit := agent.Submit{Summary: "Spec exception for outside.txt", TestsRun: []string{}}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 1 {
			out := ""
			for _, item := range req.Items {
				if item.Kind == "function_call_output" && strings.HasPrefix(item.Output, "submit scope notice: ") {
					out = item.Output
				}
			}
			requireText(t, out, "Not submitted yet", "outside.txt",
				"submit scope notice: ",
				"For necessary changes, add adjacent grounds",
				"revert only your own unnecessary changes",
				"For an explicit spec exception, identify the file and spec basis in summary (not notes)",
				"Resubmit after checking; the reviewer makes the final scope judgment, not this check",
				"The remaining calls in this response were discarded",
				"This notice is not a finding and does not belong in dispositions",
				"does not replace the write-time Direction check",
				"Do not delete explanations to hide a scope problem",
				"A resubmission can reach review while grounds are still missing",
				"neither an explanation nor a previously stored notice automatically approves the change or waives the grounds obligation")
			header := strings.SplitN(out, "\n", 2)[0]
			key := strings.TrimPrefix(header, "submit scope notice: ")
			if len(key) != 64 || strings.Trim(key, "0123456789abcdef") != "" {
				t.Fatalf("notice lacks a SHA-256 key: %q", header)
			}
		}
		if n > 1 {
			return codex.Response{}, errors.New("same scope was notified again")
		}
		return response(toolCall("submit", submit)), nil
	})
	result, err := f.e.agent(f.ctx, a, "implementer")
	if err != nil || result.Submit == nil || f.provider.count("t1/implementer") != 2 || scopeEventNotices(t, f) != 1 {
		t.Fatalf("submit boundary: result=%+v err=%v calls=%d", result, err, f.provider.count("t1/implementer"))
	}
}

func TestSubmitScopeMissingFiles(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"missing", "stated", "allowed"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, []graph.Task{{ID: "t1", Allowed: []string{`SRC\main.go`, "docs/"}}}, nil)
			files := []string{"src/main.go", "docs/nested/note.md"}
			entries := []agent.Adjacent{{File: "other/x.go", Rule: "2a", Reason: "wrong directory"}}
			if mode != "allowed" {
				files = append(files, "other/x.go", "src/missing.go")
			}
			if mode == "stated" {
				entries = append(entries, agent.Adjacent{File: "src/missing.go", Rule: "2b", Reason: "declaration"})
			} else {
				// Adjacent path matching is exact, unlike CoversPath's allowed matching.
				entries = append(entries, agent.Adjacent{File: "SRC/missing.go", Rule: "2b", Reason: "not an exact match"})
			}
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					return allowedWrites(files, entries), nil
				}
				if mode != "missing" || n != 1 {
					t.Errorf("unexpected additional response: %s %d", mode, n)
				}
				out := ""
				for _, item := range req.Items {
					if item.Kind == "function_call_output" && strings.HasPrefix(item.Output, "submit scope notice: ") {
						out = item.Output
					}
				}
				requireText(t, out, "submit scope notice: ", "Not submitted yet", "adjacent", "summary (not notes)", "reviewer", "- \"src/missing.go\"")
				if strings.Contains(out, "- \"other/x.go\"") || strings.Contains(out, "- \"src/main.go\"") || strings.Contains(out, "- \"docs/") {
					t.Fatalf("notice included a covered file: %s", out)
				}
				return response(toolCall("submit", agent.Submit{Summary: "Spec exception for src/missing.go", TestsRun: []string{}, Adjacent: entries})), nil
			})
			f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				if mode != "allowed" {
					requireText(t, req.Items[0].Text, "other/x.go [other] — §3.5 밖")
				}
				if mode == "missing" {
					requireText(t, req.Items[0].Text, "src/missing.go [same-dir] — 근거 없음", "Spec exception for src/missing.go")
				}
				return passReview(), nil
			})
			f.done()
			want := 1
			if mode == "missing" {
				want = 2
			}
			if f.provider.count("t1/implementer") != want || f.provider.count("t1/reviewer") != 1 {
				t.Fatal("notice or review boundary was not exercised")
			}
		})
	}
}

func TestSubmitScopeUsesStoredNotice(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Allowed: []string{"src/", "docs/"}}, {ID: "t2"}}, nil)
	_, a := seedTaskImplementRun(t, f, "t1")
	writeScopeFile(t, a, "outside.txt", "A")
	writeScopeFile(t, a, "second.txt", "A")
	submit := agent.Submit{Summary: "submit"}
	original := scopeNotice(t, f, a, submit)
	if original == "" || scopeNotice(t, f, a, submit) != original {
		t.Fatal("unsaved notice must be repeated with a stable key")
	}
	for _, run := range []store.Run{
		{TaskID: "t2", Attempt: 1, Stage: "implement"},
		{TaskID: "t1", Attempt: 2, Stage: "implement"},
		{TaskID: "t1", Attempt: 1, Stage: "review"},
	} {
		run.GoalID, run.Round, run.StartedAt = "g1", 1, f.clock.Now()
		id, err := f.db.StartRun(f.ctx, run)
		if err != nil {
			t.Fatal(err)
		}
		storeScopeNotice(t, f, id, original)
	}
	appendRestartEvent(t, f, a.runID, agent.ModelResponse, response(codex.Item{Kind: "message", Role: "assistant", Text: original}), f.clock.Now())
	appendRestartEvent(t, f, a.runID, agent.ToolCall, map[string]string{"name": "submit", "output": original}, f.clock.Now())
	for _, item := range []map[string]string{
		{"name": "run", "output": original},
		{"output": original},
		{"name": "submit", "output": "prefix\n" + original},
		{"name": "submit", "output": strings.Replace(original, "\n", "extra\n", 1)},
	} {
		appendRestartEvent(t, f, a.runID, agent.ToolResult, item, f.clock.Now())
	}
	submit.Summary, submit.Notes = original, original
	if scopeNotice(t, f, a, submit) != original {
		t.Fatal("unrelated records or model claims suppressed the notice")
	}
	// A different implement round in this attempt is authoritative too.
	a.round = 2
	id := startStageRow(t, f, a, "implement")
	storeScopeNotice(t, f, id, original)
	a.task.Allowed = []string{"docs/", "src/"}
	if got := scopeNotice(t, f, a, submit); got != "" {
		t.Fatalf("stored notice or sorted allowed not recognized: %s", got)
	}
	base := a.base
	for _, change := range []string{"content", "base", "allowed", "missing"} {
		t.Run(change, func(t *testing.T) {
			writeScopeFile(t, a, "outside.txt", "A")
			a.base, a.task.Allowed, submit.Adjacent = base, []string{"src/", "docs/"}, nil
			switch change {
			case "content":
				writeScopeFile(t, a, "outside.txt", "B")
			case "base":
				a.base = f.emptyCommit()
			case "allowed":
				a.task.Allowed = append(a.task.Allowed, "new/")
			case "missing":
				submit.Adjacent = []agent.Adjacent{{File: "second.txt", Rule: "1", Reason: "grounds"}}
			}
			got := scopeNotice(t, f, a, submit)
			if got == "" || got == original {
				t.Fatalf("changed %s reused the old key: %q", change, got)
			}
			storeScopeNotice(t, f, id, got)
			if scopeNotice(t, f, a, submit) != "" {
				t.Fatal("new key did not use its stored result")
			}
		})
	}
	writeScopeFile(t, a, "outside.txt", "A")
	a.base, a.task.Allowed, submit.Adjacent = base, []string{"src/", "docs/"}, nil
	if scopeNotice(t, f, a, submit) != "" {
		t.Fatal("A -> B -> A must not repeat A")
	}
	// Removing every outside change needs neither a notice nor history lookup.
	for _, file := range []string{"outside.txt", "second.txt"} {
		if err := os.Remove(filepath.Join(a.worktree, file)); err != nil {
			t.Fatal(err)
		}
	}
	if scopeNotice(t, f, a, submit) != "" {
		t.Fatal("reverted changes still reported")
	}
}

func TestSubmitScopeFailures(t *testing.T) {
	t.Parallel()
	for _, cause := range []string{"git", "runs", "events", "payload"} {
		t.Run(cause, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, []graph.Task{{ID: "t1", Allowed: []string{"src/"}}}, nil)
			_, a := seedTaskImplementRun(t, f, "t1")
			writeScopeFile(t, a, "outside.txt", "changed")
			want := "inspect submit tree"
			switch cause {
			case "git":
				f.failNext("SubmitTree", errors.New("snapshot failed"))
			case "runs":
				scopeSQL(t, f, "UPDATE runs SET started_at='invalid' WHERE id=?", a.runID)
				want = "read submit scope runs"
			case "events":
				storeScopeNotice(t, f, a.runID, "notice")
				scopeSQL(t, f, "UPDATE events SET at='invalid' WHERE run_id=?", a.runID)
				want = "read submit scope events"
			case "payload":
				storeScopeNotice(t, f, a.runID, scopeNotice(t, f, a, agent.Submit{}))
				if err := f.db.AppendEvent(f.ctx, a.runID, agent.ToolResult, `{"name":"submit","output":42}`, f.clock.Now()); err != nil {
					t.Fatal(err)
				}
				want = "parse submit scope event"
			}
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					return response(toolCall("submit", agent.Submit{Summary: "try submit", TestsRun: []string{}})), nil
				}
				requireText(t, itemsText(req.Items), "submit rejected: "+want)
				return response(toolCall("ask_user", map[string]string{"question": "stop after rejection"})), nil
			})
			result, err := f.e.agent(f.ctx, a, "implementer")
			if failure(err) != graph.NeedsInput || result.Submit != nil || f.provider.count("t1/implementer") != 2 {
				t.Fatalf("error did not reject submit: %+v %v", result, err)
			}
		})
	}
	t.Run("unconnected", testSubmitScopeUnconnected)
	t.Run("budget check first", testSubmitScopeBudgetFirst)
}

func testSubmitScopeUnconnected(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	_, a := seedTaskImplementRun(t, f, "t1")
	f.failNext("SubmitTree", errors.New("must not snapshot"))
	for _, role := range []string{"implementer", "reviewer", "curator", "maestro"} {
		if f.e.agentSpec(f.ctx, a, role).CheckAdjacent != nil {
			t.Fatalf("connected without allowed: %s", role)
		}
	}
	result, err := f.e.agent(f.ctx, a, "implementer")
	if err != nil || result.Submit == nil || len(f.calls("SubmitTree")) != 0 {
		t.Fatalf("allowed absence blocked submit: %+v %v", result, err)
	}
	a.task.Allowed = []string{"src/"}
	for _, role := range []string{"reviewer", "curator", "maestro"} {
		if f.e.agentSpec(f.ctx, a, role).CheckAdjacent != nil {
			t.Fatalf("connected non-implementer: %s", role)
		}
	}
}

func testSubmitScopeBudgetFirst(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Allowed: []string{"src/"}}}, nil)
	_, a := seedTaskImplementRun(t, f, "t1")
	f.e.deps.ReadLineBudget = func([]byte) (LineBudget, error) { return LineBudget{}, nil }
	writeScopeFile(t, a, "theora.budget.json", "changed")
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("submit", agent.Submit{Summary: "try submit", TestsRun: []string{}})), nil
		}
		requireText(t, itemsText(req.Items), "submit rejected: theora.budget.json is outside Task scope")
		return response(toolCall("ask_user", map[string]string{"question": "stop after rejection"})), nil
	})
	result, err := f.e.agent(f.ctx, a, "implementer")
	if failure(err) != graph.NeedsInput || result.Submit != nil || len(f.calls("SubmitTree")) != 0 {
		t.Fatalf("scope check bypassed budget rejection: %+v %v", result, err)
	}
}

func scopeNotice(t *testing.T, f *fixture, a *attemptState, submit agent.Submit) string {
	notice, err := f.e.agentSpec(f.ctx, a, "implementer").CheckAdjacent(submit)
	if err != nil {
		t.Fatal(err)
	}
	return notice
}

func storeScopeNotice(t *testing.T, f *fixture, id int64, notice string) {
	appendRestartEvent(t, f, id, agent.ToolResult, map[string]string{"type": "function_call_output", "name": "submit", "call_id": "submit", "output": notice}, f.clock.Now())
}

func writeScopeFile(t *testing.T, a *attemptState, name, content string) {
	if err := os.WriteFile(filepath.Join(a.worktree, name), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func scopeSQL(t *testing.T, f *fixture, query string, args ...any) {
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}
