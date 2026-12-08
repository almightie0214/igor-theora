package taskloop_test

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 41: changed files receive the checks for the publishable candidate, and a new preparation failure stops later checks.
func TestGateCandidateChecks(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	const prepare = "git grep -q enabled HEAD -- prepare.txt && echo prepared > receipt"
	const docs = "git hash-object receipt && git show HEAD:docs/guide.txt"
	const other = "git show HEAD:other.txt"
	gateBase(f, gate.Definition{Prepare: []string{prepare}, Checks: []gate.Check{
		{Run: docs, Paths: []string{"docs"}},
		{Run: other, Paths: []string{"other.txt"}},
	}}, map[string]string{
		"prepare.txt": "enabled", "docs/guide.txt": "old guide", "other.txt": "unchanged",
	})
	f.coord = turns(gatePropose(false), gateRepair("p1", 1))
	f.impl = turns(
		respond(write("docs/guide.txt", "published guide"), write("prepare.txt", "disabled"), done()),
		respond(write("prepare.txt", "enabled"), gateFixed("restored the preparation setting", "", 1)),
	)
	f.review = turns(gateClosed(true, 1), gatePass())
	coordinator, reviewer := gateRecord(&f.coord), gateRecord(&f.review)
	f.finish()
	v := gateRejected(t, coordinator())
	if !slices.Equal(v.NewFailures, []string{"cmd:" + prepare}) || !strings.Contains(v.Reason, "prepare") {
		t.Fatalf("preparation verdict: %s, new failures %v", v.Reason, v.NewFailures)
	}
	e := gateEvidenceFor(t, reviewer())
	check := gateCheck(t, e.Checks, docs)
	landed := f.git("show", "main:docs/guide.txt")
	if landed != "published guide" || check.Exit != 0 || !strings.Contains(check.Tail, landed) || !slices.Contains(e.Skipped, other) ||
		slices.ContainsFunc(e.Checks, func(c gate.CheckResult) bool { return c.Command == other }) {
		t.Fatalf("candidate checks: %v, skipped %v", e.Checks, e.Skipped)
	}
}

// Behavior 42: the verdict identifies newly failing tests and explains checks excluded because their command failed on the base.
func TestGateNewFailures(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	const command = "go test -count=1 document_test.go"
	const unavailable = "git show HEAD:missing-manifest"
	gateBase(f, gate.Definition{Prepare: []string{}, Checks: []gate.Check{{Run: command}, {Run: unavailable}}}, map[string]string{
		"document.txt": "ready",
		"document_test.go": gateDocumentTest + `
func TestLegacy(t *testing.T) { t.Error("existing failure") }
`,
	})
	f.coord = turns(gatePropose(false), gateRepair("p1", 1))
	f.impl = turns(respond(write("document.txt", "broken"), done()), respond(write("document.txt", "ready"), gateFixed("restored document contents", "", 1)))
	f.review = turns(gateClosed(true, 1), gatePass())
	coordinator := gateRecord(&f.coord)
	f.finish()
	v := gateRejected(t, coordinator())
	if !slices.Equal(v.NewFailures, []string{"go:command-line-arguments/TestDocument"}) ||
		!slices.Contains(v.BaseFailures.Keys, "go:command-line-arguments/TestLegacy") ||
		!slices.Contains(v.UnusableChecks, unavailable) {
		t.Fatalf("new %v, base %v, excluded checks %v", v.NewFailures, v.BaseFailures.Keys, v.UnusableChecks)
	}
	for line := range strings.Lines(f.log.String()) {
		if strings.Contains(line, unavailable) && strings.Contains(line, "판정에서 빼") && strings.Contains(line, "exit") {
			return
		}
	}
	t.Fatalf("missing reason for excluding %s:\n%s", unavailable, f.log.String())
}

