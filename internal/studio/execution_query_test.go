package studio

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestExecutionQueryHistoryEvidenceReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "execution.sqlite")
	db, s := openJournal(t, path)
	command := manifestFixture(t, s)
	command.Origin.NodeRun.ClaimToken = "private-claim-authority"
	manifest, err := s.Admit(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	evidence := EvidenceCommand{Lane: command.Lane, Run: manifest.ID, Command: "usage", Kind: EvidenceUsage, Invocation: "invocation", Reference: "usage/1", Digest: [32]byte{1}}
	first, err := s.appendEvidence(ctx, evidence)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := s.appendEvidence(ctx, evidence)
	if err != nil || duplicate != first {
		t.Fatal("duplicate evidence", duplicate, err)
	}
	page, err := s.QueryExecution(ctx, "p", 0, 1)
	if err != nil || len(page.Runs) != 1 || len(page.Events) != 1 || page.Runs[0].ManifestDigest != manifest.Digest {
		t.Fatal(page, err)
	}
	raw, _ := json.Marshal(page)
	if strings.Contains(string(raw), "private-claim-authority") || strings.Contains(string(raw), "workspace") {
		t.Fatal("private admission leaked")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	assertExecutionReopenCursor(t, s, page)
}

func assertExecutionReopenCursor(t *testing.T, s *Store, page ExecutionQuery) {
	t.Helper()
	ctx := context.Background()
	next, err := s.QueryExecution(ctx, "p", page.Next, 1)
	if err != nil || len(next.Events) != 0 || next.Revision != page.Revision {
		t.Fatal("reopen cursor", next, err)
	}
	other, err := s.QueryExecution(ctx, "other", 0, 1)
	if err != nil || len(other.Runs) != 0 || len(other.Events) != 0 {
		t.Fatal("cross Project history", other, err)
	}
	reset, err := s.QueryExecution(ctx, "p", page.Next+100, 1)
	if err != nil || !reset.Reset || len(reset.Events) != 1 {
		t.Fatal("future cursor", reset, err)
	}
}
