package studio

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// CodexDispatchCommand contains immutable invocation material, not an endpoint or
// credential. Production composition remains separate from this executor.
type CodexDispatchCommand struct {
	Claim       *CallExecutionClaim `json:"-"`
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
	recovery  InvocationRecoveryCapabilities
}

func NewCodexExecutor(s *Store, port DispatchPort) *CodexExecutor {
	transport := newCodexHTTPTransport()
	transport.client = s.codexClient(transport.client)
	return &CodexExecutor{store: s, port: port, transport: transport, recovery: CodexRecoveryCapabilities()}
}

func (e *CodexExecutor) Dispatch(ctx context.Context, c CodexDispatchCommand) (out DispatchEvidence, err error) {
	started := time.Now()
	if e.port.Validate == nil || e.port.ApplyAction == nil {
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
	var access []byte
	var workspace string
	err := ctx.Err()
	if err == nil {
		access, workspace, err = e.authorize(ctx, c, selection, out)
	}
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		clear(access)
		out.OAuth.NoDispatch = true
		out.OAuth.WallMilliseconds = oauthElapsedMilliseconds(started)
		if saveErr := e.store.saveDispatch(persist, out); saveErr != nil {
			return out, &unsettledDispatchError{cause: saveErr}
		}
		if settleErr := e.settle(persist, out); settleErr != nil {
			return out, &unsettledDispatchError{cause: errors.Join(err, settleErr)}
		}
		return out, err
	}
	decoded, status, receiveErr := e.transport.execute(ctx, c.Request, wire.Body, string(access), workspace, e.store.runLogPublicSink(ctx, c.Lane, c.Run, out.Dispatch))
	clear(access)
	out.Status = status
	// A fresh detached persistence window starts after network I/O.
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
		return out, &unsettledDispatchError{cause: err}
	}
	// Unknown effects also use normalized settlement; Flow retains their hold.
	if err = e.settle(persist, out); err != nil {
		return out, &unsettledDispatchError{cause: err}
	}
	if receiveErr != nil {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		if retry, err := e.retryCheckpointModelCall(persist, c.Lane, c.Run, out.Dispatch); err != nil {
			return out, modelRetryRecoveryError(err)
		} else if retry {
			return out, errRecoveredSettledFailure
		}
		return out, errors.New("Codex dispatch effect unknown; reservation retained")
	}
	return out, nil
}

type unsettledDispatchError struct{ cause error }

func (e *unsettledDispatchError) Error() string { return e.cause.Error() }
func (e *unsettledDispatchError) Unwrap() error { return e.cause }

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
	if err := e.port.Validate(ctx, out.Reservation, selectedExecutionClaim(out.Reservation.Binding, c.Claim)); err != nil {
		return nil, "", err
	}
	command := SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: selection.Binding.Invocation, Dispatch: selection.Binding.Dispatch, Claim: c.Claim}
	if err := e.store.checkFailureAdmission(ctx, command, selection.Binding.Route, out.OAuth.Grant.CredentialRevision, e.port.AuthorizeFailure); err != nil {
		return nil, "", err
	}
	return e.store.oauthDispatchCredential(ctx, selection, out.OAuth.Grant)
}

// SettleDispatch replays only a durable response, never an intent or HTTP call.
func (e *CodexExecutor) SettleDispatch(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string) error {
	out, response, err := e.store.dispatchEvidence(ctx, lane, run, dispatch)
	if err != nil {
		return err
	}
	if !response {
		if _, err := e.store.confirmedCall(ctx, run, dispatch); err != nil {
			return ErrConflict
		}
	}
	if out.OAuth == nil || e.port.ApplyAction == nil {
		return ErrConflict
	}
	return e.drainSettlement(ctx, run, dispatch)
}
