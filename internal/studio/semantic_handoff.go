package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	MaxHandoffClaims       = 8
	MaxHandoffEvidenceRefs = 8
	MaxHandoffUnverified   = 8
	MaxHandoffTextBytes    = 2048
	MaxHandoffSidecarBytes = 64 * 1024
	MaxHandoffDiagnostics  = MaxHandoffClaims + 2
)

// HandoffClaim is optional model output. Runtime-issued evidence bindings are
// resolved later and never supplied by the model.
type HandoffClaim struct {
	Claim        string   `json:"claim"`
	EvidenceRefs []string `json:"evidence_refs"`
}

type HandoffDiagnostic = LearningSidecarDiagnostic

// HandoffEvidenceBinding is the exact owner evidence selected at submission
// seal time. Source fields are populated only for current Project-readable
// source observations that a downstream reader may reopen.
type HandoffEvidenceBinding struct {
	Reference        string
	Kind             EvidenceKind
	Digest           [32]byte
	Source           string   `json:",omitempty"`
	Revision         [32]byte `json:",omitzero"`
	ProjectionDigest [32]byte `json:",omitzero"`
	DeliveredDigest  [32]byte `json:",omitzero"`
	Start, End       int      `json:",omitempty"`
	Content          string   `json:",omitempty"`
}

type HandoffClaimBinding struct {
	Claim         string
	Evidence      [MaxHandoffEvidenceRefs]HandoffEvidenceBinding
	EvidenceCount uint8
}

// HandoffBinding stays comparable so an ImplementationSubmission remains an
// exact replay receipt rather than gaining a second persistence lifecycle.
type HandoffBinding struct {
	SourceResponseDigest [32]byte
	ProjectionDigest     [32]byte
	Claims               [MaxHandoffClaims]HandoffClaimBinding
	ClaimCount           uint8
	Unverified           [MaxHandoffUnverified]string
	UnverifiedCount      uint8
	OmittedClaims        uint8
	Partial              bool
}

type ReviewerHandoffClaim struct {
	Claim    string
	Evidence []HandoffEvidenceBinding
}

// ReviewerHandoff binds the producer projection to the exact candidate being
// reviewed. It is untrusted evidence, not a verdict or completion authority.
type ReviewerHandoff struct {
	SourceAgentRun, SourceExecution string
	SubmissionDigest                [32]byte
	Candidate                       string
	Head, Commit, Tree              string
	Summary                         string
	Claims                          []ReviewerHandoffClaim
	Unverified                      []string
	OmittedSourceRanges             []HandoffEvidenceBinding `json:",omitempty"`
	SourceProjectionDigest          [32]byte
	DeliveredDigest                 [32]byte
	OmittedClaims                   int
	Partial                         bool
}

var handoffClaimSchema = []submissionField{
	{"claim", "non-empty string"}, {"evidence_refs", "array of owner-issued evidence references"},
}

