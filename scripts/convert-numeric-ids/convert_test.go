package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type noopProvider struct{}

func (noopProvider) Complete(context.Context, codex.Request) (codex.Response, error) {
	return codex.Response{}, nil
}

type fixedClock struct{ at time.Time }

func (c fixedClock) Now() time.Time { return c.at }
func (fixedClock) WithTimeout(ctx context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
	return context.WithCancel(ctx)
}
func (fixedClock) Wait(context.Context, time.Duration) error { return nil }

func TestConvertNumericIDs(t *testing.T) {
	f := setupV3Fixture(t)
	t.Setenv("HOME", f.homeDir)
	t.Setenv("USERPROFILE", f.homeDir)
	ctx := context.Background()

	// Before conversion, v4 store.Open (the exact boundary newEngineHost opens first) must reject the v3 home DB.
	homeDB := filepath.Join(f.homeDir, "data", "core.sqlite3")
	if _, err := store.Open(homeDB); err == nil || !strings.Contains(err.Error(), "user_version=3") {
		t.Fatalf("pre-conversion home store.Open = %v; want user_version=3 rejection", err)
	}

	var stdout, stderr bytes.Buffer
	code := runCLI(ctx, []string{"--project", f.projectDir, "--home", f.homeDir}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("runCLI exited %d: stderr=%s", code, stderr.String())
	}

	s, err := store.Open(filepath.Join(f.projectDir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatalf("store.Open after conversion: %v", err)
	}
	defer s.Close()

	verifyHomeDBConverted(t, ctx, homeDB)
	verifyGoalAndTaskConversion(t, ctx, s)
	verifyWikiAndRunResults(t, ctx, s, f)
	verifyUsageAndAdvisorSplit(t, ctx, s)
	verifyDraftsAndTurns(t, ctx, s)
	verifyUnregisteredDraftRegistration(t, ctx, s)
	verifyWebCacheBeforeReset(t, f)
	verifyEngineResetAndCheck(t, ctx, s, f)
	verifyLessonsAssets(t, ctx, s, f)
	verifyOtherDiskAssets(t, f)
	verifyGitRefsMigrated(t, ctx, f)
	verifyReRunRejected(t, ctx, f)
	verifyFailurePreservesOriginal(t, ctx)
	verifyMidFlightAssetFailureRollback(t, ctx)
	verifyDBReplaceFailureRollback(t, ctx)
}

func verifyGoalAndTaskConversion(t *testing.T, ctx context.Context, s *store.Store) {
	t.Helper()
	g6, err := s.Goal(ctx, "G-6")
	if err != nil || g6.Seq != 6 || g6.Title != "후속 원인 분석" {
		t.Fatalf("G-6 = %+v, %v", g6, err)
	}
	t8, err := s.Task(ctx, graph.TaskRef{GoalID: "G-6", ID: "T-8"})
	if err != nil || t8.Seq != 8 || t8.Title != "원인 수정" {
		t.Fatalf("T-8 = %+v, %v", t8, err)
	}
	edges, err := s.Edges(ctx, "G-6")
	if err != nil || !hasEdge(edges, "G-5", "T-7", "T-8") {
		t.Fatalf("G-6 edges = %+v, %v; missing G-5/T-7 -> T-8", edges, err)
	}
	verifySpecialGoals(t, ctx, s)
}

func hasEdge(edges []graph.Edge, fromGoal, fromTask, toTask string) bool {
	for _, e := range edges {
		if e.FromGoal == fromGoal && e.From == fromTask && e.To == toTask {
			return true
		}
	}
	return false
}

func verifySpecialGoals(t *testing.T, ctx context.Context, s *store.Store) {
	t.Helper()
	t7, err := s.Task(ctx, graph.TaskRef{GoalID: "G-5", ID: "T-7"})
	if err != nil || !t7.GoalReview {
		t.Fatalf("G-5/T-7 goal_review = %+v, %v", t7, err)
	}
	g7, err := s.Goal(ctx, "G-7")
	if err != nil || !g7.Compare {
		t.Fatalf("G-7 compare = %+v, %v", g7, err)
	}
	t9, err := s.Task(ctx, graph.TaskRef{GoalID: "G-7", ID: "T-9"})
	if err != nil || !strings.Contains(t9.Compare, `"source":"G-4/T-4"`) {
		t.Fatalf("T-9 compare = %q, %v", t9.Compare, err)
	}
	g8, err := s.Goal(ctx, "G-8")
	if err != nil || g8.DefectOf != "G-4/T-4" || len(g8.RelatedGoals) != 1 || g8.RelatedGoals[0] != "G-4" {
		t.Fatalf("G-8 revert goal = %+v, %v", g8, err)
	}
	t10, err := s.Task(ctx, graph.TaskRef{GoalID: "G-8", ID: "T-10"})
	if err != nil || t10.Reverts != "G-4/T-4" {
		t.Fatalf("T-10 reverts = %q, %v", t10.Reverts, err)
	}
}

func verifyWikiAndRunResults(t *testing.T, ctx context.Context, s *store.Store, f v3Fixture) {
	t.Helper()
	pendingWiki, err := s.PendingWiki(ctx)
	if err != nil || len(pendingWiki) != 1 || pendingWiki[0] != "G-5" {
		t.Fatalf("PendingWiki = %+v, %v; want [G-5]", pendingWiki, err)
	}
	events, err := s.Events(ctx, 41, "note")
	if err != nil {
		t.Fatal(err)
	}
	dropped := false
	for _, ev := range events {
		if strings.Contains(ev.Payload, `"wiki_dropped":true`) {
			dropped = true
		}
	}
	if !dropped {
		t.Fatalf("unpublished wiki run 41 missing wiki_dropped note: %+v", events)
	}
	verifyStageResults(t, ctx, s, f)
}

func verifyStageResults(t *testing.T, ctx context.Context, s *store.Store, f v3Fixture) {
	t.Helper()
	captureRuns, err := s.Runs(ctx, graph.TaskRef{GoalID: "G-4", ID: "T-4"}, nil)
	if err != nil || len(captureRuns) != 1 {
		t.Fatalf("G-4/T-4 runs = %+v, %v", captureRuns, err)
	}
	wantAsset := filepath.Join(f.projectDir, ".theora", "agent-assets", "G-4", "T-4", "a1")
	wantSalvage := filepath.Join(f.projectDir, ".theora", "salvage", "G-4--T-4--a1-r10.patch")
	var capVal struct {
		AssetRoot    string `json:"asset_root"`
		SalvagePatch string `json:"salvage_patch"`
	}
	if err := json.Unmarshal([]byte(captureRuns[0].Result), &capVal); err != nil || capVal.AssetRoot != wantAsset || capVal.SalvagePatch != wantSalvage {
		t.Fatalf("capture result = %s, err=%v", captureRuns[0].Result, err)
	}
	grRuns, err := s.Runs(ctx, graph.TaskRef{GoalID: "G-4", ID: "T-5"}, nil)
	if err != nil || len(grRuns) != 1 || !strings.Contains(grRuns[0].Result, `"added_task":"T-4"`) || !strings.Contains(grRuns[0].Result, `"task":"T-4"`) {
		t.Fatalf("goal_review result = %+v, %v", grRuns, err)
	}
	checkRuns, err := s.Runs(ctx, graph.TaskRef{GoalID: store.CheckGoal, ID: store.CheckTask}, nil)
	if err != nil || len(checkRuns) != 1 || !strings.Contains(checkRuns[0].Result, `"goal":"G-4"`) {
		t.Fatalf("check run result = %+v, %v", checkRuns, err)
	}
}

func verifyUsageAndAdvisorSplit(t *testing.T, ctx context.Context, s *store.Store) {
	t.Helper()
	byGoal, err := s.JudgeUsageBy(ctx, "")
	if err != nil {
		t.Fatalf("JudgeUsageBy(''): %v", err)
	}
	if byGoal["G-4"].Requests != 1 || len(byGoal) != 1 {
		t.Fatalf("JudgeUsageBy('') = %+v; want only G-4 with 1 request", byGoal)
	}
	byTask, err := s.JudgeUsageBy(ctx, "G-4")
	if err != nil || byTask["T-4"].Requests != 1 {
		t.Fatalf("JudgeUsageBy('G-4') = %+v, %v", byTask, err)
	}
	verifyValidAndStaleAttemptSplit(t, ctx, s)
}

func verifyValidAndStaleAttemptSplit(t *testing.T, ctx context.Context, s *store.Store) {
	t.Helper()
	at := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)
	validRef := graph.TaskRef{GoalID: "G-6", ID: "T-8"}
	if sourceID, err := s.PendingAttemptChoice(ctx, validRef); err != nil || sourceID != 20 {
		t.Fatalf("PendingAttemptChoice valid = (%d, %v); want 20", sourceID, err)
	}
	if err := s.ApplyAttemptSplit(ctx, validRef, 20, 50, at); err != nil {
		t.Fatalf("ApplyAttemptSplit on valid converted decision: %v", err)
	}
	// Stale split decision (whose prerequisite changed before conversion) must remain rejected!
	staleRef := graph.TaskRef{GoalID: "G-6", ID: "T-13"}
	if sourceID, err := s.PendingAttemptChoice(ctx, staleRef); err != nil || sourceID != 22 {
		t.Fatalf("PendingAttemptChoice stale = (%d, %v); want 22", sourceID, err)
	}
	if err := s.ApplyAttemptSplit(ctx, staleRef, 22, 51, at); !errors.Is(err, store.ErrFailureSourceChanged) {
		t.Fatalf("ApplyAttemptSplit on stale decision = %v; want ErrFailureSourceChanged", err)
	}
}

