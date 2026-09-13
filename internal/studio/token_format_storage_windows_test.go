package studio

import (
	"bytes"
	"context"
	"testing"
)

func TestTokenFormatStorageInitializesExistingAssessment(t *testing.T) {
	s, c, _, request := tokenConductorFixture(t)
	ctx := context.Background()
	invocation := "supervisor-" + request.ID
	before, err := s.supervisorCrew(ctx, c.Run, invocation)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DROP VIEW studio_token_invocations; DROP TABLE studio_token_corrections`); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	after, err := reopened.supervisorCrew(ctx, c.Run, invocation)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("initialization changed the frozen supervisor", err)
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_token_corrections`).Scan(&count); err != nil || count != 0 {
		t.Fatal("initialization invented correction history", count, err)
	}
}

func TestTokenFormatStorageMalformedLinkRollsBack(t *testing.T) {
	s, _, _, _ := tokenConductorFixture(t)
	if _, err := s.db.Exec(`DROP VIEW studio_token_invocations; DROP TABLE studio_token_corrections; CREATE TABLE studio_token_corrections(invocation TEXT PRIMARY KEY,event TEXT,previous TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(context.Background(), s.db); err == nil {
		t.Fatal("malformed correction storage accepted")
	}
	var views int
	if err := s.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='view' AND name='studio_token_invocations'`).Scan(&views); err != nil || views != 0 {
		t.Fatal("failed initialization was not rolled back", views, err)
	}
}
