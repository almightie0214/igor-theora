package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

type ImplementationSubmission struct {
	Project, Goal, Task, WorkUnit, WorkExecution string
	Epoch                                        int64
	AgentRun                                     AgentRunID
	ManifestDigest, SubmissionDigest             [32]byte
	Contract, Summary, WorkKind                  string
	WorkspaceOwner                               string
	WorkspaceWorkUnit, WorkspaceExecution        string
	WorkspaceEpoch                               int64
	SourceHead, ProspectiveTree                  string
	LearningCandidates                           [MaxLearningCandidates]LearningCandidateBinding   `json:",omitzero"`
	LearningCandidateCount                       uint8                                             `json:",omitzero"`
	LearningUses                                 [MaxLearningUseRefs]LearningUseBinding            `json:",omitzero"`
	LearningUseCount                             uint8                                             `json:",omitzero"`
	LearningDiagnostics                          [MaxLearningDiagnostics]LearningSidecarDiagnostic `json:",omitzero"`
	LearningDiagnosticCount                      uint8                                             `json:",omitzero"`
	Handoff                                      HandoffBinding
	HandoffDiagnostics                           [MaxHandoffDiagnostics]HandoffDiagnostic `json:",omitzero"`
	HandoffDiagnosticCount                       uint8                                    `json:",omitzero"`
	Generation                                   [32]byte
}

// SealImplementationSubmission binds the durable terminal Role submission to
// the exact owned checkout and the Git tree a later non-model finalizer may
// commit. It grants no capture or Flow authority.
func (s *Store) SealImplementationSubmission(ctx context.Context, m RunManifest, w WorktreeReceipt, result LoopResult, workKind string, lease WorktreeLeasePort) (ImplementationSubmission, error) {
	var out ImplementationSubmission
	q, terminal, err := s.validateImplementationSubmissionSource(ctx, m, w, result, workKind, lease)
	if err != nil {
		return out, err
	}
	head, tree, err := prospectiveImplementationTree(ctx, w, lease)
	if err != nil {
		return out, err
	}
	out = ImplementationSubmission{
		Project: q.Project, Goal: q.Goal, Task: q.Task, WorkUnit: q.WorkUnit, WorkExecution: q.RunID, Epoch: q.Epoch,
		AgentRun: m.ID, ManifestDigest: m.Digest, SubmissionDigest: terminal.OutputDigest,
		Contract: terminal.Output.Contract, Summary: terminal.Output.Summary, WorkKind: workKind, WorkspaceOwner: w.Owner, WorkspaceWorkUnit: w.Origin.WorkUnit, WorkspaceExecution: w.Origin.RunID, WorkspaceEpoch: w.Origin.Epoch, SourceHead: head, ProspectiveTree: tree,
	}
	candidates, uses, diagnostics, err := s.sealLearningSidecars(ctx, m, terminal)
	if err != nil {
		return ImplementationSubmission{}, err
	}
	setLearningSubmissionBindings(&out, candidates, uses, diagnostics)
	handoff, handoffDiagnostics, err := s.sealSemanticHandoff(ctx, m, terminal)
	if err != nil {
		return ImplementationSubmission{}, err
	}
	out.Handoff = handoff
	out.HandoffDiagnosticCount = uint8(copy(out.HandoffDiagnostics[:], handoffDiagnostics))
	raw, err := json.Marshal(out)
	if err != nil {
		return ImplementationSubmission{}, err
	}
	out.Generation = sha256.Sum256(raw)
	return s.persistImplementationSubmission(ctx, m.Admission.Lane, terminal.ContextBinding, out, candidates, uses)
}