func verifyDraftsAndTurns(t *testing.T, ctx context.Context, s *store.Store) {
	t.Helper()
	drafts1, err := s.DesignDrafts(ctx, 1)
	if err != nil || len(drafts1) != 2 || drafts1[0].ID != "D-1" || drafts1[1].ID != "D-2" {
		t.Fatalf("chat 1 drafts = %+v, %v", drafts1, err)
	}
	if drafts1[0].GoalID != "G-4" || !strings.Contains(string(drafts1[0].Body), `"id":"G-4"`) || !strings.Contains(string(drafts1[0].Body), `"id":"T-4"`) {
		t.Fatalf("registered draft body = %s", string(drafts1[0].Body))
	}
	verifyUnregisteredDraftBody(t, drafts1[1].Body)
	verifyRegisterCardTurns(t, ctx, s)
}

func verifyUnregisteredDraftBody(t *testing.T, body []byte) {
	t.Helper()
	g, tasks, edges, err := graph.ParseDraftGoalSpec(body)
	if err != nil || g.ID != "" || g.DefectOf != "G-4/T-4" || len(tasks) != 2 || len(edges) != 2 {
		t.Fatalf("unregistered draft D-2 parse = goal:%+v tasks:%+v edges:%+v err:%v", g, tasks, edges, err)
	}
}