func detachSemanticHandoff(canonical []byte, contract string) ([]byte, []HandoffClaim, []string, []HandoffDiagnostic, error) {
	if contract != "implementation_result" && contract != "revised_artifact" {
		return canonical, nil, nil, nil, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(canonical, &fields); err != nil {
		return nil, nil, nil, nil, err
	}
	digest := sha256.Sum256(canonical)
	var claims []HandoffClaim
	var unverified []string
	var diagnostics []HandoffDiagnostic
	if raw, ok := fields["claims"]; ok {
		delete(fields, "claims")
		claims, diagnostics = decodeHandoffClaims(raw, digest)
	}
	if raw, ok := fields["unverified"]; ok {
		delete(fields, "unverified")
		var issues []HandoffDiagnostic
		unverified, issues = decodeHandoffUnverified(raw, digest)
		diagnostics = append(diagnostics, issues...)
		if len(issues) != 0 {
			for i := range claims {
				diagnostics = append(diagnostics, HandoffDiagnostic{Path: fmt.Sprintf("$.claims[%d]", i), Reason: "claim omitted because unverified limits are malformed", ResponseDigest: digest})
			}
			claims = nil
		}
	}
	core, err := json.Marshal(fields)
	return core, claims, unverified, diagnostics, err
}

func decodeHandoffClaims(raw json.RawMessage, digest [32]byte) ([]HandoffClaim, []HandoffDiagnostic) {
	if len(raw) > MaxHandoffSidecarBytes {
		return nil, learningDiagnostic("$.claims", "section exceeds 64 KiB", digest)
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil || items == nil || len(items) > MaxHandoffClaims {
		return nil, learningDiagnostic("$.claims", "section must contain at most eight claims", digest)
	}
	out := make([]HandoffClaim, 0, len(items))
	var diagnostics []HandoffDiagnostic
	for i, item := range items {
		path := fmt.Sprintf("$.claims[%d]", i)
		claim, err := decodeHandoffClaim(item, path)
		if err != nil {
			diagnostics = append(diagnostics, HandoffDiagnostic{Path: path, Reason: err.Error(), ResponseDigest: digest})
			continue
		}
		out = append(out, claim)
	}
	return out, diagnostics
}

func decodeHandoffClaim(raw json.RawMessage, path string) (HandoffClaim, error) {
	_, fields, err := decodeCanonicalSubmissionFields(raw, path, true, handoffClaimSchema)
	if err != nil {
		return HandoffClaim{}, err
	}
	if err = validateSubmissionFields(fields, path, handoffClaimSchema); err != nil {
		return HandoffClaim{}, err
	}
	var claim HandoffClaim
	if err = json.Unmarshal(raw, &claim); err != nil {
		return HandoffClaim{}, submissionTypeError(err, path)
	}
	return claim, validateHandoffClaim(claim)
}

func validateHandoffClaim(claim HandoffClaim) error {
	if !validHandoffText(claim.Claim) {
		return errors.New("claim must be non-empty UTF-8 and at most 2048 bytes")
	}
	if len(claim.EvidenceRefs) > MaxHandoffEvidenceRefs {
		return errors.New("claim contains more than eight evidence references")
	}
	return validateLearningRefs(claim.EvidenceRefs, false)
}

func decodeHandoffUnverified(raw json.RawMessage, digest [32]byte) ([]string, []HandoffDiagnostic) {
	if len(raw) > MaxHandoffSidecarBytes {
		return nil, learningDiagnostic("$.unverified", "section exceeds 64 KiB", digest)
	}
	var values []string
	if json.Unmarshal(raw, &values) != nil || values == nil || len(values) > MaxHandoffUnverified {
		return nil, learningDiagnostic("$.unverified", "section must contain at most eight strings", digest)
	}
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if !validHandoffText(value) || seen[value] {
			return nil, learningDiagnostic("$.unverified", "entries must be unique non-empty UTF-8 strings of at most 2048 bytes", digest)
		}
		seen[value] = true
	}
	return values, nil
}

func validHandoffText(value string) bool {
	return strings.TrimSpace(value) != "" && len(value) <= MaxHandoffTextBytes && utf8.ValidString(value)
}

func (s *Store) sealSemanticHandoff(ctx context.Context, m RunManifest, terminal LoopResult) (HandoffBinding, []HandoffDiagnostic, error) {
	binding := HandoffBinding{SourceResponseDigest: terminal.OutputDigest}
	if terminal.Output == nil {
		return binding, nil, nil
	}
	diagnostics := append([]HandoffDiagnostic(nil), terminal.Output.HandoffDiagnostics...)
	binding.Partial = len(diagnostics) != 0
	for _, diagnostic := range diagnostics {
		if strings.HasPrefix(diagnostic.Path, "$.claims") && binding.OmittedClaims < MaxHandoffClaims {
			binding.OmittedClaims++
		}
	}
	binding.UnverifiedCount = uint8(copy(binding.Unverified[:], terminal.Output.Unverified))
	if len(terminal.Output.Unverified) > MaxHandoffUnverified {
		binding.Partial = true
		diagnostics = append(diagnostics, HandoffDiagnostic{Path: "$.unverified", Reason: "section contains more than eight entries", ResponseDigest: terminal.OutputDigest})
	}
	if len(terminal.Output.Claims) == 0 {
		binding.ProjectionDigest = handoffProjectionDigest(terminal.Output.Summary, binding)
		return binding, diagnostics, nil
	}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		for i, claim := range terminal.Output.Claims {
			if i >= MaxHandoffClaims {
				binding.Partial = true
				diagnostics = append(diagnostics, HandoffDiagnostic{Path: "$.claims", Reason: "section contains more than eight claims", ResponseDigest: terminal.OutputDigest})
				break
			}
			sealed, reason, err := sealHandoffClaim(ctx, tx, m.ID, claim)
			if err != nil {
				return err
			}
			if reason != "" {
				binding.Partial = true
				binding.OmittedClaims++
				diagnostics = append(diagnostics, HandoffDiagnostic{Path: fmt.Sprintf("$.claims[%d]", i), Reason: reason, ResponseDigest: terminal.OutputDigest})
				continue
			}
			binding.Claims[binding.ClaimCount] = sealed
			binding.ClaimCount++
		}
		return nil
	})
	if err != nil {
		return HandoffBinding{}, nil, err
	}
	binding.ProjectionDigest = handoffProjectionDigest(terminal.Output.Summary, binding)
	return binding, diagnostics, nil
}

