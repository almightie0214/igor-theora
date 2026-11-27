package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/codegraph"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
)

// A command failure still returns the report the caller records; a load or selection error does not.
func (e *Engine) runGate(ctx context.Context, a *attemptState, path, commit string, compared []string, candidateGate bool, observe func(gate.Progress)) (report gate.Report, skipped *gateSkipRecord, err error) {
	definition, err := e.loadGate(ctx, commit)
	if err != nil {
		return gate.Report{}, nil, err
	}
	env := make(map[string]string)
	tempDir := e.runTemp(a.runID, "gate")
	if tempDir != "" {
		if err := os.MkdirAll(tempDir, 0700); err != nil {
			return gate.Report{}, nil, fmt.Errorf("create gate run temp: %w", err)
		}
		defer e.removeRunTemp(tempDir)
		for _, key := range []string{"TMP", "TEMP", "TMPDIR"} {
			env[key] = tempDir
		}
	}
	envHash := gateEnvFingerprint(env)
	run := gate.Options{IdleTimeout: e.settings().RunIdleTimeout, Clock: e.deps.Clock, Env: env, TempDir: tempDir, PrepareCacheDir: e.gateCacheDir("prepare")}
	// The candidate graph reads prepared dependencies, so the links exist before selection and until the gate ends.
	prepared, cleanup, prepErr := e.prepareCandidate(ctx, path, definition, run)
	defer func() {
		if cleanupErr := cleanup(); cleanupErr != nil {
			err = errors.Join(err, cleanupErr)
			report.Passed = false
		}
	}()
	var opts gate.Options
	var graph *codegraph.Graph
	commands := definition.CommandArgvs()
	if prepErr != nil {
		commands = nil
	} else if opts, skipped, graph, err = e.gateOptions(ctx, a, path, definition, compared, candidateGate, envHash, run); err != nil {
		return gate.Report{}, nil, err
	}
	opts.IdleTimeout, opts.Clock, opts.Env, opts.TempDir, opts.PrepareCacheDir = run.IdleTimeout, run.Clock, run.Env, run.TempDir, run.PrepareCacheDir
	if prepared != nil {
		opts.Prepared, opts.PreparedResults = true, prepared
	}
	opts.Observe = observe
	report, err = e.deps.Gate.Run(ctx, path, commands, opts)
	if err = errors.Join(err, prepErr); err != nil {
		report.Passed = false
	}
	if candidateGate && a.candidate != a.base {
		afterHash := gateEnvFingerprint(env)
		if afterHash != envHash {
			afterHash = ""
		}
		a.priorGate = candidateGateReport(a, path, definition, report, afterHash, opts.Tests, graph)
		e.keepPriorGate(a)
	}
	return report, skipped, err
}

func (e *Engine) gateCacheDir(name string) string {
	return filepath.Join(e.deps.ProjectPath, ".theora", name)
}

// A non-nil result list means the prepare step ran, successfully or not, and Run only delivers it.
func (e *Engine) prepareCandidate(ctx context.Context, path string, definition config.Gate, run gate.Options) ([]gate.CommandResult, func() error, error) {
	noop := func() error { return nil }
	if len(definition.Prepare) == 0 || len(definition.Tests) == 0 {
		return nil, noop, nil
	}
	results, cleanup, err := e.deps.Gate.Prepare(ctx, path, prepareOptions(definition.Prepare), run)
	if cleanup == nil {
		cleanup = noop
	}
	if results == nil {
		results = []gate.CommandResult{}
	}
	return results, cleanup, err
}

type reusePlan struct {
	commands            []commandReuse
	tests               []testReuse
	needPrior, needBase bool
}

func (p *reusePlan) mark(incremental bool) {
	if incremental {
		p.needPrior = true
	} else {
		p.needBase = true
	}
}

