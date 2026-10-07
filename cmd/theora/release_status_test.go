package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type releaseStatusCase struct {
	name, status, result, event, fixStatus, want string
	failure                                      graph.Failure
}

func TestStatusShowsRelease(t *testing.T) {
	for _, tc := range []releaseStatusCase{
		{name: "absent"},
		{name: "merged", status: "succeeded", result: `{"pr":7,"url":"https://example.test/pull/7","merged_commit":"0123456789abcdef0123456789abcdef01234567"}`, want: "PR #7 https://example.test/pull/7  merged 0123456789ab  2026-01-02T03:05:06Z\n"},
		{name: "fix_open", status: "succeeded", result: `{"pr":7,"url":"https://example.test/pull/7","fix_goal":"fix-7-1"}`, fixStatus: "open", want: "PR #7 https://example.test/pull/7  fix goal fix-7-1  2026-01-02T03:05:06Z\nfix goal fix-7-1  open\n"},
		{name: "fix_blocked", status: "succeeded", result: `{"pr":7,"url":"https://example.test/pull/7","fix_goal":"fix-7-1"}`, fixStatus: "blocked", want: "PR #7 https://example.test/pull/7  fix goal fix-7-1  2026-01-02T03:05:06Z\nfix goal fix-7-1  blocked\n"},
		{name: "fix_closed", status: "succeeded", result: `{"pr":7,"url":"https://example.test/pull/7","fix_goal":"fix-7-1"}`, fixStatus: "closed", want: "PR #7 https://example.test/pull/7  fix goal fix-7-1  2026-01-02T03:05:06Z\nfix goal fix-7-1  closed\n"},
		{name: "fix_done", status: "succeeded", result: `{"pr":7,"url":"https://example.test/pull/7","fix_goal":"fix-7-1"}`, fixStatus: "done", want: "PR #7 https://example.test/pull/7  fix goal fix-7-1  2026-01-02T03:05:06Z\n"},
		{name: "failure_before_pr", status: "failed", failure: "release_failed", result: `{}`, want: "PR    release_failed  2026-01-02T03:05:06Z\n"},
		{name: "review_failure", status: "failed", failure: graph.BudgetExhausted, result: `{"pr":7,"url":"https://example.test/pull/7"}`, want: "PR #7 https://example.test/pull/7  budget_exhausted  2026-01-02T03:05:06Z\n"},
		{name: "interrupted", status: "interrupted", failure: graph.Interrupted, want: "PR    interrupted  2026-01-02T03:05:06Z\n"},
		{name: "running_before_pr", status: "running", want: "PR    running  2026-01-02T03:04:05Z\n"},
		{name: "running_existing_pr", status: "running", event: `{"argv":["gh","pr","list"],"exit_code":0,"stdout":"[{\"number\":7,\"url\":\"https://example.test/pull/7\"}]"}`, want: "PR #7 https://example.test/pull/7  running  2026-01-02T03:04:05Z\n"},
		{name: "running_created_pr", status: "running", event: `{"argv":["gh","pr","create"],"exit_code":0,"stdout":"https://example.test/pull/7\n"}`, want: "PR #7 https://example.test/pull/7  running  2026-01-02T03:04:05Z\n"},
		{name: "head_moved", status: "succeeded", result: `{"pr":7,"url":"https://example.test/pull/7","head_moved":true}`, want: "PR #7 https://example.test/pull/7  head_moved  2026-01-02T03:05:06Z\n"},
		{name: "fix_limit", status: "succeeded", result: `{"pr":7,"url":"https://example.test/pull/7","fix_limit":true}`, want: "PR #7 https://example.test/pull/7  fix_limit  2026-01-02T03:05:06Z\n"},
		{name: "nothing_to_release", status: "succeeded", result: `{"nothing_to_release":true}`, want: "PR    nothing_to_release  2026-01-02T03:05:06Z\n"},
	} {
		t.Run(tc.name, func(t *testing.T) { checkReleaseStatus(t, tc) })
	}
}

