package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestCompareTitlePlan(t *testing.T) {
	testHome(t)
	t.Run("RejectsLegacyID", checkCompareTitleRejectsID)
	t.Run("RejectsInvalidTitle", checkCompareTitleRejectsInvalid)
	t.Run("RegistersAndReadsReport", checkCompareTitleRegisterAndReport)
}

func writeCompareConsoleSettings(t *testing.T) {
	t.Helper()
	writeTestFile(t, settingsFileIn("theora.json"), `{"roles":{"reviewer":[{"provider":"codex","model":"reviewer","effort":"high"}]},"models":{"shown":["codex:first","claude:second","codex:other","codex:reviewer","claude:grader"],"capabilities":{"codex:first":{"context_tokens":400000},"claude:second":{"context_tokens":200000},"codex:other":{"context_tokens":300000},"codex:reviewer":{"context_tokens":250000},"claude:grader":{"context_tokens":200000}}}}`)
}

func newCompareTestHandler(t *testing.T, dir string, s *store.Store) http.Handler {
	t.Helper()
	ctx := contractContext(t)
	signals := newConsoleSignals(ctx)
	c := newConsoleControl(ctx, dir, "", signals)
	c.wakeEngine = func(string, string) {}
	return uiHandlerControl(s, dir, "127.0.0.1:1234", "", signals, c)
}

func checkCompareTitleRejectsID(t *testing.T) {
	testHome(t)
	dir, s, cfg := compareFixture(t)
	writeCompareConsoleSettings(t)
	ctx := contractContext(t)
	h := newCompareTestHandler(t, dir, s)

	withID := strings.Replace(string(comparePlanJSON("legacy", "a", "b")), `"title":"legacy"`, `"id":"legacy","title":"legacy"`, 1)
	var out bytes.Buffer
	code, err := compareRegister(ctx, s, []byte(withID), cfg, &out)
	if code != 2 || err == nil || !strings.Contains(err.Error(), `unknown field "id"`) {
		t.Fatalf("CLI compareRegister with id: code=%d err=%v out=%q", code, err, out.String())
	}
	planPath := filepath.Join(dir, "legacy-plan.json")
	writeTestFile(t, planPath, withID)
	cliCode, _, cliErr := invoke(t, dir, "compare", "add", planPath)
	var cliEntry struct {
		Error string `json:"error"`
	}
	if cliCode != 2 || json.Unmarshal([]byte(cliErr), &cliEntry) != nil || !strings.Contains(cliEntry.Error, `unknown field "id"`) {
		t.Fatalf("CLI compare add with id: code=%d stderr=%q", cliCode, cliErr)
	}

	resp := consolePost(h, "/compare/add", withID)
	var httpEntry struct {
		Error string `json:"error"`
	}
	if resp.Code != http.StatusBadRequest || json.Unmarshal(resp.Body.Bytes(), &httpEntry) != nil || !strings.Contains(httpEntry.Error, `unknown field "id"`) {
		t.Fatalf("HTTP /compare/add with id: code=%d body=%s", resp.Code, resp.Body.String())
	}
	goals, err := s.Goals(ctx)
	designOK(t, err)
	if len(goals) != 1 {
		t.Fatalf("rejected id plan registered goals: %+v", goals)
	}
}

func checkCompareTitleRejectsInvalid(t *testing.T) {
	testHome(t)
	dir, s, cfg := compareFixture(t)
	writeCompareConsoleSettings(t)
	ctx := contractContext(t)
	h := newCompareTestHandler(t, dir, s)

	valid := string(comparePlanJSON("placeholder", "a", "b"))
	cases := []struct {
		name  string
		title string
	}{
		{"empty", ""},
		{"spaces", "   \t  "},
		{"over_40_runes", strings.Repeat("가", 41)},
		{"lf", "line1\nline2"},
		{"cr", "line1\rline2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := strings.Replace(valid, `"placeholder"`, fmt.Sprintf("%q", tc.title), 1)
			code, err := compareRegister(ctx, s, []byte(raw), cfg, &bytes.Buffer{})
			if code != 2 || err == nil {
				t.Fatalf("CLI accepted invalid title %q: code=%d err=%v", tc.title, code, err)
			}
			resp := consolePost(h, "/compare/add", raw)
			if resp.Code != http.StatusBadRequest {
				t.Fatalf("HTTP accepted invalid title %q: code=%d body=%s", tc.title, resp.Code, resp.Body.String())
			}
		})
	}
}

func checkCompareTitleRegisterAndReport(t *testing.T) {
	testHome(t)
	dir, s, cfg := compareFixture(t)
	writeCompareConsoleSettings(t)
	ctx := contractContext(t)
	h := newCompareTestHandler(t, dir, s)

	cliTitle := "모델A vs 모델B: 40자 테스트! (v2)"
	var cliOut bytes.Buffer
	code, err := compareRegister(ctx, s, comparePlanJSON(cliTitle, "a", "b"), cfg, &cliOut)
	if code != 0 || err != nil {
		t.Fatalf("CLI compareRegister failed: code=%d err=%v", code, err)
	}
	assertCompareGoalRegistered(t, ctx, s, h, "G-2", cliTitle)

	httpTitle := strings.Repeat("한", 38) + "!?"
	if utf8.RuneCountInString(httpTitle) != 40 {
		t.Fatalf("test fixture rune count = %d, want 40", utf8.RuneCountInString(httpTitle))
	}
	resp := consolePost(h, "/compare/add", string(comparePlanJSON(httpTitle, "a", "b")))
	if resp.Code != http.StatusOK {
		t.Fatalf("HTTP /compare/add failed: code=%d body=%s", resp.Code, resp.Body.String())
	}
	var added struct {
		Goal  string `json:"goal"`
		Pairs int    `json:"pairs"`
		Tasks int    `json:"tasks"`
	}
	designOK(t, json.Unmarshal(resp.Body.Bytes(), &added))
	if added.Goal != "G-3" || added.Pairs != 2 || added.Tasks != 4 {
		t.Fatalf("HTTP /compare/add response = %+v, want G-3/2/4", added)
	}
	assertCompareGoalRegistered(t, ctx, s, h, "G-3", httpTitle)

	for _, path := range []string{"/api/compare/report/G-1", "/api/compare/report/sample"} {
		out := consoleGetRequest(h, path)
		if out.Code != http.StatusNotFound {
			t.Fatalf("GET %s: code=%d body=%s, want 404", path, out.Code, out.Body.String())
		}
	}
}

func assertCompareGoalRegistered(t *testing.T, ctx context.Context, s *store.Store, h http.Handler, goalID, title string) {
	t.Helper()
	goal, err := s.Goal(ctx, goalID)
	designOK(t, err)
	if !goal.Compare || goal.Title != title || strings.HasPrefix(goal.ID, "theora-compare-") {
		t.Fatalf("stored compare goal %s = %+v, want Compare=true Title=%q", goalID, goal, title)
	}
	out := consoleGetRequest(h, "/api/compare/report/"+goalID)
	if out.Code != http.StatusOK {
		t.Fatalf("GET /api/compare/report/%s: code=%d body=%s", goalID, out.Code, out.Body.String())
	}
	var report map[string]any
	designOK(t, json.Unmarshal(out.Body.Bytes(), &report))
	if report["id"] != goalID || report["goal"] != goalID || report["title"] != title {
		t.Fatalf("report %s = %+v, want id/goal=%q title=%q", goalID, report, goalID, title)
	}
}
