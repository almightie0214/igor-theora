package studio

import (
	"context"
	"database/sql"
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
