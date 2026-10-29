package engine

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

type goPathCall struct {
	dir  string
	argv []string
	root string
}

type goPathGate struct {
	planned  *combinedChecksGate
	queries  []goPathCall
	executed []goPathCall
	mode     string
	cache    string
}

func (g *goPathGate) Run(ctx context.Context, dir string, commands [][]string, opts gate.Options) (gate.Report, error) {
	if len(commands) == 1 && len(commands[0]) == 3 && commands[0][1] == "env" {
		return g.query(ctx, dir, commands[0], opts)
	}
	if opts.GoRoot == nil {
		return gate.Report{}, fmt.Errorf("managed gate lost Go root callback")
	}
	if err := g.execute(ctx, dir, opts.Affected, opts); err != nil {
		return gate.Report{}, err
	}
	commands, opts, report := g.planned.plan(commands, opts)
	for i, argv := range commands {
		cwd := dir
		if i < len(opts.CommandOptions) && opts.CommandOptions[i].Dir != "" {
			cwd = opts.CommandOptions[i].Dir
		}
		if err := g.execute(ctx, cwd, argv, opts); err != nil {
			return report, err
		}
		var option gate.CommandOptions
		if i < len(opts.CommandOptions) {
			option = opts.CommandOptions[i]
		}
		result := gate.CommandResult{Argv: argv, Label: option.Label, ExpectFailure: option.ExpectFailure}
		if option.ExpectFailure {
			result.ExitCode = 1
		}
		packages := append([]string(nil), report.Affected...)
		result.Stdout = []byte(strings.ReplaceAll(string(combinedChecksOutput(packages, "pass")), "example.org/project", g.planned.module))
		report.Commands = append(report.Commands, result)
	}
	return report, nil
}

func (g *goPathGate) execute(ctx context.Context, dir string, argv []string, opts gate.Options) error {
	if len(argv) == 0 {
		return nil
	}
	g.cache = filepath.Join(dir, "query-cache")
	env := append(gate.Environment(opts.Env), "GOCACHE="+g.cache)
	root, err := opts.GoRoot(ctx, dir, argv, env)
	if err != nil {
		return err
	}
	if root == "" {
		return fmt.Errorf("missing Go toolchain root for %v", argv)
	}
	g.executed = append(g.executed, goPathCall{dir: dir, argv: argv, root: root})
	return nil
}

func (g *goPathGate) query(ctx context.Context, dir string, argv []string, opts gate.Options) (gate.Report, error) {
	g.queries = append(g.queries, goPathCall{dir: dir, argv: argv})
	if opts.GoRoot != nil || opts.Plan != nil || opts.Observe != nil || opts.Env["GOCACHE"] != g.cache {
		return gate.Report{}, fmt.Errorf("query did not use isolated callback-free effective environment")
	}
	root := filepath.Join(dir, "toolchain "+filepath.Base(argv[0]))
	result := gate.CommandResult{Argv: argv, Stdout: []byte(root + "\r\n")}
	switch g.mode {
	case "error":
		return gate.Report{}, fmt.Errorf("toolchain unavailable")
	case "cancel":
		return gate.Report{}, context.Canceled
	case "exit":
		result.ExitCode = 2
	case "stdout":
		result.StdoutTruncated = true
	case "stderr":
		result.StderrTruncated = true
	case "missing":
		return gate.Report{Passed: true}, nil
	case "failed_report":
		return gate.Report{Commands: []gate.CommandResult{result}}, nil
	case "skipped":
		result.Skipped = "not run"
	case "blank":
		result.Stdout = []byte("\n")
	}
	return gate.Report{Passed: true, Commands: []gate.CommandResult{result}}, ctx.Err()
}

func TestGateGoPaths(t *testing.T) {
	isolateGoDefaults(t)
	for _, mode := range []string{"candidate", "merged", "pair", "separate", "other_root"} {
		t.Run(mode, func(t *testing.T) { checkGateGoRoot(t, mode) })
	}
	for _, mode := range []string{"error", "cancel", "exit", "stdout", "stderr", "missing", "failed_report", "skipped", "blank"} {
		t.Run(mode, func(t *testing.T) { checkGateGoRootFailure(t, mode) })
	}
	t.Run("rebuild", caseBuildGoRoot)
}

func checkGateGoRoot(t *testing.T, mode string) {
	f, a, planned, other := preparedTaskFixture(t, mode)
	g := &goPathGate{planned: planned}
	f.e.deps.Gate = g
	if mode == "other_root" {
		a.task.Checks[1][0] = filepath.Join(other, "go.exe")
	}
	if err := recordedRepositoryGate(f, a, mode == "merged"); err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"candidate": 2, "merged": 2, "pair": 4, "separate": 3, "other_root": 3}[mode]
	if len(g.executed) != want || len(g.queries) != want {
		t.Fatalf("each final command must select its own toolchain: executed=%v queries=%v", g.executed, g.queries)
	}
	for i, call := range g.executed {
		work := call.dir
		if mode == "other_root" && i == want-1 {
			work = other
		}
		query := g.queries[i]
		if query.dir != work || !reflect.DeepEqual(query.argv, []string{call.argv[0], "env", "GOROOT"}) || call.root != filepath.Join(work, "toolchain "+filepath.Base(call.argv[0])) {
			t.Fatalf("wrong effective toolchain: executed=%+v query=%+v", call, query)
		}
	}
	if mode == "pair" && g.executed[1].root == g.executed[2].root {
		t.Fatal("base toolchain leaked into candidate")
	}
}

func checkGateGoRootFailure(t *testing.T, mode string) {
	f, a, planned, _ := preparedTaskFixture(t, "candidate")
	g := &goPathGate{planned: planned, mode: mode}
	f.e.deps.Gate = g
	err := recordedRepositoryGate(f, a, false)
	if failure(err) != graph.GateFailed || len(g.executed) != 0 || len(g.queries) != 1 {
		t.Fatalf("bad query reached compilation: err=%v executed=%v queries=%v", err, g.executed, g.queries)
	}
}
