package taskloop_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func gateResults(t *testing.T) []gate.Verdict {
	t.Helper()
	var verdicts []gate.Verdict
	db := taskDB(t)
	rows, err := db.Query("select verdict from rounds where verdict is not null order by number")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var data []byte
		var v gate.Verdict
		if err := rows.Scan(&data); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &v); err != nil {
			t.Fatal(err)
		}
		verdicts = append(verdicts, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return verdicts
}

// The gate runs below an ignored home in an unrelated, host-owned repository.
func gitGateFixture(t *testing.T) (taskloop.Task, options, *script) {
	t.Helper()
	root := testdir.New(t)
	git(t, root, "init", "--template=", "-b", "main")
	put(t, filepath.Join(root, ".gitignore"), "/home/\n")
	git(t, root, "add", ".gitignore")
	git(t, root, "commit", "-m", "outer repository")
	g, o, p := fixtureAt(t, root, filepath.Join(root, "home"))
	put(t, filepath.Join(g.Repo, "go.mod"), "module example.org/check\n\ngo 1.26\n")
	put(t, filepath.Join(g.Repo, "main.go"), "package main\nfunc main() {}\n")
	git(t, g.Repo, "add", "go.mod", "main.go")
	return g, o, p
}

func vcsBuild() string {
	return "go build -o check.exe . && go version -m check.exe | " + shellLine(`findstr /l vcs.revision=`, `grep -F vcs.revision=`)
}

func TestGateIsolationAndBaseDefinition(t *testing.T) {
	t.Parallel()
	g, o, p := gitGateFixture(t)
	put(t, filepath.Join(g.Repo, ".gitignore"), ".env\n*.tmp\n")
	put(t, filepath.Join(g.Repo, ".env"), shellLine("original bytes\r\n", "original bytes\n"))
	setChecks(t, g.Repo,
		shellLine(`if exist "%GOCACHE%\marker" exit /b 2`, `test ! -e "$GOCACHE/marker" || exit 2`),
		shellLine(`echo gate>"%GOCACHE%\marker"`, `echo gate>"$GOCACHE/marker"`),
		shellLine("if exist build.tmp exit /b 3", "test ! -e build.tmp || exit 3"),
		shellLine("findstr /x /c:\"original bytes\" .env", `grep -qx 'original bytes' .env`),
		vcsBuild(), "git diff-index --quiet HEAD -- && git ls-files --error-unmatch main.go && git ls-files",
		"echo checked>gate-output", missingCommand)
	done := report("done", "ready")
	o.Orchestrator = &script{turns: []codex.Response{
		pieceCycle(),
		reply(tool("fix", map[string]any{"piece": "p1", "findings": []int{1}}), call("wait", "piece", "p1"), propose()),
	}}
	p.turns = []codex.Response{
		reply(tool("shell", map[string]string{"command": shellLine(`echo implementer>"%GOCACHE%\marker"`, `echo implementer>"$GOCACHE/marker"`)}), write("main.go", "package main\nfunc main() { broken() }\n"), write("candidate.txt", "created"), write(".env", "changed"), write("build.tmp", "artifact"), write(".gitignore", ""), write(gate.Filename, `{"checks":[{"run":"echo model-defined-gate"}]}`), done),
		reply(write("main.go", "package main\nfunc main() {}\n"), tool("report", map[string]any{"status": "done", "summary": "ready", "dispositions": []map[string]any{{
			"number": 1, "action": "fixed", "reason": "fixed the build", "cause": "the generator emitted an undefined call; checked every output",
		}}})),
		reply(tool("report", map[string]any{"checks": []map[string]any{{"number": 1, "closed": true, "reason": "verified the generator outputs"}}})),
		reply(tool("read", map[string]string{"path": "gate-output"})), reply(reviewPass()),
	}
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Round != 2 {
		t.Fatalf("%+v %v; verdicts %+v", res, err, gateResults(t))
	}
	vs := gateResults(t)
	if len(vs) != 2 || vs[0].Pass || !vs[1].Pass || len(vs[0].Checks) < 6 {
		t.Fatalf("verdicts %+v", vs)
	}
	for _, c := range vs[0].Checks[:4] {
		if c.Exit != 0 {
			t.Fatal(c)
		}
	}
	if !slices.ContainsFunc(vs[1].Flags, func(f gate.Flag) bool { return f.Kind == "gate" && f.Path == gate.Filename }) {
		t.Fatal(vs[1].Flags)
	}
	files := git(t, g.Repo, "ls-tree", "--name-only", res.Commit)
	checkGateRepair(t, p.requests, vs[0])
	expectOutput(t, p.requests[len(p.requests)-1], "read", "checked")
	if strings.Contains(files, ".env") || strings.Contains(files, "build.tmp") || strings.Contains(files, "gate-output") {
		t.Fatal(files)
	}
}

