package agent

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

func newRunCallID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", fmt.Errorf("allocate run execution ID: %w", err)
	}
	return fmt.Sprintf("run_%x", id), nil
}

// References name the engine-issued execution ID, not the provider's tool-call ID.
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
	if executionErr == nil || strings.HasPrefix(callID, outputReferencePrefix) || strings.HasPrefix(callID, outputFilePrefix) || gateOutputID(callID) {
		return outputReferencePrefix + url.PathEscape(callID)
	}
	return callID
}

func ParseOutputReference(ref string) (string, bool, error) {
	if strings.HasPrefix(ref, outputFilePrefix) {
		return "", false, fmt.Errorf("full-output reference requires its owned output directory")
	}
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

func issuedRunReference(output string) string {
	last := output[strings.LastIndex(output, "\n")+1:]
	if _, _, err := ParseRunReference(last); err == nil {
		return last
	}
	return ""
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
	CallID            string   `json:"call_id"`
	Argv              []string `json:"argv"`
	ExitCode          int      `json:"exit_code"`
	StartTree         string   `json:"start_tree"`
	EndTree           string   `json:"end_tree"`
	OtherWriters      []string `json:"other_writers"`
	WritersIncomplete bool     `json:"writers_incomplete"`
}
