package engine

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

// keyedJudge reports readiness and key revision like cmd/theora's live judge
// and tags a failed request with the revision it was sent with. before runs
// inside a call ahead of the request, after once the response is in.
type keyedJudge struct {
	codex.Judge
	ready         bool
	rev           string
	before, after func()
}

type revisionError struct {
	error
	rev string
}

func (e revisionError) Unwrap() error       { return e.error }
func (e revisionError) KeyRevision() string { return e.rev }

func (j *keyedJudge) Nouls(ctx context.Context, state string, qs []codex.JudgeQuestion) (map[string]float64, codex.JudgeUsage, error) {
	if j.before != nil {
		j.before()
	}
	if !j.ready {
		return nil, codex.JudgeUsage{}, ErrJudgeOff
	}
	sent := j.rev
	answers, usage, err := j.Judge.Nouls(ctx, state, qs)
	if j.after != nil {
		j.after()
	}
	if err != nil {
		err = revisionError{err, sent}
	}
	return answers, usage, err
}

func (j *keyedJudge) Ready() bool      { return j.ready }
func (j *keyedJudge) Revision() string { return j.rev }

func TestJudgeRestartsAfterKeyChange(t *testing.T) {
	t.Parallel()
	f, _ := relevantFixture(t)
	server := &judgeServer{statuses: []int{401, 200}}
	h := httptest.NewServer(server)
	defer h.Close()
	judge := &keyedJudge{Judge: codex.Judge{Model: "jev-test", Key: "k", URL: h.URL, HTTP: h.Client()}, ready: true, rev: "a"}
	f.deps.Judge = judge
	f.deps.JudgeSettings = &config.Judge{Provider: "typesafe", Model: "jev-test", URL: h.URL}
	f.e = New(f.deps)
	a := prepareRankedRelevant(t, f)
	// judgeNote also points later direct selections at the prepare run.
	if note := judgeNote(t, f, a); note == nil || !strings.Contains(note.Error, "HTTP 401") {
		t.Fatalf("first selection: %+v", note)
	}
	if err := nextJudgeSelection(f, a); err != nil || server.count() != 1 || !strings.Contains(judgeNote(t, f, a).Error, "judge_unauthorized") {
		t.Fatalf("401 did not stop judging: %v requests=%d note=%+v", err, server.count(), judgeNote(t, f, a))
	}
	if readState(t, f).JudgeUnauthorized == nil {
		t.Fatal("run.state omitted judge 401")
	}
	// A new key resumes judging in the same engine and clears the status.
	judge.rev = "b"
	if err := nextJudgeSelection(f, a); err != nil || server.count() != 2 || a.packet.RelevantFiles == "" {
		t.Fatalf("new key did not resume: %v requests=%d", err, server.count())
	}
	if readState(t, f).JudgeUnauthorized != nil {
		t.Fatal("run.state kept judge 401 after the key changed")
	}
	// Off or keyless: no request, five fallback files, the attempt goes on.
	judge.ready = false
	if err := nextJudgeSelection(f, a); err != nil || server.count() != 2 || len(sectionPaths(a.packet.RelevantFiles)) != 5 {
		t.Fatalf("not-ready judge did not use fallback: %v requests=%d", err, server.count())
	}
}

// A 401 for a key replaced while the request was in flight does not stop the
// new key, a judge switched off mid-call sends nothing and writes no row, and
// a 401 for a key saved between admission and the request stops that key.
func TestJudgeLateUnauthorizedAndMidCallOff(t *testing.T) {
	t.Parallel()
	f, _ := relevantFixture(t)
	server := &judgeServer{statuses: []int{401, 200, 401}}
	h := httptest.NewServer(server)
	defer h.Close()
	judge := &keyedJudge{Judge: codex.Judge{Model: "jev-test", Key: "k", URL: h.URL, HTTP: h.Client()}, ready: true, rev: "a"}
	judge.after = func() { judge.rev, judge.after = "b", nil }
	f.deps.Judge = judge
	f.deps.JudgeSettings = &config.Judge{Provider: "typesafe", Model: "jev-test", URL: h.URL}
	f.e = New(f.deps)
	a := prepareRankedRelevant(t, f)
	if note := judgeNote(t, f, a); note == nil || !strings.Contains(note.Error, "HTTP 401") {
		t.Fatalf("first selection: %+v", note)
	}
	if data, _ := os.ReadFile(filepath.Join(f.dir, ".theora", "data", "run.state")); strings.Contains(string(data), "judge_unauthorized") {
		t.Fatal("a stale key's 401 stopped the new key")
	}
	if err := nextJudgeSelection(f, a); err != nil || server.count() != 2 || a.packet.RelevantFiles == "" {
		t.Fatalf("new key was not judged: %v requests=%d", err, server.count())
	}
	rows, err := f.db.JudgeUsageBy(f.ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	judge.before = func() { judge.ready = false }
	if err := nextJudgeSelection(f, a); err != nil || server.count() != 2 || len(sectionPaths(a.packet.RelevantFiles)) != 5 {
		t.Fatalf("judge off mid-call: %v requests=%d", err, server.count())
	}
	after, err := f.db.JudgeUsageBy(f.ctx, "")
	if err != nil || after["g1"].Requests != rows["g1"].Requests || strings.Contains(f.log.String(), "judge_off") {
		t.Fatalf("off call left a row or WARN: %+v %+v", rows, after)
	}
	checkJudgeKeySavedBeforeRequest(t, f, a, judge, server)
}

func checkJudgeKeySavedBeforeRequest(t *testing.T, f *fixture, a *attemptState, judge *keyedJudge, server *judgeServer) {
	judge.ready, judge.before = true, func() { judge.rev, judge.before = "c", nil }
	if err := nextJudgeSelection(f, a); err != nil || server.count() != 3 || readState(t, f).JudgeUnauthorized == nil {
		t.Fatalf("401 of the key sent was not a stop: %v requests=%d", err, server.count())
	}
	if err := nextJudgeSelection(f, a); err != nil || server.count() != 3 {
		t.Fatalf("stopped key was sent again: %v requests=%d", err, server.count())
	}
}

// TestJudgeStopMovesToCurrentKey: with judging stopped for key a, a 401 for the
// current key b moves the stop to b, so admission keeps refusing b.
func TestJudgeStopMovesToCurrentKey(t *testing.T) {
	t.Parallel()
	f, _ := relevantFixture(t)
	judge := &keyedJudge{ready: true, rev: "a"}
	f.deps.Judge = judge
	f.e = New(f.deps)
	f.e.judgeStop("g1/t1", 0, "a")
	judge.rev = "b"
	f.e.judgeStop("g1/t1", 0, "b")
	if _, err := f.e.judgeAdmit(f.ctx, "g1/t1", 0); !errors.Is(err, errJudgeUnauthorized) || readState(t, f).JudgeUnauthorized == nil {
		t.Fatalf("401 for the current key was dropped: %v", err)
	}
}