func checkGateRepair(t *testing.T, requests []codex.Request, v gate.Verdict) {
	t.Helper()
	if c := v.Checks[5]; c.Exit != 0 || !slices.Contains(strings.Fields(c.Tail), "candidate.txt") || slices.Contains(strings.Fields(c.Tail), ".env") {
		t.Fatalf("candidate tracked files: %+v", c)
	}
	build := v.Checks[4]
	if !strings.Contains(build.Tail, "undefined: broken") {
		t.Fatal(build)
	}
	keys := build.NewFailures
	if len(keys) != 1 || len(requests) != 5 || requests[0].RunID != requests[1].RunID {
		t.Fatal("gate failure did not return to the implementer")
	}
	key, _ := json.Marshal(keys[0])
	if !strings.Contains(messages(requests[1]), string(key)) {
		t.Fatalf("repair request missing failure key %s", key)
	}
	var evidence struct {
		BaseChecks []gate.CheckResult         `json:"base_checks"`
		Previous   []session.Finding          `json:"previous_findings"`
		Reports    map[string]json.RawMessage `json:"piece_reports"`
	}
	readGateEvidence(t, requests[3], &evidence)
	if len(evidence.BaseChecks) != 1 || evidence.BaseChecks[0].Command != missingCommand || len(evidence.Previous) != 1 || evidence.Previous[0].FailureKey != keys[0] {
		t.Fatalf("final review lacks base or prior finding evidence: %+v", evidence)
	}
	for _, want := range []string{"the generator emitted an undefined call", "verified the generator outputs"} {
		if !strings.Contains(string(evidence.Reports["p1"]), want) {
			t.Errorf("piece report missing %q", want)
		}
	}
}

const (
	oldFailure     = "go:example.org/pkg/TestOld"
	newFailure     = "go:example.org/pkg/TestNew"
	suiteCommand   = "go test -count=1 -v ."
	pinnedCommand  = `go test -count=1 -short -run "^(TestOld|TestNew|TestPinnedOutcome)$" .`
	missingCommand = "git hash-object missing-script"
)

var baselineCommand = shellLine("call ./outcome.cmd", "sh ./outcome.cmd")

type baselineCase struct {
	name, acceptance   string
	changes            []codex.Item
	newFailures, fixed []string
	excluded           []gate.CheckExclusion
}

