package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// Large rejected requests remain exact content, not truncated ContextViews.
// Chunk size is a storage implementation bound, never a token/step allowance.
const contextInvocationChunkBytes = 1 << 20

type ContextInvocationRef struct {
	ID     string
	Bytes  int
	Digest [32]byte
}

func contextViewStorage(ctx context.Context, tx *sql.Tx, v *ContextView) ([]byte, error) {
	stored := *v
	raw, err := json.Marshal(stored)
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxManifestBytes && v.State == "parked" && v.Reason == string(ContextCapacityExceeded) && v.Invocation != nil {
		ref, err := storeContextInvocation(ctx, tx, v.Run, *v.Invocation)
		if err != nil {
			return nil, err
		}
		v.InvocationRef = &ref
		stored.Invocation, stored.InvocationRef = nil, &ref
		raw, err = json.Marshal(stored)
		if err != nil {
			return nil, err
		}
	}
	if len(raw) > MaxManifestBytes {
		return nil, errors.New("context metadata exceeds storage bound")
	}
	v.ID = fmt.Sprintf("view-%x", sha256.Sum256(raw))
	stored.ID = v.ID
	return json.Marshal(stored)
}

func storeContextInvocation(ctx context.Context, tx *sql.Tx, run AgentRunID, r InvocationRequest) (ContextInvocationRef, error) {
	raw, err := json.Marshal(r)
	if err != nil {
		return ContextInvocationRef{}, err
	}
	digest := sha256.Sum256(raw)
	ref := ContextInvocationRef{fmt.Sprintf("context-payload-%x", digest), len(raw), digest}
	for offset, ordinal := 0, 0; offset < len(raw); ordinal++ {
		end := min(offset+contextInvocationChunkBytes, len(raw))
		if _, err = tx.ExecContext(ctx, `INSERT INTO studio_context_invocation_chunks VALUES(?,?,?,?) ON CONFLICT(run_id,reference,ordinal) DO NOTHING`, run, ref.ID, ordinal, raw[offset:end]); err != nil {
			return ContextInvocationRef{}, err
		}
		offset = end
	}
	return ref, nil
}

func loadContextInvocation(ctx context.Context, tx *sql.Tx, run AgentRunID, ref ContextInvocationRef, common *[32]byte) (*InvocationRequest, error) {
	if ref.Bytes <= 0 || common == nil || ref.ID != fmt.Sprintf("context-payload-%x", ref.Digest) {
		return nil, ErrConflict
	}
	raw, err := readContextInvocationChunks(ctx, tx, run, ref)
	if err != nil {
		return nil, err
	}
	var r InvocationRequest
	if json.Unmarshal(raw, &r) != nil {
		return nil, ErrConflict
	}
	_, digest, err := CanonicalInvocationRequest(r)
	if err != nil || digest != *common {
		return nil, ErrConflict
	}
	return &r, nil
}

func readContextInvocationChunks(ctx context.Context, tx *sql.Tx, run AgentRunID, ref ContextInvocationRef) ([]byte, error) {
	rows, err := tx.QueryContext(ctx, `SELECT ordinal,content FROM studio_context_invocation_chunks WHERE run_id=? AND reference=? ORDER BY ordinal`, run, ref.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var raw bytes.Buffer
	for expected := 0; rows.Next(); expected++ {
		var ordinal int
		var part []byte
		if err = rows.Scan(&ordinal, &part); err != nil {
			return nil, err
		}
		if ordinal != expected || len(part) == 0 || len(part) > contextInvocationChunkBytes || len(part) > ref.Bytes-raw.Len() {
			return nil, ErrConflict
		}
		raw.Write(part)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if raw.Len() != ref.Bytes || sha256.Sum256(raw.Bytes()) != ref.Digest {
		return nil, ErrConflict
	}
	return raw.Bytes(), nil
}