func verifyRegisterCardTurns(t *testing.T, ctx context.Context, s *store.Store) {
	t.Helper()
	chat1, turns1, err := s.DesignChat(ctx, 1)
	if err != nil || chat1.DraftID != "D-2" || len(turns1) != 3 {
		t.Fatalf("chat 1 = (%+v, %d turns, %v)", chat1, len(turns1), err)
	}
	if !strings.Contains(string(turns1[1].Decision), "D-2 초안을 등록할까요?") {
		t.Fatalf("register decision not synced: %s", string(turns1[1].Decision))
	}
	if !strings.HasPrefix(turns1[2].Text, "D-2 초안을 등록할까요?: 아직") {
		t.Fatalf("register answer header not synced: %q", turns1[2].Text)
	}
}

func verifyUnregisteredDraftRegistration(t *testing.T, ctx context.Context, s *store.Store) {
	t.Helper()
	goalID, _, err := s.BeginDesignReviewRegistration(ctx, 2, 5, 33, 1, "D-1", store.DesignTurnMeta{}, time.Date(2026, 1, 3, 1, 0, 0, 0, time.UTC))
	if err != nil || !graph.ValidGoalID(goalID) {
		t.Fatalf("BeginDesignReviewRegistration = (%q, %v)", goalID, err)
	}
	regTasks, err := s.Tasks(ctx, goalID)
	if err != nil || len(regTasks) != 3 {
		t.Fatalf("registered draft tasks = %+v, %v", regTasks, err)
	}
}

