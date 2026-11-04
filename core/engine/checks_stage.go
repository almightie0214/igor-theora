package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// The stored shape of one gate or candidate-check command.
type commandRecord struct {
	Argv            []string `json:"argv"`
	ExitCode        int      `json:"exit_code"`
	StdoutTruncated bool     `json:"stdout_truncated"`
	StderrTruncated bool     `json:"stderr_truncated"`
	OutputEvent     int      `json:"output_event"`
	Skipped         string   `json:"skipped,omitempty"`
	Label           string   `json:"label,omitempty"`
	ExpectFailure   bool     `json:"expect_failure,omitempty"`
}

type candidateChecks struct {
	ChecksKey string          `json:"checks_key"`
	Commands  []commandRecord `json:"commands,omitempty"`
	Output    string          `json:"output"`
}

type reviewEvidenceRecord struct {
	Verdict string           `json:"verdict"`
	Digest  string           `json:"asset_digest"`
	Checks  *candidateChecks `json:"candidate_checks"`
}

// A candidate may be reused only when its candidate-only checks and its review both passed on that exact
// candidate, with the current checks input and asset snapshot.
func reviewEvidence(runs []store.Run, candidate string) (*reviewEvidenceRecord, error) {
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Stage != "review" || run.Status != "succeeded" || run.CandidateCommit != candidate {
			continue
		}
		return readReviewEvidence(run)
	}
	return nil, nil
}

func readReviewEvidence(run store.Run) (*reviewEvidenceRecord, error) {
	var value reviewEvidenceRecord
	if err := json.Unmarshal(normalizeResult(run.Result), &value); err != nil {
		return nil, err
	}
	return &value, nil
}

// A reviewer never sees these results without them passing, so the packet only needs the values themselves.
func checkSummary(checks *candidateChecks) string {
	if checks == nil {
		return ""
	}
	return checks.Output
}

func commandRecords(commands []gate.CommandResult) []commandRecord {
	records := make([]commandRecord, 0, len(commands))
	for index, command := range commands {
		records = append(records, commandRecord{Argv: command.Argv, ExitCode: command.ExitCode,
			StdoutTruncated: command.StdoutTruncated, StderrTruncated: command.StderrTruncated, OutputEvent: index + 1,
			Skipped: command.Skipped, Label: command.Label, ExpectFailure: command.ExpectFailure})
	}
	return records
}

// The review stage runs the candidate-only checks before it asks the model: the regression pairs of declared 2a
// entries first, then the Task checks. They run in the Task worktree with the gate's executor, environment
// allowlist, idle and output limits; the project definition is not loaded, so an absent definition changes nothing.
func (e *Engine) runCandidateChecks(ctx context.Context, a *attemptState) (*candidateChecks, error) {
	key, err := candidateChecksKey(a)
	if err != nil {
		return nil, err
	}
	opts, cleanup, err := e.checkOptions(a)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	commands, basePath, err := e.gateBaseCommands(ctx, a, &opts)
	if err != nil {
		if basePath != "" {
			err = errors.Join(err, e.removeGateBase(ctx, basePath))
		}
		return nil, &agent.RunError{Failure: string(graph.GateFailed), Cause: err}
	}
	commands = append(commands, a.task.Checks...)
	checks := &candidateChecks{ChecksKey: key}
	if len(commands) == 0 {
		if basePath != "" {
			err = e.removeGateBase(ctx, basePath)
		}
		return checks, err
	}
	events := &gateEvents{engine: e, ctx: context.WithoutCancel(ctx), runID: a.runID}
	opts.Observe = events.observe
	report, execErr := e.deps.Gate.Run(ctx, a.worktree, commands, opts)
	for _, command := range report.Commands[events.delivered:] {
		events.write(command)
	}
	runErr := errors.Join(execErr, events.err)
	if basePath != "" {
		runErr = errors.Join(runErr, e.removeGateBase(ctx, basePath))
	}
	checks.Commands, checks.Output = commandRecords(report.Commands), gate.Summary(report, a.runID, "", runErr)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if runErr != nil || !report.Passed {
		return checks, &agent.RunError{Failure: string(graph.GateFailed), Cause: runErr}
	}
	return checks, nil
}

// Zero options use the executor's 30 minute limit; candidate checks have no project definition to take one from.
func (e *Engine) checkOptions(a *attemptState) (gate.Options, func(), error) {
	opts := gate.Options{}
	dir := e.runTemp(a.runID, "checks")
	if dir == "" {
		return opts, func() {}, nil
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return opts, nil, fmt.Errorf("create check run temp: %w", err)
	}
	opts.Env = make(map[string]string)
	for _, name := range []string{"TMP", "TEMP", "TMPDIR"} {
		opts.Env[name] = dir
	}
	return opts, func() { e.removeRunTemp(dir) }, nil
}

func checksStageResult(data []byte, a *attemptState) ([]byte, error) {
	if a.stage != "review" || a.checks == nil {
		return data, nil
	}
	var value map[string]json.RawMessage
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	if value == nil {
		value = make(map[string]json.RawMessage)
	}
	value["candidate_checks"], _ = json.Marshal(a.checks)
	return json.Marshal(value)
}