func sealHandoffClaim(ctx context.Context, tx *sql.Tx, run AgentRunID, claim HandoffClaim) (HandoffClaimBinding, string, error) {
	if err := validateHandoffClaim(claim); err != nil {
		return HandoffClaimBinding{}, err.Error(), nil
	}
	out := HandoffClaimBinding{Claim: claim.Claim}
	for _, ref := range claim.EvidenceRefs {
		evidence, found, err := resolveLearningEvidence(ctx, tx, run, ref)
		if err != nil {
			return HandoffClaimBinding{}, "", err
		}
		if !found {
			return HandoffClaimBinding{}, "reference is not owner-issued evidence for this Run", nil
		}
		binding := HandoffEvidenceBinding{Reference: evidence.Reference, Kind: evidence.Kind, Digest: evidence.Digest}
		observation, found, err := loadRetrievalObservationTx(ctx, tx, run, ref)
		if err != nil {
			return HandoffClaimBinding{}, "", err
		}
		if !found {
			out.Evidence[out.EvidenceCount] = binding
			out.EvidenceCount++
			continue
		}
		if evidence.Visibility != Shared || (observation.Kind != retrievalIncluded && observation.Kind != retrievalOpened) {
			return HandoffClaimBinding{}, "referenced Project source is not readable for handoff", nil
		}
		sealed, current, err := handoffEvidenceTx(ctx, tx, evidence, observation)
		if err != nil {
			return HandoffClaimBinding{}, "", err
		}
		if !current {
			return HandoffClaimBinding{}, "referenced Project source is not current", nil
		}
		binding = sealed
		out.Evidence[out.EvidenceCount] = binding
		out.EvidenceCount++
	}
	return out, "", nil
}

