package studio

import (
	"context"
	"database/sql"
)

// EncodedInvocation is an adapter-owned transport envelope and its evidence
// identities. Session composition never interprets its provider-specific bytes.
type EncodedInvocation struct {
	Body                     []byte
	CommonDigest, WireDigest [32]byte
}

// This trusted internal port keeps native encoding, private continuation and
// capacity evidence inside the adapter. The store owns protection and publication.
type invocationContextAdapter interface {
	authorize(context.Context, InvocationContextCommand) error
	encode(context.Context, InvocationContextCommand, InvocationRequest) (InvocationRequest, EncodedInvocation, []RetrievalObservation, error)
	capacity(context.Context, *sql.Tx, InvocationRequest, EncodedInvocation) (ContextObservation, error)
}

type codexContextAdapter struct{ store *Store }

func (a codexContextAdapter) authorize(ctx context.Context, c InvocationContextCommand) error {
	return a.store.authorizeCodexRoute(ctx, c.Lane, c.Run, c.Request)
}

func (a codexContextAdapter) encode(ctx context.Context, c InvocationContextCommand, request InvocationRequest) (InvocationRequest, EncodedInvocation, []RetrievalObservation, error) {
	return a.store.encodeInvocationContext(ctx, c, request)
}

func (a codexContextAdapter) capacity(ctx context.Context, tx *sql.Tx, request InvocationRequest, wire EncodedInvocation) (ContextObservation, error) {
	return admitCodexCapacity(ctx, tx, request, wire)
}
