package engine

import (
	"context"
	"errors"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

const lineSyntaxFile = "core/demo/code.go"

// The same parser and error type used by policy.MeasureBudget, without importing
// policy into its engine consumer. Infrastructure errors remain unmodified.
func measureLineSyntax(f *fixture) {
	measure := f.e.deps.MeasureLines
	f.e.deps.MeasureLines = func(root string) (LineBudget, error) {
		path := filepath.Join(root, filepath.FromSlash(lineSyntaxFile))
		data, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return LineBudget{}, err
		}
		if err == nil {
			if _, err := parser.ParseFile(token.NewFileSet(), path, data, parser.ParseComments); err != nil {
				return LineBudget{}, err
			}
		}
		return measure(root)
	}
}

func assertLineSyntaxRounds(t *testing.T, f *fixture, merged bool) {
	if f.task("t1").Attempt != 1 || f.provider.count("t1/implementer") != 2 {
		t.Fatal("source error consumed an attempt", f.task("t1"), f.runs("t1"))
	}
	failed := 0
	for _, run := range f.runs("t1") {
		if run.Attempt != 1 {
			t.Fatal("attempt changed", run)
		}
		if run.Failure == graph.GateFailed || run.Failure == graph.MergedGateFailed {
			failed++
			if run.Stage == "gate" && (!strings.Contains(run.Result, "code.go") || !strings.Contains(run.Result, `"passed":false`)) {
				t.Fatal("gate lost parser diagnostics", run)
			}
		}
	}
	want := 1
	if merged {
		want = 2 // Nested gate plus its outer merge, with continuation recorded.
		merge, next := mergedFixRecord(t, f)
		if merge.Failure != graph.MergedGateFailed || next.GateRun == 0 {
			t.Fatal("no merged continuation", merge, next)
		}
	}
	if failed != want || runsAt(f.runs("t1"), "implement")[1].Round != 2 {
		t.Fatal("wrong fix round", f.runs("t1"))
	}
}

func TestLineSyntaxCandidateOpensFixRound(t *testing.T) {
	t.Parallel()
	f, g := newLineFixture(t, oneTask())
	measureLineSyntax(f)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit(lineSyntaxFile, "package demo\nfunc (\n"), nil
		}
		requireText(t, itemsText(req.Items), "# Round 2", "# Gate output", "code.go", "expected")
		if f.task("t1").Attempt != 1 {
			t.Fatal("attempt consumed before fix", f.task("t1"))
		}
		return writeSubmit(lineSyntaxFile, "package demo\nconst Fixed = 1\n"), nil
	})
	f.done()
	assertLineSyntaxRounds(t, f, false)
	if g.count() != 1 || f.provider.count("t1/reviewer") != 1 {
		t.Fatal("invalid tree reached commands/review", g.count())
	}
}

func overlappingComments() (string, string, string) {
	gap := strings.Repeat("// gap\n", 6)
	base := "package demo\n// start A\n" + gap + "// start B\n" + gap + "// end A\n" + gap + "// end B\nconst End = 1\n"
	candidate := strings.Replace(strings.Replace(base, "// start A", "/* start A", 1), "// end A", "*/", 1)
	main := strings.Replace(strings.Replace(base, "// start B", "/* start B", 1), "// end B", "*/", 1)
	return base, candidate, main
}

func TestLineSyntaxMergedOpensFixRound(t *testing.T) {
	t.Parallel()
	f, g := setLineFixture(t, newGitFixture(t, oneTask(), nil))
	base, candidate, main := overlappingComments()
	for _, data := range []string{base, candidate, main} {
		if _, err := parser.ParseFile(token.NewFileSet(), lineSyntaxFile, data, parser.ParseComments); err != nil {
			t.Fatal("independent tree must parse", err)
		}
	}
	f.base = f.commit(map[string]string{lineSyntaxFile: base})
	f.moveMain(f.base)
	measureLineSyntax(f)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit(lineSyntaxFile, candidate), nil
		}
		requireText(t, itemsText(req.Items), "# Round 2", "# Merged tree", "# Gate output", "code.go", "expected")
		merge, next := mergedFixRecord(t, f)
		data, err := os.ReadFile(filepath.Join(merge.Worktree, filepath.FromSlash(lineSyntaxFile)))
		if err != nil || f.treeHead(merge.Worktree) != next.Candidate {
			t.Fatal("fix did not adopt merged candidate", err, next)
		}
		if _, err := parser.ParseFile(token.NewFileSet(), lineSyntaxFile, data, parser.ParseComments); err == nil {
			t.Fatal("merged worktree must actually have a syntax error")
		}
		return writeSubmit(lineSyntaxFile, "package demo\nconst Fixed = 1\n"), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			f.moveMain(f.commit(map[string]string{lineSyntaxFile: main}))
		}
		return passReview(), nil
	})
	f.done()
	assertLineSyntaxRounds(t, f, true)
	if g.count() != 2 {
		t.Fatal("invalid merged tree reached gate commands", g.count())
	}
}

func TestLineMeasurementInfrastructureFailure(t *testing.T) {
	t.Parallel()
	f, g := newLineFixture(t, oneTask())
	a := seedLineCandidate(t, f, "t1")
	cause := &os.PathError{Op: "open", Path: lineSyntaxFile, Err: errors.New("measurement storage unavailable")}
	f.e.deps.MeasureLines = func(string) (LineBudget, error) { return LineBudget{}, cause }
	err := f.e.stage(f.ctx, a, "gate", func() error { return f.e.gate(f.ctx, a, a.worktree, a.base, false) })
	if failure(err) != graph.InternalError || !errors.Is(err, cause) || a.gateOutput != "" || g.count() != 0 {
		t.Fatal("infrastructure error disguised as a source defect", err)
	}
}