func handoffEvidenceTx(ctx context.Context, tx *sql.Tx, evidence LearningEvidenceReference, observation RetrievalObservation) (HandoffEvidenceBinding, bool, error) {
	var projection, revision, digest []byte
	err := tx.QueryRowContext(ctx, `SELECT s.projection,s.revision,s.projection_digest FROM studio_project_sources s JOIN studio_project_source_heads h ON h.project=s.project AND h.kind=s.kind AND h.lineage=s.lineage AND h.source_id=s.source_id WHERE s.source_id=? AND s.project_readable=1 AND h.state='available'`, observation.Source).Scan(&projection, &revision, &digest)
	if errors.Is(err, sql.ErrNoRows) {
		return HandoffEvidenceBinding{}, false, nil
	}
	if err != nil {
		return HandoffEvidenceBinding{}, false, err
	}
	if len(revision) != sha256.Size || observation.End > len(projection) || observation.Start < 0 || observation.Start >= observation.End || !equalProjectSourceDigest(revision, observation.Revision) || !equalProjectSourceDigest(digest, observation.ProjectionDigest) {
		return HandoffEvidenceBinding{}, false, nil
	}
	delivered := sha256.Sum256(projection[observation.Start:observation.End])
	return HandoffEvidenceBinding{Reference: evidence.Reference, Kind: evidence.Kind, Digest: evidence.Digest, Source: observation.Source, Revision: observation.Revision, ProjectionDigest: observation.ProjectionDigest, DeliveredDigest: delivered, Start: observation.Start, End: observation.End}, true, nil
}

func handoffProjectionDigest(summary string, binding HandoffBinding) [32]byte {
	raw, _ := json.Marshal(struct {
		Summary string
		Claims  [MaxHandoffClaims]HandoffClaimBinding
		Count   uint8
		Unknown [MaxHandoffUnverified]string
		UCount  uint8
		Omitted uint8
		Partial bool
	}{summary, binding.Claims, binding.ClaimCount, binding.Unverified, binding.UnverifiedCount, binding.OmittedClaims, binding.Partial})
	return sha256.Sum256(raw)
}

func validHandoffBinding(summary string, submissionDigest [32]byte, binding HandoffBinding) bool {
	if binding.SourceResponseDigest != submissionDigest || binding.ProjectionDigest == ([32]byte{}) || binding.ClaimCount > MaxHandoffClaims || binding.UnverifiedCount > MaxHandoffUnverified || binding.OmittedClaims > MaxHandoffClaims {
		return false
	}
	for i := range int(binding.ClaimCount) {
		if !validHandoffClaimBinding(binding.Claims[i]) {
			return false
		}
	}
	return validHandoffUnverified(binding) && binding.ProjectionDigest == handoffProjectionDigest(summary, binding)
}

func validHandoffClaimBinding(claim HandoffClaimBinding) bool {
	if !validHandoffText(claim.Claim) || claim.EvidenceCount > MaxHandoffEvidenceRefs {
		return false
	}
	for i := range int(claim.EvidenceCount) {
		if !validHandoffEvidenceBinding(claim.Evidence[i]) {
			return false
		}
	}
	return true
}

func validHandoffEvidenceBinding(evidence HandoffEvidenceBinding) bool {
	if !validKey(evidence.Reference) || evidence.Kind == "" || evidence.Digest == ([32]byte{}) {
		return false
	}
	if evidence.Source == "" {
		return evidence.Revision == ([32]byte{}) && evidence.ProjectionDigest == ([32]byte{}) && evidence.DeliveredDigest == ([32]byte{}) && evidence.Start == 0 && evidence.End == 0 && evidence.Content == ""
	}
	return validProjectSourceHandle(evidence.Source) && evidence.Revision != ([32]byte{}) && evidence.ProjectionDigest != ([32]byte{}) && evidence.DeliveredDigest != ([32]byte{}) && evidence.Start >= 0 && evidence.End > evidence.Start
}

func validHandoffUnverified(binding HandoffBinding) bool {
	seen := make(map[string]bool, binding.UnverifiedCount)
	for i := range int(binding.UnverifiedCount) {
		value := binding.Unverified[i]
		if !validHandoffText(value) || seen[value] {
			return false
		}
		seen[value] = true
	}
	return true
}

