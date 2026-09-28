package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
)

// CallBinding is Studio's immutable operation identity. Flow claim fields bind
// the operation to its admitted NodeRun without making Flow the call owner.
type CallBinding struct {
	Project, CommandID, RunID, ClaimToken string
	Epoch                                 int64
	AgentRun, Invocation, Dispatch        string
	Route                                 SelectionRoute
}
type SelectionRoute struct{ Provider, Group, Account, Model string }
type CallOperation struct {
	OperationID string
	Binding     CallBinding
}
type SelectionCommand struct {
	Claim                *CallExecutionClaim `json:"-"`
	Lane                 LaneRef
	Run                  AgentRunID
	Invocation, Dispatch string
	// Attempt advances only after durable Studio no-send evidence.
	Attempt uint32
}
type SelectionReceipt struct {
	PreviousInvocation string `json:",omitempty"`
	ID                 string
	Policy             RotationSnapshot
	Cursor             uint64
	AccountRevision    uint64
	CredentialRevision string
	Reason             string
	Binding            CallBinding
	Catalog            *CatalogRoute `json:",omitempty"`
}

type SelectionCapacity struct {
	Available                   bool
	Used, Capacity, Quarantined uint64
}

func selectionReplay(ctx context.Context, tx *sql.Tx, c SelectionCommand, request []byte) (out SelectionReceipt, found bool, err error) {
	var old, raw []byte
	err = tx.QueryRowContext(ctx, `SELECT request,receipt FROM studio_selections WHERE (invocation=? OR dispatch=?) AND attempt=?`, c.Invocation, c.Dispatch, c.Attempt).Scan(&old, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, validateSelectionAttempt(ctx, tx, c)
	}
	if err != nil {
		return out, false, err
	}
	if !bytes.Equal(old, request) {
		return out, true, ErrConflict
	}
	err = json.Unmarshal(raw, &out)
	return out, true, err
}

// SelectCall preserves the admitted Crew route and reads current global policy.
// It records the operation atomically and is safe to retry after a crash.
// A returned receipt is not dispatch permission: current credentials and durable
// dispatch intent remain the HTTP executor's responsibility.
func (s *Store) SelectCall(ctx context.Context, c SelectionCommand) (out SelectionReceipt, result CallOperation, err error) {
	if !validKey(c.Invocation) || !validKey(c.Dispatch) {
		return out, result, ErrConflict
	}
	request, _ := json.Marshal(c)
	var found bool
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if e := checkRun(ctx, tx, c.Lane, c.Run); e != nil {
			return e
		}
		var e error
		out, found, e = selectionReplay(ctx, tx, c, request)
		return e
	})
	if err != nil {
		return
	}
	if !found {
		out, err = s.prepareSelection(ctx, c, request)
		if err != nil {
			return
		}
	}
	if err = s.checkFailureAdmission(ctx, c, out.Binding.Route, out.CredentialRevision); err != nil {
		return
	}
	result, err = s.selectionOperation(ctx, out.ID)
	return
}

func (s *Store) selectAvailableCall(ctx context.Context, c SelectionCommand) (SelectionReceipt, CallOperation, error) {
	if err := s.nextSelectionAttempt(ctx, &c); err != nil {
		return SelectionReceipt{}, CallOperation{}, err
	}
	return s.SelectCall(ctx, c)
}