func verifyWebCacheBeforeReset(t *testing.T, f v3Fixture) {
	t.Helper()
	webImg := filepath.Join(f.projectDir, ".theora", "web", "G-4", "T-4", "look", "r1-1.png")
	if _, err := os.Stat(webImg); err != nil {
		t.Fatalf("converted web cache missing before Reset: %v", err)
	}
}

func verifyEngineResetAndCheck(t *testing.T, ctx context.Context, s *store.Store, f v3Fixture) {
	t.Helper()
	reportPath := filepath.Join(f.projectDir, ".theora", "evidence", "G-4", "check-12", "report.md")
	data, err := os.ReadFile(reportPath)
	if err != nil || !strings.HasPrefix(string(data), "# Landing check: G-4") {
		t.Fatalf("converted check report = %q, %v", string(data), err)
	}
	if err := os.Remove(reportPath); err != nil {
		t.Fatal(err)
	}
	e := engine.New(engine.Deps{
		Store:       s,
		Git:         engine.RepoGit{Repo: f.repo},
		Provider:    noopProvider{},
		Clock:       fixedClock{at: time.Date(2026, 1, 3, 2, 0, 0, 0, time.UTC)},
		ProjectPath: f.projectDir,
		Branch:      "main",
		Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Limits: engine.Limits{
			MaxParallelTasks:       1,
			NoProgressWindow:       6,
			CompactionPercent:      70,
			RunTimeout:             time.Hour,
			HumanWait:              20 * time.Minute,
			ProviderBackoffInitial: time.Second,
			ProviderBackoffMax:     time.Minute,
		},
		Roles:          engine.Roles{Implementer: engine.Role{Provider: "codex", Model: "gpt-5", ContextTokens: 100000}, Reviewer: engine.Role{Provider: "codex", Model: "gpt-5", ContextTokens: 100000}},
		RunIdleTimeout: 30 * time.Minute,
	})
	if err := e.Reset(ctx); err != nil {
		t.Fatalf("engine.Reset: %v", err)
	}
	recreated, err := os.ReadFile(reportPath)
	if err != nil || !strings.HasPrefix(string(recreated), "# Landing check: G-4") {
		t.Fatalf("resetCheck did not recreate G-4 report: %q, %v", string(recreated), err)
	}
	if _, err := os.Stat(filepath.Join(f.projectDir, ".theora", "evidence", "alpha")); !os.IsNotExist(err) {
		t.Fatalf("old slug evidence directory exists: %v", err)
	}
}

func verifyLessonsAssets(t *testing.T, ctx context.Context, s *store.Store, f v3Fixture) {
	t.Helper()
	theora := filepath.Join(f.projectDir, ".theora")
	localPairs, err := os.ReadFile(filepath.Join(theora, "lessons", "G-4.pairs.md"))
	if err != nil || !strings.Contains(string(localPairs), "- task: G-4/T-4 attempt 1") {
		t.Fatalf("local lessons = %q, %v", string(localPairs), err)
	}
	revPairs, err := os.ReadFile(filepath.Join(theora, "lessons", "reviewer", "pairs.md"))
	if err != nil || !strings.Contains(string(revPairs), "- task: G-4/T-4\n") {
		t.Fatalf("reviewer lessons = %q, %v", string(revPairs), err)
	}
	if _, err := s.Task(ctx, graph.TaskRef{GoalID: "G-4", ID: "T-4"}); err != nil {
		t.Fatalf("lesson task lookup failed: %v", err)
	}
	sharedPairs, err := os.ReadFile(filepath.Join(f.homeDir, "lessons", "pairs.md"))
	if err != nil || !strings.Contains(string(sharedPairs), "## "+f.projectKey+"/L10.0\n- task: G-4/T-4 attempt 1") {
		t.Fatalf("shared implementer lessons not updated: %q, %v", string(sharedPairs), err)
	}
	if !strings.Contains(string(sharedPairs), "project:other00000000000000000000000000000000000000000000000000000000/L1.0\n- task: alpha/step-a attempt 1") {
		t.Fatalf("other project shared lesson was altered: %q", string(sharedPairs))
	}
	sharedRev, err := os.ReadFile(filepath.Join(f.homeDir, "lessons", "reviewer", "pairs.md"))
	if err != nil || !strings.Contains(string(sharedRev), "## "+f.projectKey+"/R11.0\n- task: G-4/T-4\n") {
		t.Fatalf("shared reviewer lessons not updated: %q, %v", string(sharedRev), err)
	}
}

