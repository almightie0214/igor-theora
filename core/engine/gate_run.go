package engine

import (
	"context"
	"errors"
	"fmt"
	"os"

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
	var opts gate.Options
	opts, skipped, err = e.gateOptions(ctx, a, path, definition, compared, candidateGate, envHash)
	if err != nil {
		return gate.Report{}, nil, err
	}
	opts.IdleTimeout = e.settings().RunIdleTimeout
	opts.Clock = e.deps.Clock
	opts.Observe = observe
	opts.Env = env
	opts.TempDir = tempDir
	report, err = e.deps.Gate.Run(ctx, path, definition.CommandArgvs(), opts)
	if err != nil {
		report.Passed = false
	}
	if candidateGate && a.candidate != a.base {
		afterHash := gateEnvFingerprint(env)
		if afterHash != envHash {
			afterHash = ""
		}
		a.priorGate = candidateGateReport(a, path, definition, report, afterHash)
	}
	return report, skipped, err
}

func (e *Engine) gateOptions(ctx context.Context, a *attemptState, root string, definition config.Gate, compared []string, candidateGate bool, envHash string) (gate.Options, *gateSkipRecord, error) {
	opts := GateOptions(definition)
	if !definition.UsesChanges() {
		return opts, nil, nil
	}
	base, target := a.base, a.candidate
	if len(compared) == 2 {
		base, target = compared[0], compared[1]
	}
	if candidateGate && a.candidate != a.base && a.priorGate.matches(root, a.base, definition, envHash) {
		return e.incrementalGateOptions(ctx, a, root, definition, base, target, opts)
	}
	changes, err := e.deps.Git.ChangedFileStatus(ctx, base, target)
	if err != nil {
		return opts, nil, err
	}
	opts.Changes = gateChanges(changes)
	return opts, nil, nil
}

func (e *Engine) incrementalGateOptions(ctx context.Context, a *attemptState, root string, definition config.Gate, base, target string, opts gate.Options) (gate.Options, *gateSkipRecord, error) {
	module, err := e.candidateGateModule(ctx, a.candidate, definition, *a.priorGate)
	if err != nil {
		return opts, nil, err
	}
	lookup := candidateLookup{
		module:        module,
		packageExists: func(dir string) bool { return candidateGoPackageExists(root, dir) },
		fileExists:    func(name string) bool { return candidateFileExists(root, name) },
	}
	plans := make([]commandReuse, len(definition.Commands))
	needPrior, needBase := false, false
	for i, cmd := range definition.Commands {
		if !cmd.UsesInput() {
			continue
		}
		plans[i] = planCommandReuse(cmd, *a.priorGate, i, lookup)
		if plans[i].incremental {
			needPrior = true
		} else {
			needBase = true
		}
	}
	var priorRaw, baseRaw []gitops.FileChange
	if needPrior {
		priorRaw, err = e.deps.Git.ChangedFileStatus(ctx, a.priorGate.candidate, a.candidate)
		if err != nil {
			return opts, nil, err
		}
	}
	if needBase {
		baseRaw, err = e.deps.Git.ChangedFileStatus(ctx, base, target)
		if err != nil {
			return opts, nil, err
		}
	}
	priorChanges, baseChanges := gateChanges(priorRaw), gateChanges(baseRaw)
	var skipCommands []gateSkipCommand
	for i, cmd := range definition.Commands {
		if !cmd.UsesInput() {
			continue
		}
		if plans[i].incremental {
			opts.CommandOptions[i].Input = &gate.CommandInput{
				Changes:  priorChanges,
				Packages: plans[i].packages,
				Units:    plans[i].units,
			}
			skipCommands = append(skipCommands, gateSkipCommand{Argv: cmd.Argv, Range: "prior..candidate", Units: len(plans[i].packages) + len(plans[i].units)})
		} else {
			opts.CommandOptions[i].Input = &gate.CommandInput{Changes: baseChanges}
			skipCommands = append(skipCommands, gateSkipCommand{Argv: cmd.Argv, Range: "base..candidate"})
		}
	}
	if !needPrior {
		return opts, nil, nil
	}
	return opts, &gateSkipRecord{GateRun: a.priorGate.runID, Diff: a.priorGate.candidate + ".." + a.candidate, Commands: skipCommands}, nil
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

// GateOptions builds base gate execution options from a parsed gate definition.
func GateOptions(definition config.Gate) gate.Options {
	options := make([]gate.CommandOptions, len(definition.Commands))
	for i, cmd := range definition.Commands {
		var junit *gate.JUnitOptions
		if cmd.JUnit != nil {
			junit = &gate.JUnitOptions{Path: cmd.JUnit.Path, Root: cmd.JUnit.Root}
		}
		options[i] = gate.CommandOptions{Paths: cmd.Paths, JUnit: junit}
	}
	return gate.Options{
		Affected:       definition.Affected,
		CommandOptions: options,
	}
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

func candidateGateReport(a *attemptState, root string, definition config.Gate, report gate.Report, envHash string) *priorGate {
	var nonSelector []gate.CommandResult
	for _, cmd := range report.Commands {
		if !cmd.Selector {
			nonSelector = append(nonSelector, cmd)
		}
	}
	if len(nonSelector) > len(definition.Commands) {
		nonSelector = nonSelector[:len(definition.Commands)]
	}
	results := make([]priorGateCommand, len(nonSelector))
	for i, cmd := range nonSelector {
		failed := cmd.Skipped == "" && (cmd.ExitCode != 0 || (!report.Passed && i == len(nonSelector)-1))
		var items []gate.FailureItem
		if failed {
			items = gate.FailureItems(gate.Report{Commands: []gate.CommandResult{cmd}})
		}
		results[i] = priorGateCommand{result: cmd, items: items, failed: failed}
	}
	return &priorGate{
		runID: a.runID, base: a.base, candidate: a.candidate, root: root,
		affected: definition.Affected, commands: definition.Commands,
		envHash: envHash, results: results,
	}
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
