package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"testing/synctest"
)

func TestRoleLanguage(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	designOK(t, lang.Save(home, "ja"))
	for _, row := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"task_and_goal_reviews", caseLanguageTasks},
		{"designer_and_design_review", caseLanguageDesign},
		{"retro", caseLanguageRetro},
		{"checker", caseLanguageChecker},
	} {
		t.Run(row.name, row.run)
	}
	t.Run("continued_run_reads_setting", fixtureBubble(func(t *testing.T) { caseLanguageContinued(t, home) }))
}

func checkLanguageRequest(t *testing.T, req codex.Request, name string) {
	requireText(t, req.Instructions, "# Language\n", name)
}

func caseLanguageTasks(t *testing.T) { synctest.Test(t, bubblecaseLanguageTasks) }

func bubblecaseLanguageTasks(t *testing.T) {
	f := newFixture(t, twoReviewTasks(), nil)
	f.done()
	f.waitJobs()
	seen := map[string]bool{}
	f.provider.mu.Lock()
	defer f.provider.mu.Unlock()
	for _, req := range f.provider.requests {
		checkLanguageRequest(t, req, "日本語")
		switch {
		case req.Model == "implementer":
			seen["implement"] = true
		case req.Model == "reviewer" && strings.Contains(req.Items[0].Text, "# Goal review"):
			seen["goal_review"] = true
		case req.Model == "reviewer":
			seen["review"] = true
		}
	}
	for _, stage := range []string{"implement", "review", "goal_review"} {
		if !seen[stage] {
			t.Errorf("no provider request for %s", stage)
		}
	}
}

func caseLanguageDesign(t *testing.T) { synctest.Test(t, bubblecaseLanguageDesign) }

func bubblecaseLanguageDesign(t *testing.T) {
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "設計してください")
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		checkLanguageRequest(t, req, "日本語")
		return response(toolCall("reply", map[string]any{"text": "設計の回答"})), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, turn); row.Answer != "設計の回答" || row.Error != "" {
		t.Fatal(row)
	}
	turn = queueDesignReview(t, f, turn.ChatID, &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 1})
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		checkLanguageRequest(t, req, "日本語")
		return passReview(), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, turn); row.Answer == "" || row.Error != "" || f.provider.count("/reviewer") != 1 {
		t.Fatal(row)
	}
}

func caseLanguageRetro(t *testing.T) { synctest.Test(t, bubblecaseLanguageRetro) }

func bubblecaseLanguageRetro(t *testing.T) {
	f := newRetro(t)
	f.provider.set("retro/retro", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		checkLanguageRequest(t, req, "日本語")
		return response(toolCall("submit_cards", agent.Cards{Cards: []agent.Card{}})), nil
	})
	f.tick()
	waitRetro(t, f)
	if runs := retroRuns(t, f); len(runs) != 1 || runs[0].Status != "succeeded" || f.provider.count("retro/retro") != 1 {
		t.Fatal(runs)
	}
}

func caseLanguageChecker(t *testing.T) { synctest.Test(t, bubblecaseLanguageChecker) }

func bubblecaseLanguageChecker(t *testing.T) {
	f := newCheckFixture(t, `{"run_allow":[]}`)
	f.provider.set("check/checker", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		checkLanguageRequest(t, req, "日本語")
		return response(toolCall("submit_check", agent.Check{Items: []agent.CheckItem{}})), nil
	})
	f.tick()
	if run := finishCheck(t, f); run.Status != "succeeded" || f.provider.count("check/checker") != 1 {
		t.Fatal(run)
	}
}

func caseLanguageContinued(t *testing.T, home string) {
	designOK(t, lang.Save(home, "en"))
	f := newFixture(t, oneTask(), nil)
	stamp := f.clock.Now()
	setAuthFileTime(t, "codex", stamp)
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			checkLanguageRequest(t, req, "English")
			return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "kept\n"})), nil
		case 1:
			return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "rejected"}
		default:
			checkLanguageRequest(t, req, "日本語")
			return writeSubmit("t1.txt", "kept\n"), nil
		}
	})
	f.until(func() bool {
		return f.task("T-1").Status == graph.ReadyStatus && f.provider.count("T-1/implementer") == 2
	})
	designOK(t, lang.Save(home, "ja"))
	setAuthFileTime(t, "codex", stamp.Add(time.Hour))
	f.done()
	runs := runsAt(f.runs("T-1"), "implement")
	if len(runs) != 2 || runs[1].Status != "succeeded" || runs[1].Attempt != runs[0].Attempt || runs[1].Round != runs[0].Round {
		t.Fatal("expected a restarted run in the same attempt", runs)
	}
}