func (e *Engine) gateOptions(ctx context.Context, a *attemptState, root string, definition config.Gate, compared []string, candidateGate bool, envHash string, run gate.Options) (gate.Options, *gateSkipRecord, *codegraph.Graph, error) {
	opts := GateOptions(definition)
	if !definition.UsesChanges() {
		return opts, nil, nil, nil
	}
	base, target := a.base, a.candidate
	if len(compared) == 2 {
		base, target = compared[0], compared[1]
	}
	var prior *priorGate
	if candidateGate && a.candidate != a.base && a.priorGate.matches(root, a.base, definition, envHash) {
		prior = a.priorGate
	}
	plan, err := e.planReuse(ctx, a, root, definition, prior)
	if err != nil {
		return opts, nil, nil, err
	}
	var priorRaw, baseRaw []gitops.FileChange
	if plan.needPrior {
		if priorRaw, err = e.deps.Git.ChangedFileStatus(ctx, prior.candidate, a.candidate); err != nil {
			return opts, nil, nil, err
		}
	}
	if plan.needBase {
		if baseRaw, err = e.deps.Git.ChangedFileStatus(ctx, base, target); err != nil {
			return opts, nil, nil, err
		}
	}
	priorChanges, baseChanges := gateChanges(priorRaw), gateChanges(baseRaw)
	skipCommands := applyCommandReuse(&opts, definition, plan, prior != nil, priorChanges, baseChanges)
	testSkips, graph, err := e.selectGateTests(ctx, a, root, definition, run, &opts, plan.tests, prior, base, priorChanges, baseChanges)
	if err != nil {
		return opts, nil, nil, err
	}
	if !plan.needPrior {
		return opts, nil, graph, nil
	}
	return opts, &gateSkipRecord{GateRun: prior.runID, Diff: prior.candidate + ".." + a.candidate, Commands: append(skipCommands, testSkips...)}, graph, nil
}

// selectGateTests picks every test entry's cases over base..candidate or prior..candidate and returns the
// candidate graph when selection built or reused one.
func (e *Engine) selectGateTests(ctx context.Context, a *attemptState, root string, definition config.Gate, run gate.Options, opts *gate.Options, plans []testReuse, prior *priorGate, base string, priorChanges, baseChanges []gate.FileChange) ([]gateSkipCommand, *codegraph.Graph, error) {
	sel := &caseSelector{root: root, cacheDir: e.gateCacheDir("codegraph"), definition: definition, build: e.graphBuildOptions(),
		prepared: PreparedLinks{CacheDir: run.PrepareCacheDir, Items: definition.Prepare}, env: run.Env}
	baseRange := &selectRange{changes: changePaths(baseChanges), from: func(ctx context.Context) (*codegraph.Graph, error) {
		return e.baseGraph(ctx, a, base, definition, run)
	}}
	priorRange := baseRange
	if prior != nil {
		// A run of every case built no graph; the prior candidate commit is then checked out like a base.
		priorRange = &selectRange{changes: changePaths(priorChanges), from: func(ctx context.Context) (*codegraph.Graph, error) {
			if prior.graph != nil {
				return prior.graph, nil
			}
			return e.baseGraph(ctx, a, prior.candidate, definition, run)
		}}
		if prior.candidate == a.candidate && prior.graph != nil {
			sel.cand = prior.graph
		}
	}
	skips, err := sel.pickTests(ctx, opts, plans, baseRange, priorRange)
	return skips, sel.cand, err
}

func (e *Engine) planReuse(ctx context.Context, a *attemptState, root string, definition config.Gate, prior *priorGate) (reusePlan, error) {
	plan := reusePlan{commands: make([]commandReuse, len(definition.Commands)), tests: make([]testReuse, len(definition.Tests))}
	if prior == nil {
		plan.needBase = true
		return plan, nil
	}
	module, err := e.candidateGateModule(ctx, a.candidate, definition, *prior)
	if err != nil {
		return plan, err
	}
	lookup := candidateLookup{
		module:        module,
		packageExists: func(dir string) bool { return candidateGoPackageExists(root, dir) },
		fileExists:    func(name string) bool { return candidateFileExists(root, name) },
	}
	for i, cmd := range definition.Commands {
		if cmd.UsesInput() {
			plan.commands[i] = planCommandReuse(cmd, *prior, i, lookup)
			plan.mark(plan.commands[i].incremental)
		}
	}
	for k, t := range definition.Tests {
		plan.tests[k] = planTestReuse(prior, k, t)
		plan.mark(plan.tests[k].prior)
	}
	return plan, nil
}

// Without a prior gate every command reads the Run-level base..candidate changes.
func applyCommandReuse(opts *gate.Options, definition config.Gate, plan reusePlan, incremental bool, priorChanges, baseChanges []gate.FileChange) []gateSkipCommand {
	if !incremental {
		opts.Changes = baseChanges
		return nil
	}
	var skipCommands []gateSkipCommand
	for i, cmd := range definition.Commands {
		if !cmd.UsesInput() {
			continue
		}
		if plan.commands[i].incremental {
			opts.CommandOptions[i].Input = &gate.CommandInput{
				Changes:  priorChanges,
				Packages: plan.commands[i].packages,
				Units:    plan.commands[i].units,
			}
			skipCommands = append(skipCommands, gateSkipCommand{Argv: cmd.Argv, Range: "prior..candidate", Units: len(plan.commands[i].packages) + len(plan.commands[i].units)})
		} else {
			opts.CommandOptions[i].Input = &gate.CommandInput{Changes: baseChanges}
			skipCommands = append(skipCommands, gateSkipCommand{Argv: cmd.Argv, Range: "base..candidate"})
		}
	}
	return skipCommands
}

