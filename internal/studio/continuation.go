package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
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
	Input                     ChatInput
	Recent                    []ChatMessage
}

type ContextView struct {
	ID                                  string
	Run                                 AgentRunID
	ManifestDigest                      [32]byte
	Previous, Checkpoint, RemainingWork string
	State, Reason                       string
	Resumable                           bool
	RequiredChanges                     []string
	EnvelopeDigest                      [32]byte
	Observation                         ContextObservation
	Effects                             []ToolEffect
	Input                               ChatInput
	Invocation                          *InvocationRequest    `json:",omitempty"`
	CommonDigest                        *[32]byte             `json:",omitempty"`
	Rejected                            *ContextRejection     `json:",omitempty"`
	InvocationRef                       *ContextInvocationRef `json:",omitempty"`
}

// ComposeContext publishes an immutable portable candidate, not dispatch authority
// or a Flow resume command. It keeps all effect identities and source digests;
// no capacity outcome settles effects or releases a reservation.
func (s *Store) ComposeContext(ctx context.Context, c ContextCommand) (ContextView, error) {
	m, route, _, err := s.selectionMaterial(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run})
	if err != nil {
		return ContextView{}, err
	}
	if c.Input.Model != route.Model || len(c.Input.Messages) != 0 || c.Checkpoint == "" || c.RemainingWork == "" {
		return ContextView{}, ErrConflict
	}
	c.Input.Required = route.RequiredCapabilities
	v := ContextView{Run: c.Run, ManifestDigest: m.Digest, Previous: c.Previous, Checkpoint: c.Checkpoint, RemainingWork: c.RemainingWork, Input: c.Input}
	materialCapacity := false
	if err = s.composeProtected(ctx, c, m, &v); err != nil {
		if !errors.Is(err, ErrContextCapacity) {
			return ContextView{}, err
		}
		materialCapacity = true
		v.Input.Messages = []ChatMessage{{Role: "system", Content: "Required immutable task material unavailable; no execution authorized."}}
		v.Effects, err = s.materialCapacityEffects(ctx, c)
		if err != nil {
			return ContextView{}, err
		}
	}
	body, err := EncodeChat(v.Input)
	if err != nil && !errors.Is(err, ErrContextCapacity) {
		return ContextView{}, err
	}
	v.EnvelopeDigest = sha256.Sum256(body)
	v.Observation, _ = MeasureContext(v.Input, body)
	v.State = "ready"
	if materialCapacity || errors.Is(err, ErrContextCapacity) {
		parkContext(&v, string(ContextCapacityExceeded), "reduce retireable history or admit an authorized larger route")
	}
	for _, effect := range v.Effects {
		if effect.Status == ToolEffectUnknown {
			parkContext(&v, string(EffectUnknown), "reconcile unresolved Tool effects before resume")
			break
		}
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if e := checkRun(ctx, tx, c.Lane, c.Run); e != nil {
			return e
		}
		if e := rejectRepeatedContext(ctx, tx, c.Run, v.EnvelopeDigest); e != nil {
			if !errors.Is(e, ErrContextCapacity) {
				return e
			}
			parkContext(&v, string(ContextCapacityExceeded), "replace provider-rejected envelope")
		}
		if e := validateContextHead(ctx, tx, &v); e != nil {
			return e
		}
		if e := saveContextView(ctx, tx, &v); e != nil {
			return e
		}
		_, e := tx.ExecContext(ctx, `INSERT INTO studio_context_heads(run_id,view_id) VALUES(?,?) ON CONFLICT(run_id) DO UPDATE SET view_id=excluded.view_id`, v.Run, v.ID)
		return e
	})
	return v, err
}

// The durable head is authoritative: callers cannot reset continuation by omitting
// Previous or compare against a larger ancestor. Validation and advancement share
// the publication transaction, including competing Store instances.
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
	if old.Checkpoint != v.Checkpoint || old.RemainingWork != v.RemainingWork || old.Input.MaxOutputTokens != v.Input.MaxOutputTokens {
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
	fixed, err := json.Marshal(admission)
	if err != nil {
		return err
	}
	v.Input.Messages = []ChatMessage{{Role: "system", Content: string(fixed)}}
	checkpoint, _ := json.Marshal(struct{ Checkpoint, RemainingWork string }{c.Checkpoint, c.RemainingWork})
	v.Input.Messages = append(v.Input.Messages, ChatMessage{Role: "user", Content: string(checkpoint)})
	for cursor := ""; ; {
		effects, e := s.ToolEffects(ctx, c.Lane, c.Run, cursor, 100)
		if e != nil {
			return e
		}
		v.Effects = append(v.Effects, effects...)
		for _, effect := range effects {
			raw, e := json.Marshal(effect)
			if e != nil {
				return e
			}
			v.Input.Messages = append(v.Input.Messages, ChatMessage{Role: "user", Content: string(raw)})
			if effect.Kind == "file" {
				message, e := s.ToolContextMessage(ctx, c.Lane, c.Run, effect.Call, 256)
				if e != nil {
					return e
				}
				v.Input.Messages = append(v.Input.Messages, message)
			}
		}
		if len(effects) < 100 {
			break
		}
		cursor = effects[len(effects)-1].Dispatch
	}
	v.Input.Messages = append(v.Input.Messages, c.Recent...)
	return nil
}

func saveContextView(ctx context.Context, tx *sql.Tx, v *ContextView) error {
	raw, err := contextViewStorage(ctx, tx, v)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO studio_context_views(run_id,view_id,evidence) VALUES(?,?,?) ON CONFLICT(run_id,view_id) DO NOTHING`, v.Run, v.ID, raw)
	return err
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
	err = s.transaction(ctx, func(tx *sql.Tx) error {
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
	err = s.transaction(ctx, func(tx *sql.Tx) error {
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
