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

// CallBinding is an opaque Flow reservation request, translated by Bridge.
// Selection identity is the Flow command identity, so crash recovery replays
// exactly one reservation rather than minting another dispatch.
type CallBinding struct {
	Project, CommandID, RunID, ClaimToken string
	Epoch                                 int64
	AgentRun, Invocation, Dispatch        string
	Route                                 SelectionRoute
}
type SelectionRoute struct{ Provider, Group, Account, Model string }
type ReservationResult struct {
	ReservationID, Reason string
	Binding               CallBinding
}
type SelectionCommand struct {
	Claim                *CallExecutionClaim `json:"-"`
	Lane                 LaneRef
	Run                  AgentRunID
	Invocation, Dispatch string
	// Attempt advances only after a durable capacity_wait (never an unknown effect).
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

// Reservation callbacks are installed by trusted Bridge composition, not callers.
// Availability must query Flow's current holds/capacity; it is advisory until Reserve.
type SelectionCapacity struct {
	Available                   bool
	Used, Capacity, Quarantined uint64
}
type ReservationPort struct {
	Guard            func(context.Context, CallExecutionClaim, func() error) error
	CurrentOrigin    func(context.Context, NodeRunRequest) (CallBinding, error)
	AuthorizeFailure func(context.Context, FailureAdmission) error
	Availability     func(context.Context, SelectionRoute) (SelectionCapacity, error)
	Reserve          func(context.Context, CallBinding, CallExecutionClaim) (ReservationResult, error)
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
// It records intent before calling Flow and is safe to retry across either commit.
// A returned receipt is not dispatch permission: current credentials and durable
// dispatch intent remain the HTTP executor's responsibility.
func (s *Store) SelectCall(ctx context.Context, c SelectionCommand, port ReservationPort) (out SelectionReceipt, result ReservationResult, err error) {
	if !validKey(c.Invocation) || !validKey(c.Dispatch) || port.Availability == nil || port.Reserve == nil {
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
		out, err = s.prepareSelection(ctx, c, request, port)
		if err != nil {
			return
		}
	}
	if err = s.checkFailureAdmission(ctx, c, out.Binding.Route, out.CredentialRevision, port.AuthorizeFailure); err != nil {
		return
	}
	result, err = port.Reserve(ctx, out.Binding, selectedExecutionClaim(out.Binding, c.Claim))
	if err != nil {
		return
	}
	if result.Binding != out.Binding || result.ReservationID == "" && !selectionRetryReason(result.Reason) {
		return out, ReservationResult{}, ErrConflict
	}
	err = s.recordReservation(ctx, out.ID, result)
	return
}

func (s *Store) selectAvailableCall(ctx context.Context, c SelectionCommand, port ReservationPort) (SelectionReceipt, ReservationResult, error) {
	for {
		if err := s.nextSelectionAttempt(ctx, &c); err != nil {
			return SelectionReceipt{}, ReservationResult{}, err
		}
		selected, reserved, err := s.SelectCall(ctx, c, port)
		if err != nil || reserved.ReservationID != "" {
			return selected, reserved, err
		}
		if !selectionRetryReason(reserved.Reason) {
			return selected, ReservationResult{}, ErrConflict
		}
	}
}

func selectionRetryReason(reason string) bool {
	return reason == "capacity_wait" || reason == "settlement_confirmation_required"
}

func (s *Store) recordReservation(ctx context.Context, id string, result ReservationResult) error {
	raw, _ := json.Marshal(result)
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var old []byte
		e := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_selection_reservations WHERE selection=?`, id).Scan(&old)
		if e == nil {
			if !bytes.Equal(old, raw) {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_selection_reservations VALUES(?,?)`, id, raw)
		return e
	})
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

func (s *Store) prepareSelection(ctx context.Context, c SelectionCommand, request []byte, port ReservationPort) (out SelectionReceipt, err error) {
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
	if port.CurrentOrigin != nil {
		current, e := port.CurrentOrigin(ctx, *origin)
		if e != nil {
			return out, e
		}
		if bindingExecutionClaim(current) != expected {
			return out, ErrConflict
		}
	}
	candidates, err := s.selectionCandidates(ctx, c, route, port)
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
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_selections VALUES(?,?,?,?,?,?,?,?,?,?)`, id, c.Run, c.Invocation, c.Dispatch, policy.Provider, revision, out.Cursor, request, raw, c.Attempt)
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