func (s *Store) reviewerHandoff(ctx context.Context, implementation ImplementationArtifact, reference CandidateReference, candidate CandidateArtifact, inlineEvidence bool) (*ReviewerHandoff, error) {
	submission, _, _, found, err := s.readImplementationSubmissionResult(ctx, string(implementation.Provenance.SourceAgentRun), true)
	if err != nil || !found {
		return nil, err
	}
	p := implementation.Provenance
	if submission.AgentRun != p.SourceAgentRun || submission.Project != p.Project || submission.Goal != p.Goal || submission.Task != p.Task || submission.WorkExecution != p.RunID || submission.ProspectiveTree != implementation.Tree || !validHandoffBinding(submission.Summary, submission.SubmissionDigest, submission.Handoff) {
		return nil, ErrConflict
	}
	binding := submission.Handoff
	out := &ReviewerHandoff{SourceAgentRun: string(submission.AgentRun), SourceExecution: submission.WorkExecution, SubmissionDigest: submission.SubmissionDigest, Candidate: reference.Object, Head: candidate.Head, Commit: candidate.Commit, Tree: candidate.Tree, Summary: submission.Summary, SourceProjectionDigest: binding.ProjectionDigest, OmittedClaims: int(binding.OmittedClaims), Partial: binding.Partial}
	out.Unverified = append(out.Unverified, binding.Unverified[:binding.UnverifiedCount]...)
	for i := range int(binding.ClaimCount) {
		claim := binding.Claims[i]
		projected := ReviewerHandoffClaim{Claim: claim.Claim, Evidence: append([]HandoffEvidenceBinding(nil), claim.Evidence[:claim.EvidenceCount]...)}
		projected, current, err := s.currentHandoffClaim(ctx, submission.Project, projected, inlineEvidence)
		if err != nil {
			return nil, err
		}
		if !current {
			out.OmittedSourceRanges = append(out.OmittedSourceRanges, pointerOnlyHandoffEvidence(projected.Evidence)...)
			out.OmittedClaims++
			out.Partial = true
			continue
		}
		out.Claims = append(out.Claims, projected)
	}
	out.DeliveredDigest = reviewerHandoffDigest(*out)
	return out, nil
}

func (s *Store) currentHandoffClaim(ctx context.Context, project string, claim ReviewerHandoffClaim, inline bool) (ReviewerHandoffClaim, bool, error) {
	for i, evidence := range claim.Evidence {
		if evidence.Source == "" {
			continue
		}
		read, err := s.readProjectSource(ctx, project, evidence.Source, evidence.Start, evidence.End-evidence.Start)
		if err != nil {
			if ProjectSourceDiagnostic(err) != "" {
				return claim, false, nil
			}
			return claim, false, err
		}
		if read.Revision != evidence.Revision || read.ProjectionDigest != evidence.ProjectionDigest || read.DeliveredDigest != evidence.DeliveredDigest {
			return claim, false, ErrConflict
		}
		if inline {
			claim.Evidence[i].Content = read.Content
		}
	}
	return claim, true, nil
}

func validateReviewerHandoffCurrentTx(ctx context.Context, tx *sql.Tx, project string, handoff *ReviewerHandoff) error {
	if handoff == nil {
		return nil
	}
	for _, claim := range handoff.Claims {
		for _, evidence := range claim.Evidence {
			if evidence.Source == "" {
				continue
			}
			var projection, revision, digest []byte
			err := tx.QueryRowContext(ctx, `SELECT s.projection,s.revision,s.projection_digest FROM studio_project_sources s JOIN studio_project_source_heads h ON h.project=s.project AND h.kind=s.kind AND h.lineage=s.lineage AND h.source_id=s.source_id WHERE s.source_id=? AND s.project=? AND s.project_readable=1 AND h.state='available'`, evidence.Source, project).Scan(&projection, &revision, &digest)
			if err != nil || evidence.End > len(projection) || evidence.Start < 0 || evidence.Start >= evidence.End || !equalProjectSourceDigest(revision, evidence.Revision) || !equalProjectSourceDigest(digest, evidence.ProjectionDigest) || sha256.Sum256(projection[evidence.Start:evidence.End]) != evidence.DeliveredDigest {
				return errors.Join(ErrConflict, err)
			}
		}
	}
	return nil
}
