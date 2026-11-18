package agent

import "context"

func observedRunTool(ctx context.Context, spec Spec, argv []string, callID string) (string, bool, batchStats) {
	var check RunCheck
	spec.runCheck = &check
	out, denied := runTool(ctx, spec, argv, callID)
	// runCommandTool budgets the status and reference; do not clip it again.
	if check.Argv == nil {
		return out, denied, batchStats{}
	}
	return out, denied, batchStats{run: &check}
}

// ReadRunOutput uses the same filename and file-kind boundary as command output storage.
func ReadRunOutput(dir, callID string) (string, error) {
	name, err := outputFilename(callID)
	if err != nil {
		return "", err
	}
	return readFullOutput(dir, name)
}

// RunCheck contains observations, not a verdict about the checked files.
type RunCheck struct {
	Argv         []string `json:"argv"`
	ExitCode     int      `json:"exit_code"`
	StartTree    string   `json:"start_tree"`
	EndTree      string   `json:"end_tree"`
	OtherWriters []string `json:"other_writers"`
}