func (s *Store) selectionOperation(ctx context.Context, id string) (out CallOperation, err error) {
	var raw []byte
	err = s.db.QueryRowContext(ctx, `SELECT receipt FROM studio_call_operations WHERE selection=?`, id).Scan(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return
}

type admittedRoute struct {
	Provider, Model        string
	Protocol, Effort, Tier string
	RequiredCapabilities   []Capability
}

// Execution accepts only the current route shape. Unknown snapshot fields are
// rejected without rewriting the stored admission or interpreting old policy.
func (r *admittedRoute) UnmarshalJSON(data []byte) error {
	type routeFields admittedRoute
	var wire struct {
		Role string
		*routeFields
	}
	wire.routeFields = (*routeFields)(r)
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode(&wire)
}

func (s *Store) selectionMaterial(ctx context.Context, c SelectionCommand) (RunManifest, admittedRoute, uint64, error) {
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err == nil && c.Invocation != "" {
		var supervisor []byte
		supervisor, err = s.supervisorCrew(ctx, c.Run, c.Invocation)
		if supervisor != nil {
			m.Admission.Crew = supervisor
		}
	}
	var material struct {
		Route admittedRoute
		Role  struct{ RequiredCapabilities []Capability }
	}
	if err == nil {
		err = json.Unmarshal(m.Admission.Crew, &material)
	}
	route := material.Route
	route.RequiredCapabilities = mergeCodexRequirements(route.RequiredCapabilities, material.Role.RequiredCapabilities)
	revision := uint64(0)
	if err == nil {
		err = validateCodexRoute(route)
	}
	return m, route, revision, err
}

func (s *Store) prepareSelection(ctx context.Context, c SelectionCommand, request []byte) (out SelectionReceipt, err error) {
	manifest, route, revision, err := s.selectionMaterial(ctx, c)
	if err != nil {
		return out, err
	}
	origin := manifest.Admission.Origin.NodeRun
	expected := originExecutionClaim(origin)
	if c.Claim != nil {
		expected = *c.Claim
	}
	if expected.Project != origin.Project || expected.RunID != origin.RunID {
		return out, ErrConflict
	}
	originBinding := CallBinding{Project: expected.Project, RunID: expected.RunID, Epoch: expected.Epoch, ClaimToken: expected.ClaimToken}
	candidates, err := s.selectionCandidates(ctx, c, route)
	if err != nil {
		if errors.Is(err, ErrAccountUnavailable) {
			return out, &codexSelectionRefusal{command: c, cause: err}
		}
		return out, err
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		replay, found, e := selectionReplay(ctx, tx, c, request)
		if e != nil {
			return e
		}
		if found {
			out = replay
			return nil
		}
		policy, e := resolveAccountPolicy(ctx, tx, route.Provider)
		if e != nil {
			return e
		}
		revision = policy.Revision
		var cursor uint64
		e = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(cursor),0) FROM studio_selections WHERE provider=? AND policy_revision=?`, route.Provider, revision).Scan(&cursor)
		if e != nil {
			return e
		}
		previous, e := previousAccount(ctx, tx, c.Run)
		if e != nil {
			return e
		}
		chosen, reason, e := chooseAccount(candidates, policy.Mode, cursor, previous)
		if e != nil {
			return e
		}
		current, e := accountAt(ctx, tx, chosen.account.ID)
		if e != nil {
			return e
		}
		if current.Revision != chosen.account.Revision {
			return ErrConflict
		}
		id, e := newID("selection-")
		if e != nil {
			return e
		}
		binding := CallBinding{Project: originBinding.Project, CommandID: id, RunID: originBinding.RunID, ClaimToken: originBinding.ClaimToken, Epoch: originBinding.Epoch, AgentRun: string(c.Run), Invocation: selectionAttemptIdentity(c.Invocation, c.Attempt), Dispatch: selectionAttemptIdentity(c.Dispatch, c.Attempt), Route: chosen.route}
		out = SelectionReceipt{ID: id, Policy: policy, Cursor: cursor + 1, AccountRevision: current.Revision, CredentialRevision: current.CredentialRevision, Reason: reason, Binding: binding}
		out.PreviousInvocation, e = previousInvocation(ctx, tx, c.Run)
		if e != nil {
			return e
		}
		out.Catalog = chosen.catalog
		raw, _ := json.Marshal(out)
		if _, e = tx.ExecContext(ctx, `INSERT INTO studio_selections VALUES(?,?,?,?,?,?,?,?,?,?)`, id, c.Run, c.Invocation, c.Dispatch, policy.Provider, revision, out.Cursor, request, raw, c.Attempt); e != nil {
			return e
		}
		operation, _ := json.Marshal(CallOperation{OperationID: id, Binding: binding})
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_call_operations VALUES(?,?)`, id, operation)
		return e
	})
	return
}

func selectionAttemptIdentity(value string, attempt uint32) string {
	if attempt == 0 {
		return value
	}
	digest := sha256.Sum256([]byte(value + "/" + strconv.FormatUint(uint64(attempt), 10)))
	return "selection-attempt-" + hex.EncodeToString(digest[:])
}

func previousAccount(ctx context.Context, tx *sql.Tx, run AgentRunID) (AccountID, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_selections WHERE run_id=? ORDER BY rowid DESC LIMIT 1`, run).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var receipt SelectionReceipt
	if err = json.Unmarshal(raw, &receipt); err != nil {
		return "", err
	}
	return AccountID(receipt.Binding.Route.Account), nil
}

func previousInvocation(ctx context.Context, tx *sql.Tx, run AgentRunID) (string, error) {
	var invocation string
	err := tx.QueryRowContext(ctx, `SELECT invocation FROM studio_selections WHERE run_id=? ORDER BY rowid DESC LIMIT 1`, run).Scan(&invocation)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return invocation, err
}
