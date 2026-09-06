package studio

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

// DispatchPort is trusted Bridge composition: Validate must check the current
// Flow reservation/epoch/token and Settle must issue an idempotent Flow command.
// Neither callback is accepted from model input. Unknown effects retain the hold.
type DispatchPort struct {
	AuthorizeFailure func(context.Context, FailureAdmission) error
	Validate         func(context.Context, ReservationResult) error
	Settle           func(context.Context, ReservationResult, DispatchEvidence) error
}

type HTTPExecutor struct {
	store    *Store
	port     DispatchPort
	client   *http.Client
	endpoint string
}

// NewHTTPExecutor fixes the provider endpoint and disables proxy inheritance,
// redirects and retries. No caller-controlled URL can receive credentials.
func NewHTTPExecutor(store *Store, port DispatchPort) *HTTPExecutor {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &HTTPExecutor{store: store, port: port, endpoint: ChatEndpoint, client: &http.Client{
		Transport: transport, Timeout: 2 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (e *HTTPExecutor) Dispatch(ctx context.Context, c DispatchCommand) (out DispatchEvidence, err error) {
	if e.port.Validate == nil || e.port.Settle == nil {
		return out, ErrUnavailable
	}
	m, err := e.store.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		return out, err
	}
	if m.Admission.Origin.NodeRun.Material == nil {
		return out, ErrContextCapacity
	}
	body, err := EncodeChat(c.Input)
	if err != nil {
		return out, err
	}
	selection, out, err := e.store.beginDispatch(ctx, c, body)
	if err != nil {
		return out, err
	}
	// All failures beyond intent deliberately fence this identity against replay.
	if err = e.port.Validate(ctx, out.Reservation); err != nil {
		return out, err
	}
	command := SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: selection.Binding.Invocation, Dispatch: selection.Binding.Dispatch}
	if err = e.store.checkFailureAdmission(ctx, command, selection.Binding.Route, selection.CredentialRevision, e.port.AuthorizeFailure); err != nil {
		return out, err
	}
	secret, err := e.store.dispatchCredential(ctx, selection)
	if err != nil {
		return out, err
	}
	defer clear(secret)
	if len(secret) == 0 || strings.ContainsAny(string(secret), "\r\n") {
		return out, ErrUnavailable
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, bytes.NewReader(body))
	if err != nil {
		return out, ErrUnavailable
	}
	request.Header.Set("Authorization", "Bearer "+string(secret))
	request.Header.Set("Content-Type", "application/json")
	// No GetBody: an ambiguous transport failure must not trigger automatic replay.
	request.GetBody = nil
	out = e.receive(request, out, c.Input.Model)
	// Caller cancellation must not suppress durable unknown/terminal evidence.
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err = e.store.saveDispatch(persist, out); err != nil {
		return out, err
	}
	if !terminalChat(out.Output.Outcome) {
		return out, errors.New("HTTP dispatch did not prove completion; reservation retained")
	}
	err = e.port.Settle(persist, out.Reservation, out)
	return
}

func terminalChat(outcome ChatOutcome) bool {
	return outcome == Completed || outcome == OutputLimit || outcome == Refused
}

func (e *HTTPExecutor) receive(request *http.Request, out DispatchEvidence, model string) DispatchEvidence {
	response, err := e.client.Do(request)
	request.Header.Del("Authorization")
	if err != nil {
		return out
	}
	defer response.Body.Close()
	out.Status = response.StatusCode
	const maxResponseBytes = 4 << 20
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil || len(body) > maxResponseBytes {
		return out
	}
	decoded, err := DecodeChat(response.StatusCode, body, model)
	if err != nil {
		out.Output.Outcome = ProtocolUnknown
		return out
	}
	out.Output = decoded
	return out
}

// SettleDispatch retries only settlement from durable terminal evidence, never HTTP.
func (e *HTTPExecutor) SettleDispatch(ctx context.Context, lane LaneRef, run AgentRunID, dispatch string) error {
	out, err := e.store.DispatchEvidence(ctx, lane, run, dispatch)
	if err != nil {
		return err
	}
	if !terminalChat(out.Output.Outcome) || e.port.Settle == nil {
		return ErrConflict
	}
	return e.port.Settle(ctx, out.Reservation, out)
}