func gateBase(f *taskFixture, definition gate.Definition, files map[string]string) {
	f.t.Helper()
	data, err := json.Marshal(definition)
	if err != nil {
		f.t.Fatal(err)
	}
	testdir.Write(f.t, filepath.Join(f.task.Repo, "theora.gate.json"), string(data))
	for name, content := range files {
		testdir.Write(f.t, filepath.Join(f.task.Repo, name), content)
	}
	f.git("add", ".")
	f.git("commit", "-m", "prepare sample project")
}

func gateRecord(role *answer) func() []codex.Request {
	serve := *role
	var mu sync.Mutex
	var received []codex.Request
	*role = func(r *http.Request, q codex.Request) (codex.Response, error) {
		mu.Lock()
		received = append(received, q)
		mu.Unlock()
		return serve(r, q)
	}
	return func() []codex.Request {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(received)
	}
}

func gatePropose(acceptance bool) codex.Response {
	var jobs []codex.Item
	if acceptance {
		jobs = append(jobs, call("spawn", "description", "verify the published document", "acceptance", true), call("wait"))
	}
	return respond(append(jobs, call("spawn", "description", "publish the document"), call("wait"), call("propose_done", "reason", "document ready"))...)
}

func gateRepair(piece string, numbers ...int) codex.Response {
	return respond(call("fix", "piece", piece, "findings", numbers), call("wait"), call("propose_done", "reason", "findings addressed"))
}

func gateFixed(cause, command string, numbers ...int) codex.Item {
	var fixes []session.Disposition
	for _, n := range numbers {
		fixes = append(fixes, session.Disposition{Number: n, Action: "fixed", Cause: cause, Reason: "updated the affected file"})
	}
	args := []any{"status", "done", "summary", cause, "dispositions", fixes}
	if command != "" {
		args = append(args, "command", command)
	}
	return call("report", args...)
}

func gateClosed(closed bool, numbers ...int) codex.Response {
	var checks []session.CauseCheck
	for _, n := range numbers {
		checks = append(checks, session.CauseCheck{Number: n, Closed: closed, Reason: "compared the change with the requirement"})
	}
	return respond(call("report", "checks", checks))
}

func gatePass() codex.Response { return respond(call("report", "findings", []any{})) }

type gateCandidateVerdict struct {
	gate.Comparison
	Pass     *bool
	Reason   string
	Findings []session.Finding
}

func gateRejected(t *testing.T, requests []codex.Request) gateCandidateVerdict {
	t.Helper()
	for _, q := range requests {
		for _, item := range q.Items {
			var v gateCandidateVerdict
			if json.NewDecoder(strings.NewReader(item.Output)).Decode(&v) == nil && v.Pass != nil && !*v.Pass && v.Reason != "" {
				return v
			}
		}
	}
	t.Fatal("coordinator did not receive the rejected candidate verdict")
	return gateCandidateVerdict{}
}

type gateReviewEvidence struct {
	Checks     []gate.CheckResult
	Skipped    []string `json:"skipped_checks"`
	Acceptance struct {
		Command string
		Files   []string
	}
	Times struct {
		Current  gate.CheckTimes `json:"current_check_times"`
		Previous json.RawMessage `json:"previous_pass_check_times"`
	} `json:"check_times"`
}

func gateEvidenceFor(t *testing.T, requests []codex.Request) gateReviewEvidence {
	t.Helper()
	for _, q := range slices.Backward(requests) {
		for _, item := range slices.Backward(q.Items) {
			for line := range strings.Lines(item.Text) {
				var e gateReviewEvidence
				if strings.HasPrefix(line, "{") && json.Unmarshal([]byte(line), &e) == nil && e.Checks != nil {
					return e
				}
			}
		}
	}
	t.Fatal("final reviewer did not receive candidate checks")
	return gateReviewEvidence{}
}

func gateCheck(t *testing.T, checks []gate.CheckResult, command string) gate.CheckResult {
	t.Helper()
	for _, c := range checks {
		if c.Command == command {
			return c
		}
	}
	t.Fatalf("missing check %q among %v", command, checks)
	return gate.CheckResult{}
}
