package studio

import (
	"context"
	"time"
)

// transmitCall owns one committed intent. Domain-specific retry and projection
// remain with the caller; response persistence always uses the original call.
func (e *CodexExecutor) transmitCall(ctx context.Context, request InvocationRequest, wire EncodedInvocation, out DispatchEvidence, configurationRevision uint64, sink RunLogPublicSink, authorize func() ([]byte, string, error), started time.Time) (DispatchEvidence, error) {
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	// Only this intent owner can prove that transport was never entered.
	var access []byte
	var workspace string
	err := ctx.Err()
	if err == nil {
		access, workspace, err = authorize()
	}
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		clear(access)
		out.Invocation.NoDispatch = true
		out.Invocation.WallMilliseconds = oauthElapsedMilliseconds(started)
		if saveErr := e.store.saveDispatch(persist, out); saveErr != nil {
			return out, &unsettledDispatchError{cause: saveErr}
		}
		return out, err
	}
	decoded, status, receiveErr := e.transport.execute(ctx, request, wire.Body, string(access), workspace, sink)
	clear(access)
	out.Status = status
	// A fresh detached persistence window starts after network I/O.
	cancel()
	persist, cancel = context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if receiveErr == nil {
		receiveErr = captureOAuthResponse(&out, decoded)
		if receiveErr != nil {
			decoded.StreamFailure = codexCaptureDiagnostic(decoded, receiveErr)
		}
	}
	bindCodexResponseQuota(decoded.Quota, out, configurationRevision)
	out.OAuth.Quota = decoded.Quota
	out.OAuth.HTTPError = decoded.HTTPError
	out.OAuth.StreamFailure = decoded.StreamFailure
	out.Invocation.WallMilliseconds = oauthElapsedMilliseconds(started)
	if err = e.store.saveDispatch(persist, out); err != nil {
		return out, &unsettledDispatchError{cause: err}
	}
	return out, receiveErr
}