func TestGateFailureKeysAndLogs(t *testing.T) {
	t.Parallel()
	suite := gate.CheckExclusion{Stage: "checks", Index: 0, Command: suiteCommand, Keys: []string{oldFailure}}
	pinned := gate.CheckExclusion{Stage: "acceptance", Index: 0, Command: pinnedCommand, Keys: []string{oldFailure}}
	missing := gate.CheckExclusion{Stage: "checks", Index: 1, Command: baselineCommand, Keys: []string{"cmd:" + baselineCommand}}
	for _, tc := range []baselineCase{
		{name: "baseline only", acceptance: pinnedCommand, excluded: []gate.CheckExclusion{suite, missing, pinned}},
		{name: "candidate breaks another test", acceptance: pinnedCommand, changes: []codex.Item{write("broken", "yes"), write("repaired", "yes")}, newFailures: []string{newFailure}, excluded: []gate.CheckExclusion{missing, pinned}},
		{name: "pinned command fails", acceptance: baselineCommand, changes: []codex.Item{write("repaired", "yes")}, newFailures: []string{"cmd:" + baselineCommand}, fixed: []string{oldFailure}, excluded: []gate.CheckExclusion{missing}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, o, _ := fixture(t, testdir.New(t))
			g.Criteria[0] = gate.Criterion{Text: "work contains candidate", Verify: "auto"}
			addTask(t, &g, o)
			signal := filepath.Join(filepath.Dir(g.Repo), "piece-started")
			o.Implementer = tc.implementer(signal)
			coord := &script{turns: []codex.Response{reply(accept("pin outcome check"), call("wait")), pieceCycle()}}
			o.Orchestrator = coord
			review := &script{turns: []codex.Response{reply(reviewPass()), reply(reviewPass())}}
			o.Reviewer = review
			// The command is unavailable on the baseline and the candidate.
			// With only the new test on base it runs that test and fails on its assertion.
			code := shellLine(
				"@if not exist work if exist pinned_test.go goto check\r\n@"+missingCommand+"\r\n@exit /b %errorlevel%\r\n:check\r\n@go test -count=1 -run ^TestPinnedOutcome$ .\r\n",
				"if test ! -f work && test -f pinned_test.go; then exec go test -count=1 -run '^TestPinnedOutcome$' .; fi\nexec "+missingCommand+"\n")
			put(t, filepath.Join(g.Repo, "outcome.cmd"), code)
			put(t, filepath.Join(g.Repo, "suite_test.go"), get(t, "testdata", "baseline_test.go"))
			put(t, filepath.Join(g.Repo, "go.mod"), "module example.org/pkg\n\ngo 1.26\n")
			put(t, filepath.Join(g.Repo, "signal-path"), signal)
			git(t, g.Repo, "add", "suite_test.go", "go.mod", "signal-path", "outcome.cmd")
			setChecks(t, g.Repo, suiteCommand, baselineCommand)
			res, err := run(t.Context(), g.ID, o)
			fail := len(tc.newFailures) > 0
			if (!fail && res.Round != 1) || fail != (err != nil) || fail != (res.Commit == "") {
				t.Fatalf("result %+v: %v", res, err)
			}
			v := gateResults(t)[0]
			if v.Pass == fail || len(v.BaseChecks) != 2 || v.Checks[len(v.Checks)-1].Command != tc.acceptance {
				t.Fatal(v)
			}
			tc.checkComparison(t, v.Comparison)
			checkCandidateLog(t, v.Checks[0], res.Dir, len(tc.changes) == 0)
			checkBaselineNotice(t, o, g.ID, fail)
			if got := messages(review.requests[0]); !strings.Contains(got, "go:example.org/pkg/TestPinnedOutcome") {
				t.Fatal("missing preflight test failure", got)
			}
			if fail {
				tc.checkCoordinator(t, output(coord.requests[len(coord.requests)-1], "propose_done"))
				if len(review.requests) != 1 {
					t.Fatal("final review ran with new failures")
				}
			} else {
				tc.checkReview(t, review.requests[1:])
			}
		})
	}
}

func (tc baselineCase) checkComparison(t *testing.T, c gate.Comparison) {
	t.Helper()
	if !slices.Equal(c.NewFailures, tc.newFailures) || !slices.Equal(c.Fixed, tc.fixed) || !slices.Equal(c.UnusableChecks, []string{baselineCommand}) {
		t.Fatalf("candidate failures, fixes or unusable checks: %+v", c)
	}
	if !slices.Equal(c.BaseFailures.Keys, []string{"cmd:" + baselineCommand, oldFailure}) || !reflect.DeepEqual(c.BaseFailures.ExcludedFrom, tc.excluded) {
		t.Fatalf("base failures %+v, want exclusions %+v", c.BaseFailures, tc.excluded)
	}
}

func (tc baselineCase) checkCoordinator(t *testing.T, proposal string) {
	t.Helper()
	var wire struct {
		gate.Comparison
		BaseChecks json.RawMessage    `json:"base_checks"`
		Failed     []gate.CheckResult `json:"failed_checks"`
		Findings   []session.Finding  `json:"findings"`
	}
	if err := json.Unmarshal([]byte(proposal), &wire); err != nil {
		t.Fatal(err)
	}
	tc.checkComparison(t, wire.Comparison)
	if len(wire.Findings) != len(tc.newFailures) {
		t.Fatalf("unexpected findings: %+v", wire.Findings)
	}
	for i, f := range wire.Findings {
		if f.Number != i+1 || f.FailureKey != tc.newFailures[i] {
			t.Fatalf("incorrect repair finding: %+v", f)
		}
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(proposal), &fields); err != nil {
		t.Fatal(err)
	}
	if wire.BaseChecks != nil || strings.Contains(string(fields["base_failures"]), `"tail"`) {
		t.Fatal("baseline evidence repeated in coordinator verdict", proposal)
	}
	if tc.acceptance == baselineCommand && (len(wire.Failed) != 1 || wire.Failed[0].Stage != "acceptance" || !strings.Contains(wire.Failed[0].Tail, "fatal:")) {
		t.Fatal("missing candidate acceptance failure evidence", proposal)
	}
}

