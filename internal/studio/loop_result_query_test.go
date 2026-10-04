package studio

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestCompletedLoopReadsOnlySealedExactEvidence(t *testing.T) {
	s, c, _ := loopFixture(t)
	m, err := s.Manifest(t.Context(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := s.CompletedLoop(t.Context(), m); err != nil || found {
		t.Fatal(found, err)
	}
	r, _, err := s.beginLoop(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := s.CompletedLoop(t.Context(), m); err != nil || found {
		t.Fatal(found, err)
	}
	r.Run, r.ManifestDigest, r.Outcome = m.ID, m.Digest, "account_unavailable"
	if err := s.saveLoop(t.Context(), &r); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(t.Context(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	got, found, err := reopened.CompletedLoop(t.Context(), m)
	if err != nil || !found || !reflect.DeepEqual(got, r) {
		t.Fatal(got, found, err)
	}
	assertCompletedLoopRejectsCorruption(t, reopened, m, r)
}

func assertCompletedLoopRejectsCorruption(t *testing.T, s *Store, m RunManifest, r LoopResult) {
	t.Helper()
	for _, kind := range []string{"run", "manifest", "output"} {
		bad := r
		switch kind {
		case "run":
			bad.Run = "wrong"
		case "manifest":
			bad.ManifestDigest = [32]byte{9}
		case "output":
			bad.OutputDigest = [32]byte{9}
		}
		raw, err := json.Marshal(bad)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`UPDATE studio_loops SET result=? WHERE run_id=?`, raw, m.ID); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.CompletedLoop(t.Context(), m); err == nil {
			t.Fatal("malformed receipt accepted", kind)
		}
	}
}
