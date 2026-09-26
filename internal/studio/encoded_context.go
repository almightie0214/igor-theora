package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// InvocationContextCommand is a portable candidate, not dispatch authority.
// Private material must be resolved separately from protected durable evidence.
// Route switching requires a new authorized Run and fresh admission.
type InvocationContextCommand struct {
	Lane                                LaneRef
	Run                                 AgentRunID
	Previous, Checkpoint, RemainingWork string
	Request                             InvocationRequest
	Mappings                            []NativeCallMapping
	ContinuationDispatch                string
	Briefing                            json.RawMessage
}

// ComposeInvocationContext preserves the existing protected task/effect projection
// and measures the current encoded invocation against authenticated model metadata.
func (s *Store) ComposeInvocationContext(ctx context.Context, c InvocationContextCommand) (ContextView, error) {
	m, route, _, err := s.selectionMaterial(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run})
	if err != nil {
		return ContextView{}, err
	}
	if c.Request.Scope.Provider != route.Provider || c.Request.Scope.Model != route.Model || c.Checkpoint == "" || c.RemainingWork == "" {
		return ContextView{}, ErrConflict
	}
	if err = s.authorizeInvocationRequest(ctx, c.Lane, c.Run, c.Request); err != nil {
		return ContextView{}, err
	}
	if err = s.authorizeCodexRoute(ctx, c.Lane, c.Run, c.Request); err != nil {
		return ContextView{}, err
	}
	v := ContextView{Run: c.Run, ManifestDigest: m.Digest, Previous: c.Previous, Checkpoint: c.Checkpoint, RemainingWork: c.RemainingWork, Mappings: slices.Clone(c.Mappings)}
	v.ActiveWork, v.PagingGeneration, v.Archives, err = s.inheritedContextState(ctx, c)
	if err != nil {
		return ContextView{}, err
	}
	command := ContextCommand{Lane: c.Lane, Run: c.Run, Checkpoint: c.Checkpoint, RemainingWork: c.RemainingWork}
	if err = s.composeProtected(ctx, command, m, &v); err != nil {
		return ContextView{}, err
	}
	r := projectProtectedInvocation(c.Request, v.messages)
	briefing, err := currentOwnerBriefing(c.Briefing, m)
	if err != nil {
		return ContextView{}, err
	}
	replaceOwnerBriefing(&r, briefing)
	if err = protectActiveWork(&r, v.ActiveWork); err != nil {
		return ContextView{}, err
	}
	replaceContextTrail(&r, v.ActiveWork, manifestReviewerHandoff(m))
	v.messages = nil
	r, wire, selections, err := s.encodeInvocationContext(ctx, c, r)
	if err != nil && !codexEncodedSizeRejection(r, wire, err) {
		return ContextView{}, err
	}
	v.Invocation, v.CommonDigest, v.EnvelopeDigest = &r, &wire.CommonDigest, wire.WireDigest
	v.retrievalSelections = selections
	v.Observation = ContextObservation{Policy: "codex-encoded-bytes-unverified", EnvelopeBytes: len(wire.Body)}
	parkContext(&v, "context_evidence_unavailable", "obtain endpoint/model context estimator and remote output reserve evidence")
	err = s.publishInvocationContext(ctx, c, &v, wire)
	return v, err
}

func manifestReviewerHandoff(manifest RunManifest) *ReviewerHandoff {
	if manifest.Admission.Review == nil {
		return nil
	}
	return manifest.Admission.Review.Handoff
}

func (s *Store) encodeInvocationContext(ctx context.Context, c InvocationContextCommand, request InvocationRequest) (InvocationRequest, CodexEncodedInvocation, []RetrievalObservation, error) {
	private, err := s.contextPrivateMaterial(ctx, c, request.Scope)
	if err != nil {
		return request, CodexEncodedInvocation{}, nil, err
	}
	defer clearPrivateReplay(private)
	request, selections, err := s.composeRetrievalPackObserved(ctx, c.Lane, c.Run, request, c.Mappings, private)
	if err != nil {
		return request, CodexEncodedInvocation{}, nil, err
	}
	wire, err := EncodeCodexInvocation(request, c.Mappings, private)
	return request, wire, selections, err
}

