package agent

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// References escape the call ID as data, independently of output filenames.
func RunReference(runID, callID string) string { return runID + "/" + url.PathEscape(callID) }

func ParseRunReference(ref string) (int64, string, error) {
	id, encoded, ok := strings.Cut(ref, "/")
	run, err := strconv.ParseInt(id, 10, 64)
	call, decodeErr := url.PathUnescape(encoded)
	if !ok || err != nil || run <= 0 || strconv.FormatInt(run, 10) != id || decodeErr != nil || call == "" || url.PathEscape(call) != encoded {
		return 0, "", fmt.Errorf("invalid execution reference")
	}
	return run, call, nil
}

const outputReferencePrefix = "output:"

// OutputReference keeps ordinary IDs bare unless they overlap a reserved query form.
func OutputReference(callID string) string {
	_, _, executionErr := ParseRunReference(callID)
	if executionErr == nil || strings.HasPrefix(callID, outputReferencePrefix) || gateOutputID(callID) {
		return outputReferencePrefix + url.PathEscape(callID)
	}
	return callID
}

func ParseOutputReference(ref string) (string, bool, error) {
	encoded, literal := strings.CutPrefix(ref, outputReferencePrefix)
	if !literal {
		return ref, false, nil
	}
	id, err := url.PathUnescape(encoded)
	if err != nil || id == "" || url.PathEscape(id) != encoded || OutputReference(id) != ref {
		return "", true, fmt.Errorf("invalid output reference")
	}
	return id, true, nil
}

func gateOutputID(ref string) bool {
	return regexp.MustCompile(`^gate-[0-9]+-[0-9]+$`).MatchString(ref)
}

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

// RunCheck contains observations, not a verdict about the checked files.
type RunCheck struct {
	Argv              []string `json:"argv"`
	ExitCode          int      `json:"exit_code"`
	StartTree         string   `json:"start_tree"`
	EndTree           string   `json:"end_tree"`
	OtherWriters      []string `json:"other_writers"`
	WritersIncomplete bool     `json:"writers_incomplete"`
}