func (tc baselineCase) checkReview(t *testing.T, requests []codex.Request) {
	t.Helper()
	if len(requests) != 1 {
		t.Fatalf("expected one final review, got %d", len(requests))
	}
	var v gate.Verdict
	readGateEvidence(t, requests[0], &v)
	tc.checkComparison(t, v.Comparison)
	if len(v.BaseChecks) != 2 || !strings.Contains(v.BaseChecks[1].Tail, "fatal:") {
		t.Fatal("missing baseline tails")
	}
}

func readGateEvidence(t *testing.T, req codex.Request, dst any) {
	t.Helper()
	for _, item := range slices.Backward(req.Items) {
		_, data, ok := strings.Cut(item.Text, "# Task and gate evidence\n")
		if !ok {
			continue
		}
		data, _, _ = strings.Cut(data, "\n\n# Base to candidate diff")
		if err := json.Unmarshal([]byte(data), dst); err != nil {
			t.Fatalf("review evidence: %v", err)
		}
		return
	}
	t.Fatal("gate evidence missing")
}

func (tc baselineCase) implementer(signal string) model {
	return func(_ context.Context, req codex.Request) (codex.Response, error) {
		if err := os.WriteFile(signal, nil, 0600); err != nil {
			return codex.Response{}, err
		}
		if strings.Contains(toolSpec(req, "report"), "command") {
			const test = `package example
import ("os";"testing")
func TestPinnedOutcome(t *testing.T) {
	data,err:=os.ReadFile("work")
	if err!=nil || string(data)!="candidate" {t.Fatal("missing outcome")}
}
`
			return reply(write("pinned_test.go", test), call("report", "status", "done", "summary", "pinned", "command", tc.acceptance)), nil
		}
		return reply(slices.Concat(tc.changes, []codex.Item{write("work", "candidate"), report("done", "ready")})...), nil
	}
}

func checkCandidateLog(t *testing.T, c gate.CheckResult, dir string, wantOld bool) {
	t.Helper()
	full := get(t, dir, filepath.Base(c.Output))
	if strings.Contains(full, "--- FAIL: TestOld") != wantOld || !strings.Contains(full, "output-line-1200") || strings.Contains(c.Tail, "TestOld") || c.Elapsed <= 0 {
		t.Fatal("candidate evidence", c)
	}
}

