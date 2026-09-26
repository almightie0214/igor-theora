package studio

import (
	"context"

	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
)

var ErrContextUnchanged = errors.New("context resume requires a materially changed envelope")

// ContextCommand is supplied by trusted composition after stopping/draining Run
// admission. Recent contains only retireable history; fixed contracts come from
// the manifest. Checkpoint is an exact durable work projection, not an LLM summary.
// This boundary never accepts or returns provider-native continuation tokens.
// Route changes require a new authorized Run, not an account/model override here.
type ContextCommand struct {
	Lane                      LaneRef
	Run                       AgentRunID
	Previous                  string
	Checkpoint, RemainingWork string
}

type ContextView struct {
	ID                                  string
	Run                                 AgentRunID
	ManifestDigest                      [32]byte
	Previous, Checkpoint, RemainingWork string
	State, Reason                       string
	Resumable                           bool
	RequiredChanges                     []string
	PreparationReasons                  []string
	EnvelopeDigest                      [32]byte
	Observation                         ContextObservation
	Effects                             []ToolEffect
	Mappings                            []NativeCallMapping `json:",omitempty"`
	messages                            []ContextMessage
	Invocation                          *InvocationRequest       `json:",omitempty"`
	CommonDigest                        *[32]byte                `json:",omitempty"`
	Rejected                            *ContextRejection        `json:",omitempty"`
	InvocationRef                       *ContextInvocationRef    `json:",omitempty"`
	ActiveWork                          *ActiveWork              `json:",omitempty"`
	PagingGeneration                    uint64                   `json:",omitzero"`
	Archives                            []ContextArchiveManifest `json:",omitempty"`
	PagingAttempt                       *ContextPagingAttempt    `json:",omitempty"`
	retrievalSelections                 []RetrievalObservation
}

func validateContextHead(ctx context.Context, tx *sql.Tx, v *ContextView) error {
	var head string
	err := tx.QueryRowContext(ctx, `SELECT view_id FROM studio_context_heads WHERE run_id=?`, v.Run).Scan(&head)
	if errors.Is(err, sql.ErrNoRows) {
		var count int
		if e := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM studio_context_views WHERE run_id=?`, v.Run).Scan(&count); e != nil {
			return e
		}
		// Pre-head databases may contain branches; never guess a trusted tip.
		if count != 0 || v.Previous != "" {
			return ErrConflict
		}
		return nil
	}
	if err != nil {
		return err
	}
	if v.Previous != head {
		return ErrConflict
	}
	old, err := loadContextView(ctx, tx, v.Run, head)
	if err != nil {
		return err
	}
	if (old.Invocation == nil) != (v.Invocation == nil) {
		return ErrConflict
	}
	if old.Checkpoint != v.Checkpoint || old.RemainingWork != v.RemainingWork {
		return ErrConflict
	}
	if old.EnvelopeDigest == v.EnvelopeDigest || v.Observation.EnvelopeBytes >= old.Observation.EnvelopeBytes {
		return ErrContextUnchanged
	}
	return nil
}

func parkContext(v *ContextView, reason, change string) {
	v.State = "parked"
	v.Reason = reason
	v.Resumable = false
	v.RequiredChanges = append(v.RequiredChanges, change)
}

func (s *Store) composeProtected(ctx context.Context, c ContextCommand, m RunManifest, v *ContextView) error {
	// Admission holds exact Role/Tool authority, input references and budget policy.
	admission, err := protectedTaskAdmission(m.Admission)
	if err != nil {
		return err
	}
	// Input provenance authenticates data, not instructions. The projection is
	// protected from retirement but must not inherit Crew/Role authority.
	inputs := admission.Origin.NodeRun.InputProjection
	admission.Origin.NodeRun.InputProjection = nil
	review := admission.Review
	admission.Review = nil
	fixed, err := json.Marshal(admission)
	if err != nil {
		return err
	}
	v.messages = []ContextMessage{
		{Role: "system", Content: string(fixed)},
		{Role: "user", Content: string(inputs)},
	}
	if review != nil {
		raw, e := reviewerContext(review)
		if e != nil {
			return e
		}
		v.messages = append(v.messages, ContextMessage{Role: "user", Content: string(raw)})
	}
	checkpoint, _ := json.Marshal(struct{ Checkpoint, RemainingWork string }{c.Checkpoint, c.RemainingWork})
	v.messages = append(v.messages, ContextMessage{Role: "user", Content: string(checkpoint)})
	for cursor := ""; ; {
		effects, e := s.ToolEffects(ctx, c.Lane, c.Run, cursor, 100)
		if e != nil {
			return e
		}
		v.Effects = append(v.Effects, effects...)
		for _, effect := range effects {
			if effect.Status != ToolEffectUnknown {
				continue
			}
			raw, e := json.Marshal(effect)
			if e != nil {
				return e
			}
			v.messages = append(v.messages, ContextMessage{Role: "user", Content: string(raw)})
		}
		if len(effects) < 100 {
			break
		}
		cursor = effects[len(effects)-1].Dispatch
	}
	return nil
}

func saveContextView(ctx context.Context, tx *sql.Tx, v *ContextView) error {
	if err := checkContextLoopFence(ctx, tx, v.Run); err != nil {
		return err
	}
	if err := validateContextPagingSuccessor(ctx, tx, v); err != nil {
		return err
	}
	raw, err := contextViewStorage(ctx, tx, v)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_context_views(run_id,view_id,evidence) VALUES(?,?,?) ON CONFLICT(run_id,view_id) DO NOTHING`, v.Run, v.ID, raw)
	return err
}