func checkReleaseStatus(t *testing.T, tc releaseStatusCase) {
	dir, s := projectStore(t)
	seedTask(t, s)
	seedStatusRelease(t, s, tc)
	// A later non-release run must not hide the latest release run.
	id := seedRun(t, s, "maestro", 1)
	if err := s.FinishRun(context.Background(), id, "succeeded", "", `{"action":"reply","text":"hello"}`, store.Usage{}, time.Date(2026, 1, 2, 3, 6, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(uiHandler(s, dir, "127.0.0.1:7470", testWakeAddress(t)))
	defer server.Close()
	for _, goal := range []string{"", "g"} {
		args := []string{"status"}
		path := "/status"
		if goal != "" {
			args = append(args, goal)
			path += "/" + goal
		}
		code, text, stderr := invoke(t, dir, args...)
		if code != 0 || stderr != "" {
			t.Fatalf("status: %d %s", code, stderr)
		}
		want := "\nMAESTRO\ng/t  reply: hello\n"
		if tc.want != "" {
			want = "\nRELEASE\n" + tc.want + want
		} else if strings.Contains(text, "RELEASE") {
			t.Fatalf("unexpected RELEASE section: %s", text)
		}
		if !strings.HasSuffix(text, want) || strings.Count(text, "\nRELEASE\n") > 1 {
			t.Fatalf("status suffix: %q; want %q", text, want)
		}
		if got := checkUIResponse(t, server, "GET", path, 200, ""); got != text {
			t.Fatalf("UI differs from CLI: %q != %q", got, text)
		}
	}
}

func seedStatusRelease(t *testing.T, s *store.Store, tc releaseStatusCase) {
	ctx := context.Background()
	at := time.Date(2026, 1, 2, 3, 5, 6, 0, time.UTC)
	if tc.status == "" {
		return
	}
	old := seedRun(t, s, "release", 1)
	if err := s.FinishRun(ctx, old, "succeeded", "", `{"pr":99,"url":"https://example.test/pull/99","merged_commit":"old"}`, store.Usage{}, at); err != nil {
		t.Fatal(err)
	}
	id := seedRun(t, s, "release", 2)
	if tc.event != "" {
		if err := s.AppendEvent(ctx, id, "tool_result", tc.event, at); err != nil {
			t.Fatal(err)
		}
	}
	if tc.status != "running" {
		if err := s.FinishRun(ctx, id, tc.status, tc.failure, tc.result, store.Usage{}, at); err != nil {
			t.Fatal(err)
		}
	}
	if tc.fixStatus != "" {
		seedStatusFixGoal(t, s, tc.fixStatus)
	}
}

func seedStatusFixGoal(t *testing.T, s *store.Store, status string) {
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"fix-7-1","title":"fix","spec":"fix","tasks":[{"id":"fix","title":"fix","spec":"fix"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: "fix-7-1", ID: "fix"}
	switch status {
	case "closed":
		transitionTask(t, s, ref, graph.Event{Kind: graph.Close, Reason: "operator"})
	case "blocked":
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptFailed, Failure: graph.GateFailed, MaxAttempts: 1})
	case "done":
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "fixed"})
	}
}

func TestReleaseOutputErrors(t *testing.T) {
	_, s := projectStore(t)
	seedTask(t, s)
	seedRun(t, s, "release", 1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := releaseOutput(ctx, s, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled query: %v", err)
	}
	reader, writer := io.Pipe()
	reader.Close()
	defer writer.Close()
	if err := releaseOutput(context.Background(), s, writer); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("write error: %v", err)
	}
	id, err := s.LatestReleaseRun(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(context.Background(), id.ID, "succeeded", "", `bad json`, store.Usage{}, time.Date(2026, 1, 2, 3, 5, 6, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := releaseOutput(context.Background(), s, &out); err == nil || !strings.Contains(err.Error(), "result") || out.Len() != 0 {
		t.Fatalf("invalid result: %v %q", err, out.String())
	}
}

func TestReleasePRIgnoresUnrelatedOrInvalidEvents(t *testing.T) {
	for _, payload := range []string{
		`bad json`,
		`{"argv":["gh","pr","create"],"exit_code":1,"stdout":"https://example.test/pull/7"}`,
		`{"argv":["git","push"],"exit_code":0,"stdout":"https://example.test/pull/7"}`,
		`{"argv":["gh","pr","comment","7"],"exit_code":0,"stdout":"https://example.test/pull/7"}`,
		`{"argv":["gh","pr","list"],"exit_code":0,"stdout":"[]"}`,
		`{"argv":["gh","pr","list"],"exit_code":0,"stdout":"bad json"}`,
		`{"argv":["gh","pr","list"],"exit_code":0,"stdout":"[{\"number\":7}]"}`,
		`{"argv":["gh","pr","create"],"exit_code":0,"stdout":"not a URL"}`,
		`{"argv":["gh","pr","create"],"exit_code":0,"stdout":"https://example.test/pull/no"}`,
		`{"argv":["gh","pr","create"],"exit_code":0,"stdout":"https://example.test/pull/0"}`,
	} {
		n, link := releasePRFromEvents([]store.Event{{Kind: "tool_result", Payload: payload}})
		if n != 0 || link != "" {
			t.Errorf("invalid PR event %s: %d %q", payload, n, link)
		}
	}
}

func TestUIPageSeparatesReleaseFromTaskRows(t *testing.T) {
	for _, part := range []string{
		`<pre id="release"></pre>`,
		`status.split('\nRELEASE\n')`,
		`document.getElementById('release').textContent = release ? 'RELEASE\n' + release : '';`,
	} {
		if !strings.Contains(uiPage, part) {
			t.Errorf("page lacks release rendering: %s", part)
		}
	}
	if strings.Index(uiPage, `<pre id="release">`) > strings.Index(uiPage, `<pre id="maestro">`) {
		t.Fatal("RELEASE must precede MAESTRO")
	}
}