func checkBaselineNotice(t *testing.T, o options, id string, regression bool) {
	t.Helper()
	notices, err := o.Store.Inbox("", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := "landing"
	if regression {
		want = "stop"
	}
	reasons := map[string]string{}
	for _, raw := range notices {
		var d struct{ Kind, Reason, Task string }
		if err := json.Unmarshal(raw, &d); err != nil {
			t.Fatal(err)
		}
		if d.Task == id {
			reasons[d.Kind] += d.Reason + "\n"
		}
	}
	reasons["decision"] = baselineDecisions(t, o, id, 2)
	if reasons["intervention"] != "" {
		t.Fatal(reasons["intervention"])
	}
	for _, kind := range []string{"decision", want} {
		for _, evidence := range []string{"원래 코드에서 실패한 검사", "go:example.org/pkg/TestOld", "fatal:"} {
			if !strings.Contains(reasons[kind], evidence) {
				t.Fatalf("%s missing %q", kind, evidence)
			}
		}
	}
}

func baselineDecisions(t *testing.T, o options, id string, failures int) string {
	t.Helper()
	detail, err := o.Store.ConsoleDetail(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	var baseline struct {
		Complete bool
		Failures []gate.CheckResult
	}
	if err = json.Unmarshal(detail.Baseline, &baseline); err != nil || !baseline.Complete || len(baseline.Failures) != failures {
		t.Fatalf("console baseline %+v: %v", baseline, err)
	}
	var decisionText string
	for _, record := range detail.Decisions {
		var d struct{ Kind, Reason string }
		if err := json.Unmarshal(record, &d); err != nil {
			t.Fatal(err)
		}
		if d.Kind == "decision" {
			decisionText += d.Reason + "\n"
		}
	}
	return decisionText
}

func TestGatePrepareFailure(t *testing.T) {
	t.Parallel()
	g, o, p := fixture(t, testdir.New(t))
	o.Orchestrator = &script{turns: []codex.Response{pieceCycle()}}
	put(t, filepath.Join(g.Repo, gate.Filename), `{"prepare":["echo checking-install && git hash-object base"],"checks":[{"run":"echo unexpected-check"}]}`)
	git(t, g.Repo, "commit", "-am", "prepare")
	p.turns = []codex.Response{reply(tool("shell", map[string]string{"command": shellLine("del base", "rm base")}), report("done", "ready"))}
	res, err := run(t.Context(), g.ID, o)
	if err == nil || res.Reason != "all_blocked" {
		t.Fatalf("%+v %v", res, err)
	}
	v := gateResults(t)[0]
	if v.Pass || len(v.Checks) != 1 || v.Checks[0].Stage != "prepare" || !strings.Contains(v.Reason, "prepare") || !strings.Contains(v.Checks[0].Tail, "checking-install") || len(p.requests) != 1 {
		t.Fatal(v)
	}
}

func TestGateStalledCommandShowsCause(t *testing.T) {
	t.Parallel()
	g, o, p := fixture(t, testdir.New(t))
	o.Orchestrator = &script{turns: []codex.Response{pieceCycle()}}
	o.Reviewer = &script{turns: []codex.Response{reply(findings(finding(1, 0)))}}
	var progress strings.Builder
	o.Progress = &progress
	put(t, filepath.Join(g.Repo, gate.Filename), `{"prepare":["`+stallLine+`"],"checks":[{"run":"echo unexpected-check"}]}`)
	git(t, g.Repo, "commit", "-am", "prepare")
	p.turns = []codex.Response{reply(write("result", "candidate"), report("done", "ready"))}
	if _, err := run(t.Context(), g.ID, o); err == nil {
		t.Fatal("expected the orchestrator script to run out")
	}
	v := gateResults(t)[0]
	if !slices.Equal(v.UnusableChecks, []string{stallLine}) || len(v.BaseChecks) != 1 || v.BaseChecks[0].Stopped != "stalled" || len(v.Checks) != 2 {
		t.Fatal(v.Reason)
	}
	var n int
	if err := taskDB(t).QueryRow("select count(*) from decisions where actor='harness' and choice=? and reason like '%3m0s%'", "명령을 멈춤: "+stallLine).Scan(&n); err != nil || n != 2 {
		t.Fatalf("decisions %d %v", n, err)
	}
	if !strings.Contains(progress.String(), "명령을 멈춤: "+stallLine) {
		t.Fatal(progress.String())
	}
}

func TestGeneratedGateDefinition(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		bad  []codex.Response
		stop bool
	}{
		{"generated once", nil, false},
		{"generated with missing script", nil, false},
		{"failed prepare then fixed", []codex.Response{reply(report("done", `{"prepare":["echo leftover>dirty","git hash-object missing-prepare-file"],"checks":[{"run":"echo ok"}]}`))}, false},
		{"invalid then fixed", []codex.Response{reply(report("done", `{"checks":[]}`))}, false},
		{"repeated JSON error", []codex.Response{reply(report("done", `{"unknown":[]}`)), reply(report("done", `{"unknown":[]}`))}, true},
		{"missing report then fixed", []codex.Response{reply(), reply(), reply()}, false},
		{"paths outside or missing then fixed", []codex.Response{reply(report("done", `{"checks":[{"run":"echo ok","paths":["../outside"]}]}`)), reply(report("done", `{"checks":[{"run":"echo ok","paths":["base","no-such-dir"]}]}`))}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, o, p := fixture(t, testdir.New(t))
			git(t, g.Repo, "rm", gate.Filename)
			git(t, g.Repo, "commit", "-m", "no gate")
			parent := git(t, g.Repo, "rev-parse", "HEAD")
			p.turns = slices.Clone(tc.bad)
			if !tc.stop {
				definition := `{"prepare":["echo prepared>install"],"checks":[{"run":"git hash-object install"}]}`
				if tc.name == "generated with missing script" {
					definition = `{"prepare":["echo prepared>install"],"checks":[{"run":"git hash-object missing-script"}]}`
				}
				if tc.name == "failed prepare then fixed" {
					clean := shellLine("if exist dirty (exit /b 1) else (echo prepared>install)", "test ! -e dirty && echo prepared>install")
					definition = `{"prepare":["` + clean + `"],"checks":[{"run":"git hash-object install"}]}`
				}
				p.turns = append(p.turns, reply(report("done", definition)),
					reply(tool("shell", map[string]string{"command": "git ls-files --error-unmatch theora.gate.json && echo yes>result"}), report("done", "ready")), reply(reviewPass()))
			}
			res, err := run(t.Context(), g.ID, o)
			if tc.stop {
				checkGenerationStopped(t, res, err, p.requests)
				return
			}
			if err != nil || res.Reason != "passed" || len(p.requests) != len(tc.bad)+3 {
				t.Fatalf("%+v %v (%d requests)", res, err, len(p.requests))
			}
			checkReviewerTools(t, p.requests[0])
			generated, final := p.requests[len(tc.bad)], p.requests[len(p.requests)-1]
			if generated.RunID == final.RunID || strings.Contains(toolSpec(final, "report"), "summary") {
				t.Fatal("final review reused the gate definition session or its report tool")
			}
			checkGeneratedCommit(t, g.Repo, parent, res)
			if tc.name == "failed prepare then fixed" && !strings.Contains(messages(p.requests[1]), "fatal:") {
				t.Fatal("prepare output missing from rewrite handoff")
			}
			if tc.name == "generated with missing script" && !slices.Equal(gateResults(t)[0].UnusableChecks, []string{"git hash-object missing-script"}) {
				t.Fatal("missing check was not recorded as unusable")
			}
			checkGenerationRestarted(t, p.requests, len(tc.bad))

		})
	}
}

