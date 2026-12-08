package taskloop_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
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

func TestGateIsolationAndBaseDefinition(t *testing.T) {
	t.Parallel()
	g, o, p := fixture(t, testdir.New(t))
	put(t, filepath.Join(g.Repo, ".gitignore"), ".env\n*.tmp\n")
	put(t, filepath.Join(g.Repo, ".env"), shellLine("original bytes\r\n", "original bytes\n"))
	setChecks(t, g.Repo, shellLine(`if exist "%GOCACHE%\marker" exit /b 2`, `test ! -e "$GOCACHE/marker" || exit 2`), shellLine(`echo gate>"%GOCACHE%\marker"`, `echo gate>"$GOCACHE/marker"`), shellLine("if exist build.tmp exit /b 3", "test ! -e build.tmp || exit 3"), shellLine("findstr /x /c:\"original bytes\" .env", `grep -qx 'original bytes' .env`), shellLine("if not exist fixed exit /b 4", "test -f fixed || exit 4"), "echo checked>gate-output")
	done := report("done", "ready")
	o.Orchestrator = &script{turns: []codex.Response{
		pieceCycle(),
		reply(tool("fix", map[string]any{"piece": "p1", "findings": []int{1}}), call("wait", "piece", "p1"), propose()),
	}}
	p.turns = []codex.Response{
		reply(tool("shell", map[string]string{"command": shellLine(`echo implementer>"%GOCACHE%\marker"`, `echo implementer>"$GOCACHE/marker"`)}), write(".env", "changed"), write("build.tmp", "artifact"), write(".gitignore", ""), write(gate.Filename, `{"checks":[{"run":"echo model-defined-gate"}]}`), done),
		reply(write("fixed", "yes"), tool("report", map[string]any{"status": "done", "summary": "ready", "dispositions": []map[string]any{{
			"number": 1, "action": "fixed", "reason": "created the required file", "cause": "the generator omitted fixed; checked every output",
		}}})),
		reply(tool("report", map[string]any{"checks": []map[string]any{{"number": 1, "closed": true, "reason": "verified the generator outputs"}}})),
		reply(tool("read", map[string]string{"path": "gate-output"})), reply(reviewPass()),
	}
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Round != 2 {
		t.Fatalf("%+v %v; verdicts %+v", res, err, gateResults(t))
	}
	vs := gateResults(t)
	if len(vs) != 2 || vs[0].Pass || !vs[1].Pass || len(vs[0].Checks) < 5 || vs[0].Checks[4].Exit != 4 {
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
	checkGateRepair(t, p.requests, vs[0].Checks[4].Keys)
	expectOutput(t, p.requests[len(p.requests)-1], "read", "checked")
	if strings.Contains(files, ".env") || strings.Contains(files, "build.tmp") || strings.Contains(files, "gate-output") {
		t.Fatal(files)
	}
}

func checkGateRepair(t *testing.T, requests []codex.Request, keys []string) {
	t.Helper()
	if len(keys) != 1 || len(requests) != 5 || requests[0].RunID != requests[1].RunID || !strings.Contains(messages(requests[1]), keys[0]) {
		t.Fatal("gate failure did not return to the implementer with its key")
	}
	for _, want := range []string{"the generator omitted fixed", "verified the generator outputs"} {
		if !strings.Contains(messages(requests[3]), want) {
			t.Errorf("final review lacks %q", want)
		}
	}
}

func TestGateFailureKeysAndLogs(t *testing.T) {
	t.Parallel()
	g, o, p := fixture(t, testdir.New(t))
	done := report("done", "ready")
	p.turns = []codex.Response{reply(write("work", "one"), done), reply(write("work", "two"), done)}
	failGo := "type work & echo. & echo --- FAIL: TestBoundary/sub (0.01s) & echo FAIL example.org/pkg 0.02s & (for /L %i in (1,1,1200) do @echo output-line-%i)"
	// Put the failing test outside both the sandbox excerpt and handoff tail.
	goCmd := shellLine("(for /L %i in (1,1,1200) do @echo prefix-%i) & "+failGo+" & exit /b 1", `seq -f 'prefix-%g' 1200; cat work; echo; echo '--- FAIL: TestBoundary/sub (0.01s)'; echo 'FAIL example.org/pkg 0.02s'; seq -f 'output-line-%g' 1200; exit 1`)
	other := shellLine("type work & exit /b 3", "cat work; exit 3")
	setChecks(t, g.Repo, goCmd, other)
	res, err := run(t.Context(), g.ID, o)
	if err == nil || res.Reason != "all_blocked" {
		t.Fatalf("%+v %v", res, err)
	}
	vs := gateResults(t)
	if len(vs) != 2 {
		t.Fatalf("verdicts %d", len(vs))
	}
	for _, v := range vs {
		a, b := v.Checks[0], v.Checks[1]
		if !slices.Equal(a.Keys, []string{"go:example.org/pkg/TestBoundary/sub"}) || !slices.Equal(b.Keys, []string{"cmd:" + other}) {
			t.Fatalf("keys %v %v", a.Keys, b.Keys)
		}
		full := get(t, res.Dir, filepath.Base(a.Output))
		if filepath.Dir(a.Output) != res.Dir || !strings.Contains(full, "--- FAIL: TestBoundary/sub") || !strings.Contains(full, "output-line-1200") || strings.Contains(a.Tail, "TestBoundary") || a.Elapsed <= 0 || a.Exit != 1 {
			t.Fatalf("log length %d, exit %d, keys %v", len(full), a.Exit, a.Keys)
		}
	}
	if vs[0].Checks[1].Tail == vs[1].Checks[1].Tail {
		t.Fatal("expected different diagnostic text")
	}
}

func TestGatePrepareFailure(t *testing.T) {
	t.Parallel()
	g, o, p := fixture(t, testdir.New(t))
	o.Orchestrator = &script{turns: []codex.Response{pieceCycle()}}
	put(t, filepath.Join(g.Repo, gate.Filename), `{"prepare":["echo failed-install && git rev-parse --verify missing-ref"],"checks":[{"run":"echo unexpected-check"}]}`)
	git(t, g.Repo, "commit", "-am", "prepare")
	p.turns = []codex.Response{reply(write("result", "candidate"), report("done", "ready"))}
	res, err := run(t.Context(), g.ID, o)
	if err == nil || res.Reason != "all_blocked" {
		t.Fatalf("%+v %v", res, err)
	}
	v := gateResults(t)[0]
	if v.Pass || len(v.Checks) != 1 || v.Checks[0].Stage != "prepare" || !strings.Contains(v.Reason, "prepare") || !strings.Contains(v.Checks[0].Tail, "failed-install") || len(p.requests) != 1 {
		t.Fatal(v)
	}
}

func TestGateStalledCommandShowsCause(t *testing.T) {
	t.Parallel()
	g, o, p := fixture(t, testdir.New(t))
	o.Orchestrator = &script{turns: []codex.Response{pieceCycle()}}
	var progress strings.Builder
	o.Progress = &progress
	put(t, filepath.Join(g.Repo, gate.Filename), `{"prepare":["`+stallLine+`"],"checks":[{"run":"echo unexpected-check"}]}`)
	git(t, g.Repo, "commit", "-am", "prepare")
	p.turns = []codex.Response{reply(write("result", "candidate"), report("done", "ready"))}
	if _, err := run(t.Context(), g.ID, o); err == nil {
		t.Fatal("expected the orchestrator script to run out")
	}
	v := gateResults(t)[0]
	if v.Pass || !strings.Contains(v.Reason, stallLine) || !strings.Contains(v.Reason, "출력·입출력 없이 멈춤") {
		t.Fatal(v.Reason)
	}
	var n int
	if err := taskDB(t).QueryRow("select count(*) from decisions where actor='harness' and choice=? and reason like '%3m0s%'", "명령을 멈춤: "+stallLine).Scan(&n); err != nil || n != 1 {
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
		{"invalid then fixed", []codex.Response{reply(report("done", `{"checks":[]}`))}, false},
		{"repeated JSON error", []codex.Response{reply(report("done", `{"unknown":[]}`)), reply(report("done", `{"unknown":[]}`))}, true},
		{"failed prepare then fixed", []codex.Response{reply(report("done", `{"prepare":["echo missing && git rev-parse --verify missing-ref"],"checks":[{"run":"echo ok"}]}`))}, false},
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
				p.turns = append(p.turns, reply(report("done", `{"prepare":["echo prepared>install"],"checks":[{"run":"git hash-object install"}]}`)),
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
			checkGeneratedCommit(t, g.Repo, parent, res)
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
