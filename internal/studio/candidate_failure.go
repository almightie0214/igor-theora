package studio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// Byte fields preserve Git paths and diagnostics, including non-UTF-8 names.
// A conflict tree is diagnostic only: it is never a CandidateReference.
type ConflictEntry struct {
	Path         []byte
	Mode, Object string
	Stage        int
}

type ConflictMessage struct {
	Paths   [][]byte
	Type    string
	Message []byte
}

type PreparationGitEvidence struct {
	Operation          string
	Args               []string
	Stdout, Stderr     []byte
	ExitCode           int
	Started, Completed bool
}

type PreparationFailureEvidence struct {
	Kind, Effect, Diagnostic                         string
	IntegrationBranchRef, Head, ImplementationCommit string
	Implementation                                   ImplementationReference
	Preparation                                      ImplementationProvenance
	Workspace                                        WorktreeReceipt
	MergeBases                                       []string
	Strategy, GitVersion, ConflictTree               string
	Conflicts                                        []ConflictEntry
	Messages                                         []ConflictMessage
	Git                                              PreparationGitEvidence
}

// PreparationFailure means evidence was retained successfully. The workspace and
// its effects remain quarantined; this error is not authority to release a lease.
type PreparationFailureReference struct {
	Object string
	Digest [32]byte
}

type PreparationFailure struct {
	Evidence  PreparationFailureEvidence
	Reference PreparationFailureReference
}

func (e *PreparationFailure) Error() string {
	return e.Evidence.Kind + "; reconciliation required: " + e.Evidence.Diagnostic
}

type preparationGitError struct {
	evidence     PreparationGitEvidence
	cause        error
	conflictTree string
	conflicts    []ConflictEntry
	messages     []ConflictMessage
}

func (e *preparationGitError) Error() string {
	return fmt.Sprintf("candidate %s: %v", e.evidence.Operation, e.cause)
}
func (e *preparationGitError) Unwrap() error { return e.cause }

func preparationCommand(ctx context.Context, repo string, args ...string) (string, error) {
	e, err := runPreparationGit(newWorktreeGitCommand(ctx, repo, args...), args[0])
	if err != nil {
		return "", &preparationGitError{evidence: e, cause: err}
	}
	return strings.TrimSpace(string(e.Stdout)), nil
}

func runPreparationGit(cmd *exec.Cmd, operation string) (PreparationGitEvidence, error) {
	e := PreparationGitEvidence{Operation: operation, Args: append([]string(nil), cmd.Args[1:]...), ExitCode: -1}
	var out, diagnostic bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &diagnostic
	err := cmd.Run()
	e.Stdout, e.Stderr = out.Bytes(), diagnostic.Bytes()
	e.Started = cmd.Process != nil
	if cmd.ProcessState != nil {
		e.ExitCode = cmd.ProcessState.ExitCode()
		e.Completed = e.ExitCode >= 0
	}
	return e, err
}

// Only Git's documented exit 1 AND a complete machine-readable conflict result
// count as a business conflict. Cancellation, malformed output and other exits
// remain operational failures, even when their diagnostics mention conflicts.
func parseCandidateMerge(e PreparationGitEvidence, runErr error, cancelled bool) (string, error) {
	fields := bytes.Split(e.Stdout, []byte{0})
	failure := &preparationGitError{evidence: e, cause: runErr}
	if len(fields) < 2 || !exactGitOID(string(fields[0])) || len(fields[len(fields)-1]) != 0 {
		failure.cause = errors.New("invalid merge-tree output")
		return "", failure
	}
	if runErr == nil && e.ExitCode == 0 && len(fields) == 2 {
		return string(fields[0]), nil
	}
	if !cancelled && runErr != nil && e.Started && e.Completed && e.ExitCode == 1 {
		entries, messages, err := parseConflictRecords(fields[1 : len(fields)-1])
		if err == nil {
			failure.conflictTree, failure.conflicts, failure.messages = string(fields[0]), entries, messages
		}
	}
	if failure.cause == nil {
		failure.cause = errors.New("unexpected merge-tree result")
	}
	return "", failure
}

func parseConflictRecords(fields [][]byte) ([]ConflictEntry, []ConflictMessage, error) {
	var entries []ConflictEntry
	for len(fields) > 0 && len(fields[0]) > 0 {
		parts := bytes.SplitN(fields[0], []byte{'\t'}, 2)
		if len(parts) != 2 || len(parts[1]) == 0 {
			return nil, nil, errors.New("invalid conflict path")
		}
		meta := strings.Fields(string(parts[0]))
		if len(meta) != 3 || !exactGitOID(meta[1]) {
			return nil, nil, errors.New("invalid conflict object")
		}
		stage, err := strconv.Atoi(meta[2])
		if err != nil || stage < 1 || stage > 3 {
			return nil, nil, errors.New("invalid conflict stage")
		}
		entries = append(entries, ConflictEntry{Path: parts[1], Mode: meta[0], Object: meta[1], Stage: stage})
		fields = fields[1:]
	}
	if len(fields) == 0 {
		return nil, nil, errors.New("missing conflict message separator")
	}
	messages, err := parseConflictMessages(fields[1:])
	return entries, messages, err
}

func parseConflictMessages(fields [][]byte) ([]ConflictMessage, error) {
	var messages []ConflictMessage
	conflict := false
	for len(fields) > 0 {
		n, err := strconv.Atoi(string(fields[0]))
		if err != nil || n < 1 || n > len(fields)-3 {
			return nil, errors.New("invalid conflict message")
		}
		m := ConflictMessage{Paths: fields[1 : n+1], Type: string(fields[n+1]), Message: fields[n+2]}
		conflict = conflict || strings.HasPrefix(m.Type, "CONFLICT")
		messages = append(messages, m)
		fields = fields[n+3:]
	}
	if !conflict {
		return nil, errors.New("missing conflict diagnostic")
	}
	return messages, nil
}

func recordPreparationFailure(ctx context.Context, c CandidateCommand, r WorktreeReceipt, a CandidateArtifact, implementation ImplementationArtifact, cause error, slot string) error {
	e := PreparationFailureEvidence{Kind: "operational_failure", Effect: "quarantined", Diagnostic: cause.Error(), IntegrationBranchRef: c.IntegrationBranchRef, Head: c.Workspace.BaseCommit, ImplementationCommit: implementation.Commit, Implementation: c.Implementation, Preparation: candidateProvenance(r), Workspace: r, MergeBases: a.MergeBases, Strategy: c.Strategy, GitVersion: a.GitVersion}
	var gitErr *preparationGitError
	if errors.As(cause, &gitErr) {
		e.Git = gitErr.evidence
		if gitErr.conflictTree != "" {
			e.Kind, e.ConflictTree, e.Conflicts, e.Messages = "integration_conflict", gitErr.conflictTree, gitErr.conflicts, gitErr.messages
		}
	}
	// Retention after cancellation must not dispatch another merge. Use a bounded
	// local-only context to seal diagnostics; failure leaves the intent quarantined.
	ref, err := retainPreparationFailure(ctx, r.GitRepository, slot, e)
	if err != nil {
		return errors.Join(cause, fmt.Errorf("retain preparation failure: %w", err))
	}
	return &PreparationFailure{Evidence: e, Reference: ref}
}