func (s *Store) ReplayImplementationSubmission(ctx context.Context, m RunManifest, w WorktreeReceipt) (ImplementationSubmission, LoopResult, bool, error) {
	var out ImplementationSubmission
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		err := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_implementation_submissions WHERE source_agent_run=?`, m.ID).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return json.Unmarshal(raw, &out)
	})
	if err != nil || out.AgentRun == "" {
		return ImplementationSubmission{}, LoopResult{}, false, err
	}
	if m.Digest != out.ManifestDigest || w.Owner != out.WorkspaceOwner {
		return ImplementationSubmission{}, LoopResult{}, false, ErrConflict
	}
	result, err := s.validateImplementationSubmissionReceipt(ctx, m, out)
	if err != nil || !implementationSubmissionWorkspaceMatches(w, out) || m.Admission.Execution.Workspace != w.Path {
		return ImplementationSubmission{}, LoopResult{}, false, errors.Join(ErrConflict, err)
	}
	return out, result, true, err
}

// ReadImplementationSubmissionResult returns the original sealed result and its
// receipt digest. It validates the original manifest and durable terminal result,
// without reading a mutable checkout or preparing another prospective index.
func (s *Store) ReadImplementationSubmissionResult(ctx context.Context, execution string) (submission ImplementationSubmission, result LoopResult, digest [32]byte, found bool, err error) {
	return s.readImplementationSubmissionResult(ctx, execution, false)
}

func (s *Store) readImplementationSubmissionResult(ctx context.Context, value string, byAgent bool) (submission ImplementationSubmission, result LoopResult, digest [32]byte, found bool, err error) {
	var raw []byte
	query := `SELECT receipt FROM studio_implementation_submissions WHERE source_work_execution=?`
	if byAgent {
		query = `SELECT receipt FROM studio_implementation_submissions WHERE source_agent_run=?`
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, query, value).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	})
	if err != nil || len(raw) == 0 {
		return submission, result, digest, false, err
	}
	if json.Unmarshal(raw, &submission) != nil {
		return ImplementationSubmission{}, result, digest, false, ErrConflict
	}
	wrongSource := !byAgent && submission.WorkExecution != value || byAgent && string(submission.AgentRun) != value
	if wrongSource {
		return ImplementationSubmission{}, result, digest, false, ErrConflict
	}
	m, err := s.WorkExecutionManifest(ctx, submission.Project, submission.WorkExecution)
	if err != nil {
		return ImplementationSubmission{}, result, digest, false, err
	}
	if result, err = s.validateImplementationSubmissionReceipt(ctx, m, submission); err != nil {
		return ImplementationSubmission{}, LoopResult{}, digest, false, err
	}
	return submission, result, sha256.Sum256(raw), true, nil
}

func (s *Store) validateImplementationSubmissionReceipt(ctx context.Context, m RunManifest, submission ImplementationSubmission) (LoopResult, error) {
	if !validImplementationSubmissionGeneration(submission) || !implementationSubmissionManifestMatches(m, submission) || !validHandoffBinding(submission.Summary, submission.SubmissionDigest, submission.Handoff) || submission.HandoffDiagnosticCount > MaxHandoffDiagnostics {
		return LoopResult{}, ErrConflict
	}
	if err := s.validateStoredLearningReceipts(ctx, submission); err != nil {
		return LoopResult{}, err
	}
	result, err := s.workSessionResult(ctx, m)
	if err != nil || !implementationSubmissionTerminalMatches(result, submission) {
		return LoopResult{}, errors.Join(ErrConflict, err)
	}
	return result, nil
}

func (s *Store) validateImplementationSubmissionSource(ctx context.Context, m RunManifest, w WorktreeReceipt, result LoopResult, workKind string, lease WorktreeLeasePort) (*WorkExecutionRequest, LoopResult, error) {
	q := m.Admission.Origin.WorkExecution
	if !validSubmissionRequest(q, result, workKind, lease) {
		return nil, LoopResult{}, ErrConflict
	}
	stored, err := s.WorkExecutionManifest(ctx, q.Project, q.RunID)
	if err != nil || !validSubmissionManifest(stored, m, result) {
		return nil, LoopResult{}, ErrConflict
	}
	terminal, err := s.workSessionResult(ctx, m)
	if err != nil || !validSubmissionTerminal(terminal, result, m.Digest) {
		return nil, LoopResult{}, ErrConflict
	}
	if terminal.ContextBinding != (InvocationContextBinding{}) {
		if err = s.validateInvocationContextBinding(ctx, m.Admission.Lane, m.ID, terminal.ContextBinding); err != nil {
			return nil, LoopResult{}, err
		}
	}
	if !validImplementationContract(terminal.Output) {
		return nil, LoopResult{}, errors.New("model submission cannot issue an implementation reference")
	}
	if err = s.validateSubmissionEffects(ctx, m); err != nil {
		return nil, LoopResult{}, err
	}
	if !validSubmissionWorkspace(m, w, q) {
		return nil, LoopResult{}, ErrConflict
	}
	if err = lease.Validate(ctx, w.Origin, w.Path); err != nil {
		return nil, LoopResult{}, err
	}
	if err = ValidateWorktreeReceipt(ctx, w); err != nil {
		return nil, LoopResult{}, err
	}
	return q, terminal, nil
}

func validSubmissionRequest(q *WorkExecutionRequest, result LoopResult, workKind string, lease WorktreeLeasePort) bool {
	return q != nil && result.Output != nil && result.Output.Stop == nil && (workKind == "implement" || workKind == "fix") && lease.Validate != nil
}

func validSubmissionManifest(stored, expected RunManifest, result LoopResult) bool {
	return stored.ID == expected.ID && stored.Digest == expected.Digest && result.Run == expected.ID && result.ManifestDigest == expected.Digest
}

func validSubmissionTerminal(terminal, result LoopResult, manifest [32]byte) bool {
	return terminal.Output != nil && terminal.OutputDigest == result.OutputDigest && terminal.ManifestDigest == manifest && terminal.ContextBinding == result.ContextBinding
}

func validImplementationContract(output *LoopOutput) bool {
	return output != nil && (output.Contract == "implementation_result" || output.Contract == "revised_artifact") && output.Reference == ""
}

func validSubmissionWorkspace(m RunManifest, w WorktreeReceipt, q *WorkExecutionRequest) bool {
	return m.Admission.Execution.Workspace == w.Path && w.Origin.Project == q.Project && w.Origin.Goal == q.Goal && w.Origin.Task == q.Task && w.Owner != ""
}

func (s *Store) persistImplementationSubmission(ctx context.Context, lane LaneRef, binding InvocationContextBinding, submission ImplementationSubmission, candidates []LearningCandidateReceipt, uses []LearningUseReceipt) (ImplementationSubmission, error) {
	raw, err := json.Marshal(submission)
	if err != nil {
		return ImplementationSubmission{}, err
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if binding != (InvocationContextBinding{}) {
			if err := validateInvocationContextBindingTx(ctx, tx, lane, submission.AgentRun, binding); err != nil {
				return err
			}
		}
		var old []byte
		err := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_implementation_submissions WHERE source_agent_run=?`, submission.AgentRun).Scan(&old)
		if err == nil {
			if string(old) != string(raw) {
				return ErrConflict
			}
			return validateStoredLearningReceiptsTx(ctx, tx, submission)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err = persistLearningReceiptsTx(ctx, tx, submission, candidates, uses); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO studio_implementation_submissions VALUES(?,?,?,?,?)`, submission.AgentRun, submission.WorkExecution, submission.ManifestDigest[:], submission.SubmissionDigest[:], raw)
		return err
	})
	return submission, err
}

// OpenImplementationSubmission rebinds the opaque Flow Artifact to Studio's
// original manifest, terminal output, Tool receipts, and allocation evidence.
func (s *Store) OpenImplementationSubmission(ctx context.Context, submission ImplementationSubmission, lease WorktreeLeasePort) (RunManifest, WorktreeReceipt, error) {
	if err := s.validateOpenImplementationSubmission(ctx, submission, lease); err != nil {
		return RunManifest{}, WorktreeReceipt{}, err
	}
	m, err := s.WorkExecutionManifest(ctx, submission.Project, submission.WorkExecution)
	if err != nil || !implementationSubmissionManifestMatches(m, submission) {
		return RunManifest{}, WorktreeReceipt{}, ErrConflict
	}
	terminal, err := s.workSessionResult(ctx, m)
	if err != nil || !implementationSubmissionTerminalMatches(terminal, submission) {
		return RunManifest{}, WorktreeReceipt{}, ErrConflict
	}
	if err = s.validateSubmissionEffects(ctx, m); err != nil {
		return RunManifest{}, WorktreeReceipt{}, err
	}
	w, err := s.WorkSessionWorkspace(ctx, m)
	if err != nil || !implementationSubmissionWorkspaceMatches(w, submission) {
		return RunManifest{}, WorktreeReceipt{}, ErrConflict
	}
	if err = lease.Validate(ctx, w.Origin, w.Path); err != nil {
		return RunManifest{}, WorktreeReceipt{}, err
	}
	head, err := worktreeCommand(ctx, w.Path, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return RunManifest{}, WorktreeReceipt{}, err
	}
	if head == submission.SourceHead {
		_, tree, err := prospectiveImplementationTree(ctx, w, lease)
		if err != nil || tree != submission.ProspectiveTree {
			return RunManifest{}, WorktreeReceipt{}, errors.Join(ErrConflict, err)
		}
	}
	return m, w, nil
}

func (s *Store) validateOpenImplementationSubmission(ctx context.Context, submission ImplementationSubmission, lease WorktreeLeasePort) error {
	if !validImplementationSubmissionGeneration(submission) || lease.Validate == nil {
		return ErrConflict
	}
	return s.validateStoredLearningReceipts(ctx, submission)
}

func validImplementationSubmissionGeneration(submission ImplementationSubmission) bool {
	if submission.Generation == ([32]byte{}) {
		return false
	}
	check := submission
	check.Generation = [32]byte{}
	raw, err := json.Marshal(check)
	return err == nil && sha256.Sum256(raw) == submission.Generation
}

func implementationSubmissionManifestMatches(m RunManifest, submission ImplementationSubmission) bool {
	q := m.Admission.Origin.WorkExecution
	return m.ID == submission.AgentRun && m.Digest == submission.ManifestDigest && q != nil && q.Project == submission.Project && q.Goal == submission.Goal && q.Task == submission.Task && q.WorkUnit == submission.WorkUnit && q.RunID == submission.WorkExecution && q.Epoch == submission.Epoch
}

func implementationSubmissionTerminalMatches(result LoopResult, submission ImplementationSubmission) bool {
	return result.Output != nil && result.OutputDigest == submission.SubmissionDigest && result.Output.Contract == submission.Contract && result.Output.Reference == ""
}

func implementationSubmissionWorkspaceMatches(w WorktreeReceipt, submission ImplementationSubmission) bool {
	return w.Owner == submission.WorkspaceOwner && w.Origin.WorkUnit == submission.WorkspaceWorkUnit && w.Origin.RunID == submission.WorkspaceExecution && w.Origin.Epoch == submission.WorkspaceEpoch
}

func (s *Store) validateSubmissionEffects(ctx context.Context, m RunManifest) error {
	for cursor := ""; ; {
		effects, err := s.ToolEffects(ctx, m.Admission.Lane, m.ID, cursor, 100)
		if err != nil {
			return err
		}
		for _, effect := range effects {
			if effect.Status == ToolEffectUnknown {
				if !effect.LocalWriterEnded {
					return errors.New("implementation submission has an unconfirmed local writer")
				}
				if _, err := s.consumedTool(ctx, m.ID, effect.Invocation, effect.Call); err != nil {
					return errors.Join(errors.New("implementation submission has an unconsumed Tool interruption"), err)
				}
			}
		}
		if len(effects) < 100 {
			return nil
		}
		cursor = effects[len(effects)-1].Dispatch
	}
}

func prospectiveImplementationTree(ctx context.Context, w WorktreeReceipt, lease WorktreeLeasePort) (string, string, error) {
	if err := validateOwnedWorktree(ctx, w); err != nil {
		return "", "", err
	}
	ignored, err := worktreeCommand(ctx, w.Path, "-c", "core.fsmonitor=false", "status", "--porcelain=v1", "-z", "--ignored=matching", "--untracked-files=all")
	if err != nil {
		return "", "", err
	}
	for entry := range strings.SplitSeq(ignored, "\x00") {
		if strings.HasPrefix(entry, "!! ") {
			return "", "", errors.New("implementation workspace contains ignored content")
		}
	}
	head, err := worktreeCommand(ctx, w.Path, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", "", err
	}
	temp, err := os.CreateTemp(filepath.Dir(w.Path), "implementation-seal-index-")
	if err != nil {
		return "", "", err
	}
	index := temp.Name()
	if err = temp.Close(); err != nil {
		return "", "", err
	}
	if err = os.Remove(index); err != nil {
		return "", "", err
	}
	defer os.Remove(index)
	if err = lease.Validate(ctx, w.Origin, index); err != nil {
		return "", "", err
	}
	run := func(args ...string) (string, error) {
		cmd := newWorktreeGitCommand(ctx, w.Path, args...)
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+index)
		out, err := runWorktreeGit(cmd)
		return strings.TrimSpace(string(out)), err
	}
	if _, err = run("read-tree", head); err != nil {
		return "", "", err
	}
	if _, err = run("add", "--all", "--", "."); err != nil {
		return "", "", err
	}
	tree, err := run("write-tree")
	if err != nil || !exactGitOID(tree) {
		return "", "", errors.Join(errors.New("invalid prospective implementation tree"), err)
	}
	return head, tree, nil
}
