package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gate"
)

// A command failure still returns the report the caller records; a load or selection error does not.
func (e *Engine) runGate(ctx context.Context, a *attemptState, path, commit string, compared []string, candidateGate bool, observe func(gate.Progress)) (report gate.Report, skipped *gateSkipRecord, combined []gateCheckRecord, err error) {
	definition, err := e.loadGate(ctx, commit)
	if err != nil {
		return gate.Report{}, nil, nil, err
	}
	var opts gate.Options
	opts, skipped, err = e.gateOptions(ctx, a, path, definition, compared, candidateGate)
	if err != nil {
		return gate.Report{}, nil, nil, err
	}
	opts.Observe = observe
	opts.GoRoot = e.gateGoRoot
	opts.Env = make(map[string]string)
	if a.budgetFile != "" {
		opts.Env["THEORA_BUDGET_FILE"] = a.budgetFile
	}
	if dir := e.runTemp(a.runID, "gate"); dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return gate.Report{}, nil, nil, fmt.Errorf("create gate run temp: %w", err)
		}
		defer e.removeRunTemp(dir)
		for _, key := range []string{"TMP", "TEMP", "TMPDIR"} {
			opts.Env[key] = dir
		}
	}
	var commands [][]string
	if candidateGate {
		var basePath string
		commands, basePath, err = e.gateBaseCommands(ctx, a, &opts)
		if basePath != "" {
			defer func() {
				err = errors.Join(err, e.removeGateBase(ctx, basePath))
				if err != nil {
					report.Passed = false
				}
			}()
		}
		if err != nil {
			return gate.Report{}, nil, nil, err
		}
	}
	prefix := len(commands)
	commands = append(commands, definition.Commands...)
	module := ""
	var planErr error
	if candidateGate {
		fileCommands := append([][]string(nil), commands...)
		commands = append(commands, a.task.Checks...)
		opts.Plan = func(selected []string) ([][]string, []string) {
			extra := gate.Options{Env: opts.Env}
			var checks [][]string
			checks, combined, module = e.planGateChecks(ctx, a, path, definition.Commands, &extra, prefix, selected)
			planned := append(append([][]string(nil), fileCommands...), checks...)
			planned, planErr = prepareGateCommands(path, planned, opts)
			return planned, extra.Packages
		}
	}
	commands, err = prepareGateInput(path, commands, &opts)
	if err != nil {
		return gate.Report{}, nil, nil, err
	}
	defaultsKnown := goDefaultsKnown(opts)
	report, err = e.deps.Gate.Run(ctx, path, commands, opts)
	err = errors.Join(err, planErr)
	err = errors.Join(err, finishCombinedChecks(report, combined, module, err))
	if err != nil {
		report.Passed = false
	}
	if candidateGate && a.candidate != a.base {
		a.priorGate = candidateGateReport(a, path, definition, prefix, report, defaultsKnown)
	}
	return report, gateSkipped(skipped, report), combined, err
}

func (e *Engine) gateOptions(ctx context.Context, a *attemptState, root string, definition config.Gate, compared []string, candidateGate bool) (gate.Options, *gateSkipRecord, error) {
	opts := gate.Options{Timeout: time.Duration(definition.Timeout)}
	if !definition.UsesAffected() {
		return opts, nil, nil
	}
	opts.Affected = definition.Affected
	base, target := a.base, a.candidate
	if len(compared) == 2 {
		base, target = compared[0], compared[1]
	}
	if candidateGate && a.candidate != a.base && a.priorGate.matches(root, a.base, definition.Commands) && gateSkipDefinition(definition.Commands) {
		files, err := e.deps.Git.ChangedFiles(ctx, a.priorGate.candidate, a.candidate)
		if err != nil {
			return opts, nil, err
		}
		if _, eligible := gateSkipInput(*a.priorGate, a.base, files); !eligible {
			files, err = e.deps.Git.ChangedFiles(ctx, base, target)
			opts.ChangedFiles = files
			return opts, nil, err
		}
		data, err := e.deps.Git.FileAt(ctx, a.candidate, "go.mod")
		if err != nil {
			return opts, nil, err
		}
		if incremental, packages := gateSkipPlan(*a.priorGate, a.base, gateModule(data), files); incremental {
			opts.ChangedFiles, opts.Packages = files, packages
			record := &gateSkipRecord{GateRun: a.priorGate.runID, Diff: a.priorGate.candidate + ".." + a.candidate}
			command, _ := lastCompleteGoTest(a.priorGate.report)
			passed := passedGatePackages(command, gateModule(data))
			for _, pkg := range a.priorGate.report.Affected {
				if passed[pkg] {
					record.Packages = append(record.Packages, pkg)
				}
			}
			return opts, record, nil
		}
	}
	files, err := e.deps.Git.ChangedFiles(ctx, base, target)
	opts.ChangedFiles = files
	return opts, nil, err
}

func candidateGateReport(a *attemptState, root string, definition config.Gate, prefix int, report gate.Report, defaultsKnown bool) *priorGate {
	if definition.UsesAffected() {
		prefix++
	}
	start := min(prefix, len(report.Commands))
	report.Commands = report.Commands[start:min(start+len(definition.Commands), len(report.Commands))]
	return &priorGate{runID: a.runID, base: a.base, candidate: a.candidate, report: report, root: root, commands: definition.Commands, defaultsKnown: defaultsKnown && goDefaultsKnown(gate.Options{})}
}

func prepareGateInput(root string, commands [][]string, opts *gate.Options) ([][]string, error) {
	var err error
	opts.Affected, err = config.GoBuildArgs(root, opts.Affected, gate.Environment(opts.Env))
	if err != nil {
		return nil, err
	}
	return prepareGateCommands(root, commands, *opts)
}

func prepareGateCommands(root string, commands [][]string, opts gate.Options) ([][]string, error) {
	prepared := make([][]string, len(commands))
	env := gate.Environment(opts.Env)
	for i, argv := range commands {
		dir := root
		if i < len(opts.CommandOptions) && opts.CommandOptions[i].Dir != "" {
			dir = opts.CommandOptions[i].Dir
		}
		var err error
		prepared[i], err = config.GoBuildArgs(dir, argv, env)
		if err != nil {
			return nil, err
		}
	}
	return prepared, nil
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
