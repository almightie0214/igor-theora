package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// CodexDispatchCommand contains immutable invocation material, not an endpoint or
// credential. Production composition remains separate from this executor.
type CodexDispatchCommand struct {
	Lane        LaneRef
	Run         AgentRunID
	Selection   string
	Prepared    AccountSnapshot
	Request     InvocationRequest
	Mappings    []NativeCallMapping
	Private     []CodexPrivateMaterial
	ContextView string
}

type OAuthDispatchEvidence struct {
	StreamFailure                            *CodexStreamFailure `json:",omitempty"`
	HTTPError                                *CodexHTTPError     `json:",omitempty"`
	Grant                                    GrantBinding
	CommonDigest, WireDigest, EvidenceDigest [32]byte
	Request                                  InvocationRequest
	Events                                   []InvocationEvent
	Result                                   InvocationResult
	Mappings                                 []NativeCallMapping
	ProtectedPrivate                         []byte `json:",omitempty"`
	NoDispatch                               bool
	WallMilliseconds                         uint64 `json:",omitempty"`
}

type CodexExecutor struct {
	store     *Store
	port      DispatchPort
	transport *codexHTTPTransport
}

func NewCodexExecutor(s *Store, port DispatchPort) *CodexExecutor {
	transport := newCodexHTTPTransport()
	transport.client = s.codexClient(transport.client)
	return &CodexExecutor{s, port, transport}
}

func (e *CodexExecutor) Dispatch(ctx context.Context, c CodexDispatchCommand) (out DispatchEvidence, err error) {
	started := time.Now()
	if e.port.Validate == nil || e.port.Settle == nil {
		return out, ErrUnavailable
	}
	if c.Request.Scope.Protocol != CodexProtocol {
		return out, ErrUnavailable
	}
	private, err := e.store.resolvePrivateReplay(ctx, c)
	if err != nil {
		return out, e.settleContextParkError(ctx, c, e.refuseUnsentCodex(ctx, c, err))
	}
	defer clearPrivateReplay(private)
	wire, err := EncodeCodexInvocation(c.Request, c.Mappings, private)
	if err != nil && !codexEncodedSizeRejection(c.Request, wire, err) {
		return out, e.settleContextParkError(ctx, c, e.refuseUnsentCodex(ctx, c, err))
	}
	selection, out, err := e.store.beginOAuthDispatch(ctx, c, wire)
	if err != nil {
		if parked := new(codexContextPark); !errors.As(err, &parked) {
			err = e.refuseUnsentCodex(ctx, c, err)
		}
		return out, e.settleContextParkError(ctx, c, err)
	}
	return e.dispatchIntent(ctx, c, wire, selection, out, started)
}

// dispatchIntent owns a committed intent; failures before transport can prove no dispatch.
func (e *CodexExecutor) dispatchIntent(ctx context.Context, c CodexDispatchCommand, wire CodexEncodedInvocation, selection SelectionReceipt, out DispatchEvidence, started time.Time) (DispatchEvidence, error) {
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	// Only this intent owner can prove that transport was never entered.
	execution, stop, err := e.store.oauthExecutionContext(ctx, c.Run, started)
	var access []byte
	var workspace string
	if err == nil {
		defer stop()
		access, workspace, err = e.authorize(execution, c, selection, out)
		if err == nil {
			err = execution.Err()
		}
	}
	if err != nil {
		clear(access)
		out.OAuth.NoDispatch = true
		out.OAuth.WallMilliseconds = oauthElapsedMilliseconds(started)
		if saveErr := e.store.saveDispatch(persist, out); saveErr != nil {
			return out, saveErr
		}
		if settleErr := e.settle(persist, out); settleErr != nil {
			return out, settleErr
		}
		return out, err
	}
	decoded, status, receiveErr := e.transport.execute(execution, c.Request, wire.Body, string(access), workspace)
	clear(access)
	out.Status = status
	// A fresh detached persistence window starts after bounded network I/O.
	cancel()
	persist, cancel = context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if receiveErr == nil {
		receiveErr = captureOAuthResponse(out.OAuth, decoded)
		if receiveErr != nil {
			decoded.StreamFailure = codexCaptureDiagnostic(decoded, receiveErr)
		}
	}
	out.OAuth.HTTPError = decoded.HTTPError
	out.OAuth.StreamFailure = decoded.StreamFailure
	out.OAuth.WallMilliseconds = oauthElapsedMilliseconds(started)
	if err = e.store.saveDispatch(persist, out); err != nil {
		return out, err
	}
	// Unknown effects also use normalized settlement; Flow retains their hold.
	if err = e.settle(persist, out); err != nil {
		return out, err
	}
	if receiveErr != nil {
		return out, errors.New("Codex dispatch effect unknown; reservation retained")
	}
	return out, nil
}

func captureOAuthResponse(out *OAuthDispatchEvidence, decoded CodexDecodedInvocation) error {
	_, digest, err := CanonicalInvocationEvidence(out.Request, decoded.Events)
	if err != nil {
		return err
	}
	if len(decoded.Private) != 0 {
		raw, err := json.Marshal(decoded.Private)
		if err != nil {
			return err
		}
		defer clear(raw)
		out.ProtectedPrivate, err = protectCredential(raw)
		if err != nil {
			return ErrUnavailable
		}
	}
	out.Events, out.Result = decoded.Events, decoded.Result
	out.Mappings, out.EvidenceDigest = decoded.Mappings, digest
	return nil
}

func (e *CodexExecutor) authorize(ctx context.Context, c CodexDispatchCommand, selection SelectionReceipt, out DispatchEvidence) ([]byte, string, error) {
	if err := e.port.Validate(ctx, out.Reservation); err != nil {
		return nil, "", err
	}
	command := SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: selection.Binding.Invocation, Dispatch: selection.Binding.Dispatch}
	if err := e.store.checkFailureAdmission(ctx, command, selection.Binding.Route, out.OAuth.Grant.CredentialRevision, e.port.AuthorizeFailure); err != nil {
		return nil, "", err
	}
	return e.store.oauthDispatchCredential(ctx, selection, out.OAuth.Grant)
}

// SettleDispatch replays only a durable response, never an intent or HTTP call.
func (e *CodexExecutor) SettleDispatch(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string) error {
	out, err := e.store.DispatchEvidence(ctx, lane, run, dispatch)
	if err != nil {
		return err
	}
	if out.OAuth == nil || e.port.Settle == nil {
		return ErrConflict
	}
	var count int
	if err = e.store.db.QueryRowContext(ctx, `SELECT count(*) FROM studio_http_responses WHERE dispatch=?`, dispatch).Scan(&count); err != nil {
		return err
	}
	if count != 1 {
		return ErrConflict
	}
	observation, settlementErr := e.store.quotaSettlement(ctx, run, dispatch)
	if settlementErr == nil {
		return e.settleQuotaObservation(ctx, out.Reservation, observation)
	}
	if !errors.Is(settlementErr, sql.ErrNoRows) {
		return settlementErr
	}
	return e.settle(ctx, out)
}
