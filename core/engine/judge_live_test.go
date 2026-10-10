package engine

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

// keyedJudge reports readiness and key revision like cmd/theora's live judge.
type keyedJudge struct {
	codex.Judge
	ready bool
	rev   string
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
	a := prepareRelevant(t, f)
	// judgeNote also points later direct selections at the prepare run.
	if note := judgeNote(t, f, a); note == nil || !strings.Contains(note.Error, "HTTP 401") {
		t.Fatalf("first selection: %+v", note)
	}
	if err := f.e.selectRelevant(f.ctx, a); err != nil || server.count() != 1 || !strings.Contains(judgeNote(t, f, a).Error, "judge_unauthorized") {
		t.Fatalf("401 did not stop judging: %v requests=%d note=%+v", err, server.count(), judgeNote(t, f, a))
	}
	if readState(t, f).JudgeUnauthorized == nil {
		t.Fatal("run.state omitted judge 401")
	}
	// A new key resumes judging in the same engine and clears the status.
	judge.rev = "b"
	if err := f.e.selectRelevant(f.ctx, a); err != nil || server.count() != 2 || a.packet.RelevantFiles == "" {
		t.Fatalf("new key did not resume: %v requests=%d", err, server.count())
	}
	if readState(t, f).JudgeUnauthorized != nil {
		t.Fatal("run.state kept judge 401 after the key changed")
	}
	// Off or keyless: no request, no section, the attempt goes on.
	judge.ready = false
	if err := f.e.selectRelevant(f.ctx, a); err != nil || server.count() != 2 || a.packet.RelevantFiles != "" {
		t.Fatalf("not-ready judge was called: %v requests=%d", err, server.count())
	}
}