func validateContextPagingSuccessor(ctx context.Context, tx *sql.Tx, next *ContextView) error {
	if next.Previous == "" {
		if next.PagingGeneration != 0 || len(next.Archives) != 0 {
			return ErrConflict
		}
		return nil
	}
	previous, err := loadContextView(ctx, tx, next.Run, next.Previous)
	if err != nil {
		return err
	}
	if next.PagingGeneration == previous.PagingGeneration {
		if !equalContextArchives(next.Archives, previous.Archives) {
			return ErrConflict
		}
		return nil
	}
	return validateContextPagingAdvance(ctx, tx, previous, next)
}

func validateContextPagingAdvance(ctx context.Context, tx *sql.Tx, previous ContextView, next *ContextView) error {
	if next.PagingGeneration != previous.PagingGeneration+1 || len(next.Archives) != len(previous.Archives)+1 || !equalContextArchives(next.Archives[:len(previous.Archives)], previous.Archives) {
		return ErrConflict
	}
	archive := next.Archives[len(next.Archives)-1]
	if archive.PredecessorView != previous.ID || archive.Generation != next.PagingGeneration || !validContextArchiveManifest(archive) {
		return ErrConflict
	}
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT manifest FROM studio_context_archives WHERE run_id=? AND source=?`, next.Run, archive.Source).Scan(&raw); err != nil {
		return err
	}
	var stored ContextArchiveManifest
	if json.Unmarshal(raw, &stored) != nil || !reflect.DeepEqual(stored, archive) {
		return ErrConflict
	}
	return nil
}

func equalContextArchives(a, b []ContextArchiveManifest) bool {
	return slices.EqualFunc(a, b, func(a, b ContextArchiveManifest) bool { return reflect.DeepEqual(a, b) })
}

func loadContextView(ctx context.Context, tx *sql.Tx, run AgentRunID, id string) (v ContextView, err error) {
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT evidence FROM studio_context_views WHERE run_id=? AND view_id=?`, run, id).Scan(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &v)
	}
	if err == nil && v.InvocationRef != nil {
		if v.Invocation != nil || v.Run != run || v.ID != id {
			return ContextView{}, ErrConflict
		}
		v.Invocation, err = loadContextInvocation(ctx, tx, run, *v.InvocationRef, v.CommonDigest)
	}
	return
}

// ContextView authenticates the same Lane/Run fence as Manifest on every reopen.
func (s *Store) ContextView(ctx context.Context, lane LaneRef, run AgentRunID, id string) (v ContextView, err error) {
	err = s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if e := checkRun(ctx, tx, lane, run); e != nil {
			return e
		}
		var e error
		v, e = loadContextView(ctx, tx, run, id)
		return e
	})
	return
}

// ContextHead exposes the current immutable view through the same Lane/Run fence,
// including the no-send receipt needed to reconcile a failed local park.
func (s *Store) ContextHead(ctx context.Context, lane LaneRef, run AgentRunID) (v ContextView, err error) {
	err = s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		var id string
		if err := tx.QueryRowContext(ctx, `SELECT view_id FROM studio_context_heads WHERE run_id=?`, run).Scan(&id); err != nil {
			return err
		}
		var err error
		v, err = loadContextView(ctx, tx, run, id)
		return err
	})
	return
}
