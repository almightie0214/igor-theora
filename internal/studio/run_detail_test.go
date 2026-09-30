package studio

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRunDetailPrivateBoundary(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "detail.sqlite")
	db, s := openJournal(t, path)
	c := manifestFixture(t, s)
	c.Origin.WorkExecution.ClaimToken = "private-claim-authority"
	c.ContextView = "private-context"
	m, err := admitSessionFixture(s, ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.QueryRunDetail(ctx, c.Lane, m.ID, 0, 10)
	if err != nil || got.Manifest.ManifestDigest != m.Digest || got.Manifest.Execution != c.Origin.WorkExecution.RunID {
		t.Fatal(got, err)
	}
	raw, _ := json.Marshal(got)
	for _, secret := range []string{"private-claim-authority", "private-context", "ProtectedPrivate", "ClaimToken"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("private evidence leaked", secret)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	reopened, err := s.QueryRunDetail(ctx, c.Lane, m.ID, 0, 10)
	if err != nil || !reflect.DeepEqual(got, reopened) {
		t.Fatal("reopen changed history", err)
	}
	foreign := c.Lane
	foreign.Room.Project = "foreign"
	if _, err = s.QueryRunDetail(ctx, foreign, m.ID, 0, 10); err == nil {
		t.Fatal("foreign Project accepted")
	}
}
