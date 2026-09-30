package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestAutomaticAdmissionCapturesDefaultBeforeAccounts(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "default.sqlite"))
	c := manifestFixture(t, s)
	var material map[string]any
	if err := json.Unmarshal([]byte(c.Crew.content), &material); err != nil {
		t.Fatal(err)
	}
	route := material["Route"].(map[string]any)
	route["Provider"], route["Protocol"] = "openai", CodexProtocol
	raw, _ := json.Marshal(material)
	captured, err := CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
	c.Crew = captured
	first, err := admitSessionFixture(s, context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PublishRotation(context.Background(), PolicyCaller{"operator", true}, RotationCommand{Command: "global", Provider: "openai", Mode: RotationSequential}); err != nil {
		t.Fatal(err)
	}
	replay, err := admitSessionFixture(s, context.Background(), c)
	if err != nil || !reflect.DeepEqual(first, replay) {
		t.Fatal("re-resolved admission", err)
	}
	c.Origin.WorkExecution.RunID += "-new"
	_, err = admitSessionFixture(s, context.Background(), c)
	if err != nil {
		t.Fatal("new policy not captured", err)
	}
}
func TestEvidenceKindExtensionDoesNotChangeDDL(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "evidence.sqlite"))
	c := manifestFixture(t, s)
	m, err := admitSessionFixture(s, context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	event := EvidenceCommand{Lane: c.Lane, Run: m.ID, Command: "future", Kind: "new_internal_diagnostic", Invocation: "inv", Reference: "safe_reason", Digest: sha256.Sum256([]byte("facts"))}
	first, err := s.appendEvidence(context.Background(), event)
	if err != nil {
		t.Fatal(err)
	}
	same, err := s.appendEvidence(context.Background(), event)
	if err != nil || same.Sequence != first.Sequence {
		t.Fatal("replay", err)
	}
	event.Reference = "different"
	if _, err := s.appendEvidence(context.Background(), event); !errors.Is(err, ErrConflict) {
		t.Fatal("overwrite accepted", err)
	}
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	events, err := reopened.QueryEvidence(context.Background(), c.Lane, m.ID, 0, 10)
	if err != nil || len(events) != 1 || events[0].Kind != "new_internal_diagnostic" || events[0].Sequence != first.Sequence {
		t.Fatal("new kind reopen", events, err)
	}
	for _, kind := range []EvidenceKind{"", "Upper", "a-b", "a\x00", EvidenceKind(strings.Repeat("a", 65)), "한글"} {
		event.Kind, event.Command = kind, "invalid"
		if _, err := s.appendEvidence(context.Background(), event); err == nil {
			t.Fatal("invalid kind", kind)
		}
	}
}
func TestQuotaCheckDoesNotExpireByAge(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name string
		q    QuotaObservation
		want string
	}{
		{"unknown", QuotaObservation{ObservedAt: now}, "quota_observation_required"},
		{"remaining-after-a-day", QuotaObservation{ObservedAt: now.Add(-24 * time.Hour), Windows: []QuotaWindow{{Name: "primary", UsedPercent: new(16.0)}}}, ""},
		{"reset-missing", QuotaObservation{ObservedAt: now, Windows: []QuotaWindow{{Name: "primary", UsedPercent: new(100.0)}}}, "quota_reset_required"},
		{"mixed-resets", QuotaObservation{ObservedAt: now, Windows: []QuotaWindow{{Name: "primary", UsedPercent: new(100.0)}, {Name: "secondary", UsedPercent: new(100.0), ResetAt: now.Add(time.Hour)}}}, "quota_unavailable"},
		{"mixed-resets-reversed", QuotaObservation{ObservedAt: now, Windows: []QuotaWindow{{Name: "secondary", UsedPercent: new(100.0), ResetAt: now.Add(time.Hour)}, {Name: "primary", UsedPercent: new(100.0)}}}, "quota_unavailable"},
		{"future", QuotaObservation{ObservedAt: now.Add(time.Minute), Windows: []QuotaWindow{{Name: "primary", UsedPercent: new(16.0)}}}, "quota_observation_required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := checkedQuotaStatus(tc.q, now); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}