// checkGenerationStopped finds a repeated JSON error ending the Task before
// any round.
func checkGenerationStopped(t *testing.T, res taskloop.Result, err error, requests []codex.Request) {
	t.Helper()
	if err == nil || res.Reason != "error" || !strings.Contains(res.Detail, "unknown gate field") || res.Round != 0 || res.Commit != "" || len(requests) != 2 {
		t.Fatalf("%+v %v", res, err)
	}
}

// checkGenerationRestarted finds each refused definition followed by a new
// session that starts from a handoff.
func checkGenerationRestarted(t *testing.T, requests []codex.Request, bad int) {
	t.Helper()
	if bad > 0 {
		req := requests[bad]
		if req.RunID == requests[0].RunID || !strings.Contains(messages(req), "# Handoff") {
			t.Fatal("generation did not restart with handoff")
		}
		if bad == 2 && !strings.Contains(messages(requests[1]), "../outside") {
			t.Fatal("refused path missing from handoff", messages(requests[1]))
		}
	}
}

func checkGeneratedCommit(t *testing.T, repo, parent string, res taskloop.Result) {
	t.Helper()
	if git(t, repo, "rev-parse", res.Commit+"^^") != parent || git(t, repo, "log", "-1", "--format=%s", res.Commit+"^") != "Theora: gate 정의 생성" || git(t, repo, "diff", "--name-only", parent, res.Commit+"^") != gate.Filename {
		t.Fatal("wrong generated ancestor")
	}
	var n int
	if err := taskDB(t).QueryRow("select count(*) from decisions where actor='harness' and situation='base에 gate 정의가 없음' and choice <> '' and reason <> ''").Scan(&n); err != nil || n != 1 {
		t.Fatal("gate definition decision", n, err)
	}
	v := gateResults(t)[0]
	if !v.Pass || len(v.Checks) != 2 {
		t.Fatal(v)
	}
	if git(t, repo, "show", res.Commit+":result") != "yes" {
		t.Fatal("implementer did not see tracked definition")
	}
}