func (e *Engine) candidateGateModule(ctx context.Context, candidate string, definition config.Gate, prior priorGate) (string, error) {
	need := false
	for i, cmd := range definition.Commands {
		if i < len(prior.results) && prior.results[i].failed && cmd.UsesAffected() {
			need = true
			break
		}
	}
	if !need {
		return "", nil
	}
	data, err := e.deps.Git.FileAt(ctx, candidate, "go.mod")
	if errors.Is(err, gitops.ErrFileNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return gateModule(data), nil
}

// GateOptions builds base gate execution options from a parsed gate definition. Test entries start
// without cases; a caller selects them before Run.
func GateOptions(definition config.Gate) gate.Options {
	options := make([]gate.CommandOptions, len(definition.Commands))
	for i, cmd := range definition.Commands {
		var junit *gate.JUnitOptions
		if cmd.JUnit != nil {
			junit = &gate.JUnitOptions{Path: cmd.JUnit.Path, Root: cmd.JUnit.Root}
		}
		options[i] = gate.CommandOptions{Paths: cmd.Paths, JUnit: junit, AfterTests: cmd.AfterTests}
	}
	var tests []gate.TestOption
	for _, t := range definition.Tests {
		tests = append(tests, gate.TestOption{Runner: t.Runner, Dir: t.Dir, Args: t.Args, Include: t.Include, Exclude: t.Exclude})
	}
	return gate.Options{
		Affected:       definition.Affected,
		CommandOptions: options,
		Prepare:        prepareOptions(definition.Prepare),
		Tests:          tests,
	}
}

func prepareOptions(items []config.GatePrepare) []gate.PrepareOption {
	var out []gate.PrepareOption
	for _, item := range items {
		out = append(out, gate.PrepareOption{Argv: item.Argv, Keys: item.Keys, Outputs: item.Outputs})
	}
	return out
}

func gateChanges(changes []gitops.FileChange) []gate.FileChange {
	if len(changes) == 0 {
		return nil
	}
	out := make([]gate.FileChange, len(changes))
	for i, change := range changes {
		out[i] = gate.FileChange{Status: change.Status, Path: change.Path}
	}
	return out
}

func changePaths(changes []gate.FileChange) []string {
	paths := make([]string, len(changes))
	for i, change := range changes {
		paths[i] = change.Path
	}
	return paths
}

// Results map to definition commands by DefinitionIndex, so a Tests stage between the commands that run
// before and after it leaves every definition slot in place; a slot the gate never reached stays unexecuted.
func candidateGateReport(a *attemptState, root string, definition config.Gate, report gate.Report, envHash string, tests []gate.TestOption, graph *codegraph.Graph) *priorGate {
	results := make([]priorGateCommand, len(definition.Commands))
	for i := range results {
		results[i].unexecuted = true
	}
	var records []priorGateTest
	for i, cmd := range report.Commands {
		if cmd.Stage == "test" && len(records) < len(tests) {
			records = append(records, priorTestRecord(cmd, tests[len(records)]))
			continue
		}
		if cmd.Selector || cmd.Stage != "" || cmd.DefinitionIndex < 0 || cmd.DefinitionIndex >= len(results) {
			continue
		}
		failed := cmd.Skipped == "" && (cmd.ExitCode != 0 || (!report.Passed && i == len(report.Commands)-1))
		var items []gate.FailureItem
		if failed {
			items = gate.FailureItems(gate.Report{Commands: []gate.CommandResult{cmd}})
		}
		results[cmd.DefinitionIndex] = priorGateCommand{result: cmd, items: items, failed: failed}
	}
	return &priorGate{
		runID: a.runID, attempt: a.task.Attempt, base: a.base, candidate: a.candidate, root: root,
		definition: definition, envHash: envHash, results: results, tests: records, graph: graph,
	}
}

func priorTestRecord(cmd gate.CommandResult, opt gate.TestOption) priorGateTest {
	record := priorGateTest{all: opt.All}
	for _, c := range opt.Cases {
		record.selected = append(record.selected, c.ID)
	}
	switch {
	case cmd.TestReport != nil:
		record.report = *cmd.TestReport
	case cmd.Skipped != "":
		record.report = gate.TestReport{Completed: true}
	default:
		record.report = gate.TestReport{PreTestError: true}
	}
	return record
}

func gateAffectedRecord(packages []string) any {
	if packages == nil {
		return nil
	}
	if len(packages) > 200 {
		return len(packages)
	}
	return packages
}