func (s *Store) inheritedContextState(ctx context.Context, c InvocationContextCommand) (*ActiveWork, uint64, []ContextArchiveManifest, error) {
	if c.Previous == "" {
		return nil, 0, nil, nil
	}
	previous, err := s.ContextView(ctx, c.Lane, c.Run, c.Previous)
	if err != nil {
		return nil, 0, nil, err
	}
	return previous.ActiveWork, previous.PagingGeneration, slices.Clone(previous.Archives), nil
}

func (s *Store) contextPrivateMaterial(ctx context.Context, c InvocationContextCommand, scope InvocationScope) ([]CodexPrivateMaterial, error) {
	if c.ContinuationDispatch == "" {
		return nil, nil
	}
	return s.CodexContinuation(ctx, c.Lane, c.Run, c.ContinuationDispatch, scope)
}

// publishInvocationContext owns atomic capacity/head validation and persistence,
// separate from assembling protected material and computing the candidate wire.
func (s *Store) publishInvocationContext(ctx context.Context, c InvocationContextCommand, v *ContextView, wire CodexEncodedInvocation) error {
	r := *v.Invocation
	return s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if e := checkRun(ctx, tx, c.Lane, c.Run); e != nil {
			return e
		}
		observation, e := admitCodexCapacity(ctx, tx, r, wire)
		v.Observation = observation
		if e == nil {
			v.State, v.Reason, v.RequiredChanges = "ready", "", nil
		} else if errors.Is(e, ErrContextCapacity) {
			parkContext(v, string(ContextCapacityExceeded), "reduce retireable history before resuming")
		} else if !errors.Is(e, ErrUnavailable) {
			return e
		}
		for _, effect := range v.Effects {
			if effect.Status == ToolEffectUnknown {
				_, err := toolConsumptionTx(ctx, tx, v.Run, effect.Invocation, effect.Call)
				if err == nil {
					continue
				}
				if !errors.Is(err, sql.ErrNoRows) {
					return err
				}
				parkContext(v, string(EffectUnknown), "reconcile unresolved Tool effects before resume")
				break
			}
		}
		if e := validateInvocationContextHead(ctx, tx, v); e != nil {
			return e
		}
		if e := validateContextHead(ctx, tx, v); e != nil {
			return e
		}
		if e := saveContextView(ctx, tx, v); e != nil {
			return e
		}
		for _, observation := range v.retrievalSelections {
			if e := insertRetrievalObservationTx(ctx, tx, v.Run, observation); e != nil {
				return e
			}
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_context_heads(run_id,view_id) VALUES(?,?) ON CONFLICT(run_id) DO UPDATE SET view_id=excluded.view_id`, v.Run, v.ID)
		return e
	})
}

// Protection controls retention, not instruction authority. Rebuild this prefix
// from durable material on every resume, independently of retireable history.
func projectProtectedInvocation(r InvocationRequest, messages []ContextMessage) InvocationRequest {
	r.Instructions = append([]string(nil), r.Instructions...)
	content := make([]InvocationContent, 0, len(messages)+len(r.Content))
	for i, message := range messages {
		if message.Role == "system" {
			r.Instructions = append(r.Instructions, message.Content)
			continue
		}
		content = append(content, InvocationContent{ID: fmt.Sprintf("protected-context-%d", i), Kind: "text", Role: message.Role, Text: message.Content})
	}
	r.Content = append(content, r.Content...)
	return r
}

func validateInvocationContextHead(ctx context.Context, tx *sql.Tx, v *ContextView) error {
	if v.Previous == "" {
		return nil
	}
	old, err := loadContextView(ctx, tx, v.Run, v.Previous)
	if err != nil {
		return err
	}
	if old.Invocation == nil || old.Invocation.Scope != v.Invocation.Scope || old.ManifestDigest != v.ManifestDigest {
		return ErrConflict
	}
	// Retiring history cannot change fixed route, output policy or private scope.
	a, b := *old.Invocation, *v.Invocation
	a.ID, b.ID = "", ""
	a.Content, b.Content = nil, nil
	a.Retrieval, b.Retrieval = nil, nil
	rawA, _ := json.Marshal(a)
	rawB, _ := json.Marshal(b)
	if string(rawA) != string(rawB) {
		return ErrConflict
	}
	return nil
}