func TestGateClassification(t *testing.T) {
	t.Parallel()
	g, o, p := fixture(t, testdir.New(t))
	prepareClassificationBase(t, g.Repo)
	token := "AKIA" + strings.Repeat("X", 16)
	p.turns = []codex.Response{reply(write("go.mod", "module example\n"), write("package.json", "{}"), write(".github/workflows/ci.yml", "ci"), write("install.ps1", "echo build"), write("tools/check.go", "file"), write("tools-alt/check.go", "file"), write("test/added", "test"), write("testdata/input", "data"), write("tests/short", "first\n"), write("new_test.go", "test"), write("config.txt", token), write("README", "harmless"), tool("shell", map[string]string{"command": shellLine(`del old.spec.ts && move moved\keep renamed`, "rm old.spec.ts && mv moved/keep renamed")}), report("done", "ready")), reply(reviewPass())}
	_, err := run(t.Context(), g.ID, o)
	if err != nil {
		t.Fatal(err)
	}
	v := gateResults(t)[0]
	unchecked := checkClassifiedFlags(t, v, token)
	checkSelectedChecks(t, v, unchecked)
	var baselineRuns int
	if err := taskDB(t).QueryRow("select count(*) from events where kind='check' and summary like 'base 검사 · checks: echo web (%'").Scan(&baselineRuns); err != nil || baselineRuns != 1 {
		t.Fatalf("path-filtered check ran %d times on base: %v", baselineRuns, err)
	}

	if prompt := messages(p.requests[1]); !strings.Contains(prompt, `"Flags":[`) || !strings.Contains(prompt, `"check_times":{`) || !strings.Contains(prompt, "test_reduction") || !strings.Contains(prompt, `"skipped_checks":["echo web"]`) || !strings.Contains(prompt, "unchecked") {
		t.Fatal("missing review evidence")
	}
}

// prepareClassificationBase commits the folders and files the changes touch
// and a gate whose checks name paths.
func prepareClassificationBase(t *testing.T, repo string) {
	t.Helper()
	for _, name := range []string{"tools", "tools-alt", "test", "testdata", "tests", ".github/workflows", "web", "moved"} {
		if err := os.MkdirAll(filepath.Join(repo, name), 0700); err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(repo, name, "keep"), "base")
	}
	put(t, filepath.Join(repo, "tests", "short"), "first\nsecond\n")
	put(t, filepath.Join(repo, "old.spec.ts"), "removed\n")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-m", "classification base")
	// paths match whole segments, ignore case and count both names of a rename.
	put(t, filepath.Join(repo, gate.Filename), `{"prepare":[],"checks":[{"run":"echo ./tools ./... || go test ./...","paths":["TOOLS","tests/","Old.Spec.ts"]},{"run":"echo web","paths":["web\\"]},{"run":"echo moved","paths":["moved/keep"]}]}`)
	git(t, repo, "commit", "-am", "gate fixture")
}

// checkClassifiedFlags finds each change flagged by kind without the
// credential, and returns the unchecked paths.
func checkClassifiedFlags(t *testing.T, v gate.Verdict, token string) []string {
	t.Helper()
	var got, unchecked []string
	for _, f := range v.Flags {
		if f.Kind == "unchecked" {
			unchecked = append(unchecked, f.Path)
			continue
		}
		got = append(got, f.Kind+"/"+f.Path)
		if strings.Contains(f.Detail, token) {
			t.Fatal("credential leaked in flag")
		}
	}
	want := []string{"dependency/go.mod", "dependency/package.json", "gate/package.json", "build/.github/workflows/ci.yml", "build/install.ps1", "gate/tools/check.go", "gate/testdata/input", "gate/moved/keep", "test_reduction/tests/short", "test_reduction/old.spec.ts", "secret/config.txt"}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("flags %q, want %q", got, want)
	}
	return unchecked
}

// checkSelectedChecks finds only the checks whose paths changed run, and the
// changed paths no check names left unchecked.
func checkSelectedChecks(t *testing.T, v gate.Verdict, unchecked []string) {
	t.Helper()
	var ran []string
	for _, c := range v.Checks {
		ran = append(ran, c.Command)
	}
	if !slices.Equal(ran, []string{"echo ./tools ./... || go test ./...", "echo moved"}) || !slices.Equal(v.Skipped, []string{"echo web"}) ||
		!slices.Contains(unchecked, "tools-alt/check.go") || slices.ContainsFunc(unchecked, func(p string) bool { return p == "tools/check.go" || p == "tests/short" || p == "renamed" }) {
		t.Fatalf("ran %q, skipped %q, unchecked %q", ran, v.Skipped, unchecked)
	}
}