func verifyOtherDiskAssets(t *testing.T, f v3Fixture) {
	t.Helper()
	theora := filepath.Join(f.projectDir, ".theora")
	cards, err := engine.ReadRetroCards(f.projectDir, func(name string, err error) { t.Errorf("retro warn %s: %v", name, err) })
	if err != nil || len(cards) != 1 || cards[0].Goal != "G-4" {
		t.Fatalf("ReadRetroCards = %+v, %v", cards, err)
	}
	decText, err := os.ReadFile(filepath.Join(theora, "decisions", "G-4", "T-4.md"))
	if err != nil || !strings.Contains(string(decText), "Goal: G-4 / Task: T-4 / ") {
		t.Fatalf("decision file = %q, %v", string(decText), err)
	}
	for _, mustExist := range []string{
		filepath.Join(theora, "goal-review", "G-4", "index.md"),
		filepath.Join(theora, "evidence", "uicheck", "keep.txt"),
		filepath.Join(theora, "agent-assets", "G-4", "T-4", "a1", "skill.md"),
		filepath.Join(theora, "outputs", "G-4--T-4--a1", "out.txt"),
		filepath.Join(theora, "salvage", "G-4--T-4--a1-r10.patch"),
	} {
		if _, err := os.Stat(mustExist); err != nil {
			t.Fatalf("expected converted asset %s: %v", mustExist, err)
		}
	}
	inbox, err := os.ReadFile(filepath.Join(theora, "data", "inbox-dismissed.json"))
	if err != nil || !strings.Contains(string(inbox), `"design-ready:1/D-2:r1"`) || !strings.Contains(string(inbox), `"other-key"`) {
		t.Fatalf("inbox-dismissed.json = %q, %v", string(inbox), err)
	}
}

func verifyGitRefsMigrated(t *testing.T, ctx context.Context, f v3Fixture) {
	t.Helper()
	wtNew := filepath.Join(f.projectDir, ".theora", "worktrees", "G-4--T-4--a1")
	reg, owner, err := f.repo.Registration(ctx, wtNew)
	if err != nil || reg != "theora/G-4/T-4/a1" || owner != "theora/G-4/T-4/a1" {
		t.Fatalf("worktree registration = (%q, %q, %v)", reg, owner, err)
	}
	if ok, err := f.repo.BranchExists(ctx, "theora/G-5/T-7/a1"); err != nil || !ok {
		t.Fatalf("standalone branch missing: ok=%v err=%v", ok, err)
	}
	cmpRef, err := f.repo.CompareRef(ctx, "G-7", "T-9", "")
	if err != nil || cmpRef != f.baseCommit {
		t.Fatalf("compare ref = (%q, %v); want %q", cmpRef, err, f.baseCommit)
	}
	wikiRefs, err := f.repo.Local(ctx, f.projectDir, "for-each-ref", "refs/theora-wiki/41")
	if err != nil || strings.TrimSpace(wikiRefs) != "" {
		t.Fatalf("unpublished wiki ref 41 not released: %q, %v", wikiRefs, err)
	}
}

func verifyReRunRejected(t *testing.T, ctx context.Context, f v3Fixture) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := runCLI(ctx, []string{"--project", f.projectDir}, &stdout, &stderr)
	if code == 0 || !strings.Contains(stderr.String(), "user_version=4") {
		t.Fatalf("re-run on v4 = code %d stderr=%q; want failure mentioning user_version=4", code, stderr.String())
	}
}

