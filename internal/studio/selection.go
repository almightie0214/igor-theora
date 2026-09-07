package studio

import (
	"bytes"
	"context"
	"database/sql"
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
	Lane                 LaneRef
	Run                  AgentRunID
	Invocation, Dispatch string
	// Attempt advances only after a durable capacity_wait (never an unknown effect).
	Attempt uint32
}
type SelectionReceipt struct {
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
	Available      bool
	Used, Capacity uint64
}
type ReservationPort struct {
	AuthorizeFailure func(context.Context, FailureAdmission) error
	Availability     func(context.Context, SelectionRoute) (SelectionCapacity, error)
	Reserve          func(context.Context, CallBinding) (ReservationResult, error)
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

// SelectCall pins the admitted Crew route and policy, not the latest UI settings.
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
	result, err = port.Reserve(ctx, out.Binding)
	if err != nil {
		return
	}
	if result.Binding != out.Binding || (result.ReservationID == "" && result.Reason != "capacity_wait") {
		return out, ReservationResult{}, ErrConflict
	}
	err = s.recordReservation(ctx, out.ID, result)
	return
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
	continuation                          bool
	Provider, Model                       string
	Protocol, Effort, Tier, ContextPolicy string
	LocalReserveTokens                    uint64
	ToolNamePolicy                        string
	PrivateContinuationPolicy             string
	CatalogRevisions                      map[AccountID]string
	RequiredCapabilities                  []Capability
	ApprovedPool                          []AccountID
	FixedAccount                          AccountID
	Policy                                struct{ ID, Revision string }
}

func (s *Store) selectionMaterial(ctx context.Context, c SelectionCommand) (RunManifest, admittedRoute, uint64, error) {
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	var material struct {
		Route         admittedRoute
		Role, Profile struct{ RequiredCapabilities []Capability }
	}
	if err == nil {
		err = json.Unmarshal(m.Admission.Crew, &material)
	}
	route := material.Route
	if route.Protocol != "" {
		route.RequiredCapabilities = mergeCodexRequirements(route.RequiredCapabilities, material.Role.RequiredCapabilities, material.Profile.RequiredCapabilities)
	}
	revision, e := strconv.ParseUint(route.Policy.Revision, 10, 64)
	if err == nil {
		err = e
	}
	if err == nil && (revision == 0 || route.Policy.ID != route.Provider || (len(route.ApprovedPool) == 0) == (route.FixedAccount == "")) {
		err = ErrConflict
	}
	if err == nil && route.Protocol == "" {
		_, err = ResolveModel(route.Provider, route.Model, route.RequiredCapabilities)
	}
	if err == nil && route.Protocol != "" {
		err = validateCodexRoute(route)
	}
	return m, route, revision, err
}

func (s *Store) prepareSelection(ctx context.Context, c SelectionCommand, request []byte, port ReservationPort) (out SelectionReceipt, err error) {
	manifest, route, revision, err := s.selectionMaterial(ctx, c)
	if err != nil {
		return out, err
	}
	route, err = s.codexRunSelectionRoute(ctx, c, route)
	if err != nil {
		return out, err
	}
	candidates, err := s.selectionCandidates(ctx, c, route, port)
	if err != nil {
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
		policy, e := rotationAt(ctx, tx, route.Provider, revision)
		if e != nil {
			return e
		}
		var cursor uint64
		e = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(cursor),0) FROM studio_selections WHERE provider=? AND policy_revision=?`, route.Provider, revision).Scan(&cursor)
		if e != nil {
			return e
		}
		previous, e := previousAccount(ctx, tx, c.Run)
		if e != nil {
			return e
		}
		choiceCursor, e := codexSelectionCursor(ctx, tx, route, revision, cursor)
		if e != nil {
			return e
		}
		chosen, reason, e := chooseAccount(candidates, policy.Mode, choiceCursor, previous, route.FixedAccount)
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
		origin := manifest.Admission.Origin.NodeRun
		if route.continuation {
			reason = "run_continuity"
		}
		binding := CallBinding{Project: origin.Project, CommandID: id, RunID: origin.RunID, ClaimToken: origin.ClaimToken, Epoch: origin.Epoch, AgentRun: string(c.Run), Invocation: c.Invocation, Dispatch: c.Dispatch, Route: chosen.route}
		out = SelectionReceipt{ID: id, Policy: policy, Cursor: cursor + 1, AccountRevision: current.Revision, CredentialRevision: current.CredentialRevision, Reason: reason, Binding: binding}
		out.Catalog = chosen.catalog
		raw, _ := json.Marshal(out)
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_selections VALUES(?,?,?,?,?,?,?,?,?,?)`, id, c.Run, c.Invocation, c.Dispatch, policy.Provider, revision, out.Cursor, request, raw, c.Attempt)
		return e
	})
	return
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
