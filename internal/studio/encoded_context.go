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
	return s.composeInvocationContext(ctx, c, codexContextAdapter{s})
}

func (s *Store) composeInvocationContext(ctx context.Context, c InvocationContextCommand, adapter invocationContextAdapter) (ContextView, error) {
	m, route, _, err := s.invocationRouteMaterial(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run})
	if err != nil {
		return ContextView{}, err
	}
	if c.Request.Scope.Provider != route.Provider || c.Request.Scope.Model != route.Model || c.Checkpoint == "" || c.RemainingWork == "" || c.Request.Session != m.Admission.Session {
		return ContextView{}, ErrConflict
	}
	if err = s.authorizeInvocationRequest(ctx, c.Lane, c.Run, c.Request); err != nil {
		return ContextView{}, err
	}
	if err = adapter.authorize(ctx, c); err != nil {
		return ContextView{}, err
	}
	v := ContextView{Run: c.Run, ManifestDigest: m.Digest, Previous: c.Previous, Checkpoint: c.Checkpoint, RemainingWork: c.RemainingWork, Mappings: slices.Clone(c.Mappings)}
	v.ActiveWork, v.PagingGeneration, v.ArchiveHead, err = s.inheritedContextState(ctx, c)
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
	appendOwnerBriefing(&r, briefing)
	if err = protectActiveWork(&r, v.ActiveWork); err != nil {
		return ContextView{}, err
	}
	appendContextTrail(&r, v.ActiveWork, manifestReviewerHandoff(m))
	v.messages = nil
	r, wire, selections, err := adapter.encode(ctx, c, r)
	if err != nil && !errors.Is(err, ErrContextCapacity) {
		return ContextView{}, err
	}
	v.Invocation, v.CommonDigest, v.EnvelopeDigest = &r, &wire.CommonDigest, wire.WireDigest
	v.retrievalSelections = selections
	v.Observation = ContextObservation{Policy: "encoded-bytes-unverified", EnvelopeBytes: len(wire.Body)}
	parkContext(&v, "context_evidence_unavailable", "obtain endpoint/model context estimator and remote output reserve evidence")
	err = s.publishInvocationContext(ctx, c, &v, wire, adapter)
	return v, err
}

func manifestReviewerHandoff(manifest RunManifest) *ReviewerHandoff {
	if manifest.Admission.Review == nil {
		return nil
	}
	return manifest.Admission.Review.Handoff
}

func (s *Store) encodeInvocationContext(ctx context.Context, c InvocationContextCommand, request InvocationRequest) (InvocationRequest, EncodedInvocation, []RetrievalObservation, error) {
	private, err := s.contextPrivateMaterial(ctx, c, &request)
	if err != nil {
		return request, EncodedInvocation{}, nil, err
	}
	defer clearPrivateReplay(private)
	request, selections, err := s.composeRetrievalPackObserved(ctx, c.Lane, c.Run, request, c.Mappings, private)
	if err != nil {
		return request, EncodedInvocation{}, nil, err
	}
	wire, err := EncodeCodexInvocation(request, c.Mappings, private)
	return request, wire, selections, err
}

func (s *Store) inheritedContextState(ctx context.Context, c InvocationContextCommand) (*ActiveWork, uint64, string, error) {
	if c.Previous == "" {
		manifest, err := s.Manifest(ctx, c.Lane, c.Run)
		if err != nil {
			return nil, 0, "", err
		}
		previous, err := s.sessionContext(ctx, manifest)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, 0, "", nil
		}
		return previous.ActiveWork, previous.PagingGeneration, previous.ArchiveHead, err
	}
	previous, err := s.ContextView(ctx, c.Lane, c.Run, c.Previous)
	if err != nil {
		return nil, 0, "", err
	}
	return previous.ActiveWork, previous.PagingGeneration, previous.ArchiveHead, nil
}

func (s *Store) contextPrivateMaterial(ctx context.Context, c InvocationContextCommand, request *InvocationRequest) ([]CodexPrivateMaterial, error) {
	if len(retainedSourceInvocations(request.Content)) == 0 {
		return nil, nil
	}
	var raw []byte
	if err := s.db.QueryRowContext(ctx, `SELECT receipt FROM studio_selections WHERE run_id=? AND invocation=? ORDER BY attempt DESC LIMIT 1`, c.Run, request.ID).Scan(&raw); err != nil {
		return nil, err
	}
	var selected SelectionReceipt
	if err := json.Unmarshal(raw, &selected); err != nil {
		return nil, err
	}
	account, err := s.Account(ctx, AccountID(selected.Binding.Route.Account))
	if err != nil {
		return nil, err
	}
	command := CodexDispatchCommand{Lane: c.Lane, Run: c.Run, Selection: selected.ID, Prepared: account, Request: *request, Mappings: c.Mappings}
	material, history, err := s.collectPrivateReplay(ctx, command)
	if err != nil {
		return nil, err
	}
	if err = history.requireMappings(*request, c.Mappings); err != nil {
		clearPrivateReplay(material)
		return nil, err
	}
	request.Private = nil
	for _, item := range material {
		request.Private = append(request.Private, item.Ref)
	}
	return material, nil
}

// publishInvocationContext owns atomic capacity/head validation and persistence,
// separate from assembling protected material and computing the candidate wire.
func (s *Store) publishInvocationContext(ctx context.Context, c InvocationContextCommand, v *ContextView, wire EncodedInvocation, adapter invocationContextAdapter) error {
	r := *v.Invocation
	return s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if e := checkRun(ctx, tx, c.Lane, c.Run); e != nil {
			return e
		}
		observation, e := adapter.capacity(ctx, tx, r, wire)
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
	hasBase := slices.ContainsFunc(r.Content, func(item InvocationContent) bool { return item.ID == "protected-context-1" })
	content := make([]InvocationContent, 0, len(messages)+len(r.Content))
	for i, message := range messages {
		if message.Role == "system" {
			r.Instructions = append(r.Instructions, message.Content)
			continue
		}
		if hasBase {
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