func verifyFailurePreservesOriginal(t *testing.T, ctx context.Context) {
	t.Helper()
	f := setupV3Fixture(t)
	dbPath := filepath.Join(f.projectDir, ".theora", "data", "core.sqlite3")
	db, err := sql.Open("sqlite", sqliteDSN(dbPath, "busy_timeout(5000)"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA user_version = 2`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	beforeLesson, err := os.ReadFile(filepath.Join(f.projectDir, ".theora", "lessons", "alpha.pairs.md"))
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := runCLI(ctx, []string{"--project", f.projectDir, "--home", f.homeDir}, &stdout, &stderr); code == 0 {
		t.Fatal("expected failure on user_version=2")
	}
	afterLesson, err := os.ReadFile(filepath.Join(f.projectDir, ".theora", "lessons", "alpha.pairs.md"))
	if err != nil || !bytes.Equal(beforeLesson, afterLesson) {
		t.Fatalf("assets modified on failed conversion")
	}
	if ok, err := f.repo.BranchExists(ctx, "theora/alpha/step-a/a1"); err != nil || !ok {
		t.Fatalf("git branch modified on failed conversion: ok=%v err=%v", ok, err)
	}
	if ver, err := readSQLiteUserVersion(ctx, filepath.Join(f.homeDir, "data", "core.sqlite3")); err != nil || ver != 3 {
		t.Fatalf("home DB modified on failed conversion: ver=%d err=%v", ver, err)
	}
}

// Mid-flight asset error (after Git migration and local lessons already ran) must roll back everything.
func verifyMidFlightAssetFailureRollback(t *testing.T, ctx context.Context) {
	t.Helper()
	f := setupV3Fixture(t)
	beforeLocal, err := os.ReadFile(filepath.Join(f.projectDir, ".theora", "lessons", "alpha.pairs.md"))
	if err != nil {
		t.Fatal(err)
	}
	// Replace shared lessons pairs.md with a directory so convertSharedLessons fails after local lessons & Git ran.
	sharedPairs := filepath.Join(f.homeDir, "lessons", "pairs.md")
	if err := os.Remove(sharedPairs); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(sharedPairs, 0700); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := runCLI(ctx, []string{"--project", f.projectDir, "--home", f.homeDir}, &stdout, &stderr); code == 0 {
		t.Fatal("expected mid-flight asset failure when shared lessons path is a directory")
	}
	verifyV3OriginalsIntact(t, ctx, f, beforeLocal)
	if ver, err := readSQLiteUserVersion(ctx, filepath.Join(f.homeDir, "data", "core.sqlite3")); err != nil || ver != 3 {
		t.Fatalf("home DB modified on mid-flight asset failure: ver=%d err=%v", ver, err)
	}
}

// Final DB replacement failure (after Git and all disk assets succeeded) must roll back every asset & ref.
func verifyDBReplaceFailureRollback(t *testing.T, ctx context.Context) {
	t.Helper()
	f := setupV3Fixture(t)
	beforeLocal, err := os.ReadFile(filepath.Join(f.projectDir, ".theora", "lessons", "alpha.pairs.md"))
	if err != nil {
		t.Fatal(err)
	}
	beforeShared, err := os.ReadFile(filepath.Join(f.homeDir, "lessons", "pairs.md"))
	if err != nil {
		t.Fatal(err)
	}
	err = convertProjectWith(ctx, f.projectDir, f.homeDir, io.Discard, migrationHooks{
		replaceDB: func(_, _ string) error { return errors.New("simulated database file lock") },
	})
	if err == nil || !strings.Contains(err.Error(), "simulated database file lock") {
		t.Fatalf("expected DB replace failure, got %v", err)
	}
	verifyV3OriginalsIntact(t, ctx, f, beforeLocal)
	verifyV3AllAssetsRestored(t, f, beforeShared)
	// A subsequent clean retry must succeed with zero leftover target-conflict artifacts.
	if err := convertProject(ctx, f.projectDir, f.homeDir, io.Discard); err != nil {
		t.Fatalf("retry after rolled-back DB failure failed: %v", err)
	}
}

func verifyV3AllAssetsRestored(t *testing.T, f v3Fixture, wantShared []byte) {
	t.Helper()
	theora := filepath.Join(f.projectDir, ".theora")
	afterShared, err := os.ReadFile(filepath.Join(f.homeDir, "lessons", "pairs.md"))
	if err != nil || !bytes.Equal(wantShared, afterShared) {
		t.Fatalf("shared lessons not rolled back after DB replace failure")
	}
	checks := []struct {
		path string
		want string
	}{
		{filepath.Join(theora, "retro", "cards", "R1.1.md"), "goal: alpha"},
		{filepath.Join(theora, "decisions", "alpha", "step-a.md"), "Goal: alpha / Task: step-a / "},
		{filepath.Join(theora, "evidence", "alpha", "check-12", "report.md"), "# Landing check: alpha"},
		{filepath.Join(theora, "data", "inbox-dismissed.json"), "design-ready:1/new-draft:r1"},
	}
	for _, c := range checks {
		data, err := os.ReadFile(c.path)
		if err != nil || !strings.Contains(string(data), c.want) {
			t.Fatalf("asset %s not rolled back: %q (%v)", c.path, string(data), err)
		}
	}
	for _, path := range []string{
		filepath.Join(theora, "goal-review", "alpha", "index.md"),
		filepath.Join(theora, "outputs", "alpha--step-a--a1", "out.txt"),
		filepath.Join(theora, "salvage", "alpha--step-a--a1-r10.patch"),
		filepath.Join(theora, "agent-assets", "alpha", "step-a", "a1", "skill.md"),
		filepath.Join(theora, "web", "alpha", "step-a", "look", "r1-1.png"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("rolled-back path missing %s: %v", path, err)
		}
	}
}

func verifyV3OriginalsIntact(t *testing.T, ctx context.Context, f v3Fixture, wantLocalLesson []byte) {
	t.Helper()
	theora := filepath.Join(f.projectDir, ".theora")
	db, err := sql.Open("sqlite", sqliteDSN(filepath.Join(theora, "data", "core.sqlite3"), "busy_timeout(5000)"))
	if err != nil {
		t.Fatal(err)
	}
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != 3 {
		db.Close()
		t.Fatalf("DB user_version = %d (%v); want 3", version, err)
	}
	db.Close()
	gotLocal, err := os.ReadFile(filepath.Join(theora, "lessons", "alpha.pairs.md"))
	if err != nil || !bytes.Equal(gotLocal, wantLocalLesson) {
		t.Fatalf("local lesson not rolled back: %q, %v", string(gotLocal), err)
	}
	if _, err := os.Stat(filepath.Join(theora, "lessons", "G-4.pairs.md")); !os.IsNotExist(err) {
		t.Fatalf("rolled-back G-4.pairs.md still exists")
	}
	verifyV3GitStateIntact(t, ctx, f)
}

func verifyV3GitStateIntact(t *testing.T, ctx context.Context, f v3Fixture) {
	t.Helper()
	wtOld := filepath.Join(f.projectDir, ".theora", "worktrees", "alpha--step-a--a1")
	reg, owner, err := f.repo.Registration(ctx, wtOld)
	if err != nil || reg != "theora/alpha/step-a/a1" || owner != "theora/alpha/step-a/a1" {
		t.Fatalf("worktree not rolled back: (%q, %q, %v)", reg, owner, err)
	}
	if ok, err := f.repo.BranchExists(ctx, "theora/numeric-card-ids/goal-review/a1"); err != nil || !ok {
		t.Fatalf("standalone branch not rolled back: ok=%v err=%v", ok, err)
	}
	cmpRefs, err := f.repo.Local(ctx, f.projectDir, "for-each-ref", "refs/theora-compare/theora-compare-ab/arm-a")
	if err != nil || !strings.Contains(cmpRefs, f.baseCommit) {
		t.Fatalf("compare ref not rolled back: %q, %v", cmpRefs, err)
	}
	wikiRef, err := f.repo.Local(ctx, f.projectDir, "for-each-ref", "refs/theora-wiki/41")
	if err != nil || !strings.Contains(wikiRef, f.baseCommit) {
		t.Fatalf("wiki ref 41 not rolled back: %q, %v", wikiRef, err)
	}
}
