package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestContextPayloadIntegrityAndScope(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "payload.sqlite"))
	c, _ := selectionFixture(t, s, true)
	r := codecRequest()
	r.Content[0].Text = strings.Repeat("<", contextInvocationChunkBytes)
	_, common, err := CanonicalInvocationRequest(r)
	if err != nil {
		t.Fatal(err)
	}
	var ref ContextInvocationRef
	if err = s.transaction(ctx, func(tx *sql.Tx) error { var e error; ref, e = storeContextInvocation(ctx, tx, c.Run, r); return e }); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"valid", "length", "scope", "common-digest"} {
		t.Run(mode, func(t *testing.T) {
			candidate, run, digest := ref, c.Run, common
			switch mode {
			case "length":
				candidate.Bytes++
			case "scope":
				run = "foreign-run"
			case "common-digest":
				digest[0] ^= 1
			}
			err := s.transaction(ctx, func(tx *sql.Tx) error { _, e := loadContextInvocation(ctx, tx, run, candidate, &digest); return e })
			if (err == nil) != (mode == "valid") {
				t.Fatal("payload integrity boundary", err)
			}
		})
	}
	if _, err = s.db.Exec(`UPDATE studio_context_invocation_chunks SET content=? WHERE run_id=?`, []byte("changed"), c.Run); err == nil {
		t.Fatal("mutable context chunks")
	}
	if _, err = s.db.Exec(`DELETE FROM studio_context_invocation_chunks WHERE run_id=?`, c.Run); err == nil {
		t.Fatal("deletable context chunks")
	}
	ref.ID = "missing"
	err = s.transaction(ctx, func(tx *sql.Tx) error { _, e := loadContextInvocation(ctx, tx, c.Run, ref, &common); return e })
	if !errors.Is(err, ErrConflict) {
		t.Fatal("unbound payload reference", err)
	}
}

func TestToolContextMessageKeepsUnauthorizedEvidenceInline(t *testing.T) {
	s, c, _ := productionRouteFixture(t)
	source := []byte(strings.Repeat("evidence", 80))
	receipt := ToolResult{Run: c.Run, Invocation: "source-inv", Call: "source-call", Status: ToolSucceeded, Output: source, Digest: sha256.Sum256(source), Size: len(source)}
	raw, _ := json.Marshal(receipt)
	requestDigest := sha256.Sum256([]byte("source request"))
	if _, err := s.db.Exec(`INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt,source) VALUES(?,?,?,?,?)`, c.Run, receipt.Call, requestDigest[:], raw, source); err != nil {
		t.Fatal(err)
	}

	message, err := s.ToolContextMessage(t.Context(), c.Lane, c.Run, receipt.Call, 64)
	if err != nil {
		t.Fatal(err)
	}
	var projection struct {
		Receipt   ToolResult
		ExactOpen string
	}
	if err = json.Unmarshal([]byte(message.Content), &projection); err != nil {
		t.Fatal(err)
	}
	if len(projection.Receipt.Output) != 64 || projection.ExactOpen != "" {
		t.Fatal("consumer without source.read received a dead locator", projection.ExactOpen, len(projection.Receipt.Output))
	}
}
